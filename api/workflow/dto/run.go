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

package dto

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/apache/airavata/internal/httpx"

	model "github.com/apache/airavata/api/workflow/model"
)

const valueMessage = `Value must be a JSON document, either {"value": "..."} or {"values": [...]}`

// ValidValue reports whether s is a value document as every input mapping stores one:
// {"value": "<string>"} for a single value or {"values": ["<string>", ...]} for a list.
func ValidValue(s string) bool {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &doc); err != nil || len(doc) != 1 {
		return false
	}
	if raw, ok := doc["value"]; ok {
		var v string
		return json.Unmarshal(raw, &v) == nil
	}
	if raw, ok := doc["values"]; ok {
		var vs []string
		return json.Unmarshal(raw, &vs) == nil && vs != nil
	}
	return false
}

func newID() string { return uuid.NewString() }

// RunInputDTO is the value a run gives one workflow input.
type RunInputDTO struct {
	WorkflowInputID string `json:"workflowInputId"`
	// A JSON document, {"value": "..."} or {"values": [...]}. A FILE value is a data
	// product id.
	Value string `json:"value"`
}

// Validate implements httpx.Validator.
func (d *RunInputDTO) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("workflowInputId", "Workflow input id cannot be blank", d.WorkflowInputID)
	if !ValidValue(d.Value) {
		c.Add("value", valueMessage)
	}
	return c.Fields()
}

// StepProcessDTO names the already-created process that carries out one step.
type StepProcessDTO struct {
	WorkflowStepID string `json:"workflowStepId"`
	ProcessID      string `json:"processId"`
}

// Validate implements httpx.Validator.
func (d *StepProcessDTO) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("workflowStepId", "Workflow step id cannot be blank", d.WorkflowStepID)
	c.NotBlank("processId", "Process id cannot be blank", d.ProcessID)
	return c.Fields()
}

// RunRequest is the body that starts a run of a template version.
type RunRequest struct {
	WorkflowTemplateID string           `json:"workflowTemplateId"`
	Inputs             []RunInputDTO    `json:"inputs"`
	StepRuns           []StepProcessDTO `json:"stepRuns"`
}

// Validate implements httpx.Validator. Whether the ids belong to the template, and
// whether the processes fit their steps, is the service's to check.
func (r *RunRequest) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("workflowTemplateId", "Workflow template id cannot be blank", r.WorkflowTemplateID)

	inputs := map[string]bool{}
	for i := range r.Inputs {
		c.Nested(indexed("inputs", i), &r.Inputs[i])
		if id := r.Inputs[i].WorkflowInputID; id != "" {
			if inputs[id] {
				c.Add(indexed("inputs", i)+".workflowInputId", "Workflow input is given more than once: "+id)
			}
			inputs[id] = true
		}
	}
	steps, processes := map[string]bool{}, map[string]bool{}
	for i := range r.StepRuns {
		c.Nested(indexed("stepRuns", i), &r.StepRuns[i])
		if id := r.StepRuns[i].WorkflowStepID; id != "" {
			if steps[id] {
				c.Add(indexed("stepRuns", i)+".workflowStepId", "Step is given more than one process: "+id)
			}
			steps[id] = true
		}
		if id := r.StepRuns[i].ProcessID; id != "" {
			if processes[id] {
				c.Add(indexed("stepRuns", i)+".processId", "Process is given to more than one step: "+id)
			}
			processes[id] = true
		}
	}
	return c.Fields()
}

// StepRunResponse is one step of a run and the process that carries it out.
type StepRunResponse struct {
	ID             string                      `json:"id"`
	WorkflowStepID string                      `json:"workflowStepId"`
	ProcessID      string                      `json:"processId"`
	Status         model.WorkflowStepRunStatus `json:"status"`
	Reason         *string                     `json:"reason"`
	LaunchedAt     *int64                      `json:"launchedAt"`
	EndedAt        *int64                      `json:"endedAt"`
}

// RunResponse is the read model of a run.
type RunResponse struct {
	ID                 string                  `json:"id"`
	WorkflowTemplateID string                  `json:"workflowTemplateId"`
	Status             model.WorkflowRunStatus `json:"status"`
	OwnerID            string                  `json:"ownerId"`
	CreatedAt          int64                   `json:"createdAt"`
	Inputs             []RunInputDTO           `json:"inputs"`
	StepRuns           []StepRunResponse       `json:"stepRuns"`
}

// ToRunResponse renders a run loaded with its inputs and step runs.
func ToRunResponse(r *model.WorkflowRun) RunResponse {
	inputs := make([]RunInputDTO, 0, len(r.Inputs))
	for _, in := range r.Inputs {
		inputs = append(inputs, RunInputDTO{WorkflowInputID: in.WorkflowInputID, Value: in.Value})
	}
	steps := make([]StepRunResponse, 0, len(r.StepRuns))
	for _, s := range r.StepRuns {
		steps = append(steps, StepRunResponse{
			ID: s.ID, WorkflowStepID: s.WorkflowStepID, ProcessID: s.ProcessID,
			Status: s.Status, Reason: s.Reason, LaunchedAt: s.LaunchedAt, EndedAt: s.EndedAt,
		})
	}
	return RunResponse{
		ID: r.ID, WorkflowTemplateID: r.WorkflowTemplateID, Status: r.Status,
		OwnerID: r.OwnerID, CreatedAt: r.CreatedAt, Inputs: inputs, StepRuns: steps,
	}
}

// ToRunResponses renders a list of runs.
func ToRunResponses(runs []model.WorkflowRun) []RunResponse {
	out := make([]RunResponse, 0, len(runs))
	for i := range runs {
		out = append(out, ToRunResponse(&runs[i]))
	}
	return out
}

// AuditResponse is one recorded change of a run or of one of its steps.
type AuditResponse struct {
	ID                string                       `json:"id"`
	WorkflowStepRunID *string                      `json:"workflowStepRunId"`
	RunStatus         *model.WorkflowRunStatus     `json:"runStatus"`
	StepRunStatus     *model.WorkflowStepRunStatus `json:"stepRunStatus"`
	Reason            *string                      `json:"reason"`
	Timestamp         int64                        `json:"timestamp"`
}

// ToAuditResponses renders a run's audit trail.
func ToAuditResponses(audits []model.WorkflowRunAudit) []AuditResponse {
	out := make([]AuditResponse, 0, len(audits))
	for _, a := range audits {
		out = append(out, AuditResponse{
			ID: a.ID, WorkflowStepRunID: a.WorkflowStepRunID, RunStatus: a.RunStatus,
			StepRunStatus: a.StepRunStatus, Reason: a.Reason, Timestamp: a.Timestamp,
		})
	}
	return out
}
