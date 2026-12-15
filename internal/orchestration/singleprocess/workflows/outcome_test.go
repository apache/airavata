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
	"errors"
	"sync"
	"testing"

	"github.com/cschleiden/go-workflows/tester"
	workflow "github.com/cschleiden/go-workflows/workflow"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	model "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	"github.com/apache/airavata/internal/db"
	"github.com/apache/airavata/internal/orchestration/singleprocess/events"
)

// runRecorded runs a workflow whose body returns bodyErr under recordingOutcome, with
// the real RecordWorkflowStatus activity writing to an in-memory database, and returns
// the workflow's error and the record it left.
func runRecorded(t *testing.T, bodyErr error) (error, model.ProcessWorkflow) {
	wfErr, rec, _ := runRecordedAs(t, bodyErr, model.ProcessWorkflowTypeBatchJobSubmission, false)
	return wfErr, rec
}

// runRecordedAs is runRecorded for a workflow of the given type, on a process whose
// cancellation was requested when cancelled is set. It also returns the ProcessFailed
// events the workflow published.
func runRecordedAs(t *testing.T, bodyErr error, workflowType model.ProcessWorkflowType, cancelled bool) (error, model.ProcessWorkflow, []events.Event) {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open("file::memory:?_pragma=foreign_keys(1)"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(gdb); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	proc := &model.Process{}
	if cancelled {
		proc.CancelRequestedAt = new(int64)
	}
	if err := gdb.Create(proc).Error; err != nil {
		t.Fatalf("create process: %v", err)
	}

	bus := events.NewBus()
	var mu sync.Mutex
	var failed []events.Event
	bus.Subscribe(events.ProcessFailed, "test", func(_ context.Context, e events.Event) error {
		mu.Lock()
		defer mu.Unlock()
		failed = append(failed, e)
		return nil
	})

	w := New(nil, nil, nil, nil, nil, nil, nil, processrepo.NewWorkflowRepository(gdb),
		processrepo.NewProcessRepository(gdb), bus)
	wf := func(ctx workflow.Context, processID string) error {
		return w.recordingOutcome(ctx, processID, workflowType,
			func() error { return bodyErr })
	}

	wft := tester.NewWorkflowTester[any](wf)
	if err := wft.Registry().RegisterActivity(w.RecordWorkflowStatus); err != nil {
		t.Fatalf("register activity: %v", err)
	}
	wft.Execute(context.Background(), proc.ID)
	if !wft.WorkflowFinished() {
		t.Fatal("workflow did not finish")
	}
	_, wfErr := wft.WorkflowResult()

	var rows []model.ProcessWorkflow
	if err := gdb.Where("process_id = ?", proc.ID).Find(&rows).Error; err != nil {
		t.Fatalf("find process workflows: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("process workflows = %d, want one record updated in place", len(rows))
	}
	bus.Wait()
	return wfErr, rows[0], failed
}

func TestRecordingOutcomeMarksSuccess(t *testing.T) {
	wfErr, rec := runRecorded(t, nil)
	if wfErr != nil {
		t.Fatalf("workflow error = %v, want nil", wfErr)
	}
	if rec.Status == nil || *rec.Status != model.ProcessWorkflowStatusTypeSucceeded {
		t.Errorf("status = %v, want SUCCEEDED", rec.Status)
	}
	if rec.WorkflowID == "" {
		t.Error("record names no workflow instance")
	}
}

func TestRecordingOutcomeMarksFailure(t *testing.T) {
	wfErr, rec := runRecorded(t, errors.New("staging failed"))
	if wfErr == nil {
		t.Fatal("workflow error = nil, want the body's error passed through")
	}
	if rec.Status == nil || *rec.Status != model.ProcessWorkflowStatusTypeFailed {
		t.Errorf("status = %v, want FAILED", rec.Status)
	}
}

func TestRecordingOutcomeMarksCancelledWorkflowOfCancelledProcess(t *testing.T) {
	_, rec, failed := runRecordedAs(t, errors.New("stopped"), model.ProcessWorkflowTypeBatchJobSubmission, true)
	if rec.Status == nil || *rec.Status != model.ProcessWorkflowStatusTypeCancelled {
		t.Errorf("status = %v, want CANCELLED", rec.Status)
	}
	if len(failed) != 0 {
		t.Errorf("ProcessFailed events = %v, want none for a cancelled process", failed)
	}
}

func TestRecordingOutcomeKeepsSuccessOfCancelledProcess(t *testing.T) {
	_, rec, _ := runRecordedAs(t, nil, model.ProcessWorkflowTypeBatchJobSubmission, true)
	if rec.Status == nil || *rec.Status != model.ProcessWorkflowStatusTypeSucceeded {
		t.Errorf("status = %v, want SUCCEEDED", rec.Status)
	}
}

// When the cancellation workflow itself fails, the cancellation did: it must read as a
// failure, not as having been cancelled.
func TestRecordingOutcomeMarksFailedCancellationAsFailed(t *testing.T) {
	_, rec, failed := runRecordedAs(t, errors.New("scancel failed"), model.ProcessWorkflowTypeBatchJobCancellation, true)
	if rec.Status == nil || *rec.Status != model.ProcessWorkflowStatusTypeFailed {
		t.Errorf("status = %v, want FAILED", rec.Status)
	}
	if len(failed) != 0 {
		t.Errorf("ProcessFailed events = %v, want none for a failed cancellation", failed)
	}
}

func TestFailedWorkflowPublishesProcessFailed(t *testing.T) {
	_, rec, failed := runRecordedAs(t, errors.New("staging failed"), model.ProcessWorkflowTypeBatchJobSubmission, false)
	if len(failed) != 1 {
		t.Fatalf("ProcessFailed events = %d, want 1", len(failed))
	}
	e := failed[0]
	if rec.ProcessID == nil || e.ProcessID != *rec.ProcessID {
		t.Errorf("event = %+v, want the recorded process and workflow %s, BATCH_JOB_SUBMISSION", e, rec.WorkflowID)
	}
}

func TestSucceededWorkflowPublishesNoFailure(t *testing.T) {
	_, _, failed := runRecordedAs(t, nil, model.ProcessWorkflowTypeBatchJobSubmission, false)
	if len(failed) != 0 {
		t.Errorf("ProcessFailed events = %v, want none", failed)
	}
}
