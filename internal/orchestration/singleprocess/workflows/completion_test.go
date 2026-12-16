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
	"sync"
	"testing"
	"time"

	"github.com/cschleiden/go-workflows/tester"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	applicationmodel "github.com/apache/airavata/api/application/model"
	computemodel "github.com/apache/airavata/api/compute/model"
	computerepo "github.com/apache/airavata/api/compute/repository"
	credmodel "github.com/apache/airavata/api/credentials/model"
	iammodel "github.com/apache/airavata/api/iam/model"
	model "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	"github.com/apache/airavata/internal/db"
	"github.com/apache/airavata/internal/orchestration/singleprocess/events"
	"github.com/apache/airavata/internal/orchestration/singleprocess/execution"
	"github.com/apache/airavata/internal/orchestration/singleprocess/tasks/monitoring"
	"github.com/apache/airavata/internal/ptr"
	"github.com/apache/airavata/internal/ssh"
)

func runCompletionWorkflow(t *testing.T, batchStatuses []model.BatchJobStatusType, runner monitoring.CommandRunner) (
	wfErr error,
	procStatuses []model.ProcessStatus,
	wfRows []model.ProcessWorkflow,
	completedEvents int,
	failedEvents int,
) {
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

	user := &iammodel.User{ID: "alice", CreatedAt: 1}
	if err := gdb.Create(user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	cred := &credmodel.SSHCredential{
		SSHCredentialName: "alice-key",
		PublicKey:         "ssh-ed25519 AAAA",
		PrivateKey:        "PRIVATE",
		OwnerID:           user.ID,
	}
	if err := gdb.Create(cred).Error; err != nil {
		t.Fatalf("create credential: %v", err)
	}
	cluster := &computemodel.SlurmCluster{
		ClusterName:  "delta",
		HeadnodeHost: "login.delta.example.edu",
		HeadnodePort: 22,
	}
	if err := gdb.Create(cluster).Error; err != nil {
		t.Fatalf("create cluster: %v", err)
	}
	clusterCfg := &computemodel.SlurmClusterConfig{
		SlurmClusterID:  cluster.ID,
		LoginUser:       "alice",
		WorkRoot:        "/scratch/alice",
		SSHCredentialID: &cred.ID,
		OwnerID:         &user.ID,
	}
	if err := gdb.Create(clusterCfg).Error; err != nil {
		t.Fatalf("create cluster config: %v", err)
	}
	jobCfg := &applicationmodel.BatchJobConfig{WallTimeMinutes: 30, Allocation: "TEST-ALLOC"}
	if err := gdb.Create(jobCfg).Error; err != nil {
		t.Fatalf("create batch job config: %v", err)
	}

	proc := &model.Process{
		OwnerID:     &user.ID,
		ProcessType: ptr.To(model.ProcessTypeBatchJob),
	}
	if err := gdb.Create(proc).Error; err != nil {
		t.Fatalf("create process: %v", err)
	}
	batch := &model.BatchJobProcess{
		ProcessID:            &proc.ID,
		SlurmClusterConfigID: clusterCfg.ID,
		BatchJobConfigID:     jobCfg.ID,
		JobID:                ptr.To("1001"),
	}
	if err := gdb.Create(batch).Error; err != nil {
		t.Fatalf("create batch process: %v", err)
	}

	statusRepo := processrepo.NewStatusRepository(gdb)
	if err := statusRepo.Create(context.Background(), &model.ProcessStatus{
		ProcessID: &proc.ID,
		Status:    ptr.To(model.ProcessStatusTypeSubmitted),
		Timestamp: ptr.To(time.Now().UnixMilli()),
	}); err != nil {
		t.Fatalf("create submitted status: %v", err)
	}

	base := time.Now().Add(-time.Minute)
	for i, st := range batchStatuses {
		if err := gdb.Create(&model.BatchJobStatus{
			BatchProcessID: batch.ID,
			Status:         st,
			UpdatedAt:      base.Add(time.Duration(i) * time.Second),
		}).Error; err != nil {
			t.Fatalf("create batch status: %v", err)
		}
	}

	jmt := &model.JobMonitoringTask{
		ProcessID:  &proc.ID,
		OnFailure:  ptr.To(model.OnFailureActionRetry),
		RetryCount: ptr.To(10),
		TaskOrder:  ptr.To(3),
	}
	if err := gdb.Create(jmt).Error; err != nil {
		t.Fatalf("create monitoring task: %v", err)
	}

	bus := events.NewBus()
	var mu sync.Mutex
	bus.Subscribe(events.ProcessCompleted, "test", func(_ context.Context, _ events.Event) error {
		mu.Lock()
		defer mu.Unlock()
		completedEvents++
		return nil
	})
	bus.Subscribe(events.ProcessFailed, "test", func(_ context.Context, _ events.Event) error {
		mu.Lock()
		defer mu.Unlock()
		failedEvents++
		return nil
	})

	processes := processrepo.NewProcessRepository(gdb)
	jmts := processrepo.NewJobMonitoringTaskRepository(gdb)
	dsts := processrepo.NewDataStagingTaskRepository(gdb)
	jsts := processrepo.NewJobSubmissionTaskRepository(gdb)
	configs := computerepo.NewSlurmClusterConfigRepository(gdb)
	workflowsRepo := processrepo.NewWorkflowRepository(gdb)
	tracker := execution.NewTaskTracker(processrepo.NewTaskStatusRepository(gdb), processes)
	mon := monitoring.New(processes, jmts, configs, nil, tracker).WithCommandRunner(runner)

	w := New(nil, nil, mon, dsts, jsts, jmts, statusRepo, workflowsRepo, processes, bus)
	wft := tester.NewWorkflowTester[any](w.HandleBatchJobCompletion)
	for _, act := range []any{w.monitoring.MonitorBatchJob, w.CompleteProcess, w.RecordWorkflowStatus} {
		if err := wft.Registry().RegisterActivity(act); err != nil {
			t.Fatalf("register activity: %v", err)
		}
	}
	wft.Execute(context.Background(), proc.ID)
	if !wft.WorkflowFinished() {
		t.Fatal("workflow did not finish")
	}
	_, wfErr = wft.WorkflowResult()
	bus.Wait()

	var errFind error
	procStatuses, errFind = statusRepo.FindByProcessID(context.Background(), proc.ID)
	if errFind != nil {
		t.Fatalf("find process statuses: %v", errFind)
	}
	wfRows, errFind = workflowsRepo.FindByProcessID(context.Background(), proc.ID)
	if errFind != nil {
		t.Fatalf("find process workflows: %v", errFind)
	}
	return wfErr, procStatuses, wfRows, completedEvents, failedEvents
}

func TestHandleBatchJobCompletionStopsBeforeCompleteProcessWhenJobFailed(t *testing.T) {
	wfErr, procStatuses, wfRows, completedEvents, failedEvents := runCompletionWorkflow(
		t,
		[]model.BatchJobStatusType{model.BatchJobStatusSubmitted, model.BatchJobStatusFailed},
		func(_ context.Context, _ ssh.SSHDialConfig, _, _ string) (string, string, error) {
			return "FAILED|2:0\n", "", nil
		},
	)

	if wfErr == nil {
		t.Fatal("HandleBatchJobCompletion succeeded for failed Slurm job, want error")
	}
	for _, st := range procStatuses {
		if st.Status != nil && *st.Status == model.ProcessStatusTypeCompleted {
			t.Fatalf("process status unexpectedly reached COMPLETED: %+v", procStatuses)
		}
	}
	if len(wfRows) != 1 || wfRows[0].Status == nil || *wfRows[0].Status != model.ProcessWorkflowStatusTypeFailed {
		t.Errorf("workflow records = %+v, want single FAILED record", wfRows)
	}
	if completedEvents != 0 || failedEvents != 1 {
		t.Errorf("events completed=%d failed=%d, want 0 and 1", completedEvents, failedEvents)
	}
}

func TestHandleBatchJobCompletionMarksCompletedOnCleanExit(t *testing.T) {
	wfErr, procStatuses, wfRows, completedEvents, failedEvents := runCompletionWorkflow(
		t,
		[]model.BatchJobStatusType{model.BatchJobStatusSubmitted, model.BatchJobStatusEnded},
		func(_ context.Context, _ ssh.SSHDialConfig, _, _ string) (string, string, error) {
			return "COMPLETED|0:0\n", "", nil
		},
	)

	if wfErr != nil {
		t.Fatalf("HandleBatchJobCompletion returned error: %v", wfErr)
	}
	if len(procStatuses) == 0 || procStatuses[len(procStatuses)-1].Status == nil ||
		*procStatuses[len(procStatuses)-1].Status != model.ProcessStatusTypeCompleted {
		t.Errorf("latest process status = %+v, want COMPLETED", procStatuses)
	}
	if len(wfRows) != 1 || wfRows[0].Status == nil || *wfRows[0].Status != model.ProcessWorkflowStatusTypeSucceeded {
		t.Errorf("workflow records = %+v, want single SUCCEEDED record", wfRows)
	}
	if completedEvents != 1 || failedEvents != 0 {
		t.Errorf("events completed=%d failed=%d, want 1 and 0", completedEvents, failedEvents)
	}
}
