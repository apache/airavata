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

// Package model holds the workflow entities: workflow templates, which chain
// application templates into a graph of steps, and workflow runs, which launch one
// already-created process per step as the steps before it complete.
//
// Within a workflow template, everything is keyed and constrained: a mapping names its
// upstream step, workflow input or workflow output by id. The inputs and outputs of a
// step's application template are named instead (StepInputName, StepOutputName). The
// application repository replaces those rows wholesale on every edit, so their ids do
// not survive one while their names do, and a foreign key to them would either block
// the edit (RESTRICT) or silently drop the mapping (CASCADE).
package model

import (
	"github.com/google/uuid"
	"gorm.io/gorm"

	application "github.com/apache/airavata/api/application/model"
	iammodel "github.com/apache/airavata/api/iam/model"
)

// WorkflowTemplate is a reusable graph of steps.
//
// Inputs, steps and outputs are owned by the template: created, replaced and deleted
// with it. A template with runs cannot be deleted (RESTRICT on WorkflowRun); a new
// version is a new row with the same owner and name, which leaves runs of the old
// version pointing at what they ran.
type WorkflowTemplate struct {
	ID string `gorm:"column:workflow_template_id;primaryKey;type:varchar(36)" json:"id"`

	Name        string `gorm:"column:name;type:varchar(255);not null;uniqueIndex:uk_workflow_template_version" json:"name"`
	Description string `gorm:"column:description;type:varchar(2048)" json:"description"`

	// Unique per owner and name, so a version identifies exactly one template.
	Version string `gorm:"column:version;type:varchar(64);not null;uniqueIndex:uk_workflow_template_version" json:"version"`

	OwnerID string         `gorm:"column:user_id;type:varchar(255);not null;index;uniqueIndex:uk_workflow_template_version" json:"ownerId"`
	Owner   *iammodel.User `gorm:"references:ID;constraint:OnDelete:RESTRICT,OnUpdate:CASCADE" json:"-"`

	// When the template was created, in milliseconds since the epoch.
	CreatedAt int64 `gorm:"column:created_at;not null" json:"createdAt"`

	WorkflowInputs  []*WorkflowInput  `gorm:"foreignKey:WorkflowTemplateID;references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"workflowInputs"`
	Steps           []*WorkflowStep   `gorm:"foreignKey:WorkflowTemplateID;references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"steps"`
	WorkflowOutputs []*WorkflowOutput `gorm:"foreignKey:WorkflowTemplateID;references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"workflowOutputs"`
}

// TableName returns the table backing WorkflowTemplate.
func (WorkflowTemplate) TableName() string { return "workflow_templates" }

// BeforeCreate assigns a UUID when none was supplied.
func (t *WorkflowTemplate) BeforeCreate(*gorm.DB) error {
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	return nil
}

// OwnedBy reports whether userID created the template.
func (t *WorkflowTemplate) OwnedBy(userID string) bool { return t.OwnerID == userID }

// WorkflowInput is a value the user supplies when running the template. Steps read it
// through WorkflowInputMappings.
type WorkflowInput struct {
	ID string `gorm:"column:workflow_input_id;primaryKey;type:varchar(36)" json:"id"`

	// Owned by WorkflowTemplate.WorkflowInputs, which declares the cascade.
	WorkflowTemplateID string `gorm:"column:workflow_template_id;type:varchar(36);not null;uniqueIndex:uk_workflow_input_name" json:"workflowTemplateId"`

	InputName        string  `gorm:"column:input_name;type:varchar(255);not null;uniqueIndex:uk_workflow_input_name" json:"inputName"`
	DisplayName      *string `gorm:"column:display_name;type:varchar(255)" json:"displayName,omitempty"`
	InputDescription *string `gorm:"column:input_description;type:varchar(2048)" json:"inputDescription,omitempty"`

	InputType *application.TemplateInputType `gorm:"column:input_type;type:varchar(32)" json:"inputType,omitempty"`

	IsRequired bool `gorm:"column:is_required;not null" json:"isRequired"`

	// DefaultValue is a JSON document, either {"value": "..."} for a single value or
	// {"values": [...]} for a list.
	DefaultValue *string `gorm:"column:default_value;type:text" json:"defaultValue,omitempty"`
}

// TableName returns the table backing WorkflowInput.
func (WorkflowInput) TableName() string { return "workflow_template_inputs" }

// BeforeCreate assigns a UUID when none was supplied.
func (i *WorkflowInput) BeforeCreate(*gorm.DB) error {
	if i.ID == "" {
		i.ID = uuid.NewString()
	}
	return nil
}

// WorkflowOutput is a result of the whole workflow. Exactly one step output is mapped
// to it, through a WorkflowOutputMapping.
type WorkflowOutput struct {
	ID string `gorm:"column:workflow_output_id;primaryKey;type:varchar(36)" json:"id"`

	// Owned by WorkflowTemplate.WorkflowOutputs, which declares the cascade.
	WorkflowTemplateID string `gorm:"column:workflow_template_id;type:varchar(36);not null;uniqueIndex:uk_workflow_output_name" json:"workflowTemplateId"`

	OutputType *application.TemplateOutputType `gorm:"column:output_type;type:varchar(32)" json:"outputType,omitempty"`

	OutputName        string  `gorm:"column:output_name;type:varchar(255);not null;uniqueIndex:uk_workflow_output_name" json:"outputName"`
	DisplayName       *string `gorm:"column:display_name;type:varchar(255)" json:"displayName,omitempty"`
	OutputDescription *string `gorm:"column:output_description;type:varchar(2048)" json:"outputDescription,omitempty"`
}

// TableName returns the table backing WorkflowOutput.
func (WorkflowOutput) TableName() string { return "workflow_template_outputs" }

// BeforeCreate assigns a UUID when none was supplied.
func (o *WorkflowOutput) BeforeCreate(*gorm.DB) error {
	if o.ID == "" {
		o.ID = uuid.NewString()
	}
	return nil
}

// WorkflowStep is one node of the graph: an application template to run. The process
// that runs it is created by the user beforehand and named by the WorkflowStepRun.
type WorkflowStep struct {
	ID string `gorm:"column:workflow_step_id;primaryKey;type:varchar(36)" json:"id"`

	// Owned by WorkflowTemplate.Steps, which declares the cascade.
	WorkflowTemplateID string `gorm:"column:workflow_template_id;type:varchar(36);not null;uniqueIndex:uk_workflow_step_name" json:"workflowTemplateId"`

	StepName        string `gorm:"column:step_name;type:varchar(255);not null;uniqueIndex:uk_workflow_step_name" json:"stepName"`
	StepDescription string `gorm:"column:step_description;type:varchar(2048)" json:"stepDescription"`

	// RESTRICT: an application template cannot be deleted while a workflow step uses it.
	ApplicationTemplateID string                `gorm:"column:application_template_id;type:varchar(36);not null;index" json:"applicationTemplateId"`
	ApplicationTemplate   *application.Template `gorm:"references:ID;constraint:OnDelete:RESTRICT,OnUpdate:CASCADE" json:"-"`

	UpstreamStepInputMappings []*UpstreamStepInputMapping `gorm:"foreignKey:WorkflowStepID;references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"upstreamStepInputMappings"`
	ConstantInputMappings     []*ConstantInputMapping     `gorm:"foreignKey:WorkflowStepID;references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"constantInputMappings"`
	WorkflowInputMappings     []*WorkflowInputMapping     `gorm:"foreignKey:WorkflowStepID;references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"workflowInputMappings"`
	WorkflowOutputMappings    []*WorkflowOutputMapping    `gorm:"foreignKey:WorkflowStepID;references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"workflowOutputMappings"`
}

// TableName returns the table backing WorkflowStep.
func (WorkflowStep) TableName() string { return "workflow_template_steps" }

// BeforeCreate assigns a UUID when none was supplied.
func (s *WorkflowStep) BeforeCreate(*gorm.DB) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	return nil
}

// UpstreamStepInputMapping feeds a step input from an output of an earlier step. When
// the upstream step completes, the id of the data product its output was registered as
// becomes the value of this step's input mapping.
//
// Each table keys its mappings uniquely by (step, input), but an input could still be
// mapped in two of the three input-mapping tables; the service must reject that.
type UpstreamStepInputMapping struct {
	ID string `gorm:"column:upstream_step_input_mapping_id;primaryKey;type:varchar(36)" json:"id"`

	// The step whose input this feeds. Owned by WorkflowStep.UpstreamStepInputMappings.
	WorkflowStepID string `gorm:"column:workflow_step_id;type:varchar(36);not null;uniqueIndex:uk_upstream_step_input" json:"workflowStepId"`

	// The InputName of an input of this step's application template.
	StepInputName string `gorm:"column:step_input_name;type:varchar(255);not null;uniqueIndex:uk_upstream_step_input" json:"stepInputName"`

	// The step whose output is read; it must be in the same template. Not serialised:
	// the nested step would carry its own mappings, and so on up the graph.
	UpstreamStepID string        `gorm:"column:upstream_step_id;type:varchar(36);not null;index" json:"upstreamStepId"`
	UpstreamStep   *WorkflowStep `gorm:"foreignKey:UpstreamStepID;references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"-"`

	// The OutputName of an output of the upstream step's application template.
	UpstreamOutputName string `gorm:"column:upstream_output_name;type:varchar(255);not null" json:"upstreamOutputName"`
}

// TableName returns the table backing UpstreamStepInputMapping.
func (UpstreamStepInputMapping) TableName() string { return "workflow_upstream_input_mappings" }

// BeforeCreate assigns a UUID when none was supplied.
func (m *UpstreamStepInputMapping) BeforeCreate(*gorm.DB) error {
	if m.ID == "" {
		m.ID = uuid.NewString()
	}
	return nil
}

// ConstantInputMapping fixes a step input to a value in the template.
type ConstantInputMapping struct {
	ID string `gorm:"column:constant_input_mapping_id;primaryKey;type:varchar(36)" json:"id"`

	// Owned by WorkflowStep.ConstantInputMappings, which declares the cascade.
	WorkflowStepID string `gorm:"column:workflow_step_id;type:varchar(36);not null;uniqueIndex:uk_constant_step_input" json:"workflowStepId"`

	// The InputName of an input of this step's application template.
	StepInputName string `gorm:"column:step_input_name;type:varchar(255);not null;uniqueIndex:uk_constant_step_input" json:"stepInputName"`

	// A JSON document, either {"value": "..."} or {"values": [...]}.
	ConstantValue string `gorm:"column:constant_value;type:text;not null" json:"constantValue"`
}

// TableName returns the table backing ConstantInputMapping.
func (ConstantInputMapping) TableName() string { return "workflow_constant_input_mappings" }

// BeforeCreate assigns a UUID when none was supplied.
func (m *ConstantInputMapping) BeforeCreate(*gorm.DB) error {
	if m.ID == "" {
		m.ID = uuid.NewString()
	}
	return nil
}

// WorkflowInputMapping feeds a step input from a workflow input. One workflow input may
// feed any number of steps.
type WorkflowInputMapping struct {
	ID string `gorm:"column:workflow_input_mapping_id;primaryKey;type:varchar(36)" json:"id"`

	// Owned by WorkflowStep.WorkflowInputMappings, which declares the cascade.
	WorkflowStepID string `gorm:"column:workflow_step_id;type:varchar(36);not null;uniqueIndex:uk_workflow_step_input" json:"workflowStepId"`

	// The InputName of an input of this step's application template.
	StepInputName string `gorm:"column:step_input_name;type:varchar(255);not null;uniqueIndex:uk_workflow_step_input" json:"stepInputName"`

	// The workflow input read; it must be in the same template.
	WorkflowInputID string         `gorm:"column:workflow_input_id;type:varchar(36);not null;index" json:"workflowInputId"`
	WorkflowInput   *WorkflowInput `gorm:"references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"-"`
}

// TableName returns the table backing WorkflowInputMapping.
func (WorkflowInputMapping) TableName() string { return "workflow_input_mappings" }

// BeforeCreate assigns a UUID when none was supplied.
func (m *WorkflowInputMapping) BeforeCreate(*gorm.DB) error {
	if m.ID == "" {
		m.ID = uuid.NewString()
	}
	return nil
}

// WorkflowOutputMapping publishes a step output as a workflow output. A workflow output
// is mapped at most once (unique WorkflowOutputID), so it has a single source.
type WorkflowOutputMapping struct {
	ID string `gorm:"column:workflow_output_mapping_id;primaryKey;type:varchar(36)" json:"id"`

	// The step whose output is published. Owned by WorkflowStep.WorkflowOutputMappings.
	WorkflowStepID string `gorm:"column:workflow_step_id;type:varchar(36);not null;index" json:"workflowStepId"`

	// The OutputName of an output of this step's application template.
	StepOutputName string `gorm:"column:step_output_name;type:varchar(255);not null" json:"stepOutputName"`

	WorkflowOutputID string          `gorm:"column:workflow_output_id;type:varchar(36);not null;uniqueIndex" json:"workflowOutputId"`
	WorkflowOutput   *WorkflowOutput `gorm:"references:ID;constraint:OnDelete:CASCADE,OnUpdate:CASCADE" json:"-"`
}

// TableName returns the table backing WorkflowOutputMapping.
func (WorkflowOutputMapping) TableName() string { return "workflow_output_mappings" }

// BeforeCreate assigns a UUID when none was supplied.
func (m *WorkflowOutputMapping) BeforeCreate(*gorm.DB) error {
	if m.ID == "" {
		m.ID = uuid.NewString()
	}
	return nil
}
