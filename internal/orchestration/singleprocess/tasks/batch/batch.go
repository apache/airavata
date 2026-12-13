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

// Package batch holds the tasks that act on a batch job through its cluster's
// scheduler: building the submission script, submitting it and cancelling it.
package batch

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/cschleiden/go-workflows/workflow"

	applicationmodel "github.com/apache/airavata/api/application/model"
	applicationrepo "github.com/apache/airavata/api/application/repository"
	computerepo "github.com/apache/airavata/api/compute/repository"
	model "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	"github.com/apache/airavata/internal/orchestration/singleprocess/execution"
	ssh "github.com/apache/airavata/internal/ssh"
)

// Tasks carries out the batch tasks of a process. Its methods are workflow activities.
type Tasks struct {
	processes           *processrepo.ProcessRepository
	jobSubmissionTasks  *processrepo.JobSubmissionTaskRepository
	slurmClusterConfigs *computerepo.SlurmClusterConfigRepository
	batchDeployments    *applicationrepo.BatchDeploymentRepository
	templates           *applicationrepo.TemplateRepository
	batchStatus         *processrepo.BatchJobStatusRepository
	sshContext          *ssh.GlobalSSHContext
	tracker             *execution.TaskTracker
}

// New returns the batch tasks over the given repositories.
func New(processes *processrepo.ProcessRepository,
	jobSubmissionTasks *processrepo.JobSubmissionTaskRepository,
	slurmClusterConfigs *computerepo.SlurmClusterConfigRepository,
	batchDeployments *applicationrepo.BatchDeploymentRepository,
	templates *applicationrepo.TemplateRepository,
	batchStatus *processrepo.BatchJobStatusRepository,
	sshContext *ssh.GlobalSSHContext,
	tracker *execution.TaskTracker,
) *Tasks {
	return &Tasks{
		processes:           processes,
		jobSubmissionTasks:  jobSubmissionTasks,
		slurmClusterConfigs: slurmClusterConfigs,
		batchDeployments:    batchDeployments,
		templates:           templates,
		batchStatus:         batchStatus,
		sshContext:          sshContext,
		tracker:             tracker,
	}
}

type SubmitBatchJobParameters struct {
	ProcessID      string
	ExecutablePath string
	Arguments      []string
	Environment    map[string]string
}

// SubmitBatchJob builds the process's submission script, uploads it and submits it,
// recording the task's status as it goes.
func (a *Tasks) SubmitBatchJob(ctx context.Context, executionContext *execution.Context, processID string, taskID string) (*execution.Context, error) {
	return a.tracker.Track(ctx, processID, taskID, model.TaskTypeJobSubmission, executionContext, func() (*execution.Context, error) {
		return a.submitBatchJob(ctx, executionContext, processID, taskID)
	})
}

func (a *Tasks) submitBatchJob(ctx context.Context, executionContext *execution.Context, processID string, taskID string) (*execution.Context, error) {
	slog.Info("Starting to submit batch job", "taskId", taskID, "processId", processID)

	process, err := execution.FindBatchProcess(ctx, a.processes, processID)
	if err != nil {
		slog.Error("Failed to retrieve process for submitting batch job", "taskId", taskID, "processId", processID, "error", err)
		return nil, err
	}
	jst, err := a.jobSubmissionTasks.FindByIDAndProcessID(ctx, taskID, processID)
	if err != nil {
		slog.Error("Failed to retrieve job submission task for submitting batch job", "taskId", taskID, "processId", processID, "error", err)
		return nil, err
	}

	if jst.WorkingDir == nil || strings.TrimSpace(*jst.WorkingDir) == "" {
		err := fmt.Errorf("job submission task %s of process %s names no working directory", taskID, processID)
		slog.Error("Failed to submit batch job", "taskId", taskID, "processId", processID, "error", err)
		return nil, err
	}

	script, err := a.slurmScript(ctx, process, executionContext.GlobalJobConfigs)
	if err != nil {
		slog.Error("Failed to build slurm script for submitting batch job", "taskId", taskID, "processId", processID, "error", err)
		return nil, err
	}

	slog.Info("Built slurm script for batch job", "taskId", taskID, "processId", processID, "script", script)

	jst.Script = &script
	if err := a.jobSubmissionTasks.Save(ctx, jst); err != nil {
		slog.Error("Failed to record slurm script on job submission task", "taskId", taskID, "processId", processID, "error", err)
		return nil, err
	}

	scriptPath := fmt.Sprintf("/tmp/%s.slurm", processID)
	err = os.WriteFile(scriptPath, []byte(script), 0644)
	if err != nil {
		slog.Error("Failed to write slurm script to temporary location", "taskId", taskID, "processId", processID, "error", err)
		return nil, err
	}

	defer os.Remove(scriptPath)

	clusterConfig, err := a.slurmClusterConfigs.FindByID(ctx, process.BatchProcess.SlurmClusterConfigID)
	if err != nil {
		slog.Error("Failed to retrieve slurm cluster config for submitting batch job", "taskId", taskID, "processId", processID, "error", err)
		return nil, err
	}

	slog.Info("Retrieved slurm cluster config for batch job", "taskId", taskID, "processId", processID, "clusterConfigId", clusterConfig.ID)

	dialConfig := ssh.NewSSHDialConfig(
		clusterConfig.SlurmCluster.HeadnodeHost,
		clusterConfig.SlurmCluster.HeadnodePort,
		clusterConfig.LoginUser,
		*clusterConfig.SSHCredential,
		*process.OwnerID,
	)

	slog.Info("Creating job working directory through SSH", "taskId", taskID, "processId", processID, "destinationDirectory", *jst.WorkingDir)
	if err := ssh.CreateDirectorySSH(ctx, dialConfig, a.sshContext, *jst.WorkingDir); err != nil {
		slog.Error("Failed to create destination directory through SSH", "taskId", taskID, "processId", processID,
			"destinationDirectory", *jst.WorkingDir, "error", err)
		return nil, err
	}

	scriptUploadPath := path.Join(*jst.WorkingDir, "script.slurm")
	slog.Info("Uploading slurm script to cluster", "taskId", taskID, "processId", processID, "scriptPath", scriptPath, "remotePath", scriptUploadPath)
	if err := ssh.UploadFileToSCP(ctx, dialConfig, a.sshContext, scriptPath, scriptUploadPath); err != nil {
		slog.Error("Failed to upload slurm script to cluster", "taskId", taskID, "processId", processID, "remotePath", scriptUploadPath, "error", err)
		return nil, err
	}

	slog.Info("Uploaded slurm script to cluster", "taskId", taskID, "processId", processID, "scriptPath", scriptPath, "remotePath", scriptUploadPath)

	slog.Info("Submitting slurm script to cluster", "taskId", taskID, "processId", processID, "remotePath", scriptUploadPath)

	sbatchPath := "sbatch"
	if clusterConfig.SlurmCluster.SlurmHome != nil && strings.TrimSpace(*clusterConfig.SlurmCluster.SlurmHome) != "" {
		sbatchPath = path.Join(*clusterConfig.SlurmCluster.SlurmHome, "sbatch")
	}

	// sbatch is run from the working directory so that a script writing relative paths —
	// and the job's own stdout and stderr files — land beside the staged inputs rather
	// than in the login user's home.
	submitCommand := "cd " + ssh.ShellQuote(*jst.WorkingDir) + " && " + ssh.ShellQuote(sbatchPath) + " " + ssh.ShellQuote(scriptUploadPath)

	stdout, stderr, err := ssh.RunSSHCommand(ctx, dialConfig, a.sshContext, submitCommand,
		fmt.Sprintf("ssh sbatch %s@%s:%s", clusterConfig.LoginUser, clusterConfig.SlurmCluster.HeadnodeHost, scriptUploadPath))
	if err != nil {
		slog.Error("Failed to submit slurm script to cluster", "taskId", taskID, "processId", processID, "remotePath", scriptUploadPath, "stdout", stdout, "stderr", stderr, "error", err)
		return nil, err
	}

	jobID, err := parseSbatchJobID(stdout)
	if err != nil {
		slog.Error("Failed to read job id from sbatch output", "taskId", taskID, "processId", processID, "stdout", stdout, "stderr", stderr, "error", err)
		a.batchStatus.Create(ctx, &model.BatchJobStatus{
			BatchProcessID: process.BatchProcess.ID,
			Status:         model.BatchJobStatusSubmissionFailed,
			UpdatedAt:      time.Now(),
		})
		return nil, err
	}

	slog.Info("Submitted batch job", "jobId", jobID, "taskId", taskID, "processId", processID, "jobId", jobID)

	err = a.batchStatus.Create(ctx, &model.BatchJobStatus{
		BatchProcessID: process.BatchProcess.ID,
		Status:         model.BatchJobStatusSubmitted,
		UpdatedAt:      time.Now(),
	})

	if err != nil {
		slog.Error("Failed to record batch job status", "taskId", taskID, "processId", processID, "jobId", jobID, "error", err)
		return nil, err
	}

	jst.JobId = &jobID
	if err := a.jobSubmissionTasks.Save(ctx, jst); err != nil {
		slog.Error("Failed to record job id on job submission task", "taskId", taskID, "processId", processID, "jobId", jobID, "error", err)
		return nil, err
	}

	process.BatchProcess.JobID = &jobID
	if err := a.processes.SaveBatchProcess(ctx, process.BatchProcess); err != nil {
		slog.Error("Failed to record job id on batch process", "taskId", taskID, "processId", processID, "jobId", jobID, "error", err)
		return nil, err
	}

	// Cancellation may have been requested while sbatch was running, after the
	// cancellation workflow looked for a job id and found none. The id is recorded above
	// before this check, so between the two the job is always cancelled by someone: by the
	// cancellation workflow if it read the id, otherwise here, since the flag was set
	// before that workflow started.
	if cancelled, err := execution.CancelRequested(ctx, a.processes, processID); err != nil {
		slog.Error("Failed to read cancellation of process after submitting batch job", "taskId", taskID, "processId", processID, "error", err)
	} else if cancelled {
		slog.Info("Process was cancelled while its job was being submitted; cancelling the job", "taskId", taskID, "processId", processID, "jobId", jobID)
		if err := a.scancel(ctx, process, jobID); err != nil {
			slog.Error("Failed to cancel batch job submitted after cancellation was requested", "taskId", taskID, "processId", processID, "jobId", jobID, "error", err)
		} else if err := a.batchStatus.Create(ctx, &model.BatchJobStatus{
			BatchProcessID: process.BatchProcess.ID,
			Status:         model.BatchJobStatusCancelled,
			UpdatedAt:      time.Now(),
		}); err != nil {
			slog.Error("Failed to record cancelled batch job status", "taskId", taskID, "processId", processID, "jobId", jobID, "error", err)
		}
		return nil, workflow.NewPermanentError(execution.ErrProcessCancelled)
	}

	slog.Info("Completed submitting batch job", "taskId", taskID, "processId", processID, "deploymentId", process.BatchProcess.DeploymentID, "JST Id", jst.ID, "jobId", jobID)
	return executionContext, nil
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

func (a *Tasks) slurmScript(ctx context.Context, process *model.Process, globalJobConfigs *execution.GlobalJobConfigs) (string, error) {
	batch := process.BatchProcess

	if batch.DeploymentID == nil {
		return "", fmt.Errorf("batch process %s names no deployment", batch.ID)
	}
	deployment, err := a.batchDeployments.FindByID(ctx, *batch.DeploymentID)
	if err != nil {
		return "", fmt.Errorf("deployment %s of process %s could not be read: %w", *batch.DeploymentID, process.ID, err)
	}

	clusterConfig, err := a.slurmClusterConfigs.FindByID(ctx, batch.SlurmClusterConfigID)
	if err != nil {
		return "", fmt.Errorf("cluster config %s of process %s could not be read: %w", batch.SlurmClusterConfigID, process.ID, err)
	}

	var template *applicationmodel.Template
	if deployment.TemplateID != nil {
		template, err = a.templates.FindByID(ctx, *deployment.TemplateID)
		if err != nil {
			return "", fmt.Errorf("template %s of deployment %s could not be read: %w", *deployment.TemplateID, deployment.ID, err)
		}
	}

	slog.Info("Building slurm script for process", "processId", process.ID)
	return buildSlurmScript(process, deployment, template, clusterConfig, globalJobConfigs)
}

// CancelBatchJob stops the scheduler job of a process whose cancellation was requested,
// then records it CANCELLED. A process that never reached the scheduler, or whose job the
// scheduler already reported finished, has nothing to stop. taskID names the process's
// job submission task, which carries the job id.
//
// It is deliberately not run through the task tracker: the tracker refuses every task of
// a cancelled process, and this is the one task that exists for exactly such a process.
func (a *Tasks) CancelBatchJob(ctx context.Context, executionContext *execution.Context, processID string, taskID string) (*execution.Context, error) {
	slog.Info("Starting to cancel batch job", "taskId", taskID, "processId", processID)
	process, err := execution.FindBatchProcess(ctx, a.processes, processID)
	if err != nil {
		slog.Error("Failed to retrieve process for cancelling batch job", "taskId", taskID, "processId", processID, "error", err)
		return nil, err
	}

	jobID := process.BatchProcess.JobID
	if jobID == nil || strings.TrimSpace(*jobID) == "" {
		// The submission task records the id there too, and is the first to have it.
		jst, err := a.jobSubmissionTasks.FindByIDAndProcessID(ctx, taskID, processID)
		if err != nil {
			slog.Error("Failed to retrieve job submission task for cancelling batch job", "taskId", taskID, "processId", processID, "error", err)
			return nil, err
		}
		jobID = jst.JobId
	}
	if jobID == nil || strings.TrimSpace(*jobID) == "" {
		slog.Info("Batch job was never submitted; nothing to cancel on the cluster", "taskId", taskID, "processId", processID)
		return executionContext, nil
	}

	latest, err := a.batchStatus.FindLatestByBatchProcessID(ctx, process.BatchProcess.ID)
	if err == nil && jobFinished(latest.Status) {
		slog.Info("Batch job already finished; nothing to cancel on the cluster", "taskId", taskID,
			"processId", processID, "jobId", *jobID, "status", latest.Status)
		return executionContext, nil
	}

	if err := a.scancel(ctx, process, *jobID); err != nil {
		slog.Error("Failed to cancel batch job", "taskId", taskID, "processId", processID, "jobId", *jobID, "error", err)
		return nil, err
	}

	if err := a.batchStatus.Create(ctx, &model.BatchJobStatus{
		BatchProcessID: process.BatchProcess.ID,
		Status:         model.BatchJobStatusCancelled,
		UpdatedAt:      time.Now(),
	}); err != nil {
		slog.Error("Failed to record cancelled batch job status", "taskId", taskID, "processId", processID, "jobId", *jobID, "error", err)
		return nil, err
	}
	slog.Info("Completed cancelling batch job", "taskId", taskID, "processId", processID, "jobId", *jobID)
	return executionContext, nil
}

// jobFinished reports whether a scheduler state means the job is no longer queued or
// running, so there is nothing left on the cluster to cancel.
func jobFinished(status model.BatchJobStatusType) bool {
	switch status {
	case model.BatchJobStatusEnded, model.BatchJobStatusFailed, model.BatchJobStatusTimeLimit,
		model.BatchJobStatusCancelled, model.BatchJobStatusSubmissionFailed:
		return true
	}
	return false
}

// scancelGone matches what scancel prints for a job the scheduler no longer holds:
// one that has finished, or has aged out of its memory. Either way it is not running,
// which is all a cancellation asks for.
var scancelGone = regexp.MustCompile(`(?i)already completing or completed|invalid job id`)

// scancel asks the cluster's scheduler to cancel one job, over SSH under the identity
// the process submitted it with.
func (a *Tasks) scancel(ctx context.Context, process *model.Process, jobID string) error {
	clusterConfig, err := a.slurmClusterConfigs.FindByID(ctx, process.BatchProcess.SlurmClusterConfigID)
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
	command := ssh.ShellQuote(scancelPath) + " " + ssh.ShellQuote(jobID)

	stdout, stderr, err := ssh.RunSSHCommand(ctx, dialConfig, a.sshContext, command,
		fmt.Sprintf("ssh scancel %s@%s:%s", clusterConfig.LoginUser, clusterConfig.SlurmCluster.HeadnodeHost, jobID))
	if err != nil {
		if scancelGone.MatchString(stderr) || scancelGone.MatchString(stdout) {
			slog.Info("Scheduler no longer holds the job; treating it as cancelled", "processId", process.ID,
				"jobId", jobID, "stderr", strings.TrimSpace(stderr))
			return nil
		}
		return err
	}
	return nil
}
