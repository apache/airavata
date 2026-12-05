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

package repository_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"gorm.io/gorm"

	iammodel "github.com/apache/airavata/api/iam/model"
	processmodel "github.com/apache/airavata/api/process/model"
	model "github.com/apache/airavata/api/workflow/model"
	repository "github.com/apache/airavata/api/workflow/repository"
)

// newRun records a run of templateID with one step run per step, each carried out by a
// fresh process, and returns the step run ids by step id.
func newRun(t *testing.T, gdb *gorm.DB, runs *repository.RunRepository, templateID, runID string, stepIDs []string) map[string]string {
	t.Helper()
	owner := "alice"
	run := &model.WorkflowRun{ID: runID, WorkflowTemplateID: templateID, Status: model.WorkflowRunStatusPending, OwnerID: owner, CreatedAt: 1}
	for _, stepID := range stepIDs {
		proc := &processmodel.Process{OwnerID: &owner}
		if err := gdb.Create(proc).Error; err != nil {
			t.Fatalf("create process: %v", err)
		}
		run.StepRuns = append(run.StepRuns, model.WorkflowStepRun{
			// Ids chosen so the later run's step runs sort first by primary key, which is
			// what an unscoped First would pick.
			ID:             runID + "-" + stepID,
			WorkflowStepID: stepID, ProcessID: proc.ID, Status: model.WorkflowStepRunStatusPending,
		})
	}
	if err := runs.Create(context.Background(), run); err != nil {
		t.Fatalf("create run: %v", err)
	}
	out := map[string]string{}
	for _, s := range run.StepRuns {
		out[s.WorkflowStepID] = s.ID
	}
	return out
}

// FindStepRunByStepID returns the step run of a step within one run. A template step has
// a step run in every run of the template, so the lookup is meaningless without the run.
func TestFindStepRunByStepID(t *testing.T) {
	gdb := newDB(t)
	if err := gdb.Create(&iammodel.User{ID: "alice", CreatedAt: 1}).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	templates := repository.NewTemplateRepository(gdb)
	runs := repository.NewRunRepository(gdb)
	steps := saveGraph(t, gdb, templates, "main", []string{"a", "b"}, map[string][]string{"b": {"a"}})
	var template model.WorkflowTemplate
	if err := gdb.First(&template, "name = ?", "main").Error; err != nil {
		t.Fatalf("load template: %v", err)
	}
	stepIDs := []string{steps["a"], steps["b"]}

	first := newRun(t, gdb, runs, template.ID, "run-z", stepIDs)
	second := newRun(t, gdb, runs, template.ID, "run-a", stepIDs)

	ctx := context.Background()
	for _, tc := range []struct {
		runID, step string
		want        string
	}{
		{"run-z", "a", first[steps["a"]]},
		{"run-z", "b", first[steps["b"]]},
		{"run-a", "a", second[steps["a"]]},
		{"run-a", "b", second[steps["b"]]},
	} {
		got, err := runs.FindStepRunByStepID(ctx, tc.runID, steps[tc.step])
		if err != nil {
			t.Fatalf("FindStepRunByStepID(%s, %s): %v", tc.runID, tc.step, err)
		}
		if got.ID != tc.want || got.WorkflowRunID != tc.runID || got.WorkflowStepID != steps[tc.step] {
			t.Errorf("FindStepRunByStepID(%s, %s) = %s of run %s, want %s", tc.runID, tc.step, got.ID, got.WorkflowRunID, tc.want)
		}
	}

	// A step of the run that is unknown, or a run that does not exist, is not found.
	for _, tc := range []struct{ runID, stepID string }{
		{"run-z", "no-such-step"},
		{"no-such-run", steps["a"]},
	} {
		if _, err := runs.FindStepRunByStepID(ctx, tc.runID, tc.stepID); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Errorf("FindStepRunByStepID(%s, %s) error = %v, want gorm.ErrRecordNotFound", tc.runID, tc.stepID, err)
		}
	}
}

// stepAudits returns the audit rows of one step run, oldest first.
func stepAudits(t *testing.T, runs *repository.RunRepository, runID, stepRunID string) []model.WorkflowRunAudit {
	t.Helper()
	all, err := runs.FindAudits(context.Background(), runID)
	if err != nil {
		t.Fatalf("FindAudits: %v", err)
	}
	var out []model.WorkflowRunAudit
	for _, a := range all {
		if a.WorkflowStepRunID != nil && *a.WorkflowStepRunID == stepRunID {
			out = append(out, a)
		}
	}
	return out
}

// TransitionStepRun moves a step to the status given and audits the status it left.
func TestTransitionStepRun(t *testing.T) {
	gdb := newDB(t)
	if err := gdb.Create(&iammodel.User{ID: "alice", CreatedAt: 1}).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	templates, runs := repository.NewTemplateRepository(gdb), repository.NewRunRepository(gdb)
	steps := saveGraph(t, gdb, templates, "main", []string{"a"}, nil)
	var template model.WorkflowTemplate
	if err := gdb.First(&template, "name = ?", "main").Error; err != nil {
		t.Fatalf("load template: %v", err)
	}
	stepRunID := newRun(t, gdb, runs, template.ID, "run-1", []string{steps["a"]})[steps["a"]]
	ctx := context.Background()

	type move struct {
		to       model.WorkflowStepRunStatus
		ts       int64
		changed  bool
		previous model.WorkflowStepRunStatus // audited status, when changed
	}
	for i, m := range []move{
		{model.WorkflowStepRunStatusLaunching, 10, true, model.WorkflowStepRunStatusPending},
		// A second claim of a step already LAUNCHING must lose, or it would launch twice.
		{model.WorkflowStepRunStatusLaunching, 11, false, ""},
		{model.WorkflowStepRunStatusLaunched, 20, true, model.WorkflowStepRunStatusLaunching},
		{model.WorkflowStepRunStatusCompleted, 30, true, model.WorkflowStepRunStatusLaunched},
	} {
		before := len(stepAudits(t, runs, "run-1", stepRunID))
		reason := "move " + string(m.to)
		changed, err := runs.TransitionStepRun(ctx, stepRunID, m.to, reason, m.ts)
		if err != nil {
			t.Fatalf("move %d to %s: %v", i, m.to, err)
		}
		if changed != m.changed {
			t.Fatalf("move %d to %s: changed = %v, want %v", i, m.to, changed, m.changed)
		}
		audits := stepAudits(t, runs, "run-1", stepRunID)
		if !m.changed {
			if len(audits) != before {
				t.Errorf("move %d to %s changed nothing but added %d audit rows", i, m.to, len(audits)-before)
			}
			continue
		}
		if len(audits) != before+1 {
			t.Fatalf("move %d to %s: %d audit rows, want %d", i, m.to, len(audits), before+1)
		}
		a := audits[len(audits)-1]
		if a.StepRunStatus == nil || *a.StepRunStatus != m.previous || a.RunStatus != nil ||
			a.Reason == nil || *a.Reason != reason || a.Timestamp != m.ts || a.WorkflowRunID != "run-1" {
			t.Errorf("move %d to %s: audit = %+v, want previous status %s", i, m.to, a, m.previous)
		}
	}

	var got model.WorkflowStepRun
	if err := gdb.First(&got, "workflow_step_run_id = ?", stepRunID).Error; err != nil {
		t.Fatalf("load step run: %v", err)
	}
	if got.Status != model.WorkflowStepRunStatusCompleted || got.LaunchedAt == nil || *got.LaunchedAt != 20 ||
		got.EndedAt == nil || *got.EndedAt != 30 || got.Reason == nil || *got.Reason != "move COMPLETED" {
		t.Errorf("step run = %+v, want COMPLETED, launched at 20, ended at 30", got)
	}

	if _, err := runs.TransitionStepRun(ctx, "no-such-step-run", model.WorkflowStepRunStatusFailed, "x", 1); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("unknown step run: error = %v, want gorm.ErrRecordNotFound", err)
	}
}

// Of many handlers claiming one PENDING step at once, exactly one wins.
func TestTransitionStepRunClaimHasOneWinner(t *testing.T) {
	gdb := newDB(t)
	// One connection: an in-memory SQLite database is private to its connection.
	sqlDB, err := gdb.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := gdb.Create(&iammodel.User{ID: "alice", CreatedAt: 1}).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	templates, runs := repository.NewTemplateRepository(gdb), repository.NewRunRepository(gdb)
	steps := saveGraph(t, gdb, templates, "main", []string{"a"}, nil)
	var template model.WorkflowTemplate
	if err := gdb.First(&template, "name = ?", "main").Error; err != nil {
		t.Fatalf("load template: %v", err)
	}
	stepRunID := newRun(t, gdb, runs, template.ID, "run-1", []string{steps["a"]})[steps["a"]]

	const handlers = 8
	wins := make(chan bool, handlers)
	var wg sync.WaitGroup
	for range handlers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			changed, err := runs.TransitionStepRun(context.Background(), stepRunID, model.WorkflowStepRunStatusLaunching, "claim", 1)
			if err != nil {
				t.Errorf("claim: %v", err)
			}
			wins <- changed
		}()
	}
	wg.Wait()
	close(wins)
	n := 0
	for w := range wins {
		if w {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d handlers won the claim, want 1", n)
	}
	if audits := stepAudits(t, runs, "run-1", stepRunID); len(audits) != 1 {
		t.Errorf("%d audit rows for the claim, want 1", len(audits))
	}
}
