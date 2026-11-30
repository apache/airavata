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

package service

import (
	"context"
	"log/slog"
	"time"

	"github.com/apache/airavata/internal/httpx"
	"github.com/apache/airavata/internal/ptr"

	"github.com/apache/airavata/api/process/dto"
	procmodel "github.com/apache/airavata/api/process/model"
)

// CancelProcess stops a process: no new work starts for it, its running workflows are
// cancelled, and its batch job, if it reached the scheduler, is cancelled there.
//
// The first thing done is to set the process's cancellation flag, which every later step
// checks — launch and retry, the start of each workflow and of each task, and the job
// monitor handling the scheduler's mail — so whatever is in flight when the request
// arrives winds down at its next step rather than starting more work.
//
// A process that was never launched has nothing running and is CANCELLED at once. A
// launched one is CANCELLING until the cancellation workflow has stopped its job, and
// then CANCELLED. Asking again while it is CANCELLING runs the cancellation again, which
// is how a cancellation whose scancel failed is retried.
//
// Owner-scoped, like LaunchProcess. A process that already COMPLETED or was CANCELLED is
// refused with a conflict.
func (s *LaunchService) CancelProcess(ctx context.Context, processID string) (*dto.Response, error) {
	proc, err := s.processService.Get(ctx, processID)
	if err != nil {
		return nil, notFoundAs(err, "Process not found: %s", processID)
	}
	if err := requireOwnershipTo(ctx, proc, "cancel"); err != nil {
		return nil, err
	}

	latest, err := s.latestStatus(ctx, proc)
	if err != nil {
		return nil, err
	}
	switch latest {
	case procmodel.ProcessStatusTypeCompleted:
		return nil, httpx.Conflict("Process %s has already completed", processID)
	case procmodel.ProcessStatusTypeCancelled:
		return nil, httpx.Conflict("Process %s has already been cancelled", processID)
	}

	if _, err := s.processService.processes.RequestCancel(ctx, processID, time.Now().UnixMilli()); err != nil {
		return nil, notFoundAs(err, "Process not found: %s", processID)
	}

	if latest == procmodel.ProcessStatusTypeCreated {
		if _, err := s.statusService.Record(ctx, processID, procmodel.ProcessStatusTypeCancelled,
			ptr.To("Process was cancelled before it was launched")); err != nil {
			return nil, err
		}
		slog.Info("Cancelled process that was never launched", "processId", processID)
		return s.processService.Get(ctx, processID)
	}

	if latest != procmodel.ProcessStatusTypeCancelling {
		if _, err := s.statusService.Record(ctx, processID, procmodel.ProcessStatusTypeCancelling,
			ptr.To("Cancellation was requested")); err != nil {
			return nil, err
		}
	}

	workflowID, err := s.executionEngine.CancelProcess(ctx, processID)
	if err != nil {
		slog.Error("Failed to cancel process", "processId", processID, "error", err)
		return nil, err
	}
	slog.Info("Cancelling process", "processId", processID, "workflowId", workflowID)
	return s.processService.Get(ctx, processID)
}

// latestStatus returns the status a process last recorded, or "" when it has none.
func (s *LaunchService) latestStatus(ctx context.Context, proc *dto.Response) (procmodel.ProcessStatusType, error) {
	if proc.LastStatusID == nil {
		return "", nil
	}
	st, err := s.statusService.statuses.FindByIDAndProcessID(ctx, *proc.LastStatusID, proc.ProcessID)
	if err != nil {
		return "", notFoundAs(err, "Status not found: %s in process %s", *proc.LastStatusID, proc.ProcessID)
	}
	if st.Status == nil {
		return "", nil
	}
	return *st.Status, nil
}
