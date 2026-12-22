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
// scheduler: preparing the submission, placing it and cancelling it.
package batch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/cschleiden/go-workflows/workflow"

	model "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	"github.com/apache/airavata/internal/orchestration/singleprocess/execution"
)

// Tasks carries out the batch tasks of a process. Its methods are workflow activities.
type Tasks struct {
	processes          *processrepo.ProcessRepository
	jobSubmissionTasks *processrepo.JobSubmissionTaskRepository
	batchStatus        *processrepo.BatchJobStatusRepository
	scheduler          Scheduler
	tracker            *execution.TaskTracker
}

// New returns the batch tasks over the given repositories and scheduler.
func New(processes *processrepo.ProcessRepository,
	jobSubmissionTasks *processrepo.JobSubmissionTaskRepository,
	batchStatus *processrepo.BatchJobStatusRepository,
	scheduler Scheduler,
	tracker *execution.TaskTracker,
) *Tasks {
	return &Tasks{
		processes:          processes,
		jobSubmissionTasks: jobSubmissionTasks,
		batchStatus:        batchStatus,
		scheduler:          scheduler,
		tracker:            tracker,
	}
}

// SubmitBatchJob builds the process's submission, uploads it and submits it,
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

	script, err := a.scheduler.Prepare(ctx, PrepareRequest{
		Process:          process,
		GlobalJobConfigs: executionContext.GlobalJobConfigs,
	})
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

	jobID, err := a.scheduler.Submit(ctx, SubmitRequest{
		Process:    process,
		WorkingDir: *jst.WorkingDir,
		Artifact:   script,
	})
	if err != nil {
		if errors.Is(err, ErrJobIDUnreadable) {
			a.batchStatus.Create(ctx, &model.BatchJobStatus{
				BatchProcessID: process.BatchProcess.ID,
				Status:         model.BatchJobStatusSubmissionFailed,
				UpdatedAt:      time.Now(),
			})
		}
		return nil, err
	}

	slog.Info("Submitted batch job", "jobId", jobID, "taskId", taskID, "processId", processID)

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

	// Cancellation may have been requested while the job was being submitted, after the
	// cancellation workflow looked for a job id and found none. The id is recorded above
	// before this check, so between the two the job is always cancelled by someone: by the
	// cancellation workflow if it read the id, otherwise here, since the flag was set
	// before that workflow started.
	if cancelled, err := execution.CancelRequested(ctx, a.processes, processID); err != nil {
		slog.Error("Failed to read cancellation of process after submitting batch job", "taskId", taskID, "processId", processID, "error", err)
	} else if cancelled {
		slog.Info("Process was cancelled while its job was being submitted; cancelling the job", "taskId", taskID, "processId", processID, "jobId", jobID)
		if err := a.scheduler.Cancel(ctx, CancelRequest{Process: process, JobID: jobID}); err != nil {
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

	if err := a.scheduler.Cancel(ctx, CancelRequest{Process: process, JobID: *jobID}); err != nil {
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
