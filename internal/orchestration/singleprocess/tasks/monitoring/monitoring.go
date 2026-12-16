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

// Package monitoring follows a submitted batch job: the task that watches it, and the
// mailbox the scheduler reports its state changes to.
package monitoring

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"

	"github.com/cschleiden/go-workflows/workflow"

	computerepo "github.com/apache/airavata/api/compute/repository"
	model "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	"github.com/apache/airavata/internal/orchestration/singleprocess/execution"
	ssh "github.com/apache/airavata/internal/ssh"
)

// CommandRunner runs one command on a cluster host, returning its stdout and stderr.
type CommandRunner func(ctx context.Context, dial ssh.SSHDialConfig, command, target string) (string, string, error)

var (
	errSacctUnavailable   = errors.New("sacct is unavailable on cluster")
	errJobDidNotComplete  = errors.New("batch job did not complete cleanly")
	errMissingClusterInfo = errors.New("missing cluster, credential, or owner")
)

// Tasks carries out the monitoring tasks of a process. Its methods are workflow
// activities.
type Tasks struct {
	processes           *processrepo.ProcessRepository
	jobMonitoringTasks  *processrepo.JobMonitoringTaskRepository
	slurmClusterConfigs *computerepo.SlurmClusterConfigRepository
	sshContext          *ssh.GlobalSSHContext
	tracker             *execution.TaskTracker
	runCommand          CommandRunner
}

// New returns the monitoring tasks over the given repositories.
func New(
	processes *processrepo.ProcessRepository,
	jobMonitoringTasks *processrepo.JobMonitoringTaskRepository,
	slurmClusterConfigs *computerepo.SlurmClusterConfigRepository,
	sshContext *ssh.GlobalSSHContext,
	tracker *execution.TaskTracker,
) *Tasks {
	return &Tasks{
		processes:           processes,
		jobMonitoringTasks:  jobMonitoringTasks,
		slurmClusterConfigs: slurmClusterConfigs,
		sshContext:          sshContext,
		tracker:             tracker,
		runCommand: func(ctx context.Context, dial ssh.SSHDialConfig, command, target string) (string, string, error) {
			return ssh.RunSSHCommand(ctx, dial, sshContext, command, target)
		},
	}
}

// WithCommandRunner returns a copy of a running remote commands through run, for tests.
func (a *Tasks) WithCommandRunner(run CommandRunner) *Tasks {
	cp := *a
	cp.runCommand = run
	return &cp
}

// MonitorBatchJob checks the outcome of a finished batch job, recording the task's
// status as it goes.
func (a *Tasks) MonitorBatchJob(ctx context.Context, executionContext *execution.Context, processID string, taskID string) (*execution.Context, error) {
	return a.tracker.Track(ctx, processID, taskID, model.TaskTypeJobMonitoring, executionContext, func() (*execution.Context, error) {
		return a.monitorBatchJob(ctx, executionContext, processID, taskID)
	})
}

func (a *Tasks) monitorBatchJob(ctx context.Context, executionContext *execution.Context, processID string, taskID string) (*execution.Context, error) {
	slog.Info("Starting to monitor batch job", "taskId", taskID, "processId", processID)
	process, err := execution.FindBatchProcess(ctx, a.processes, processID)
	if err != nil {
		slog.Error("Failed to retrieve process for monitoring batch job", "taskId", taskID, "processId", processID, "error", err)
		return nil, err
	}
	jmt, err := a.jobMonitoringTasks.FindByIDAndProcessID(ctx, taskID, processID)
	if err != nil {
		slog.Error("Failed to retrieve job monitoring task for monitoring batch job", "taskId", taskID, "processId", processID, "error", err)
		return nil, err
	}

	jobID := resolveJobID(process, jmt)
	failedByNotification := reportedJobFailure(process.BatchProcess.BatchJobStatuses)
	if jobID == "" {
		if failedByNotification {
			return nil, workflow.NewPermanentError(fmt.Errorf("batch job for process %s failed according to scheduler notification", processID))
		}
		return nil, workflow.NewPermanentError(fmt.Errorf("process %s has no batch job id to monitor", processID))
	}

	if err := a.verifyBatchJobOutcome(ctx, process, taskID, jobID, failedByNotification); err != nil {
		return nil, err
	}

	slog.Info("Completed monitoring batch job", "taskId", taskID, "processId", processID, "jobId", jobID, "JMT Id", jmt.ID)
	return executionContext, nil
}

func resolveJobID(process *model.Process, jmt *model.JobMonitoringTask) string {
	if process.BatchProcess != nil && process.BatchProcess.JobID != nil {
		if id := strings.TrimSpace(*process.BatchProcess.JobID); id != "" {
			return id
		}
	}
	if jmt != nil && jmt.JobId != nil {
		return strings.TrimSpace(*jmt.JobId)
	}
	return ""
}

func (a *Tasks) verifyBatchJobOutcome(ctx context.Context, process *model.Process, taskID, jobID string, failedByNotification bool) error {
	err := a.checkSacctOutcome(ctx, process, taskID, jobID)
	if err == nil {
		return nil
	}
	if errors.Is(err, errJobDidNotComplete) {
		return workflow.NewPermanentError(err)
	}
	if errors.Is(err, errMissingClusterInfo) {
		if failedByNotification {
			return workflow.NewPermanentError(fmt.Errorf("batch job %s failed according to scheduler notification", jobID))
		}
		return workflow.NewPermanentError(err)
	}
	if errors.Is(err, errSacctUnavailable) {
		if failedByNotification {
			return workflow.NewPermanentError(fmt.Errorf("batch job %s failed according to scheduler notification", jobID))
		}
		// Keep existing completion behaviour on clusters without sacct or accounting storage.
		slog.Warn("sacct is unavailable on cluster; skipping batch job exit check",
			"taskId", taskID, "processId", process.ID, "jobId", jobID, "error", err)
		return nil
	}
	if failedByNotification {
		return workflow.NewPermanentError(fmt.Errorf("batch job %s failed according to scheduler notification (%w)", jobID, err))
	}
	return err
}

func (a *Tasks) checkSacctOutcome(ctx context.Context, process *model.Process, taskID, jobID string) error {
	if a.slurmClusterConfigs == nil {
		return fmt.Errorf("slurm cluster config repository is not configured to monitor job %s", jobID)
	}

	clusterConfig, err := a.slurmClusterConfigs.FindByID(ctx, process.BatchProcess.SlurmClusterConfigID)
	if err != nil {
		slog.Error("Failed to retrieve slurm cluster config for monitoring batch job", "taskId", taskID, "processId", process.ID, "error", err)
		return err
	}
	if clusterConfig.SlurmCluster == nil || clusterConfig.SSHCredential == nil || process.OwnerID == nil {
		return fmt.Errorf("process %s is %w to monitor job %s", process.ID, errMissingClusterInfo, jobID)
	}

	dialConfig := ssh.NewSSHDialConfig(
		clusterConfig.SlurmCluster.HeadnodeHost,
		clusterConfig.SlurmCluster.HeadnodePort,
		clusterConfig.LoginUser,
		*clusterConfig.SSHCredential,
		*process.OwnerID,
	)

	sacctPath := "sacct"
	if clusterConfig.SlurmCluster.SlurmHome != nil && strings.TrimSpace(*clusterConfig.SlurmCluster.SlurmHome) != "" {
		sacctPath = path.Join(strings.TrimSpace(*clusterConfig.SlurmCluster.SlurmHome), "sacct")
	}
	command := ssh.ShellQuote(sacctPath) + " -j " + ssh.ShellQuote(jobID) + " -X -n -P -o State,ExitCode"
	target := fmt.Sprintf("ssh sacct %s@%s:%s", clusterConfig.LoginUser, clusterConfig.SlurmCluster.HeadnodeHost, jobID)

	stdout, stderr, err := a.runCommand(ctx, dialConfig, command, target)
	if err != nil {
		if isSacctUnavailable(stderr) {
			return fmt.Errorf("%w: %s", errSacctUnavailable, strings.TrimSpace(stderr))
		}
		slog.Error("Failed to query sacct for batch job", "taskId", taskID, "processId", process.ID, "jobId", jobID,
			"stderr", strings.TrimSpace(stderr), "error", err)
		return err
	}

	results, err := parseSacctOutput(stdout)
	if err != nil {
		return err
	}
	return checkSacctResults(jobID, results)
}

type sacctResult struct {
	State    string
	ExitCode string
}

// reportedJobFailure reports whether the latest submission attempt in the batch job's
// recorded status history includes a FAIL notification from the scheduler.
func reportedJobFailure(statuses []*model.BatchJobStatus) bool {
	for i := len(statuses) - 1; i >= 0; i-- {
		s := statuses[i]
		if s == nil {
			continue
		}
		if s.Status == model.BatchJobStatusSubmitted {
			return false
		}
		if s.Status == model.BatchJobStatusFailed {
			return true
		}
	}
	return false
}

func isSacctUnavailable(stderr string) bool {
	lower := strings.ToLower(stderr)
	return strings.Contains(lower, "command not found") ||
		strings.Contains(lower, ": not found") ||
		strings.Contains(lower, "no such file") ||
		strings.Contains(lower, "accounting storage is disabled")
}

// parseSacctOutput reads `sacct -j <jobId> -X -n -P -o State,ExitCode` lines, ignoring
// login shell banners that do not carry a State|ExitCode record.
func parseSacctOutput(out string) ([]sacctResult, error) {
	var results []sacctResult
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		cols := strings.Split(line, "|")
		if len(cols) < 2 {
			continue
		}
		state := strings.TrimSpace(cols[0])
		exitCode := strings.TrimSpace(cols[1])
		if state == "" || !isSlurmExitCode(exitCode) {
			continue
		}
		results = append(results, sacctResult{State: state, ExitCode: exitCode})
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("sacct returned no job state for job (output: %q)", strings.TrimSpace(out))
	}
	return results, nil
}

func isSlurmExitCode(s string) bool {
	code, sig, ok := strings.Cut(s, ":")
	return ok && isDigits(code) && isDigits(sig)
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func checkSacctResults(jobID string, results []sacctResult) error {
	var transientErr error
	for _, r := range results {
		if strings.EqualFold(r.State, "COMPLETED") && r.ExitCode == "0:0" {
			continue
		}
		if isTransientSacctState(r.State) {
			if transientErr == nil {
				transientErr = fmt.Errorf("batch job %s is still in state %s (exit code %s)", jobID, r.State, r.ExitCode)
			}
			continue
		}
		return fmt.Errorf("batch job %s: %w (state %s, exit code %s)", jobID, errJobDidNotComplete, r.State, r.ExitCode)
	}
	return transientErr
}

func isTransientSacctState(state string) bool {
	switch strings.ToUpper(state) {
	case "PENDING", "RUNNING", "COMPLETING", "CONFIGURING", "RESIZING", "REQUEUED", "STAGE_OUT", "SUSPENDED":
		return true
	}
	return false
}
