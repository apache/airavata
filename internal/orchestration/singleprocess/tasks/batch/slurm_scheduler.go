/**
*
* Licensed to the Apache Software Foundation (ASF) under one
* or more contributor license agreements. See the NOTICE file
* distributed with this work for additional information
* regarding copyright ownership. The ASF licenses this file
* to you under the Apache License, Version 2.0 (the
* "License"); you may not use this file except in compliance
* with the License. You may obtain a copy of the License at
*
* http://www.apache.org/licenses/LICENSE-2.0
*
* Unless required by applicable law or agreed to in writing,
* software distributed under the License is distributed on an
* "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
* KIND, either express or implied. See the License for the
* specific language governing permissions and limitations
* under the License.
 */

package batch

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path"
	"regexp"
	"strings"

	applicationmodel "github.com/apache/airavata/api/application/model"
	applicationrepo "github.com/apache/airavata/api/application/repository"
	computerepo "github.com/apache/airavata/api/compute/repository"
	model "github.com/apache/airavata/api/process/model"
	"github.com/apache/airavata/internal/orchestration/singleprocess/execution"
	ssh "github.com/apache/airavata/internal/ssh"
)

// slurmScheduler is the Scheduler for a Slurm cluster reached over SSH: it
// renders an sbatch script, uploads it to the head node and submits it there,
// and cancels jobs with scancel.
type slurmScheduler struct {
	clusterConfigs   *computerepo.SlurmClusterConfigRepository
	batchDeployments *applicationrepo.BatchDeploymentRepository
	templates        *applicationrepo.TemplateRepository
	sshContext       *ssh.GlobalSSHContext
}

// NewSlurmScheduler returns the Scheduler for Slurm clusters.
func NewSlurmScheduler(
	clusterConfigs *computerepo.SlurmClusterConfigRepository,
	batchDeployments *applicationrepo.BatchDeploymentRepository,
	templates *applicationrepo.TemplateRepository,
	sshContext *ssh.GlobalSSHContext,
) Scheduler {
	return &slurmScheduler{
		clusterConfigs:   clusterConfigs,
		batchDeployments: batchDeployments,
		templates:        templates,
		sshContext:       sshContext,
	}
}

// Prepare renders the process's sbatch script.
func (s *slurmScheduler) Prepare(ctx context.Context, req PrepareRequest) (string, error) {
	return s.slurmScript(ctx, req.Process, req.GlobalJobConfigs)
}

// Submit uploads the script to the cluster and submits it with sbatch, run from
// the job's working directory so that relative paths in the script land beside
// the staged inputs.
func (s *slurmScheduler) Submit(ctx context.Context, req SubmitRequest) (string, error) {
	process := req.Process

	scriptPath := fmt.Sprintf("/tmp/%s.slurm", process.ID)
	if err := os.WriteFile(scriptPath, []byte(req.Artifact), 0644); err != nil {
		slog.Error("Failed to write slurm script to temporary location", "processId", process.ID, "error", err)
		return "", err
	}
	defer os.Remove(scriptPath)

	clusterConfig, err := s.clusterConfigs.FindByID(ctx, process.BatchProcess.SlurmClusterConfigID)
	if err != nil {
		slog.Error("Failed to retrieve slurm cluster config for submitting batch job", "processId", process.ID, "error", err)
		return "", err
	}

	slog.Info("Retrieved slurm cluster config for batch job", "processId", process.ID, "clusterConfigId", clusterConfig.ID)

	dialConfig := ssh.NewSSHDialConfig(
		clusterConfig.SlurmCluster.HeadnodeHost,
		clusterConfig.SlurmCluster.HeadnodePort,
		clusterConfig.LoginUser,
		*clusterConfig.SSHCredential,
		*process.OwnerID,
	)

	slog.Info("Creating job working directory through SSH", "processId", process.ID, "destinationDirectory", req.WorkingDir)
	if err := ssh.CreateDirectorySSH(ctx, dialConfig, s.sshContext, req.WorkingDir); err != nil {
		slog.Error("Failed to create destination directory through SSH", "processId", process.ID,
			"destinationDirectory", req.WorkingDir, "error", err)
		return "", err
	}

	scriptUploadPath := path.Join(req.WorkingDir, "script.slurm")
	slog.Info("Uploading slurm script to cluster", "processId", process.ID, "scriptPath", scriptPath, "remotePath", scriptUploadPath)
	if err := ssh.UploadFileToSCP(ctx, dialConfig, s.sshContext, scriptPath, scriptUploadPath); err != nil {
		slog.Error("Failed to upload slurm script to cluster", "processId", process.ID, "remotePath", scriptUploadPath, "error", err)
		return "", err
	}

	slog.Info("Uploaded slurm script to cluster", "processId", process.ID, "scriptPath", scriptPath, "remotePath", scriptUploadPath)
	slog.Info("Submitting slurm script to cluster", "processId", process.ID, "remotePath", scriptUploadPath)

	sbatchPath := "sbatch"
	if clusterConfig.SlurmCluster.SlurmHome != nil && strings.TrimSpace(*clusterConfig.SlurmCluster.SlurmHome) != "" {
		sbatchPath = path.Join(*clusterConfig.SlurmCluster.SlurmHome, "sbatch")
	}

	// sbatch is run from the working directory so that a script writing relative paths —
	// and the job's own stdout and stderr files — land beside the staged inputs rather
	// than in the login user's home.
	submitCommand := "cd " + ssh.ShellQuote(req.WorkingDir) + " && " + ssh.ShellQuote(sbatchPath) + " " + ssh.ShellQuote(scriptUploadPath)

	stdout, stderr, err := ssh.RunSSHCommand(ctx, dialConfig, s.sshContext, submitCommand,
		fmt.Sprintf("ssh sbatch %s@%s:%s", clusterConfig.LoginUser, clusterConfig.SlurmCluster.HeadnodeHost, scriptUploadPath))
	if err != nil {
		slog.Error("Failed to submit slurm script to cluster", "processId", process.ID, "remotePath", scriptUploadPath, "stdout", stdout, "stderr", stderr, "error", err)
		return "", err
	}

	jobID, err := parseSbatchJobID(stdout)
	if err != nil {
		slog.Error("Failed to read job id from sbatch output", "processId", process.ID, "stdout", stdout, "stderr", stderr, "error", err)
		return "", fmt.Errorf("%w: %v", ErrJobIDUnreadable, err)
	}
	return jobID, nil
}

// Cancel asks the cluster's scheduler to cancel one job, over SSH under the
// identity the process submitted it with.
func (s *slurmScheduler) Cancel(ctx context.Context, req CancelRequest) error {
	process := req.Process

	clusterConfig, err := s.clusterConfigs.FindByID(ctx, process.BatchProcess.SlurmClusterConfigID)
	if err != nil {
		return fmt.Errorf("cluster config %s of process %s could not be read: %w",
			process.BatchProcess.SlurmClusterConfigID, process.ID, err)
	}
	if process.OwnerID == nil || clusterConfig.SSHCredential == nil {
		return fmt.Errorf("process %s has no owner or credential to cancel its job under", process.ID)
	}
	dialConfig := ssh.NewSSHDialConfig(
		clusterConfig.SlurmCluster.HeadnodeHost,
		clusterConfig.SlurmCluster.HeadnodePort,
		clusterConfig.LoginUser,
		*clusterConfig.SSHCredential,
		*process.OwnerID,
	)

	scancelPath := "scancel"
	if clusterConfig.SlurmCluster.SlurmHome != nil && strings.TrimSpace(*clusterConfig.SlurmCluster.SlurmHome) != "" {
		scancelPath = path.Join(*clusterConfig.SlurmCluster.SlurmHome, "scancel")
	}
	command := ssh.ShellQuote(scancelPath) + " " + ssh.ShellQuote(req.JobID)

	stdout, stderr, err := ssh.RunSSHCommand(ctx, dialConfig, s.sshContext, command,
		fmt.Sprintf("ssh scancel %s@%s:%s", clusterConfig.LoginUser, clusterConfig.SlurmCluster.HeadnodeHost, req.JobID))
	if err != nil {
		if scancelGone.MatchString(stderr) || scancelGone.MatchString(stdout) {
			slog.Info("Scheduler no longer holds the job; treating it as cancelled", "processId", process.ID,
				"jobId", req.JobID, "stderr", strings.TrimSpace(stderr))
			return nil
		}
		return err
	}
	return nil
}

// slurmScript reads the deployment, template and cluster config a run needs and
// renders its sbatch script.
func (s *slurmScheduler) slurmScript(ctx context.Context, process *model.Process, globalJobConfigs *execution.GlobalJobConfigs) (string, error) {
	batch := process.BatchProcess

	if batch.DeploymentID == nil {
		return "", fmt.Errorf("batch process %s names no deployment", batch.ID)
	}
	deployment, err := s.batchDeployments.FindByID(ctx, *batch.DeploymentID)
	if err != nil {
		return "", fmt.Errorf("deployment %s of process %s could not be read: %w", *batch.DeploymentID, process.ID, err)
	}

	clusterConfig, err := s.clusterConfigs.FindByID(ctx, batch.SlurmClusterConfigID)
	if err != nil {
		return "", fmt.Errorf("cluster config %s of process %s could not be read: %w", batch.SlurmClusterConfigID, process.ID, err)
	}

	var template *applicationmodel.Template
	if deployment.TemplateID != nil {
		template, err = s.templates.FindByID(ctx, *deployment.TemplateID)
		if err != nil {
			return "", fmt.Errorf("template %s of deployment %s could not be read: %w", *deployment.TemplateID, deployment.ID, err)
		}
	}

	slog.Info("Building slurm script for process", "processId", process.ID)
	return buildSlurmScript(process, deployment, template, clusterConfig, globalJobConfigs)
}

// sbatchJobID matches the line sbatch prints when it accepts a script: "Submitted batch
// job 4242", which on a federated install carries a trailing " on cluster <name>".
var sbatchJobID = regexp.MustCompile(`Submitted batch job (\d+)`)

// parseSbatchJobID reads the scheduler's job id out of what sbatch printed.
//
// The line is searched for rather than the whole output matched: a login shell is free
// to print a banner, a module load notice or a warning before it, and none of that makes
// the submission any less successful.
func parseSbatchJobID(out string) (string, error) {
	match := sbatchJobID.FindStringSubmatch(out)
	if match == nil {
		return "", fmt.Errorf("sbatch announced no job id, and its output was %q", strings.TrimSpace(out))
	}
	return match[1], nil
}

// scancelGone matches what scancel prints for a job the scheduler no longer holds:
// one that has finished, or has aged out of its memory. Either way it is not running,
// which is all a cancellation asks for.
var scancelGone = regexp.MustCompile(`(?i)already completing or completed|invalid job id`)
