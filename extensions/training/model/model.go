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

// Package model holds the training extension's entities and the bash runner template it
// seeds. It is apart from package training so internal/db can migrate and seed it
// without importing the process services the training service is built on.
package model

import (
	iammodel "github.com/apache/airavata/api/iam/model"
	procmodel "github.com/apache/airavata/api/process/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// DefaultTemplateID is the bash runner template the 0022 migration (and, under
// AutoMigrate, SeedTemplate) installs. A training run is a process of a deployment of
// this template unless AIRAVATA_TRAINING_TEMPLATE_ID names another.
const DefaultTemplateID = "8f0c6a8e-6b0e-4c55-9a43-7e2d1c0b7a11"

// defaultRunCommandInputID is the seeded template's one input.
const defaultRunCommandInputID = "8f0c6a8e-6b0e-4c55-9a43-7e2d1c0b7a12"

// RunCommandInput is the name of the template input that carries the training
// command. A deployment of the template runs it with {{ inputs.run_command[0] }}.
const RunCommandInput = "run_command"

// TrainingRun is one model training a user asked for: a run command and the
// processes submitted to carry it out. The first process is submitted with the run;
// each retry of a failed one submits another, cloned from the last, so every attempt
// keeps its own job, work directory and history.
//
// What an attempt runs with — deployment, cluster config, resources — lives on its
// process. The run keeps only what is its own: its name, owner and command.
type TrainingRun struct {
	ID string `gorm:"column:training_run_id;primaryKey;type:varchar(36)"`

	OwnerID string         `gorm:"column:user_id;type:varchar(255);not null;index"`
	Owner   *iammodel.User `gorm:"references:ID;constraint:OnDelete:RESTRICT,OnUpdate:CASCADE"`

	Name       string `gorm:"column:name;type:varchar(255);not null"`
	RunCommand string `gorm:"column:run_command;type:text;not null"`

	// OnTimeLimit is what happens when an attempt's job is stopped by the scheduler for
	// reaching its wall time.
	OnTimeLimit TimeLimitAction `gorm:"column:on_time_limit;type:varchar(32);not null;default:'NONE'"`

	// When the run was created, in milliseconds since the epoch.
	CreatedAt int64 `gorm:"column:created_at;not null"`

	Attempts []TrainingRunAttempt `gorm:"foreignKey:TrainingRunID;references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE"`
}

// TimeLimitAction is a run's preset for an attempt whose job reached its time limit.
type TimeLimitAction string

const (
	// TimeLimitActionNone leaves the run as the attempt ended; the owner decides what
	// comes next.
	TimeLimitActionNone TimeLimitAction = "NONE"
	// TimeLimitActionResubmit submits the next attempt, cloned from the timed-out one,
	// as a continue or retry by the owner would: a training that checkpoints picks up
	// where the job was stopped.
	TimeLimitActionResubmit TimeLimitAction = "RESUBMIT"
)

// Valid reports whether a is one of the known actions.
func (a TimeLimitAction) Valid() bool {
	return a == TimeLimitActionNone || a == TimeLimitActionResubmit
}

// TableName returns the table backing TrainingRun.
func (TrainingRun) TableName() string { return "training_runs" }

// BeforeCreate assigns a UUID when none was supplied.
func (r *TrainingRun) BeforeCreate(*gorm.DB) error {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	return nil
}

// OwnedBy reports whether userID created the run.
func (r *TrainingRun) OwnedBy(userID string) bool { return r.OwnerID == userID }

// TrainingRunAttempt is one process submitted for a training run, numbered from 1.
// It goes with its process: deleting the process deletes the attempt.
type TrainingRunAttempt struct {
	ProcessID string             `gorm:"column:process_id;primaryKey;type:varchar(36)"`
	Process   *procmodel.Process `gorm:"references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE"`

	TrainingRunID string `gorm:"column:training_run_id;type:varchar(36);not null;uniqueIndex:uk_training_run_attempt"`
	Attempt       int32  `gorm:"column:attempt;not null;uniqueIndex:uk_training_run_attempt"`

	// When the attempt was submitted, in milliseconds since the epoch.
	CreatedAt int64 `gorm:"column:created_at;not null"`
}

// TableName returns the table backing TrainingRunAttempt.
func (TrainingRunAttempt) TableName() string { return "training_run_attempts" }
