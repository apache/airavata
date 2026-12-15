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

package workflows

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	workflow "github.com/cschleiden/go-workflows/workflow"

	model "github.com/apache/airavata/api/process/model"
	"github.com/apache/airavata/internal/orchestration/singleprocess/execution"
	internalptr "github.com/apache/airavata/internal/ptr"
)

// HandleBatchJobCancellation stops the batch job of a process whose cancellation was
// requested and then marks the process CANCELLED. The other workflows of the process are
// cancelled in the engine before this starts, and every task refuses to begin once the
// cancellation flag is set, so all that is left here is the job on the cluster.
func (w *Workflows) HandleBatchJobCancellation(ctx workflow.Context, processID string) error {
	return w.recordingOutcome(ctx, processID, model.ProcessWorkflowTypeBatchJobCancellation, func() error {
		return w.handleBatchJobCancellation(ctx, processID)
	})
}

func (w *Workflows) handleBatchJobCancellation(ctx workflow.Context, processID string) error {
	jsts, err := w.jobSubmissionTasks.FindByProcessID(context.Background(), processID)
	if err != nil {
		slog.Error("Failed to list job submission tasks", "processId", processID, "error", err)
		return err
	}
	if len(jsts) > 1 {
		return fmt.Errorf("Multiple job submission tasks found for process %s", processID)
	}

	executionContext := &execution.Context{Data: make(map[string]interface{})}

	if len(jsts) == 1 {
		// scancel is retried a few times: a dropped connection to the head node should
		// not leave a job running that its owner asked to stop.
		opts := workflow.ActivityOptions{RetryOptions: retryOptions(model.OnFailureActionRetry, 3)}
		executionContext, err = workflow.ExecuteActivity[*execution.Context](ctx, opts,
			w.batch.CancelBatchJob, executionContext, processID, jsts[0].ID).Get(ctx)
		if err != nil {
			slog.Error("Failed cancelling batch job", "processId", processID, "taskId", jsts[0].ID, "error", err)
			return err
		}
	}

	_, err = workflow.ExecuteActivity[*execution.Context](ctx,
		workflow.ActivityOptions{RetryOptions: retryOptions(model.OnFailureActionExit, 0)},
		w.FinishCancellation, executionContext, processID).Get(ctx)
	if err != nil {
		slog.Error("Failed finishing cancellation of process", "processId", processID, "error", err)
		return err
	}
	return nil
}

// FinishCancellation is the last activity of the cancellation workflow: it marks the
// process CANCELLED once its job is no longer running.
func (w *Workflows) FinishCancellation(ctx context.Context, executionContext *execution.Context, processID string) (*execution.Context, error) {
	slog.Info("Finishing cancellation of process", "processID", processID)
	cancelled := model.ProcessStatusTypeCancelled
	if err := w.processStatus.Create(ctx, &model.ProcessStatus{
		ProcessID: &processID,
		Status:    &cancelled,
		Log:       internalptr.To("Process was cancelled"),
		Timestamp: internalptr.To(time.Now().UnixMilli()),
	}); err != nil {
		slog.Error("Failed to create process status", "processID", processID, "error", err)
		return nil, err
	}
	return executionContext, nil
}
