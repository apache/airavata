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

package repository

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	model "github.com/apache/airavata/api/workflow/model"
)

// RunRepository reads and writes workflow runs, the inputs and step runs they own, and
// their audit trail.
//
// Besides what the API needs, it carries the operations the engine is built on: finding
// a step run by the process it launches, claiming a step for launch with a conditional
// update, and moving a run or step to a new status together with its audit row.
type RunRepository struct{ db *gorm.DB }

// NewRunRepository returns a repository backed by db.
func NewRunRepository(db *gorm.DB) *RunRepository { return &RunRepository{db: db} }

// WithTx returns a repository bound to tx.
func (r *RunRepository) WithTx(tx *gorm.DB) *RunRepository { return &RunRepository{db: tx} }

func (r *RunRepository) query(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).
		Preload("Inputs", func(db *gorm.DB) *gorm.DB { return db.Order("workflow_input_id") }).
		Preload("StepRuns", func(db *gorm.DB) *gorm.DB { return db.Order("workflow_step_id") })
}

// FindByOwnerID returns one user's runs, newest first, optionally only those of one
// template (templateID empty for all).
func (r *RunRepository) FindByOwnerID(ctx context.Context, ownerID, templateID string) ([]model.WorkflowRun, error) {
	q := r.query(ctx).Where("user_id = ?", ownerID)
	if templateID != "" {
		q = q.Where("workflow_template_id = ?", templateID)
	}
	var out []model.WorkflowRun
	err := q.Order("created_at DESC").Find(&out).Error
	return out, err
}

// FindByID returns one run with its inputs and step runs, or gorm.ErrRecordNotFound.
func (r *RunRepository) FindByID(ctx context.Context, id string) (*model.WorkflowRun, error) {
	var out model.WorkflowRun
	if err := r.query(ctx).First(&out, "workflow_run_id = ?", id).Error; err != nil {
		return nil, err
	}
	return &out, nil
}

// Create inserts a run with its inputs and step runs, and the audit row recording its
// initial status.
func (r *RunRepository) Create(ctx context.Context, run *model.WorkflowRun) error {
	db := r.db.WithContext(ctx)
	if err := db.Omit(clause.Associations).Create(run).Error; err != nil {
		return err
	}
	for i := range run.Inputs {
		run.Inputs[i].WorkflowRunID = run.ID
	}
	for i := range run.StepRuns {
		run.StepRuns[i].WorkflowRunID = run.ID
	}
	if err := createAll(db, run.Inputs); err != nil {
		return err
	}
	if err := createAll(db, run.StepRuns); err != nil {
		return err
	}
	status := run.Status
	return db.Create(&model.WorkflowRunAudit{
		WorkflowRunID: run.ID, RunStatus: &status, Timestamp: run.CreatedAt,
	}).Error
}

// Delete removes a run, its inputs, step runs and audit rows. The processes the step
// runs named are left alone.
func (r *RunRepository) Delete(ctx context.Context, run *model.WorkflowRun) error {
	db := r.db.WithContext(ctx)
	for _, m := range []any{&model.WorkflowRunAudit{}, &model.WorkflowStepRun{}, &model.WorkflowRunInput{}} {
		if err := db.Where("workflow_run_id = ?", run.ID).Delete(m).Error; err != nil {
			return err
		}
	}
	return db.Omit(clause.Associations).Delete(run).Error
}

// FindAudits returns a run's audit trail, oldest first.
func (r *RunRepository) FindAudits(ctx context.Context, runID string) ([]model.WorkflowRunAudit, error) {
	var out []model.WorkflowRunAudit
	err := r.db.WithContext(ctx).Where("workflow_run_id = ?", runID).
		Order("timestamp, workflow_run_audit_id").Find(&out).Error
	return out, err
}

// ProcessesInUse returns which of processIDs a step run already names.
func (r *RunRepository) ProcessesInUse(ctx context.Context, processIDs []string) ([]string, error) {
	var out []string
	if len(processIDs) == 0 {
		return out, nil
	}
	err := r.db.WithContext(ctx).Model(&model.WorkflowStepRun{}).
		Where("process_id IN ?", processIDs).Pluck("process_id", &out).Error
	return out, err
}

// withStep returns a session that loads a step run's template step and the step's
// upstream mappings: what the engine needs to find a step's neighbours and feed its
// inputs. The process is not loaded; the engine reads it through the process repository,
// which loads its batch section and mappings.
func (r *RunRepository) withStep(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).
		Preload("WorkflowStep").
		Preload("WorkflowStep.UpstreamStepInputMappings")
}

// FindStepRunByProcessID returns the step run that launches a process, or
// gorm.ErrRecordNotFound when the process is not part of any run. Process events carry
// only a process id, so this is how the engine finds the step they concern. The step
// run's WorkflowStep is loaded with its upstream mappings.
func (r *RunRepository) FindStepRunByProcessID(ctx context.Context, processID string) (*model.WorkflowStepRun, error) {
	var out model.WorkflowStepRun
	if err := r.withStep(ctx).First(&out, "process_id = ?", processID).Error; err != nil {
		return nil, err
	}
	return &out, nil
}

// FindStepRunByStepID returns the step run of one template step within one run, or
// gorm.ErrRecordNotFound. The run is required: a step has a step run in every run of its
// template, and (run, step) is what is unique. The engine uses it to go from a step
// FindDependentSteps returns to that step's run in the run that just progressed. The
// step run's WorkflowStep is loaded with its upstream mappings.
func (r *RunRepository) FindStepRunByStepID(ctx context.Context, runID, stepID string) (*model.WorkflowStepRun, error) {
	var out model.WorkflowStepRun
	err := r.withStep(ctx).
		Where("workflow_run_id = ? AND workflow_step_id = ?", runID, stepID).
		Take(&out).Error
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// TransitionStepRun moves a step run to status to, and records in the audit trail the
// status it moved from. It reports whether this call made the change, and returns
// gorm.ErrRecordNotFound if no step run has that id.
//
// The update applies only if the step is still in the status read at the start, so a
// change made concurrently by another caller is never overwritten: the loser gets false.
// A move to the status the step already has changes nothing and also reports false.
// Together these keep the claim of design decision 8: when two handlers react to two
// upstream steps completing at once, both try to move the step to LAUNCHING, and only one
// of them gets true and launches it.
func (r *RunRepository) TransitionStepRun(ctx context.Context, stepRunID string, to model.WorkflowStepRunStatus, reason string, ts int64) (bool, error) {
	var changed bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var step model.WorkflowStepRun
		if err := tx.Select("workflow_step_run_id", "workflow_run_id", "status").
			Take(&step, "workflow_step_run_id = ?", stepRunID).Error; err != nil {
			return err
		}
		from := step.Status
		if from == to {
			return nil
		}

		updates := map[string]any{"status": to, "reason": reason}
		switch to {
		case model.WorkflowStepRunStatusLaunched:
			updates["launched_at"] = ts
		case model.WorkflowStepRunStatusCompleted, model.WorkflowStepRunStatusFailed,
			model.WorkflowStepRunStatusSkipped, model.WorkflowStepRunStatusCancelled:
			updates["ended_at"] = ts
		}
		res := tx.Model(&model.WorkflowStepRun{}).
			Where("workflow_step_run_id = ? AND status = ?", stepRunID, from).Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil // moved by another caller since it was read
		}
		changed = true

		return tx.Create(&model.WorkflowRunAudit{
			WorkflowRunID: step.WorkflowRunID, WorkflowStepRunID: &step.ID,
			StepRunStatus: &from, Reason: &reason, Timestamp: ts,
		}).Error
	})
	return changed, err
}

// TransitionRun moves a run from one status to another, with its audit row, only if it
// is still in from. It reports whether this call made the change.
func (r *RunRepository) TransitionRun(ctx context.Context, runID string, from, to model.WorkflowRunStatus, reason *string, ts int64) (bool, error) {
	var changed bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.WorkflowRun{}).
			Where("workflow_run_id = ? AND status = ?", runID, from).Update("status", to)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		changed = true
		return tx.Create(&model.WorkflowRunAudit{
			WorkflowRunID: runID, RunStatus: &to, Reason: reason, Timestamp: ts,
		}).Error
	})
	return changed, err
}
