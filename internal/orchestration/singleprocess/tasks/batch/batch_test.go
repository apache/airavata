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
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	model "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	"github.com/apache/airavata/internal/db"
	"github.com/apache/airavata/internal/orchestration/singleprocess/execution"
)

// The id has to survive whatever a login shell prints around it, and a submission that
// announced no id at all has to be a failure rather than an empty job id recorded
// against the run.
func TestParseSbatchJobID(t *testing.T) {
	cases := []struct {
		name    string
		out     string
		want    string
		wantErr bool
	}{
		{name: "plain", out: "Submitted batch job 4242\n", want: "4242"},
		{name: "no trailing newline", out: "Submitted batch job 4242", want: "4242"},
		{name: "federated cluster", out: "Submitted batch job 4242 on cluster delta\n", want: "4242"},
		{
			name: "after shell noise",
			out:  "Lmod is automatically replacing intel with gcc.\nSubmitted batch job 987654\n",
			want: "987654",
		},
		{name: "empty", out: "", wantErr: true},
		{name: "unrecognised", out: "sbatch: error: Batch job submission failed: Invalid account\n", wantErr: true},
		{name: "no digits", out: "Submitted batch job\n", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseSbatchJobID(tc.out)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseSbatchJobID(%q) = %q, want an error", tc.out, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseSbatchJobID(%q) returned %v", tc.out, err)
			}
			if got != tc.want {
				t.Errorf("parseSbatchJobID(%q) = %q, want %q", tc.out, got, tc.want)
			}
		})
	}
}

// fakeScheduler stands in for the cluster: it records what the tasks asked of
// it and returns canned outcomes, so the tasks' bookkeeping can be tested
// without Slurm or SSH.
type fakeScheduler struct {
	artifact string
	jobID    string

	prepareErr error
	submitErr  error
	cancelErr  error

	prepared  []PrepareRequest
	submitted []SubmitRequest
	cancelled []CancelRequest

	// onSubmit runs inside Submit after the request is recorded, so a test can
	// change the world while the submission is in flight.
	onSubmit func()
}

func (f *fakeScheduler) Prepare(_ context.Context, req PrepareRequest) (string, error) {
	f.prepared = append(f.prepared, req)
	return f.artifact, f.prepareErr
}

func (f *fakeScheduler) Submit(_ context.Context, req SubmitRequest) (string, error) {
	f.submitted = append(f.submitted, req)
	if f.onSubmit != nil {
		f.onSubmit()
	}
	return f.jobID, f.submitErr
}

func (f *fakeScheduler) Cancel(_ context.Context, req CancelRequest) error {
	f.cancelled = append(f.cancelled, req)
	return f.cancelErr
}

// fixture is one in-memory deployment of the batch tasks: a process with a
// batch section, its job submission task and the fake scheduler it submits to.
type fixture struct {
	tasks   *Tasks
	fake    *fakeScheduler
	gdb     *gorm.DB
	process *model.Process
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	gdb, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(gdb); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	owner := "jdoe"
	processID := "proc-1"
	workingDir := "/scratch/jdoe/run"

	process := &model.Process{
		ID:      processID,
		OwnerID: &owner,
		BatchProcess: &model.BatchJobProcess{
			ID:                   "bp-1",
			ProcessID:            &processID,
			SlurmClusterConfigID: "cfg-1",
			BatchJobConfigID:     "bjc-1",
		},
	}
	if err := gdb.Create(process).Error; err != nil {
		t.Fatalf("create process: %v", err)
	}
	if err := gdb.Create(&model.JobSubmissionTask{
		ID:         "task-1",
		ProcessID:  &processID,
		WorkingDir: &workingDir,
	}).Error; err != nil {
		t.Fatalf("create job submission task: %v", err)
	}

	fake := &fakeScheduler{artifact: "#!/bin/bash\necho hi\n", jobID: "4242"}
	processes := processrepo.NewProcessRepository(gdb)

	return &fixture{
		tasks: New(
			processes,
			processrepo.NewJobSubmissionTaskRepository(gdb),
			processrepo.NewBatchJobStatusRepository(gdb),
			fake,
			execution.NewTaskTracker(processrepo.NewTaskStatusRepository(gdb), processes),
		),
		fake:    fake,
		gdb:     gdb,
		process: process,
	}
}

// latestBatchStatus returns the most recently written batch job status. Rows
// are ordered by insertion (rowid), since two statuses of one submission can
// share a timestamp.
func (f *fixture) latestBatchStatus(t *testing.T) *model.BatchJobStatus {
	t.Helper()
	var status model.BatchJobStatus
	if err := f.gdb.Order("rowid desc").First(&status).Error; err != nil {
		t.Fatalf("read batch job status: %v", err)
	}
	return &status
}

func (f *fixture) reloadTask(t *testing.T) *model.JobSubmissionTask {
	t.Helper()
	var task model.JobSubmissionTask
	if err := f.gdb.First(&task, "task_id = ?", "task-1").Error; err != nil {
		t.Fatalf("reload job submission task: %v", err)
	}
	return &task
}

func (f *fixture) reloadBatchProcess(t *testing.T) *model.BatchJobProcess {
	t.Helper()
	var bp model.BatchJobProcess
	if err := f.gdb.First(&bp, "batch_process_id = ?", "bp-1").Error; err != nil {
		t.Fatalf("reload batch process: %v", err)
	}
	return &bp
}

// A successful submission hands the prepared artifact to the scheduler, and
// records the script, the job id and the SUBMITTED status where the rest of the
// run reads them.
func TestSubmitBatchJobRecordsSuccessfulSubmission(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	if _, err := f.tasks.SubmitBatchJob(ctx, &execution.Context{}, "proc-1", "task-1"); err != nil {
		t.Fatalf("SubmitBatchJob: %v", err)
	}

	if len(f.fake.prepared) != 1 || len(f.fake.submitted) != 1 {
		t.Fatalf("prepared %d times, submitted %d times, want one of each",
			len(f.fake.prepared), len(f.fake.submitted))
	}
	if got := f.fake.submitted[0].Artifact; got != f.fake.artifact {
		t.Errorf("submitted artifact = %q, want the prepared %q", got, f.fake.artifact)
	}
	if got := f.fake.submitted[0].WorkingDir; got != "/scratch/jdoe/run" {
		t.Errorf("submitted working dir = %q, want /scratch/jdoe/run", got)
	}

	task := f.reloadTask(t)
	if task.Script == nil || *task.Script != f.fake.artifact {
		t.Errorf("task script = %v, want the prepared artifact", task.Script)
	}
	if task.JobId == nil || *task.JobId != "4242" {
		t.Errorf("task job id = %v, want 4242", task.JobId)
	}

	if bp := f.reloadBatchProcess(t); bp.JobID == nil || *bp.JobID != "4242" {
		t.Errorf("batch process job id = %v, want 4242", bp.JobID)
	}

	if status := f.latestBatchStatus(t); status.Status != model.BatchJobStatusSubmitted {
		t.Errorf("latest batch status = %s, want %s", status.Status, model.BatchJobStatusSubmitted)
	}
}

// A scheduler that accepted the submission but announced no id leaves a job
// that may be running: the task records SUBMISSION_FAILED and records no id.
func TestSubmitBatchJobRecordsUnreadableJobIDAsSubmissionFailure(t *testing.T) {
	f := newFixture(t)
	f.fake.submitErr = fmt.Errorf("%w: sbatch announced no job id", ErrJobIDUnreadable)

	_, err := f.tasks.SubmitBatchJob(context.Background(), &execution.Context{}, "proc-1", "task-1")
	if !errors.Is(err, ErrJobIDUnreadable) {
		t.Fatalf("SubmitBatchJob error = %v, want one wrapping ErrJobIDUnreadable", err)
	}

	if status := f.latestBatchStatus(t); status.Status != model.BatchJobStatusSubmissionFailed {
		t.Errorf("latest batch status = %s, want %s", status.Status, model.BatchJobStatusSubmissionFailed)
	}
	if task := f.reloadTask(t); task.JobId != nil {
		t.Errorf("task job id = %v, want none", task.JobId)
	}
}

// An artifact that cannot be prepared is never submitted, and nothing is
// recorded as if it had been.
func TestSubmitBatchJobDoesNotSubmitUnpreparedArtifact(t *testing.T) {
	f := newFixture(t)
	f.fake.prepareErr = errors.New("template gone")

	if _, err := f.tasks.SubmitBatchJob(context.Background(), &execution.Context{}, "proc-1", "task-1"); err == nil {
		t.Fatal("SubmitBatchJob accepted a failed preparation")
	}

	if len(f.fake.submitted) != 0 {
		t.Errorf("submitted %d times after a failed preparation, want none", len(f.fake.submitted))
	}
	if task := f.reloadTask(t); task.Script != nil {
		t.Errorf("task script = %v, want none", task.Script)
	}
}

// Cancellation requested while the submission is in flight is honoured once
// the job id is known: the job is cancelled and recorded CANCELLED.
func TestSubmitBatchJobCancelsJobWhenCancellationRequestedMidSubmission(t *testing.T) {
	f := newFixture(t)
	f.fake.onSubmit = func() {
		if err := f.gdb.Model(&model.Process{}).Where("process_id = ?", "proc-1").
			Update("cancel_requested_at", time.Now().UnixMilli()).Error; err != nil {
			t.Errorf("request cancellation: %v", err)
		}
	}

	if _, err := f.tasks.SubmitBatchJob(context.Background(), &execution.Context{}, "proc-1", "task-1"); err == nil {
		t.Fatal("SubmitBatchJob succeeded although cancellation was requested")
	}

	if len(f.fake.cancelled) != 1 || f.fake.cancelled[0].JobID != "4242" {
		t.Fatalf("cancelled %d jobs, want the just-submitted 4242", len(f.fake.cancelled))
	}
	if status := f.latestBatchStatus(t); status.Status != model.BatchJobStatusCancelled {
		t.Errorf("latest batch status = %s, want %s", status.Status, model.BatchJobStatusCancelled)
	}
}

// Cancelling a submitted job asks the scheduler to stop it and records
// CANCELLED.
func TestCancelBatchJobCancelsSubmittedJob(t *testing.T) {
	f := newFixture(t)
	if err := f.gdb.Model(&model.BatchJobProcess{}).Where("batch_process_id = ?", "bp-1").
		Update("job_id", "4242").Error; err != nil {
		t.Fatalf("record job id: %v", err)
	}

	if _, err := f.tasks.CancelBatchJob(context.Background(), &execution.Context{}, "proc-1", "task-1"); err != nil {
		t.Fatalf("CancelBatchJob: %v", err)
	}

	if len(f.fake.cancelled) != 1 || f.fake.cancelled[0].JobID != "4242" {
		t.Fatalf("cancelled %d jobs, want 4242 once", len(f.fake.cancelled))
	}
	if status := f.latestBatchStatus(t); status.Status != model.BatchJobStatusCancelled {
		t.Errorf("latest batch status = %s, want %s", status.Status, model.BatchJobStatusCancelled)
	}
}

// A process whose job never reached the scheduler has nothing to stop, and
// nothing is recorded as cancelled.
func TestCancelBatchJobDoesNothingForUnsubmittedJob(t *testing.T) {
	f := newFixture(t)

	if _, err := f.tasks.CancelBatchJob(context.Background(), &execution.Context{}, "proc-1", "task-1"); err != nil {
		t.Fatalf("CancelBatchJob: %v", err)
	}

	if len(f.fake.cancelled) != 0 {
		t.Errorf("cancelled %d jobs, want none", len(f.fake.cancelled))
	}
	var statuses int64
	if err := f.gdb.Model(&model.BatchJobStatus{}).Count(&statuses).Error; err != nil {
		t.Fatalf("count batch statuses: %v", err)
	}
	if statuses != 0 {
		t.Errorf("recorded %d batch statuses, want none", statuses)
	}
}

// A job the scheduler already reported finished is not cancelled again.
func TestCancelBatchJobDoesNothingForFinishedJob(t *testing.T) {
	f := newFixture(t)
	if err := f.gdb.Model(&model.BatchJobProcess{}).Where("batch_process_id = ?", "bp-1").
		Update("job_id", "4242").Error; err != nil {
		t.Fatalf("record job id: %v", err)
	}
	if err := f.gdb.Create(&model.BatchJobStatus{
		BatchProcessID: "bp-1",
		Status:         model.BatchJobStatusEnded,
		UpdatedAt:      time.Now(),
	}).Error; err != nil {
		t.Fatalf("record finished status: %v", err)
	}

	if _, err := f.tasks.CancelBatchJob(context.Background(), &execution.Context{}, "proc-1", "task-1"); err != nil {
		t.Fatalf("CancelBatchJob: %v", err)
	}

	if len(f.fake.cancelled) != 0 {
		t.Errorf("cancelled %d finished jobs, want none", len(f.fake.cancelled))
	}
}
