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

// Package repository reads and writes workflow templates and workflow runs.
package repository

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	model "github.com/apache/airavata/api/workflow/model"
)

// TemplateRepository reads and writes workflow templates together with the graph they
// own: inputs, outputs, steps and the steps' mappings.
//
// The graph is never read or written in pieces. A template is loaded whole, and on
// update its graph is replaced wholesale, as an application template's declarations
// are: the request names nodes rather than carrying their ids, so there is nothing to
// match an incoming node to an existing row by.
type TemplateRepository struct{ db *gorm.DB }

// NewTemplateRepository returns a repository backed by db.
func NewTemplateRepository(db *gorm.DB) *TemplateRepository { return &TemplateRepository{db: db} }

// WithTx returns a repository bound to tx.
func (r *TemplateRepository) WithTx(tx *gorm.DB) *TemplateRepository {
	return &TemplateRepository{db: tx}
}

// query returns a session preloading the whole graph, in a stable order so responses
// do not reshuffle between reads.
func (r *TemplateRepository) query(ctx context.Context) *gorm.DB {
	byName := func(col string) func(*gorm.DB) *gorm.DB {
		return func(db *gorm.DB) *gorm.DB { return db.Order(col) }
	}
	return r.db.WithContext(ctx).
		Preload("WorkflowInputs", byName("input_name")).
		Preload("WorkflowOutputs", byName("output_name")).
		Preload("Steps", byName("step_name")).
		Preload("Steps.UpstreamStepInputMappings", byName("step_input_name")).
		Preload("Steps.ConstantInputMappings", byName("step_input_name")).
		Preload("Steps.WorkflowInputMappings", byName("step_input_name")).
		Preload("Steps.WorkflowOutputMappings", byName("step_output_name"))
}

// FindByOwnerID returns every template one user owns, every version included.
func (r *TemplateRepository) FindByOwnerID(ctx context.Context, ownerID string) ([]model.WorkflowTemplate, error) {
	var out []model.WorkflowTemplate
	err := r.query(ctx).Where("user_id = ?", ownerID).Order("name, version").Find(&out).Error
	return out, err
}

// FindByID returns one template with its graph, or gorm.ErrRecordNotFound.
func (r *TemplateRepository) FindByID(ctx context.Context, id string) (*model.WorkflowTemplate, error) {
	var out model.WorkflowTemplate
	if err := r.query(ctx).First(&out, "workflow_template_id = ?", id).Error; err != nil {
		return nil, err
	}
	return &out, nil
}

// FindDependentSteps returns the steps that read an output of stepID directly, through
// an upstream step input mapping, ordered by name. A step that reads several of its
// outputs is returned once. Steps further downstream are not included, and the
// mappings are not loaded.
func (r *TemplateRepository) FindDependentSteps(ctx context.Context, stepID string) ([]*model.WorkflowStep, error) {
	db := r.db.WithContext(ctx)
	readers := db.Model(&model.UpstreamStepInputMapping{}).
		Select("workflow_step_id").Where("upstream_step_id = ?", stepID)
	var steps []*model.WorkflowStep
	err := db.Where("workflow_step_id IN (?)", readers).Order("step_name").Find(&steps).Error
	return steps, err
}

func (r *TemplateRepository) FindParentSteps(ctx context.Context, stepID string) ([]*model.WorkflowStep, error) {
	db := r.db.WithContext(ctx)
	parents := db.Model(&model.UpstreamStepInputMapping{}).
		Select("upstream_step_id").Where("workflow_step_id = ?", stepID)
	var steps []*model.WorkflowStep
	err := db.Where("workflow_step_id IN (?)", parents).Order("step_name").Find(&steps).Error
	return steps, err
}

// ExistsVersion reports whether ownerID already has a template with this name and
// version, other than the one excludeID names (empty to exclude nothing).
func (r *TemplateRepository) ExistsVersion(ctx context.Context, ownerID, name, version, excludeID string) (bool, error) {
	var n int64
	q := r.db.WithContext(ctx).Model(&model.WorkflowTemplate{}).
		Where("user_id = ? AND name = ? AND version = ?", ownerID, name, version)
	if excludeID != "" {
		q = q.Where("workflow_template_id <> ?", excludeID)
	}
	err := q.Count(&n).Error
	return n > 0, err
}

// HasRuns reports whether any run was started from the template.
func (r *TemplateRepository) HasRuns(ctx context.Context, templateID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.WorkflowRun{}).
		Where("workflow_template_id = ?", templateID).Count(&n).Error
	return n > 0, err
}

// Save writes the template row alone. The graph is written by ReplaceGraph.
func (r *TemplateRepository) Save(ctx context.Context, t *model.WorkflowTemplate) error {
	return r.db.WithContext(ctx).Omit(clause.Associations).Save(t).Error
}

// ReplaceGraph deletes the template's inputs, outputs and steps (the database cascades
// their mappings) and inserts the given ones in their place.
//
// The rows must already carry their ids and the ids they reference: the service
// assigns them while resolving the names a request uses, so the mappings can point at
// steps, inputs and outputs that are inserted in the same call.
func (r *TemplateRepository) ReplaceGraph(ctx context.Context, templateID string, inputs []*model.WorkflowInput, outputs []*model.WorkflowOutput, steps []*model.WorkflowStep) error {
	db := r.db.WithContext(ctx)

	// Steps first: their mappings reference the inputs and outputs. The mappings are
	// deleted explicitly rather than left to ON DELETE CASCADE, which SQLite only
	// honours with foreign keys switched on.
	stepIDs := db.Model(&model.WorkflowStep{}).Select("workflow_step_id").Where("workflow_template_id = ?", templateID)
	for _, m := range []any{
		&model.UpstreamStepInputMapping{}, &model.ConstantInputMapping{},
		&model.WorkflowInputMapping{}, &model.WorkflowOutputMapping{},
	} {
		if err := db.Where("workflow_step_id IN (?)", stepIDs).Delete(m).Error; err != nil {
			return err
		}
	}
	for _, m := range []any{&model.WorkflowStep{}, &model.WorkflowInput{}, &model.WorkflowOutput{}} {
		if err := db.Where("workflow_template_id = ?", templateID).Delete(m).Error; err != nil {
			return err
		}
	}

	var (
		upstream  []*model.UpstreamStepInputMapping
		constants []*model.ConstantInputMapping
		wfInputs  []*model.WorkflowInputMapping
		wfOutputs []*model.WorkflowOutputMapping
	)
	for _, s := range steps {
		upstream = append(upstream, s.UpstreamStepInputMappings...)
		constants = append(constants, s.ConstantInputMappings...)
		wfInputs = append(wfInputs, s.WorkflowInputMappings...)
		wfOutputs = append(wfOutputs, s.WorkflowOutputMappings...)
	}
	return firstErr(
		func() error { return createAll(db, inputs) },
		func() error { return createAll(db, outputs) },
		func() error { return createAll(db, steps) },
		func() error { return createAll(db, upstream) },
		func() error { return createAll(db, constants) },
		func() error { return createAll(db, wfInputs) },
		func() error { return createAll(db, wfOutputs) },
	)
}

// Delete removes a template and its graph. The caller must have checked HasRuns: the
// RESTRICT on workflow_runs would refuse it, but as an opaque driver error.
func (r *TemplateRepository) Delete(ctx context.Context, t *model.WorkflowTemplate) error {
	if err := r.ReplaceGraph(ctx, t.ID, nil, nil, nil); err != nil {
		return err
	}
	return r.db.WithContext(ctx).Omit(clause.Associations).Delete(t).Error
}

// createAll inserts rows, without their associations, unless there are none: GORM
// rejects an empty batch.
func createAll[T any](db *gorm.DB, rows []T) error {
	if len(rows) == 0 {
		return nil
	}
	return db.Omit(clause.Associations).Create(rows).Error
}

// firstErr runs each step in order and stops at the first error.
func firstErr(steps ...func() error) error {
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}
