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

// Package orchestration runs the workflows that carry out a process. The workflows are
// in the workflows package and the tasks they are made of in the tasks packages; this
// package wires them to the workflow backend and starts them.
package orchestration

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/cschleiden/go-workflows/backend"
	"github.com/cschleiden/go-workflows/client"
	"github.com/cschleiden/go-workflows/worker"
	"github.com/cschleiden/go-workflows/workflow"
	"github.com/google/uuid"

	applicationrepo "github.com/apache/airavata/api/application/repository"
	computerepo "github.com/apache/airavata/api/compute/repository"
	datastorerepo "github.com/apache/airavata/api/data/repository"
	model "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	"github.com/apache/airavata/internal/orchestration/singleprocess/events"
	"github.com/apache/airavata/internal/orchestration/singleprocess/execution"
	"github.com/apache/airavata/internal/orchestration/singleprocess/tasks/batch"
	"github.com/apache/airavata/internal/orchestration/singleprocess/tasks/data"
	"github.com/apache/airavata/internal/orchestration/singleprocess/tasks/monitoring"
	"github.com/apache/airavata/internal/orchestration/singleprocess/workflows"
	internalptr "github.com/apache/airavata/internal/ptr"
	ssh "github.com/apache/airavata/internal/ssh"
)

// ExecutionEngine runs the workflows that carry out a process, and starts them when a
// process is launched or the scheduler reports its job has finished.
type ExecutionEngine struct {
	workflows        *workflows.Workflows
	orchestrator     *worker.WorkflowOrchestrator
	processes        *processrepo.ProcessRepository
	batchStatus      *processrepo.BatchJobStatusRepository
	processStatus    *processrepo.StatusRepository
	processWorkflows *processrepo.WorkflowRepository
	events           *events.Bus
}

// NewExecutionEngine returns the workflow set scheduling acts. bus is told when a
func NewExecutionEngine(dataStagingTasks *processrepo.DataStagingTaskRepository,
	jobSubmissionTasks *processrepo.JobSubmissionTaskRepository,
	jobMonitoringTasks *processrepo.JobMonitoringTaskRepository,
	dataProducts *datastorerepo.DataProductRepository,
	scpStorages *datastorerepo.SCPDataStorageRepository,
	airavataStorages *datastorerepo.AiravataDataStorageRepository,
	slurmClusterConfigs *computerepo.SlurmClusterConfigRepository,
	processes *processrepo.ProcessRepository,
	batchDeployments *applicationrepo.BatchDeploymentRepository,
	templates *applicationrepo.TemplateRepository,
	batchStatus *processrepo.BatchJobStatusRepository,
	processStatus *processrepo.StatusRepository,
	taskStatus *processrepo.TaskStatusRepository,
	processWorkflows *processrepo.WorkflowRepository,
	workflowBackend backend.Backend,
	sshContext *ssh.GlobalSSHContext,
	bus *events.Bus,
) *ExecutionEngine {

	// workflowBackend may be nil in tests to prevent sqlite driver collision. Only create
	// the orchestrator if a backend is provided. This has to be fixed later by intoducing a custom test backend.
	var orchestrator *worker.WorkflowOrchestrator
	if workflowBackend != nil {
		orchestrator = worker.NewWorkflowOrchestrator(workflowBackend, nil)
	}

	tracker := execution.NewTaskTracker(taskStatus, processes)

	return &ExecutionEngine{
		workflows: workflows.New(
			data.New(processes, dataStagingTasks, dataProducts, scpStorages, airavataStorages, slurmClusterConfigs, sshContext, tracker),
			batch.New(processes, jobSubmissionTasks, slurmClusterConfigs, batchDeployments, templates, batchStatus, sshContext, tracker),
			monitoring.New(processes, jobMonitoringTasks, slurmClusterConfigs, sshContext, tracker),
			dataStagingTasks, jobSubmissionTasks, jobMonitoringTasks, processStatus,
			processWorkflows, processes, bus,
		),
		orchestrator:     orchestrator,
		processes:        processes,
		batchStatus:      batchStatus,
		processStatus:    processStatus,
		processWorkflows: processWorkflows,
		events:           bus,
	}
}

func (w *ExecutionEngine) StartEngine() {
	if w.orchestrator == nil {
		slog.Info("Execution engine built without a workflow backend; not starting the workflow worker")
		return
	}

	slog.Info("Starting execution engine...........")
	ctx := context.Background()
	if err := w.workflows.Register(w.orchestrator); err != nil {
		slog.Error("Failed to register workflows", "error", err)
		panic("Could not register workflows")
	}

	if err := w.orchestrator.Start(ctx); err != nil {
		slog.Error("Failed to start execution engine", "error", err)
		panic("Could not start execution engine")
	}
}

// This is invoked when an email related to a batch job is received.
// It handles the email response accordingly.
func (w *ExecutionEngine) HandleBatchJobEmailResponse(ctx context.Context, email monitoring.Email) error {
	slog.Info("Handling batch job email response", "from", email.From, "subject", email.Subject)
	parsed, err := monitoring.ParseBatchJobSubject(email.Subject)
	if err != nil {
		slog.Error("Failed to parse batch job email subject", "subject", email.Subject, "error", err)
		// Do not return error. That will prevent the email from being read.
		return nil
	}
	slog.Info("Parsed batch job email subject", "jobID", parsed.JobID, "jobName", parsed.JobName, "status", parsed.Status)

	process, err := w.processes.FindByID(ctx, parsed.JobName)
	if err != nil {
		slog.Error("Processing batch email: Failed to find process by ID", "processID", parsed.JobName, "error", err)
		return nil
	}

	slog.Info("Found process", "processID", process.ID)

	if process == nil || process.BatchProcess == nil {
		slog.Error("Processing batch email: Process has no batch section", "processID", parsed.JobName)
		return nil
	}

	latestStatus, err := w.batchStatus.FindLatestByBatchProcessID(ctx, *&process.BatchProcess.ID)
	if err != nil {
		slog.Error("Failed to find latest batch job status", "BatchProcessID", *&process.BatchProcess.ID, "processID", *process.BatchProcess.ProcessID, "error", err)
		return nil
	}

	isValid := validateNewStatus(latestStatus.Status, parsed.Status)

	if !isValid {
		slog.Error("Invalid status transition", "processID", *process.BatchProcess.ProcessID, "from", latestStatus.Status, "to", parsed.Status)
		return nil
	}

	// What the scheduler reports is recorded even for a cancelled process — it is how
	// the run's history shows the job actually stopped — but nothing further is done for
	// the job: no completion workflow is started and the process status is left alone.
	err = w.batchStatus.Create(ctx, &model.BatchJobStatus{
		BatchProcessID: process.BatchProcess.ID,
		Status:         parsed.Status,
		UpdatedAt:      time.Now(),
	})

	if err != nil {
		slog.Error("Failed to create batch job status", "processID", process.BatchProcess.ID, "error", err)
		return nil
	}

	if process.CancelRequested() {
		slog.Info("Process cancellation was requested; taking no further action on its job",
			"processID", process.ID, "jobID", parsed.JobID, "status", parsed.Status)
		return nil
	}

	w.events.Publish(ctx, events.Event{
		Type:      events.JobStatusChanged,
		ProcessID: process.ID,
	})

	triggeringStatus := map[model.BatchJobStatusType]struct{}{
		model.BatchJobStatusFailed:    {},
		model.BatchJobStatusEnded:     {},
		model.BatchJobStatusTimeLimit: {},
	}

	// Trigger actions for specific batch job statuses (failed or ended)
	if _, ok := triggeringStatus[parsed.Status]; ok {
		slog.Info("Triggering action for batch job status", "status", parsed.Status)
		if workflowID, err := w.LaunchBatchJobCompletion(ctx, process.ID); err != nil {
			slog.Error("Failed to create workflow instance for batch job completion", "processID", process.ID, "error", err)
			return nil
		} else {
			slog.Info("Launched batch job completion", "processID", process.ID, "workflowId", workflowID)
		}
	}

	if parsed.Status == model.BatchJobStatusBegin {
		slog.Info("Handling begun batch job", "processID", process.ID)
		// Update the process status to indicate that the batch job has begun
		runningStatus := model.ProcessStatusTypeRunning
		if err := w.processStatus.Create(ctx, &model.ProcessStatus{
			ProcessID: &process.ID,
			Status:    &runningStatus,
			Log:       internalptr.To("Batch job has begun"),
			Timestamp: internalptr.To(time.Now().UnixMilli()),
		}); err != nil {
			slog.Error("Failed to create process status", "processID", process.ID, "error", err)
			return nil
		}
	}

	return nil
}

/*
Possible status transitions.

BatchJobStatusSubmitted        BatchJobStatusType = "SUBMITTED"
BatchJobStatusSubmissionFailed BatchJobStatusType = "SUBMISSION_FAILED"
BatchJobStatusCancelling       BatchJobStatusType = "CANCELLING"
BatchJobStatusCancelled        BatchJobStatusType = "CANCELLED"

// SLURM specific status codes
BatchJobStatusBegin         BatchJobStatusType = "BEGIN"
BatchJobStatusRequeued      BatchJobStatusType = "REQUEUE"
BatchJobStatusInvalidDepend BatchJobStatusType = "INVALID_DEPEND"
BatchJobStatusStageOut      BatchJobStatusType = "STAGE_OUT"
BatchJobStatusTimeLimit     BatchJobStatusType = "TIME_LIMIT"
BatchJobStatusTimeLimit90   BatchJobStatusType = "TIME_LIMIT_90"
BatchJobStatusTimeLimit80   BatchJobStatusType = "TIME_LIMIT_80"
BatchJobStatusTimeLimit50   BatchJobStatusType = "TIME_LIMIT_50"
BatchJobStatusFailed        BatchJobStatusType = "FAIL"
BatchJobStatusEnded         BatchJobStatusType = "END"
*/

func validateNewStatus(latestStatus model.BatchJobStatusType, newStatus model.BatchJobStatusType) bool {
	// Define valid status transitions
	validTransitions := map[model.BatchJobStatusType][]model.BatchJobStatusType{
		model.BatchJobStatusSubmitted: {
			model.BatchJobStatusCancelling,
			model.BatchJobStatusCancelled,
			model.BatchJobStatusBegin,
			model.BatchJobStatusRequeued,
			model.BatchJobStatusInvalidDepend,
			model.BatchJobStatusStageOut,
			model.BatchJobStatusTimeLimit,
			model.BatchJobStatusTimeLimit90,
			model.BatchJobStatusTimeLimit80,
			model.BatchJobStatusTimeLimit50,
			model.BatchJobStatusFailed,
			model.BatchJobStatusEnded,
		},
		model.BatchJobStatusBegin: {
			model.BatchJobStatusCancelling,
			model.BatchJobStatusCancelled,
			model.BatchJobStatusRequeued,
			model.BatchJobStatusInvalidDepend,
			model.BatchJobStatusStageOut,
			model.BatchJobStatusTimeLimit,
			model.BatchJobStatusTimeLimit90,
			model.BatchJobStatusTimeLimit80,
			model.BatchJobStatusTimeLimit50,
			model.BatchJobStatusFailed,
			model.BatchJobStatusEnded,
		},
		model.BatchJobStatusRequeued: {
			model.BatchJobStatusCancelling,
			model.BatchJobStatusCancelled,
			model.BatchJobStatusBegin,
			model.BatchJobStatusInvalidDepend,
			model.BatchJobStatusStageOut,
			model.BatchJobStatusTimeLimit,
			model.BatchJobStatusTimeLimit90,
			model.BatchJobStatusTimeLimit80,
			model.BatchJobStatusTimeLimit50,
			model.BatchJobStatusFailed,
			model.BatchJobStatusEnded,
		},
		model.BatchJobStatusCancelling: {
			model.BatchJobStatusCancelled,
		},
		model.BatchJobStatusTimeLimit50: {
			model.BatchJobStatusCancelling,
			model.BatchJobStatusCancelled,
			model.BatchJobStatusRequeued,
			model.BatchJobStatusStageOut,
			model.BatchJobStatusTimeLimit,
			model.BatchJobStatusTimeLimit90,
			model.BatchJobStatusTimeLimit80,
			model.BatchJobStatusFailed,
			model.BatchJobStatusEnded,
		},
		model.BatchJobStatusTimeLimit80: {
			model.BatchJobStatusCancelling,
			model.BatchJobStatusCancelled,
			model.BatchJobStatusRequeued,
			model.BatchJobStatusStageOut,
			model.BatchJobStatusTimeLimit,
			model.BatchJobStatusTimeLimit90,
			model.BatchJobStatusFailed,
			model.BatchJobStatusEnded,
		},
		model.BatchJobStatusTimeLimit90: {
			model.BatchJobStatusCancelling,
			model.BatchJobStatusCancelled,
			model.BatchJobStatusRequeued,
			model.BatchJobStatusStageOut,
			model.BatchJobStatusTimeLimit,
			model.BatchJobStatusFailed,
			model.BatchJobStatusEnded,
		},
		model.BatchJobStatusFailed: {
			model.BatchJobStatusTimeLimit,
		},
		model.BatchJobStatusTimeLimit: {
			model.BatchJobStatusFailed,
		},
	}

	allowedStatuses, ok := validTransitions[latestStatus]
	if !ok {
		return false
	}

	for _, status := range allowedStatuses {
		if status == newStatus {
			return true
		}
	}
	return false
}

var ErrNoWorkflowBackend = errors.New("execution engine was built without a workflow backend")

func (w *ExecutionEngine) LaunchBatchJobSubmission(ctx context.Context, processID string) (string, error) {
	workflowID := uuid.NewString()
	return workflowID, w.LaunchWorkflow(ctx, workflowID, processID, model.ProcessWorkflowTypeBatchJobSubmission)
}

func (w *ExecutionEngine) LaunchBatchJobCompletion(ctx context.Context, processID string) (string, error) {
	workflowID := uuid.NewString()
	return workflowID, w.LaunchWorkflow(ctx, workflowID, processID, model.ProcessWorkflowTypeJobCompletion)
}

// ErrProcessCancelled is returned when a workflow is asked to start for a process whose
// cancellation was requested.
var ErrProcessCancelled = execution.ErrProcessCancelled

// LaunchWorkflow starts the workflow of the given type for a process under an instance
// id the caller chose, so a caller can record the workflow before it starts.
//
// The workflow is recorded RUNNING before the instance is created — never after, where
// it could land on top of a fast workflow's outcome — and the engine's execution id is
// noted on it afterwards, which is what lets CancelProcess cancel it later. A process
// whose cancellation was requested starts no workflow but its cancellation.
func (w *ExecutionEngine) LaunchWorkflow(ctx context.Context, workflowID, processID string,
	workflowType model.ProcessWorkflowType) error {

	var wf workflow.Workflow
	switch workflowType {
	case model.ProcessWorkflowTypeBatchJobSubmission:
		wf = w.workflows.HandleBatchJobSubmission
	case model.ProcessWorkflowTypeJobCompletion:
		wf = w.workflows.HandleBatchJobCompletion
	case model.ProcessWorkflowTypeBatchJobCancellation:
		wf = w.workflows.HandleBatchJobCancellation
	default:
		return fmt.Errorf("no workflow runs %s", workflowType)
	}

	if workflowType != model.ProcessWorkflowTypeBatchJobCancellation {
		cancelled, err := execution.CancelRequested(ctx, w.processes, processID)
		if err != nil {
			return err
		}
		if cancelled {
			slog.Info("Not starting workflow of a cancelled process", "processId", processID, "workflowType", workflowType)
			return ErrProcessCancelled
		}
	}

	if _, err := w.processWorkflows.Record(ctx, processID, workflowID, workflowType,
		model.ProcessWorkflowStatusTypeRunning); err != nil {
		return err
	}
	instance, err := w.createInstance(ctx, workflowID, wf, processID)
	if err != nil {
		if _, recErr := w.processWorkflows.Record(context.WithoutCancel(ctx), processID, workflowID, workflowType,
			model.ProcessWorkflowStatusTypeFailed); recErr != nil {
			slog.Error("Failed to record process workflow", "processId", processID, "workflowId", workflowID, "error", recErr)
		}
		return err
	}
	if err := w.processWorkflows.SetExecutionID(context.WithoutCancel(ctx), processID, workflowID, instance.ExecutionID); err != nil {
		// The workflow runs regardless; only cancelling it in the engine is lost.
		slog.Error("Failed to record workflow execution id", "processId", processID, "workflowId", workflowID, "error", err)
	}
	return nil
}

// createInstance creates the workflow instance in the engine, or fails with
// ErrNoWorkflowBackend when there is no engine to create it in.
func (w *ExecutionEngine) createInstance(ctx context.Context, workflowID string, wf workflow.Workflow,
	processID string) (*workflow.Instance, error) {

	if w.orchestrator == nil {
		return nil, ErrNoWorkflowBackend
	}
	return w.orchestrator.CreateWorkflowInstance(ctx, client.WorkflowInstanceOptions{
		InstanceID: workflowID,
	}, wf, processID)
}

// CancelProcess stops the work in flight for a process whose cancellation flag has
// already been set: it cancels every workflow of the process still running in the engine
// and starts the cancellation workflow, which stops the batch job and marks the process
// CANCELLED. It returns the id of the cancellation workflow.
//
// Cancelling a workflow in the engine stops it from scheduling anything further, but an
// activity already running finishes; each task checks the cancellation flag before it
// starts, and the submission task checks it again once sbatch returns, so nothing that
// finishes late goes on to start more work.
func (w *ExecutionEngine) CancelProcess(ctx context.Context, processID string) (string, error) {
	recorded, err := w.processWorkflows.FindByProcessID(ctx, processID)
	if err != nil {
		return "", err
	}
	for _, pw := range recorded {
		if pw.Status == nil || *pw.Status != model.ProcessWorkflowStatusTypeRunning {
			continue
		}
		if pw.WorkflowType != nil && *pw.WorkflowType == model.ProcessWorkflowTypeBatchJobCancellation {
			continue
		}
		if w.orchestrator == nil {
			// Nothing to cancel it in; the cancellation workflow below fails the same way.
			continue
		}
		if pw.ExecutionID == nil || *pw.ExecutionID == "" {
			// Started before execution ids were recorded. Its tasks still refuse to start
			// once the flag is set, so it winds down on its own at the next step.
			slog.Warn("Running workflow has no execution id; leaving it to stop at its next task",
				"processId", processID, "workflowId", pw.WorkflowID)
			continue
		}
		instance := &workflow.Instance{InstanceID: pw.WorkflowID, ExecutionID: *pw.ExecutionID}
		if err := w.orchestrator.Client.CancelWorkflowInstance(ctx, instance); err != nil {
			if errors.Is(err, backend.ErrInstanceNotFound) {
				continue
			}
			slog.Error("Failed to cancel workflow", "processId", processID, "workflowId", pw.WorkflowID, "error", err)
			return "", err
		}
		slog.Info("Cancelled workflow", "processId", processID, "workflowId", pw.WorkflowID)
	}

	workflowID := uuid.NewString()
	return workflowID, w.LaunchWorkflow(ctx, workflowID, processID, model.ProcessWorkflowTypeBatchJobCancellation)
}
