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

// Package dto holds the request and response bodies of the workflow routes.
//
// A template request names its steps, workflow inputs and workflow outputs, and the
// mappings refer to them by those names: none of them has an id until the template is
// saved. Responses carry both the id and the name, so a template read back can be sent
// again as an update unchanged. Ids in a request are ignored, because an update
// replaces the graph wholesale.
package dto

import (
	"strconv"

	"github.com/apache/airavata/internal/httpx"

	application "github.com/apache/airavata/api/application/model"
	model "github.com/apache/airavata/api/workflow/model"
)

// InputDTO is one workflow input.
type InputDTO struct {
	ID               string                         `json:"id"`
	InputName        string                         `json:"inputName"`
	DisplayName      *string                        `json:"displayName"`
	InputDescription *string                        `json:"inputDescription"`
	InputType        *application.TemplateInputType `json:"inputType"`
	IsRequired       bool                           `json:"isRequired"`
	// A JSON document, {"value": "..."} or {"values": [...]}.
	DefaultValue *string `json:"defaultValue"`
}

// Validate implements httpx.Validator.
func (d *InputDTO) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("inputName", "Input name cannot be blank", d.InputName)
	c.NotNil("inputType", "Input type cannot be null", d.InputType)
	if d.InputType != nil && !d.InputType.Valid() {
		c.Add("inputType", "Input type is not recognised")
	}
	if d.DefaultValue != nil && !ValidValue(*d.DefaultValue) {
		c.Add("defaultValue", valueMessage)
	}
	return c.Fields()
}

// OutputDTO is one workflow output.
type OutputDTO struct {
	ID                string                          `json:"id"`
	OutputName        string                          `json:"outputName"`
	DisplayName       *string                         `json:"displayName"`
	OutputDescription *string                         `json:"outputDescription"`
	OutputType        *application.TemplateOutputType `json:"outputType"`
}

// Validate implements httpx.Validator.
func (d *OutputDTO) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("outputName", "Output name cannot be blank", d.OutputName)
	c.NotNil("outputType", "Output type cannot be null", d.OutputType)
	if d.OutputType != nil && !d.OutputType.Valid() {
		c.Add("outputType", "Output type is not recognised")
	}
	return c.Fields()
}

// UpstreamMappingDTO feeds a step input from an output of an earlier step.
type UpstreamMappingDTO struct {
	ID            string `json:"id"`
	StepInputName string `json:"stepInputName"`
	// Read only; a request names the step by UpstreamStepName.
	UpstreamStepID     string `json:"upstreamStepId"`
	UpstreamStepName   string `json:"upstreamStepName"`
	UpstreamOutputName string `json:"upstreamOutputName"`
}

// Validate implements httpx.Validator.
func (d *UpstreamMappingDTO) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("stepInputName", "Step input name cannot be blank", d.StepInputName)
	c.NotBlank("upstreamStepName", "Upstream step name cannot be blank", d.UpstreamStepName)
	c.NotBlank("upstreamOutputName", "Upstream output name cannot be blank", d.UpstreamOutputName)
	return c.Fields()
}

// ConstantMappingDTO fixes a step input to a value.
type ConstantMappingDTO struct {
	ID            string `json:"id"`
	StepInputName string `json:"stepInputName"`
	// A JSON document, {"value": "..."} or {"values": [...]}.
	ConstantValue string `json:"constantValue"`
}

// Validate implements httpx.Validator.
func (d *ConstantMappingDTO) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("stepInputName", "Step input name cannot be blank", d.StepInputName)
	if !ValidValue(d.ConstantValue) {
		c.Add("constantValue", valueMessage)
	}
	return c.Fields()
}

// WorkflowInputMappingDTO feeds a step input from a workflow input.
type WorkflowInputMappingDTO struct {
	ID            string `json:"id"`
	StepInputName string `json:"stepInputName"`
	// Read only; a request names the input by WorkflowInputName.
	WorkflowInputID   string `json:"workflowInputId"`
	WorkflowInputName string `json:"workflowInputName"`
}

// Validate implements httpx.Validator.
func (d *WorkflowInputMappingDTO) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("stepInputName", "Step input name cannot be blank", d.StepInputName)
	c.NotBlank("workflowInputName", "Workflow input name cannot be blank", d.WorkflowInputName)
	return c.Fields()
}

// WorkflowOutputMappingDTO publishes a step output as a workflow output.
type WorkflowOutputMappingDTO struct {
	ID             string `json:"id"`
	StepOutputName string `json:"stepOutputName"`
	// Read only; a request names the output by WorkflowOutputName.
	WorkflowOutputID   string `json:"workflowOutputId"`
	WorkflowOutputName string `json:"workflowOutputName"`
}

// Validate implements httpx.Validator.
func (d *WorkflowOutputMappingDTO) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("stepOutputName", "Step output name cannot be blank", d.StepOutputName)
	c.NotBlank("workflowOutputName", "Workflow output name cannot be blank", d.WorkflowOutputName)
	return c.Fields()
}

// StepDTO is one step: an application template to run, and where its inputs come from.
type StepDTO struct {
	ID                        string                     `json:"id"`
	StepName                  string                     `json:"stepName"`
	StepDescription           string                     `json:"stepDescription"`
	ApplicationTemplateID     string                     `json:"applicationTemplateId"`
	UpstreamStepInputMappings []UpstreamMappingDTO       `json:"upstreamStepInputMappings"`
	ConstantInputMappings     []ConstantMappingDTO       `json:"constantInputMappings"`
	WorkflowInputMappings     []WorkflowInputMappingDTO  `json:"workflowInputMappings"`
	WorkflowOutputMappings    []WorkflowOutputMappingDTO `json:"workflowOutputMappings"`
}

// Validate implements httpx.Validator. It checks the step on its own; how it connects
// to the rest of the template is TemplateRequest's to check.
func (d *StepDTO) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("stepName", "Step name cannot be blank", d.StepName)
	c.NotBlank("applicationTemplateId", "Application template id cannot be blank", d.ApplicationTemplateID)
	for i := range d.UpstreamStepInputMappings {
		c.Nested(indexed("upstreamStepInputMappings", i), &d.UpstreamStepInputMappings[i])
	}
	for i := range d.ConstantInputMappings {
		c.Nested(indexed("constantInputMappings", i), &d.ConstantInputMappings[i])
	}
	for i := range d.WorkflowInputMappings {
		c.Nested(indexed("workflowInputMappings", i), &d.WorkflowInputMappings[i])
	}
	for i := range d.WorkflowOutputMappings {
		c.Nested(indexed("workflowOutputMappings", i), &d.WorkflowOutputMappings[i])
	}

	// An input has one source, whichever of the three tables it is mapped in.
	mapped := map[string]bool{}
	claim := func(field, name string) {
		if name == "" {
			return
		}
		if mapped[name] {
			c.Add(field+".stepInputName", "Step input is mapped more than once: "+name)
		}
		mapped[name] = true
	}
	for i, m := range d.UpstreamStepInputMappings {
		claim(indexed("upstreamStepInputMappings", i), m.StepInputName)
	}
	for i, m := range d.ConstantInputMappings {
		claim(indexed("constantInputMappings", i), m.StepInputName)
	}
	for i, m := range d.WorkflowInputMappings {
		claim(indexed("workflowInputMappings", i), m.StepInputName)
	}
	return c.Fields()
}

// TemplateRequest is the create and update body of a workflow template.
type TemplateRequest struct {
	Name            string      `json:"name"`
	Description     string      `json:"description"`
	Version         string      `json:"version"`
	WorkflowInputs  []InputDTO  `json:"workflowInputs"`
	WorkflowOutputs []OutputDTO `json:"workflowOutputs"`
	Steps           []StepDTO   `json:"steps"`
}

// Validate implements httpx.Validator.
//
// It checks everything the request can be checked against on its own: names are
// unique, every name a mapping uses is declared, each workflow output has exactly one
// source, and the upstream mappings form no cycle. What needs the application
// templates — that the step input and output names exist, and the types agree — is the
// service's to check.
func (r *TemplateRequest) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("name", "Name cannot be blank", r.Name)
	c.NotBlank("version", "Version cannot be blank", r.Version)
	if len(r.Steps) == 0 {
		c.Add("steps", "A workflow needs at least one step")
	}

	inputs := map[string]bool{}
	for i := range r.WorkflowInputs {
		c.Nested(indexed("workflowInputs", i), &r.WorkflowInputs[i])
		unique(&c, indexed("workflowInputs", i)+".inputName", "Workflow input", r.WorkflowInputs[i].InputName, inputs)
	}
	outputs := map[string]bool{}
	for i := range r.WorkflowOutputs {
		c.Nested(indexed("workflowOutputs", i), &r.WorkflowOutputs[i])
		unique(&c, indexed("workflowOutputs", i)+".outputName", "Workflow output", r.WorkflowOutputs[i].OutputName, outputs)
	}
	steps := map[string]bool{}
	for i := range r.Steps {
		c.Nested(indexed("steps", i), &r.Steps[i])
		unique(&c, indexed("steps", i)+".stepName", "Step", r.Steps[i].StepName, steps)
	}

	sources := map[string]int{}
	for i := range r.Steps {
		step := &r.Steps[i]
		prefix := indexed("steps", i)
		for j, m := range step.UpstreamStepInputMappings {
			field := prefix + "." + indexed("upstreamStepInputMappings", j) + ".upstreamStepName"
			switch {
			case m.UpstreamStepName == "":
			case !steps[m.UpstreamStepName]:
				c.Add(field, "No step is named "+m.UpstreamStepName)
			case m.UpstreamStepName == step.StepName:
				c.Add(field, "A step cannot read its own output")
			}
		}
		for j, m := range step.WorkflowInputMappings {
			if m.WorkflowInputName != "" && !inputs[m.WorkflowInputName] {
				c.Add(prefix+"."+indexed("workflowInputMappings", j)+".workflowInputName",
					"No workflow input is named "+m.WorkflowInputName)
			}
		}
		for j, m := range step.WorkflowOutputMappings {
			if m.WorkflowOutputName == "" {
				continue
			}
			field := prefix + "." + indexed("workflowOutputMappings", j) + ".workflowOutputName"
			if !outputs[m.WorkflowOutputName] {
				c.Add(field, "No workflow output is named "+m.WorkflowOutputName)
				continue
			}
			sources[m.WorkflowOutputName]++
			if sources[m.WorkflowOutputName] > 1 {
				c.Add(field, "Workflow output is mapped more than once: "+m.WorkflowOutputName)
			}
		}
	}
	for i, o := range r.WorkflowOutputs {
		if o.OutputName != "" && sources[o.OutputName] == 0 {
			c.Add(indexed("workflowOutputs", i)+".outputName", "No step output is mapped to workflow output "+o.OutputName)
		}
	}

	if len(c.Fields()) == 0 {
		if cycle := r.cycle(); cycle != "" {
			c.Add("steps", "Upstream mappings form a cycle through step "+cycle)
		}
	}
	return c.Fields()
}

// cycle returns the name of a step on a cycle of upstream mappings, or "" if the
// steps form a DAG. It assumes every upstream step name resolves.
func (r *TemplateRequest) cycle() string {
	upstream := make(map[string][]string, len(r.Steps))
	for _, s := range r.Steps {
		for _, m := range s.UpstreamStepInputMappings {
			upstream[s.StepName] = append(upstream[s.StepName], m.UpstreamStepName)
		}
	}
	const (
		unvisited = iota
		visiting
		done
	)
	state := make(map[string]int, len(r.Steps))
	var visit func(string) string
	visit = func(name string) string {
		switch state[name] {
		case visiting:
			return name
		case done:
			return ""
		}
		state[name] = visiting
		for _, up := range upstream[name] {
			if found := visit(up); found != "" {
				return found
			}
		}
		state[name] = done
		return ""
	}
	for _, s := range r.Steps {
		if found := visit(s.StepName); found != "" {
			return found
		}
	}
	return ""
}

// TemplateResponse is the read model of a workflow template.
type TemplateResponse struct {
	ID              string      `json:"id"`
	Name            string      `json:"name"`
	Description     string      `json:"description"`
	Version         string      `json:"version"`
	OwnerID         string      `json:"ownerId"`
	CreatedAt       int64       `json:"createdAt"`
	WorkflowInputs  []InputDTO  `json:"workflowInputs"`
	WorkflowOutputs []OutputDTO `json:"workflowOutputs"`
	Steps           []StepDTO   `json:"steps"`
}

// ToTemplateResponse renders a template loaded with its whole graph.
func ToTemplateResponse(t *model.WorkflowTemplate) TemplateResponse {
	inputNames := make(map[string]string, len(t.WorkflowInputs))
	inputs := make([]InputDTO, 0, len(t.WorkflowInputs))
	for _, in := range t.WorkflowInputs {
		inputNames[in.ID] = in.InputName
		inputs = append(inputs, InputDTO{
			ID: in.ID, InputName: in.InputName, DisplayName: in.DisplayName,
			InputDescription: in.InputDescription, InputType: in.InputType,
			IsRequired: in.IsRequired, DefaultValue: in.DefaultValue,
		})
	}
	outputNames := make(map[string]string, len(t.WorkflowOutputs))
	outputs := make([]OutputDTO, 0, len(t.WorkflowOutputs))
	for _, out := range t.WorkflowOutputs {
		outputNames[out.ID] = out.OutputName
		outputs = append(outputs, OutputDTO{
			ID: out.ID, OutputName: out.OutputName, DisplayName: out.DisplayName,
			OutputDescription: out.OutputDescription, OutputType: out.OutputType,
		})
	}
	stepNames := make(map[string]string, len(t.Steps))
	for _, s := range t.Steps {
		stepNames[s.ID] = s.StepName
	}

	steps := make([]StepDTO, 0, len(t.Steps))
	for _, s := range t.Steps {
		step := StepDTO{
			ID: s.ID, StepName: s.StepName, StepDescription: s.StepDescription,
			ApplicationTemplateID:     s.ApplicationTemplateID,
			UpstreamStepInputMappings: make([]UpstreamMappingDTO, 0, len(s.UpstreamStepInputMappings)),
			ConstantInputMappings:     make([]ConstantMappingDTO, 0, len(s.ConstantInputMappings)),
			WorkflowInputMappings:     make([]WorkflowInputMappingDTO, 0, len(s.WorkflowInputMappings)),
			WorkflowOutputMappings:    make([]WorkflowOutputMappingDTO, 0, len(s.WorkflowOutputMappings)),
		}
		for _, m := range s.UpstreamStepInputMappings {
			step.UpstreamStepInputMappings = append(step.UpstreamStepInputMappings, UpstreamMappingDTO{
				ID: m.ID, StepInputName: m.StepInputName, UpstreamStepID: m.UpstreamStepID,
				UpstreamStepName: stepNames[m.UpstreamStepID], UpstreamOutputName: m.UpstreamOutputName,
			})
		}
		for _, m := range s.ConstantInputMappings {
			step.ConstantInputMappings = append(step.ConstantInputMappings, ConstantMappingDTO{
				ID: m.ID, StepInputName: m.StepInputName, ConstantValue: m.ConstantValue,
			})
		}
		for _, m := range s.WorkflowInputMappings {
			step.WorkflowInputMappings = append(step.WorkflowInputMappings, WorkflowInputMappingDTO{
				ID: m.ID, StepInputName: m.StepInputName, WorkflowInputID: m.WorkflowInputID,
				WorkflowInputName: inputNames[m.WorkflowInputID],
			})
		}
		for _, m := range s.WorkflowOutputMappings {
			step.WorkflowOutputMappings = append(step.WorkflowOutputMappings, WorkflowOutputMappingDTO{
				ID: m.ID, StepOutputName: m.StepOutputName, WorkflowOutputID: m.WorkflowOutputID,
				WorkflowOutputName: outputNames[m.WorkflowOutputID],
			})
		}
		steps = append(steps, step)
	}

	return TemplateResponse{
		ID: t.ID, Name: t.Name, Description: t.Description, Version: t.Version,
		OwnerID: t.OwnerID, CreatedAt: t.CreatedAt,
		WorkflowInputs: inputs, WorkflowOutputs: outputs, Steps: steps,
	}
}

// ToGraph turns a validated request into the rows of a template's graph, with fresh
// ids assigned up front so the mappings can name steps, inputs and outputs that are
// inserted alongside them.
func (r *TemplateRequest) ToGraph(templateID string) ([]*model.WorkflowInput, []*model.WorkflowOutput, []*model.WorkflowStep) {
	inputs := make([]*model.WorkflowInput, 0, len(r.WorkflowInputs))
	inputIDs := make(map[string]string, len(r.WorkflowInputs))
	for _, in := range r.WorkflowInputs {
		row := &model.WorkflowInput{
			ID: newID(), WorkflowTemplateID: templateID, InputName: in.InputName,
			DisplayName: in.DisplayName, InputDescription: in.InputDescription,
			InputType: in.InputType, IsRequired: in.IsRequired, DefaultValue: in.DefaultValue,
		}
		inputIDs[in.InputName] = row.ID
		inputs = append(inputs, row)
	}
	outputs := make([]*model.WorkflowOutput, 0, len(r.WorkflowOutputs))
	outputIDs := make(map[string]string, len(r.WorkflowOutputs))
	for _, out := range r.WorkflowOutputs {
		row := &model.WorkflowOutput{
			ID: newID(), WorkflowTemplateID: templateID, OutputName: out.OutputName,
			DisplayName: out.DisplayName, OutputDescription: out.OutputDescription, OutputType: out.OutputType,
		}
		outputIDs[out.OutputName] = row.ID
		outputs = append(outputs, row)
	}
	stepIDs := make(map[string]string, len(r.Steps))
	for _, s := range r.Steps {
		stepIDs[s.StepName] = newID()
	}

	steps := make([]*model.WorkflowStep, 0, len(r.Steps))
	for _, s := range r.Steps {
		row := &model.WorkflowStep{
			ID: stepIDs[s.StepName], WorkflowTemplateID: templateID, StepName: s.StepName,
			StepDescription: s.StepDescription, ApplicationTemplateID: s.ApplicationTemplateID,
		}
		for _, m := range s.UpstreamStepInputMappings {
			row.UpstreamStepInputMappings = append(row.UpstreamStepInputMappings, &model.UpstreamStepInputMapping{
				WorkflowStepID: row.ID, StepInputName: m.StepInputName,
				UpstreamStepID: stepIDs[m.UpstreamStepName], UpstreamOutputName: m.UpstreamOutputName,
			})
		}
		for _, m := range s.ConstantInputMappings {
			row.ConstantInputMappings = append(row.ConstantInputMappings, &model.ConstantInputMapping{
				WorkflowStepID: row.ID, StepInputName: m.StepInputName, ConstantValue: m.ConstantValue,
			})
		}
		for _, m := range s.WorkflowInputMappings {
			row.WorkflowInputMappings = append(row.WorkflowInputMappings, &model.WorkflowInputMapping{
				WorkflowStepID: row.ID, StepInputName: m.StepInputName, WorkflowInputID: inputIDs[m.WorkflowInputName],
			})
		}
		for _, m := range s.WorkflowOutputMappings {
			row.WorkflowOutputMappings = append(row.WorkflowOutputMappings, &model.WorkflowOutputMapping{
				WorkflowStepID: row.ID, StepOutputName: m.StepOutputName, WorkflowOutputID: outputIDs[m.WorkflowOutputName],
			})
		}
		steps = append(steps, row)
	}
	return inputs, outputs, steps
}

func unique(c *httpx.Constraints, field, kind, name string, seen map[string]bool) {
	if name == "" {
		return
	}
	if seen[name] {
		c.Add(field, kind+" name must be unique within a workflow: "+name)
	}
	seen[name] = true
}

func indexed(field string, i int) string { return field + "[" + strconv.Itoa(i) + "]" }
