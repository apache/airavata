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

// Package service holds the workflow vertical's business rules: the checks a template's
// graph must pass that the database cannot make, and the checks a run's processes must
// pass before the run is recorded.
//
// Templates and runs are private to their owner. A holder of workflow:manage_any (ADMIN
// by default) may read, edit and delete anyone's.
package service

import (
	"context"
	"errors"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/httpx"
	"github.com/apache/airavata/internal/permission"

	applicationmodel "github.com/apache/airavata/api/application/model"
	applicationrepo "github.com/apache/airavata/api/application/repository"
	iamrepo "github.com/apache/airavata/api/iam/repository"
	dto "github.com/apache/airavata/api/workflow/dto"
	model "github.com/apache/airavata/api/workflow/model"
	"github.com/apache/airavata/api/workflow/repository"
)

func notFoundAs(err error, format string, args ...any) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return httpx.NotFound(format, args...)
	}
	return err
}

// requireOwnerOrOverride checks the caller may act on a record ownerID owns.
func requireOwnerOrOverride(principal *auth.Principal, ownerID, what string) error {
	if ownerID != principal.Name && !principal.Can(permission.WorkflowManageAny) {
		return httpx.Forbidden("Access denied: you may only use your own %s", what)
	}
	return nil
}

func nowMillis() int64 { return time.Now().UnixMilli() }

// TemplateService manages workflow templates.
//
// Creating a template is self-service. A template that has runs is frozen: changing it
// would change what those runs say they ran, so it is refused, and the change is made
// as a new version instead (a new template with the same name).
type TemplateService struct {
	db           *gorm.DB
	templates    *repository.TemplateRepository
	applications *applicationrepo.TemplateRepository
	users        *iamrepo.UserRepository
}

// NewTemplateService returns a workflow template service.
func NewTemplateService(db *gorm.DB, templates *repository.TemplateRepository, applications *applicationrepo.TemplateRepository, users *iamrepo.UserRepository) *TemplateService {
	return &TemplateService{db: db, templates: templates, applications: applications, users: users}
}

// List returns the caller's templates, every version included.
func (s *TemplateService) List(ctx context.Context) ([]dto.TemplateResponse, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	found, err := s.templates.FindByOwnerID(ctx, principal.Name)
	if err != nil {
		return nil, err
	}
	out := make([]dto.TemplateResponse, 0, len(found))
	for i := range found {
		out = append(out, dto.ToTemplateResponse(&found[i]))
	}
	return out, nil
}

// Get returns one template. Owner or workflow:manage_any.
func (s *TemplateService) Get(ctx context.Context, id string) (*dto.TemplateResponse, error) {
	template, err := s.load(ctx, s.templates, id)
	if err != nil {
		return nil, err
	}
	out := dto.ToTemplateResponse(template)
	return &out, nil
}

// Create saves a template for the caller.
func (s *TemplateService) Create(ctx context.Context, req *dto.TemplateRequest) (*dto.TemplateResponse, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}

	var out dto.TemplateResponse
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		templates := s.templates.WithTx(tx)

		owner, err := s.users.WithTx(tx).FindByID(ctx, principal.Name)
		if err != nil {
			return notFoundAs(err, "No user record found for authenticated principal: %s", principal.Name)
		}
		template := &model.WorkflowTemplate{OwnerID: owner.ID, CreatedAt: nowMillis()}
		saved, err := s.write(ctx, tx, templates, template, req)
		if err != nil {
			return err
		}
		out = dto.ToTemplateResponse(saved)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Update replaces a template's fields and graph. Refused once the template has runs.
func (s *TemplateService) Update(ctx context.Context, id string, req *dto.TemplateRequest) (*dto.TemplateResponse, error) {
	var out dto.TemplateResponse
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		templates := s.templates.WithTx(tx)

		template, err := s.load(ctx, templates, id)
		if err != nil {
			return err
		}
		if err := requireNoRuns(ctx, templates, id, "changed; save the change as a new version instead"); err != nil {
			return err
		}
		saved, err := s.write(ctx, tx, templates, template, req)
		if err != nil {
			return err
		}
		out = dto.ToTemplateResponse(saved)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete removes a template and its graph. Refused while it has runs.
func (s *TemplateService) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		templates := s.templates.WithTx(tx)

		template, err := s.load(ctx, templates, id)
		if err != nil {
			return err
		}
		if err := requireNoRuns(ctx, templates, id, "deleted"); err != nil {
			return err
		}
		return templates.Delete(ctx, template)
	})
}

// load returns a template the caller may act on.
func (s *TemplateService) load(ctx context.Context, templates *repository.TemplateRepository, id string) (*model.WorkflowTemplate, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	template, err := templates.FindByID(ctx, id)
	if err != nil {
		return nil, notFoundAs(err, "Workflow template not found: %s", id)
	}
	if err := requireOwnerOrOverride(principal, template.OwnerID, "workflow templates"); err != nil {
		return nil, err
	}
	return template, nil
}

func requireNoRuns(ctx context.Context, templates *repository.TemplateRepository, id, action string) error {
	hasRuns, err := templates.HasRuns(ctx, id)
	if err != nil {
		return err
	}
	if hasRuns {
		return httpx.Conflict("Workflow template %s has runs and cannot be %s", id, action)
	}
	return nil
}

// write checks req against the application templates its steps run, then saves the
// template row and replaces its graph, and returns the template as saved.
func (s *TemplateService) write(ctx context.Context, tx *gorm.DB, templates *repository.TemplateRepository, template *model.WorkflowTemplate, req *dto.TemplateRequest) (*model.WorkflowTemplate, error) {
	taken, err := templates.ExistsVersion(ctx, template.OwnerID, req.Name, req.Version, template.ID)
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, httpx.Conflict("A workflow template named %s already has version %s", req.Name, req.Version)
	}
	if err := checkAgainstApplications(ctx, s.applications.WithTx(tx), req); err != nil {
		return nil, err
	}

	template.Name, template.Description, template.Version = req.Name, req.Description, req.Version
	if err := templates.Save(ctx, template); err != nil {
		return nil, err
	}
	inputs, outputs, steps := req.ToGraph(template.ID)
	if err := templates.ReplaceGraph(ctx, template.ID, inputs, outputs, steps); err != nil {
		return nil, err
	}
	return templates.FindByID(ctx, template.ID)
}

// application is an application template's inputs and outputs, by name.
type application struct {
	inputs  map[string]*applicationmodel.TemplateInput
	outputs map[string]*applicationmodel.TemplateOutput
}

func indexApplication(t *applicationmodel.Template) *application {
	app := &application{
		inputs:  make(map[string]*applicationmodel.TemplateInput, len(t.Inputs)),
		outputs: make(map[string]*applicationmodel.TemplateOutput, len(t.Outputs)),
	}
	for i := range t.Inputs {
		if t.Inputs[i].InputName != nil {
			app.inputs[*t.Inputs[i].InputName] = &t.Inputs[i]
		}
	}
	for i := range t.Outputs {
		if t.Outputs[i].OutputName != nil {
			app.outputs[*t.Outputs[i].OutputName] = &t.Outputs[i]
		}
	}
	return app
}

// checkAgainstApplications makes the checks of the README that need the application
// templates: each name a mapping uses exists, the types on both ends of a mapping
// agree, and every required application input without a default is mapped. The
// request's own structure has been checked by its Validate.
func checkAgainstApplications(ctx context.Context, applications *applicationrepo.TemplateRepository, req *dto.TemplateRequest) error {
	var c httpx.Constraints

	apps := make(map[string]*application, len(req.Steps)) // by step name
	for i, step := range req.Steps {
		t, err := applications.FindByID(ctx, step.ApplicationTemplateID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.Add(field("steps", i, "applicationTemplateId"), "No application template with id "+step.ApplicationTemplateID)
			continue
		}
		if err != nil {
			return err
		}
		apps[step.StepName] = indexApplication(t)
	}
	if len(c.Fields()) > 0 {
		return httpx.Invalid(c.Fields())
	}

	wfInputs := make(map[string]*dto.InputDTO, len(req.WorkflowInputs))
	for i := range req.WorkflowInputs {
		wfInputs[req.WorkflowInputs[i].InputName] = &req.WorkflowInputs[i]
	}
	wfOutputs := make(map[string]*dto.OutputDTO, len(req.WorkflowOutputs))
	for i := range req.WorkflowOutputs {
		wfOutputs[req.WorkflowOutputs[i].OutputName] = &req.WorkflowOutputs[i]
	}

	for i, step := range req.Steps {
		app := apps[step.StepName]
		mapped := map[string]bool{}
		stepInput := func(f, name string) *applicationmodel.TemplateInput {
			mapped[name] = true
			in, ok := app.inputs[name]
			if !ok {
				c.Add(f, "The step's application has no input named "+name)
			}
			return in
		}

		for j, m := range step.UpstreamStepInputMappings {
			f := field("steps", i, "upstreamStepInputMappings", j)
			in := stepInput(f+".stepInputName", m.StepInputName)
			out, ok := apps[m.UpstreamStepName].outputs[m.UpstreamOutputName]
			if !ok {
				c.Add(f+".upstreamOutputName", "The upstream step's application has no output named "+m.UpstreamOutputName)
				continue
			}
			if in != nil && !feeds(out.OutputType, in.InputType) {
				c.Add(f, "Output "+m.UpstreamOutputName+" of type "+str(out.OutputType)+
					" cannot feed input "+m.StepInputName+" of type "+str(in.InputType))
			}
		}
		for j, m := range step.ConstantInputMappings {
			stepInput(field("steps", i, "constantInputMappings", j)+".stepInputName", m.StepInputName)
		}
		for j, m := range step.WorkflowInputMappings {
			f := field("steps", i, "workflowInputMappings", j)
			in := stepInput(f+".stepInputName", m.StepInputName)
			wf := wfInputs[m.WorkflowInputName]
			if in != nil && str(in.InputType) != str(wf.InputType) {
				c.Add(f, "Workflow input "+m.WorkflowInputName+" of type "+str(wf.InputType)+
					" cannot feed input "+m.StepInputName+" of type "+str(in.InputType))
			}
		}
		for j, m := range step.WorkflowOutputMappings {
			f := field("steps", i, "workflowOutputMappings", j)
			out, ok := app.outputs[m.StepOutputName]
			if !ok {
				c.Add(f+".stepOutputName", "The step's application has no output named "+m.StepOutputName)
				continue
			}
			wf := wfOutputs[m.WorkflowOutputName]
			if str(out.OutputType) != str(wf.OutputType) {
				c.Add(f, "Output "+m.StepOutputName+" of type "+str(out.OutputType)+
					" cannot be published as workflow output "+m.WorkflowOutputName+" of type "+str(wf.OutputType))
			}
		}

		for name, in := range app.inputs {
			if in.IsRequired && in.DefaultValue == nil && !mapped[name] {
				c.Add(field("steps", i, "stepName"), "Required input "+name+" of step "+step.StepName+" is not mapped")
			}
		}
	}
	if len(c.Fields()) > 0 {
		return httpx.Invalid(c.Fields())
	}
	return nil
}

// feeds reports whether an upstream output of type out can feed an input of type in:
// FILE feeds FILE or FILE_LIST, FILE_LIST feeds FILE_LIST, DIRECTORY feeds DIRECTORY.
func feeds(out *applicationmodel.TemplateOutputType, in *applicationmodel.TemplateInputType) bool {
	if out == nil || in == nil {
		return false
	}
	switch *out {
	case applicationmodel.TemplateOutputTypeFile:
		return *in == applicationmodel.TemplateInputTypeFile || *in == applicationmodel.TemplateInputTypeFileList
	case applicationmodel.TemplateOutputTypeFileList:
		return *in == applicationmodel.TemplateInputTypeFileList
	case applicationmodel.TemplateOutputTypeDirectory:
		return *in == applicationmodel.TemplateInputTypeDirectory
	}
	return false
}

func str[T ~string](p *T) string {
	if p == nil {
		return "unset"
	}
	return string(*p)
}

// field builds a field path such as steps[2].workflowInputMappings[0]: collection
// names followed by an index each, then optionally a trailing plain name.
func field(parts ...any) string {
	out := ""
	for _, p := range parts {
		switch v := p.(type) {
		case string:
			if out != "" {
				out += "."
			}
			out += v
		case int:
			out += "[" + strconv.Itoa(v) + "]"
		}
	}
	return out
}
