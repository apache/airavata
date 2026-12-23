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

// Package repository reads and writes application templates and batch deployments.
package repository

import (
	"context"

	"gorm.io/gorm"

	model "github.com/apache/airavata/api/application/model"
	"github.com/apache/airavata/internal/ptr"
)

// TemplateRepository reads and writes application templates and their owned
// input/output declarations.
type TemplateRepository struct{ db *gorm.DB }

// NewTemplateRepository returns a repository backed by db.
func NewTemplateRepository(db *gorm.DB) *TemplateRepository { return &TemplateRepository{db: db} }

// WithTx returns a repository bound to tx.
func (r *TemplateRepository) WithTx(tx *gorm.DB) *TemplateRepository {
	return &TemplateRepository{db: tx}
}

// FindAll returns every template with its declarations.
func (r *TemplateRepository) FindAll(ctx context.Context) ([]model.Template, error) {
	var out []model.Template
	err := r.db.WithContext(ctx).Preload("Inputs").Preload("Outputs").Find(&out).Error
	return out, err
}

// FindByID returns one template with its declarations, or gorm.ErrRecordNotFound.
func (r *TemplateRepository) FindByID(ctx context.Context, id string) (*model.Template, error) {
	var out model.Template
	err := r.db.WithContext(ctx).Preload("Inputs").Preload("Outputs").
		First(&out, "template_id = ?", id).Error
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SaveTemplate writes the template row only, leaving its declarations alone. Children
// are replaced explicitly by ReplaceChildren rather than cascaded from here, so an
// update cannot quietly drop declarations the caller did not mention.
func (r *TemplateRepository) SaveTemplate(ctx context.Context, t *model.Template) error {
	return r.db.WithContext(ctx).Omit("Inputs", "Outputs").Save(t).Error
}

// ReplaceChildren swaps a template's declarations for the given ones.
//
// The Java service replaced the collections wholesale on every update, so child ids
// are regenerated and any id supplied on the request is ignored. That is preserved
// here: an update declares the whole set, not a patch, but a kept name keeps its id.
func (r *TemplateRepository) ReplaceChildren(ctx context.Context, t *model.Template, inputs []model.TemplateInput, outputs []model.TemplateOutput) error {
	inputIDs, outputIDs := map[string]string{}, map[string]string{}
	for _, in := range t.Inputs {
		inputIDs[ptr.From(in.InputName)] = in.ID
	}
	for _, out := range t.Outputs {
		outputIDs[ptr.From(out.OutputName)] = out.ID
	}
	for i := range inputs {
		inputs[i].ID = inputIDs[ptr.From(inputs[i].InputName)]
	}
	for i := range outputs {
		name := ptr.From(outputs[i].OutputName)
		outputs[i].ID = outputIDs[name]
		delete(outputIDs, name) // Output names may repeat.
	}

	db := r.db.WithContext(ctx).Session(&gorm.Session{FullSaveAssociations: true})
	if err := db.Model(t).Association("Inputs").Unscoped().Replace(&inputs); err != nil {
		return err
	}
	return db.Model(t).Association("Outputs").Unscoped().Replace(&outputs)
}

// Delete removes a template; its declarations go with it via the cascade.
func (r *TemplateRepository) Delete(ctx context.Context, t *model.Template) error {
	return r.db.WithContext(ctx).Select("Inputs", "Outputs").Delete(t).Error
}

// ExistsByName reports whether a template of that name exists. Declared but never
// called in the Java service.
func (r *TemplateRepository) ExistsByName(ctx context.Context, name string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.Template{}).Where("template_name = ?", name).Count(&n).Error
	return n > 0, err
}

// BatchDeploymentRepository reads and writes deployments.
type BatchDeploymentRepository struct{ db *gorm.DB }

// NewBatchDeploymentRepository returns a repository backed by db.
func NewBatchDeploymentRepository(db *gorm.DB) *BatchDeploymentRepository {
	return &BatchDeploymentRepository{db: db}
}

// WithTx returns a repository bound to tx.
func (r *BatchDeploymentRepository) WithTx(tx *gorm.DB) *BatchDeploymentRepository {
	return &BatchDeploymentRepository{db: tx}
}

// FindAll returns every deployment with its owned batch job config.
func (r *BatchDeploymentRepository) FindAll(ctx context.Context) ([]model.BatchDeployment, error) {
	var out []model.BatchDeployment
	err := r.db.WithContext(ctx).Preload("DefaultBatchJobConfig").Find(&out).Error
	return out, err
}

// FindByTemplateID returns every deployment of one template.
func (r *BatchDeploymentRepository) FindByTemplateID(ctx context.Context, templateID string) ([]model.BatchDeployment, error) {
	var out []model.BatchDeployment
	err := r.db.WithContext(ctx).Preload("DefaultBatchJobConfig").
		Where("template_id = ?", templateID).Find(&out).Error
	return out, err
}

// FindByID returns one deployment, or gorm.ErrRecordNotFound.
func (r *BatchDeploymentRepository) FindByID(ctx context.Context, id string) (*model.BatchDeployment, error) {
	var out model.BatchDeployment
	err := r.db.WithContext(ctx).Preload("DefaultBatchJobConfig").
		First(&out, "deployment_id = ?", id).Error
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ExistsByTemplateID reports whether a template still has deployments. This is what
// blocks template deletion with a conflict.
func (r *BatchDeploymentRepository) ExistsByTemplateID(ctx context.Context, templateID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.BatchDeployment{}).
		Where("template_id = ?", templateID).Count(&n).Error
	return n > 0, err
}

// CountProcesses reports how many batch processes were run against a deployment.
// A process keeps naming its deployment as part of its history, so the schema
// restricts deleting a deployment that has been run, and the service turns a nonzero
// count into a conflict. The table is named directly because the process model
// belongs to a package that depends on this one.
func (r *BatchDeploymentRepository) CountProcesses(ctx context.Context, deploymentID string) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Table("batch_processes").
		Where("deployment_id = ?", deploymentID).Count(&n).Error
	return n, err
}

// Save writes the deployment row. The owned config is written separately by
// SaveConfig, so that an update mutates the existing config row rather than
// replacing it and leaving an orphan.
func (r *BatchDeploymentRepository) Save(ctx context.Context, d *model.BatchDeployment) error {
	return r.db.WithContext(ctx).Omit("DefaultBatchJobConfig").Save(d).Error
}

// SaveConfig inserts or updates an owned batch job config.
func (r *BatchDeploymentRepository) SaveConfig(ctx context.Context, c *model.BatchJobConfig) error {
	return r.db.WithContext(ctx).Save(c).Error
}

// Delete removes a deployment; the AfterDelete hook removes its owned config.
func (r *BatchDeploymentRepository) Delete(ctx context.Context, d *model.BatchDeployment) error {
	return r.db.WithContext(ctx).Delete(d).Error
}
