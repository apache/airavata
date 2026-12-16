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

package monitoring

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cschleiden/go-workflows/workflow"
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
	"github.com/apache/airavata/internal/orchestration/singleprocess/execution"
	"github.com/apache/airavata/internal/ptr"
	"github.com/apache/airavata/internal/ssh"
)

type monitoringFixture struct {
	t     *testing.T
	gdb   *gorm.DB
	proc  *model.Process
	batch *model.BatchJobProcess
	jmt   *model.JobMonitoringTask
	tasks *Tasks
}

func newMonitoringFixture(t *testing.T, slurmHome *string, statuses ...model.BatchJobStatusType) *monitoringFixture {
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
		SlurmHome:    slurmHome,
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

	base := time.Now().Add(-time.Minute)
	for i, st := range statuses {
		row := &model.BatchJobStatus{
			BatchProcessID: batch.ID,
			Status:         st,
			UpdatedAt:      base.Add(time.Duration(i) * time.Second),
		}
		if err := gdb.Create(row).Error; err != nil {
			t.Fatalf("create batch status %s: %v", st, err)
		}
	}

	jmt := &model.JobMonitoringTask{
		ProcessID:  &proc.ID,
		OnFailure:  ptr.To(model.OnFailureActionRetry),
		RetryCount: ptr.To(10),
		TaskOrder:  ptr.To(3),
	}
	if err := gdb.Create(jmt).Error; err != nil {
		t.Fatalf("create job monitoring task: %v", err)
	}

	processes := processrepo.NewProcessRepository(gdb)
	jmts := processrepo.NewJobMonitoringTaskRepository(gdb)
	configs := computerepo.NewSlurmClusterConfigRepository(gdb)
	taskStatuses := processrepo.NewTaskStatusRepository(gdb)
	tracker := execution.NewTaskTracker(taskStatuses, processes)
	tasks := New(processes, jmts, configs, nil, tracker)

	return &monitoringFixture{
		t:     t,
		gdb:   gdb,
		proc:  proc,
		batch: batch,
		jmt:   jmt,
		tasks: tasks,
	}
}

func (f *monitoringFixture) latestTaskStatus() model.TaskStatus {
	f.t.Helper()
	rows, err := processrepo.NewTaskStatusRepository(f.gdb).FindByTaskID(context.Background(), f.jmt.ID)
	if err != nil {
		f.t.Fatalf("find task statuses: %v", err)
	}
	if len(rows) == 0 {
		f.t.Fatal("expected at least one task status")
	}
	return rows[len(rows)-1]
}

func TestMonitorBatchJobCleanCompletion(t *testing.T) {
	f := newMonitoringFixture(t, ptr.To("/opt/slurm/bin"), model.BatchJobStatusSubmitted, model.BatchJobStatusEnded)

	var gotCmd string
	tasks := f.tasks.WithCommandRunner(func(_ context.Context, _ ssh.SSHDialConfig, command, _ string) (string, string, error) {
		gotCmd = command
		return "Lmod warning\nCOMPLETED|0:0\n", "", nil
	})

	in := &execution.Context{SomeData: "keep"}
	out, err := tasks.MonitorBatchJob(context.Background(), in, f.proc.ID, f.jmt.ID)
	if err != nil {
		t.Fatalf("MonitorBatchJob returned error: %v", err)
	}
	if out != in {
		t.Errorf("MonitorBatchJob returned %v, want input context", out)
	}
	wantCmd := "'/opt/slurm/bin/sacct' -j '1001' -X -n -P -o State,ExitCode"
	if gotCmd != wantCmd {
		t.Errorf("command = %q, want %q", gotCmd, wantCmd)
	}
	if st := f.latestTaskStatus(); st.Status == nil || *st.Status != model.TaskStatusTypeCompleted {
		t.Errorf("task status = %v, want COMPLETED", st.Status)
	}
}

func TestMonitorBatchJobRejectsFailedSacctStates(t *testing.T) {
	cases := []struct {
		name         string
		sacctOut     string
		wantCanRetry bool
	}{
		{name: "failed exit code 2", sacctOut: "FAILED|2:0\n", wantCanRetry: false},
		{name: "failed signal 9", sacctOut: "FAILED|0:9\n", wantCanRetry: false},
		{name: "timeout", sacctOut: "TIMEOUT|0:0\n", wantCanRetry: false},
		{name: "out of memory", sacctOut: "OUT_OF_MEMORY|0:125\n", wantCanRetry: false},
		{name: "cancelled by user", sacctOut: "CANCELLED by 1001|0:0\n", wantCanRetry: false},
		{name: "completed with nonzero exit", sacctOut: "COMPLETED|1:0\n", wantCanRetry: false},
		{name: "array task failure", sacctOut: "COMPLETED|0:0\nFAILED|1:0\n", wantCanRetry: false},
		{name: "still completing", sacctOut: "COMPLETING|0:0\n", wantCanRetry: true},
		{name: "empty output", sacctOut: "", wantCanRetry: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newMonitoringFixture(t, nil, model.BatchJobStatusSubmitted, model.BatchJobStatusEnded)
			tasks := f.tasks.WithCommandRunner(func(_ context.Context, _ ssh.SSHDialConfig, _, _ string) (string, string, error) {
				return tc.sacctOut, "", nil
			})

			_, err := tasks.MonitorBatchJob(context.Background(), &execution.Context{}, f.proc.ID, f.jmt.ID)
			if err == nil {
				t.Fatalf("MonitorBatchJob(%q) = nil, want error", tc.sacctOut)
			}
			if got := workflow.CanRetry(err); got != tc.wantCanRetry {
				t.Errorf("CanRetry(%v) = %v, want %v", err, got, tc.wantCanRetry)
			}
			if st := f.latestTaskStatus(); st.Status == nil || *st.Status != model.TaskStatusTypeFailed {
				t.Errorf("task status = %v, want FAILED", st.Status)
			}
		})
	}
}

func TestMonitorBatchJobWithoutSacct(t *testing.T) {
	t.Run("keeps existing behavior for END when sacct is missing", func(t *testing.T) {
		f := newMonitoringFixture(t, nil, model.BatchJobStatusSubmitted, model.BatchJobStatusEnded)
		tasks := f.tasks.WithCommandRunner(func(_ context.Context, _ ssh.SSHDialConfig, _, _ string) (string, string, error) {
			return "", "bash: sacct: command not found", errors.New("exit status 127")
		})

		if _, err := tasks.MonitorBatchJob(context.Background(), &execution.Context{}, f.proc.ID, f.jmt.ID); err != nil {
			t.Fatalf("MonitorBatchJob returned error when sacct missing: %v", err)
		}
		if st := f.latestTaskStatus(); st.Status == nil || *st.Status != model.TaskStatusTypeCompleted {
			t.Errorf("task status = %v, want COMPLETED", st.Status)
		}
	})

	t.Run("keeps existing behavior for END when accounting storage is disabled", func(t *testing.T) {
		f := newMonitoringFixture(t, nil, model.BatchJobStatusSubmitted, model.BatchJobStatusEnded)
		tasks := f.tasks.WithCommandRunner(func(_ context.Context, _ ssh.SSHDialConfig, _, _ string) (string, string, error) {
			return "", "sacct: error: Slurm accounting storage is disabled", errors.New("exit status 1")
		})

		if _, err := tasks.MonitorBatchJob(context.Background(), &execution.Context{}, f.proc.ID, f.jmt.ID); err != nil {
			t.Fatalf("MonitorBatchJob returned error when accounting disabled: %v", err)
		}
	})

	t.Run("fails permanently when scheduler reported FAIL even without sacct", func(t *testing.T) {
		f := newMonitoringFixture(t, nil, model.BatchJobStatusSubmitted, model.BatchJobStatusFailed)
		tasks := f.tasks.WithCommandRunner(func(_ context.Context, _ ssh.SSHDialConfig, _, _ string) (string, string, error) {
			return "", "sacct: error: Slurm accounting storage is disabled", errors.New("exit status 1")
		})

		_, err := tasks.MonitorBatchJob(context.Background(), &execution.Context{}, f.proc.ID, f.jmt.ID)
		if err == nil {
			t.Fatal("MonitorBatchJob = nil, want error for FAIL status")
		}
		if workflow.CanRetry(err) {
			t.Errorf("error %v is retryable, want permanent", err)
		}
	})

	t.Run("fails permanently when scheduler reported FAIL and SSH is unreachable", func(t *testing.T) {
		f := newMonitoringFixture(t, nil, model.BatchJobStatusSubmitted, model.BatchJobStatusFailed, model.BatchJobStatusTimeLimit)
		tasks := f.tasks.WithCommandRunner(func(_ context.Context, _ ssh.SSHDialConfig, _, _ string) (string, string, error) {
			return "", "", errors.New("dial tcp: lookup login.delta.example.edu: no such host")
		})

		_, err := tasks.MonitorBatchJob(context.Background(), &execution.Context{}, f.proc.ID, f.jmt.ID)
		if err == nil {
			t.Fatal("MonitorBatchJob = nil, want error for FAIL status")
		}
		if workflow.CanRetry(err) {
			t.Errorf("error %v is retryable, want permanent", err)
		}
	})

	t.Run("fails retryably when END cannot reach cluster", func(t *testing.T) {
		f := newMonitoringFixture(t, nil, model.BatchJobStatusSubmitted, model.BatchJobStatusEnded)
		tasks := f.tasks.WithCommandRunner(func(_ context.Context, _ ssh.SSHDialConfig, _, _ string) (string, string, error) {
			return "", "", errors.New("dial tcp: connection refused")
		})

		_, err := tasks.MonitorBatchJob(context.Background(), &execution.Context{}, f.proc.ID, f.jmt.ID)
		if err == nil {
			t.Fatal("MonitorBatchJob = nil, want error when cluster is unreachable")
		}
		if !workflow.CanRetry(err) {
			t.Errorf("error %v is permanent, want retryable for transient SSH failure", err)
		}
	})
}

func TestParseSacctOutputIgnoresBannersAndTrailingPipes(t *testing.T) {
	out := strings.Join([]string{
		"Welcome | Cluster Notice",
		"COMPLETED|0:0|",
		"",
	}, "\r\n")

	results, err := parseSacctOutput(out)
	if err != nil {
		t.Fatalf("parseSacctOutput: %v", err)
	}
	if len(results) != 1 || results[0].State != "COMPLETED" || results[0].ExitCode != "0:0" {
		t.Errorf("results = %+v, want [{COMPLETED 0:0}]", results)
	}
}
