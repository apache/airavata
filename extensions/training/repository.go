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

package training

import (
	"context"

	runmodel "github.com/apache/airavata/extensions/training/model"

	"gorm.io/gorm"
)

// Repository persists training runs and their attempts.
type Repository struct{ db *gorm.DB }

// NewRepository returns a repository over db.
func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) withAttempts(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).Preload("Attempts", func(db *gorm.DB) *gorm.DB {
		return db.Order("attempt ASC")
	})
}

// FindByID returns the run with its attempts, oldest first, or gorm.ErrRecordNotFound.
func (r *Repository) FindByID(ctx context.Context, id string) (*runmodel.TrainingRun, error) {
	var out runmodel.TrainingRun
	if err := r.withAttempts(ctx).First(&out, "training_run_id = ?", id).Error; err != nil {
		return nil, err
	}
	return &out, nil
}

// FindByOwnerID returns the user's runs, newest first.
func (r *Repository) FindByOwnerID(ctx context.Context, userID string) ([]runmodel.TrainingRun, error) {
	var out []runmodel.TrainingRun
	err := r.withAttempts(ctx).Where("user_id = ?", userID).Order("created_at DESC").Find(&out).Error
	return out, err
}

// Create inserts a run.
func (r *Repository) Create(ctx context.Context, run *runmodel.TrainingRun) error {
	return r.db.WithContext(ctx).Omit("Attempts").Create(run).Error
}

// Delete removes a run; its attempts cascade, their processes stay.
func (r *Repository) Delete(ctx context.Context, run *runmodel.TrainingRun) error {
	return r.db.WithContext(ctx).Select("Attempts").Delete(run).Error
}

// UpdateRunCommand replaces the command a run's next attempts are submitted with.
func (r *Repository) UpdateRunCommand(ctx context.Context, id, command string) error {
	return r.db.WithContext(ctx).Model(&runmodel.TrainingRun{}).
		Where("training_run_id = ?", id).Update("run_command", command).Error
}

// FindByAttemptProcessID returns the run one of whose attempts is processID, or
// gorm.ErrRecordNotFound when the process is not a training attempt.
func (r *Repository) FindByAttemptProcessID(ctx context.Context, processID string) (*runmodel.TrainingRun, error) {
	var attempt runmodel.TrainingRunAttempt
	if err := r.db.WithContext(ctx).First(&attempt, "process_id = ?", processID).Error; err != nil {
		return nil, err
	}
	return r.FindByID(ctx, attempt.TrainingRunID)
}

// UpdateOnTimeLimit replaces what a run does when an attempt reaches its time limit.
func (r *Repository) UpdateOnTimeLimit(ctx context.Context, id string, action runmodel.TimeLimitAction) error {
	return r.db.WithContext(ctx).Model(&runmodel.TrainingRun{}).
		Where("training_run_id = ?", id).Update("on_time_limit", action).Error
}

// CreateAttempt records a process submitted for a run.
func (r *Repository) CreateAttempt(ctx context.Context, attempt *runmodel.TrainingRunAttempt) error {
	return r.db.WithContext(ctx).Create(attempt).Error
}
