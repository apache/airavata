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

package model

import (
	"github.com/google/uuid"
	"gorm.io/gorm"

	iammodel "github.com/apache/airavata/api/iam/model"
	procmodel "github.com/apache/airavata/api/process/model"
)

type WorkflowRunStatus string

const (
	WorkflowRunStatusPending   WorkflowRunStatus = "PENDING"
	WorkflowRunStatusRunning   WorkflowRunStatus = "RUNNING"
	WorkflowRunStatusCompleted WorkflowRunStatus = "COMPLETED"
	WorkflowRunStatusFailed    WorkflowRunStatus = "FAILED"
)

type WorkflowStepRunStatus string

const (
	// Waiting for the steps it reads from to complete.
	WorkflowStepRunStatusPending WorkflowStepRunStatus = "PENDING"
	// Claimed for launch by one handler. The engine moves a step here from PENDING with
	// a conditional update before calling LaunchProcess, so two handlers reacting to two
	// upstream steps completing at once cannot both launch it.
	WorkflowStepRunStatusLaunching WorkflowStepRunStatus = "LAUNCHING"
	WorkflowStepRunStatusLaunched  WorkflowStepRunStatus = "LAUNCHED"
	WorkflowStepRunStatusCompleted WorkflowStepRunStatus = "COMPLETED"
	WorkflowStepRunStatusFailed    WorkflowStepRunStatus = "FAILED"
	// Never launched, because a step upstream of it failed or was skipped.
	WorkflowStepRunStatusSkipped   WorkflowStepRunStatus = "SKIPPED"
	WorkflowStepRunStatusCancelled WorkflowStepRunStatus = "CANCELLED"
)

// WorkflowRun is one execution of a WorkflowTemplate: the values its inputs were given
// and, per step, the process that carries the step out.
type WorkflowRun struct {
	ID string `gorm:"column:workflow_run_id;primaryKey;type:varchar(36)" json:"id"`

	// RESTRICT: a template version with runs cannot be deleted.
	WorkflowTemplateID string            `gorm:"column:workflow_template_id;type:varchar(36);not null;index" json:"workflowTemplateId"`
	WorkflowTemplate   *WorkflowTemplate `gorm:"references:ID;constraint:OnDelete:RESTRICT,OnUpdate:CASCADE" json:"-"`

	Status WorkflowRunStatus `gorm:"column:status;type:varchar(32);not null" json:"status"`

	OwnerID string         `gorm:"column:user_id;type:varchar(255);not null;index" json:"ownerId"`
	Owner   *iammodel.User `gorm:"references:ID;constraint:OnDelete:RESTRICT,OnUpdate:CASCADE" json:"-"`

	// When the run was created, in milliseconds since the epoch.
	CreatedAt int64 `gorm:"column:created_at;not null" json:"createdAt"`

	StepRuns []WorkflowStepRun  `gorm:"foreignKey:WorkflowRunID;references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"stepRuns"`
	Inputs   []WorkflowRunInput `gorm:"foreignKey:WorkflowRunID;references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"inputs"`
}

// TableName returns the table backing WorkflowRun.
func (WorkflowRun) TableName() string { return "workflow_runs" }

// BeforeCreate assigns a UUID when none was supplied.
func (r *WorkflowRun) BeforeCreate(*gorm.DB) error {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	return nil
}

// OwnedBy reports whether userID started the run.
func (r *WorkflowRun) OwnedBy(userID string) bool { return r.OwnerID == userID }

// WorkflowRunInput is the value a run was given for one workflow input; inputs left
// out take the workflow input's default.
type WorkflowRunInput struct {
	// Owned by WorkflowRun.Inputs, which declares the cascade. With WorkflowInputID it
	// is the key, so an input has one value per run.
	WorkflowRunID string `gorm:"column:workflow_run_id;primaryKey;type:varchar(36)" json:"workflowRunId"`

	// The workflow input this supplies; it must belong to the run's template.
	WorkflowInputID string         `gorm:"column:workflow_input_id;primaryKey;type:varchar(36);index" json:"workflowInputId"`
	WorkflowInput   *WorkflowInput `gorm:"references:ID;constraint:OnDelete:RESTRICT,OnUpdate:CASCADE" json:"-"`

	// A JSON document, either {"value": "..."} or {"values": [...]}. A FILE value is a
	// data product id.
	Value string `gorm:"column:value;type:text;not null" json:"value"`
}

// TableName returns the table backing WorkflowRunInput.
func (WorkflowRunInput) TableName() string { return "workflow_run_inputs" }

// WorkflowStepRun pairs one step of the run's template with the process that carries
// it out. The process is created by the user before the run, with its deployment,
// cluster config and resources; the run only launches it.
type WorkflowStepRun struct {
	ID string `gorm:"column:workflow_step_run_id;primaryKey;type:varchar(36)" json:"id"`

	// Owned by WorkflowRun.StepRuns, which declares the cascade. Unique with
	// WorkflowStepID: a step runs once per run.
	WorkflowRunID string `gorm:"column:workflow_run_id;type:varchar(36);not null;uniqueIndex:uk_workflow_step_run" json:"workflowRunId"`

	// The template step this carries out; it must belong to the run's template.
	WorkflowStepID string        `gorm:"column:workflow_step_id;type:varchar(36);not null;uniqueIndex:uk_workflow_step_run;index" json:"workflowStepId"`
	WorkflowStep   *WorkflowStep `gorm:"references:ID;constraint:OnDelete:RESTRICT,OnUpdate:CASCADE" json:"-"`

	// Unique, because a process carries out one step of one run, and indexed for the
	// event handlers, which are told only a process id. RESTRICT: a process cannot be
	// deleted while a run names it.
	ProcessID string             `gorm:"column:process_id;type:varchar(36);not null;uniqueIndex" json:"processId"`
	Process   *procmodel.Process `gorm:"references:ID;constraint:OnDelete:RESTRICT,OnUpdate:CASCADE" json:"-"`

	Status WorkflowStepRunStatus `gorm:"column:status;type:varchar(32);not null" json:"status"`

	// Why the step failed, was skipped or was cancelled.
	Reason *string `gorm:"column:reason;type:text" json:"reason,omitempty"`

	// When the step was launched and when it ended, in milliseconds since the epoch.
	LaunchedAt *int64 `gorm:"column:launched_at" json:"launchedAt,omitempty"`
	EndedAt    *int64 `gorm:"column:ended_at" json:"endedAt,omitempty"`
}

// TableName returns the table backing WorkflowStepRun.
func (WorkflowStepRun) TableName() string { return "workflow_step_runs" }

// BeforeCreate assigns a UUID when none was supplied.
func (s *WorkflowStepRun) BeforeCreate(*gorm.DB) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	return nil
}

// WorkflowRunAudit is one recorded change of a run or of one of its steps. A run change
// leaves WorkflowStepRunID unset and sets RunStatus; a step change sets
// WorkflowStepRunID and StepRunStatus.
type WorkflowRunAudit struct {
	ID string `gorm:"column:workflow_run_audit_id;primaryKey;type:varchar(36)" json:"id"`

	WorkflowRunID string       `gorm:"column:workflow_run_id;type:varchar(36);not null;index" json:"workflowRunId"`
	WorkflowRun   *WorkflowRun `gorm:"references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"-"`

	WorkflowStepRunID *string          `gorm:"column:workflow_step_run_id;type:varchar(36);index" json:"workflowStepRunId,omitempty"`
	WorkflowStepRun   *WorkflowStepRun `gorm:"references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"-"`

	RunStatus *WorkflowRunStatus `gorm:"column:run_status;type:varchar(32)" json:"runStatus,omitempty"`

	// The status the step run moved from. Its new status is the StepRunStatus of the
	// next audit row of the same step run, or the step run's current status if there is
	// none.
	StepRunStatus *WorkflowStepRunStatus `gorm:"column:step_run_status;type:varchar(32)" json:"stepRunStatus,omitempty"`

	// Why the change happened, e.g. the error a launch failed with.
	Reason *string `gorm:"column:reason;type:text" json:"reason,omitempty"`

	// When the change was recorded, in milliseconds since the epoch.
	Timestamp int64 `gorm:"column:timestamp;not null" json:"timestamp"`
}

// TableName returns the table backing WorkflowRunAudit.
func (WorkflowRunAudit) TableName() string { return "workflow_run_audits" }

// BeforeCreate assigns a UUID when none was supplied.
func (a *WorkflowRunAudit) BeforeCreate(*gorm.DB) error {
	if a.ID == "" {
		a.ID = uuid.NewString()
	}
	return nil
}
