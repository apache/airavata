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

package service

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/httpx"

	applicationrepo "github.com/apache/airavata/api/application/repository"
	iamrepo "github.com/apache/airavata/api/iam/repository"
	processdto "github.com/apache/airavata/api/process/dto"
	processmodel "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	dto "github.com/apache/airavata/api/workflow/dto"
	model "github.com/apache/airavata/api/workflow/model"
	"github.com/apache/airavata/api/workflow/repository"
)

// RunService records workflow runs.
//
// Creating a run checks that it is complete and that each step's process can be
// launched by it, and records the run and every step as PENDING. Launching the steps is
// the workflow engine's work, not this service's.
type RunService struct {
	db              *gorm.DB
	runs            *repository.RunRepository
	templates       *repository.TemplateRepository
	applications    *applicationrepo.TemplateRepository
	deployments     *applicationrepo.BatchDeploymentRepository
	processes       *processrepo.ProcessRepository
	stagingTasks    *processrepo.DataStagingTaskRepository
	submissionTasks *processrepo.JobSubmissionTaskRepository
	users           *iamrepo.UserRepository
	launcher        ProcessLauncher
}

// ProcessLauncher launches one process; the process launch service implements it.
type ProcessLauncher interface {
	LaunchProcess(ctx context.Context, processID string) (*processdto.Response, error)
}

// NewRunService returns a workflow run service.
func NewRunService(
	db *gorm.DB,
	runs *repository.RunRepository,
	templates *repository.TemplateRepository,
	applications *applicationrepo.TemplateRepository,
	deployments *applicationrepo.BatchDeploymentRepository,
	processes *processrepo.ProcessRepository,
	stagingTasks *processrepo.DataStagingTaskRepository,
	submissionTasks *processrepo.JobSubmissionTaskRepository,
	users *iamrepo.UserRepository,
	launcher ProcessLauncher,
) *RunService {
	return &RunService{
		db: db, runs: runs, templates: templates, applications: applications,
		deployments: deployments, processes: processes,
		stagingTasks: stagingTasks, submissionTasks: submissionTasks, users: users, launcher: launcher,
	}
}

// Launch starts a PENDING run: it moves the run to RUNNING and launches the process of
// every step that reads no upstream output, i.e. whose inputs come only from workflow
// inputs, constants or the process itself. Steps reading an upstream output stay PENDING
// for the engine to launch once their parents complete. A step whose launch fails is
// marked FAILED; the others still launch. Owner or workflow:manage_any.
func (s *RunService) Launch(ctx context.Context, id string) (*dto.RunResponse, error) {
	run, err := s.load(ctx, s.runs, id)
	if err != nil {
		return nil, err
	}
	template, err := s.templates.FindByID(ctx, run.WorkflowTemplateID)
	if err != nil {
		return nil, notFoundAs(err, "Workflow template not found: %s", run.WorkflowTemplateID)
	}
	if ok, err := s.runs.TransitionRun(ctx, run.ID, model.WorkflowRunStatusPending, model.WorkflowRunStatusRunning, nil, nowMillis()); err != nil {
		return nil, err
	} else if !ok {
		return nil, httpx.Conflict("Workflow run %s is not pending", id)
	}

	roots := map[string]bool{}
	for _, st := range template.Steps {
		roots[st.ID] = len(st.UpstreamStepInputMappings) == 0
	}
	for _, sr := range run.StepRuns {
		if !roots[sr.WorkflowStepID] {
			continue
		}
		// Claimed before launching, so a process is never launched twice.
		ok, err := s.runs.TransitionStepRun(ctx, sr.ID, model.WorkflowStepRunStatusLaunching, "Run launched", nowMillis())
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		to, reason := model.WorkflowStepRunStatusLaunched, "Process launched"
		if _, err := s.launcher.LaunchProcess(ctx, sr.ProcessID); err != nil {
			to, reason = model.WorkflowStepRunStatusFailed, "Launch failed: "+err.Error()
		}
		if _, err := s.runs.TransitionStepRun(ctx, sr.ID, to, reason, nowMillis()); err != nil {
			return nil, err
		}
	}
	return s.Get(ctx, id)
}

// List returns the caller's runs, newest first, optionally only those of one template.
func (s *RunService) List(ctx context.Context, templateID string) ([]dto.RunResponse, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	found, err := s.runs.FindByOwnerID(ctx, principal.Name, templateID)
	if err != nil {
		return nil, err
	}
	return dto.ToRunResponses(found), nil
}

// Get returns one run. Owner or workflow:manage_any.
func (s *RunService) Get(ctx context.Context, id string) (*dto.RunResponse, error) {
	run, err := s.load(ctx, s.runs, id)
	if err != nil {
		return nil, err
	}
	out := dto.ToRunResponse(run)
	return &out, nil
}

// Audits returns a run's change history, oldest first. Owner or workflow:manage_any.
func (s *RunService) Audits(ctx context.Context, id string) ([]dto.AuditResponse, error) {
	if _, err := s.load(ctx, s.runs, id); err != nil {
		return nil, err
	}
	audits, err := s.runs.FindAudits(ctx, id)
	if err != nil {
		return nil, err
	}
	return dto.ToAuditResponses(audits), nil
}

// Delete removes a run with its inputs, step runs and audit trail; the processes are
// kept. Refused while the run is RUNNING, since the engine is still acting on it.
func (s *RunService) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		runs := s.runs.WithTx(tx)
		run, err := s.load(ctx, runs, id)
		if err != nil {
			return err
		}
		if run.Status == model.WorkflowRunStatusRunning {
			return httpx.Conflict("Workflow run %s is running and cannot be deleted", id)
		}
		return runs.Delete(ctx, run)
	})
}

func (s *RunService) load(ctx context.Context, runs *repository.RunRepository, id string) (*model.WorkflowRun, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	run, err := runs.FindByID(ctx, id)
	if err != nil {
		return nil, notFoundAs(err, "Workflow run not found: %s", id)
	}
	if err := requireOwnerOrOverride(principal, run.OwnerID, "workflow runs"); err != nil {
		return nil, err
	}
	return run, nil
}

// Create records a run of a template version for the caller, with every step PENDING.
//
// It makes the run-creation checks of the README: every step has exactly one process,
// every required workflow input has a value or a default, and each process fits its
// step — a BATCH_JOB process of the caller's, of the step's application, neither
// launched nor cancelled, with the inputs an upstream step feeds left empty and the
// outputs a downstream step reads tracked.
func (s *RunService) Create(ctx context.Context, req *dto.RunRequest) (*dto.RunResponse, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}

	var out dto.RunResponse
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		owner, err := s.users.WithTx(tx).FindByID(ctx, principal.Name)
		if err != nil {
			return notFoundAs(err, "No user record found for authenticated principal: %s", principal.Name)
		}
		template, err := s.templates.WithTx(tx).FindByID(ctx, req.WorkflowTemplateID)
		if err != nil {
			return notFoundAs(err, "Workflow template not found: %s", req.WorkflowTemplateID)
		}
		if err := requireOwnerOrOverride(principal, template.OwnerID, "workflow templates"); err != nil {
			return err
		}

		var c httpx.Constraints
		checkRunInputs(&c, template, req)
		checkStepCoverage(&c, template, req)
		if len(c.Fields()) > 0 {
			return httpx.Invalid(c.Fields())
		}
		if err := s.checkProcesses(ctx, tx, &c, owner.ID, template, req); err != nil {
			return err
		}
		if len(c.Fields()) > 0 {
			return httpx.Invalid(c.Fields())
		}

		run := &model.WorkflowRun{
			WorkflowTemplateID: template.ID, Status: model.WorkflowRunStatusPending,
			OwnerID: owner.ID, CreatedAt: nowMillis(),
		}
		for _, in := range req.Inputs {
			run.Inputs = append(run.Inputs, model.WorkflowRunInput{WorkflowInputID: in.WorkflowInputID, Value: in.Value})
		}
		for _, sr := range req.StepRuns {
			run.StepRuns = append(run.StepRuns, model.WorkflowStepRun{
				WorkflowStepID: sr.WorkflowStepID, ProcessID: sr.ProcessID, Status: model.WorkflowStepRunStatusPending,
			})
		}
		runs := s.runs.WithTx(tx)
		if err := runs.Create(ctx, run); err != nil {
			return err
		}
		saved, err := runs.FindByID(ctx, run.ID)
		if err != nil {
			return err
		}
		out = dto.ToRunResponse(saved)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// checkRunInputs checks each value names an input of the template, and that every
// required input has a value or a default.
func checkRunInputs(c *httpx.Constraints, template *model.WorkflowTemplate, req *dto.RunRequest) {
	declared := make(map[string]bool, len(template.WorkflowInputs))
	for _, in := range template.WorkflowInputs {
		declared[in.ID] = true
	}
	given := make(map[string]bool, len(req.Inputs))
	for i, in := range req.Inputs {
		given[in.WorkflowInputID] = true
		if !declared[in.WorkflowInputID] {
			c.Add(field("inputs", i, "workflowInputId"), "The template has no workflow input with id "+in.WorkflowInputID)
		}
	}
	for _, in := range template.WorkflowInputs {
		if in.IsRequired && in.DefaultValue == nil && !given[in.ID] {
			c.Add("inputs", "Required workflow input "+in.InputName+" has no value")
		}
	}
}

// checkStepCoverage checks each step run names a step of the template, and every step
// has one.
func checkStepCoverage(c *httpx.Constraints, template *model.WorkflowTemplate, req *dto.RunRequest) {
	declared := make(map[string]bool, len(template.Steps))
	for _, s := range template.Steps {
		declared[s.ID] = true
	}
	given := make(map[string]bool, len(req.StepRuns))
	for i, sr := range req.StepRuns {
		given[sr.WorkflowStepID] = true
		if !declared[sr.WorkflowStepID] {
			c.Add(field("stepRuns", i, "workflowStepId"), "The template has no step with id "+sr.WorkflowStepID)
		}
	}
	for _, s := range template.Steps {
		if !given[s.ID] {
			c.Add("stepRuns", "Step "+s.StepName+" has no process")
		}
	}
}

// checkProcesses checks each step's process fits its step. Problems with a process are
// added to c; a process already in another run is a conflict and returned.
func (s *RunService) checkProcesses(ctx context.Context, tx *gorm.DB, c *httpx.Constraints, ownerID string, template *model.WorkflowTemplate, req *dto.RunRequest) error {
	processIDs := make([]string, 0, len(req.StepRuns))
	for _, sr := range req.StepRuns {
		processIDs = append(processIDs, sr.ProcessID)
	}
	inUse, err := s.runs.WithTx(tx).ProcessesInUse(ctx, processIDs)
	if err != nil {
		return err
	}
	if len(inUse) > 0 {
		return httpx.Conflict("Process %s already carries out a step of another workflow run", inUse[0])
	}

	steps := make(map[string]*model.WorkflowStep, len(template.Steps))
	for _, st := range template.Steps {
		steps[st.ID] = st
	}
	// The outputs of each step that a later step reads, by step id.
	readDownstream := map[string]map[string]bool{}
	for _, st := range template.Steps {
		for _, m := range st.UpstreamStepInputMappings {
			if readDownstream[m.UpstreamStepID] == nil {
				readDownstream[m.UpstreamStepID] = map[string]bool{}
			}
			readDownstream[m.UpstreamStepID][m.UpstreamOutputName] = true
		}
	}

	processes, applications := s.processes.WithTx(tx), s.applications.WithTx(tx)
	for i, sr := range req.StepRuns {
		f := field("stepRuns", i, "processId")
		step := steps[sr.WorkflowStepID]

		proc, err := processes.FindByID(ctx, sr.ProcessID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.Add(f, "No process with id "+sr.ProcessID)
			continue
		}
		if err != nil {
			return err
		}
		if !proc.OwnedBy(ownerID) {
			c.Add(f, "Process "+sr.ProcessID+" is not yours")
			continue
		}
		if proc.ProcessType == nil || *proc.ProcessType != processmodel.ProcessTypeBatchJob || proc.BatchProcess == nil {
			c.Add(f, "Process "+sr.ProcessID+" is not a BATCH_JOB process")
			continue
		}
		if proc.CancelRequested() {
			c.Add(f, "Process "+sr.ProcessID+" has been cancelled")
			continue
		}
		launched, err := s.launched(ctx, tx, proc.ID)
		if err != nil {
			return err
		}
		if launched {
			c.Add(f, "Process "+sr.ProcessID+" has already been launched")
			continue
		}

		batch := proc.BatchProcess
		if batch.DeploymentID == nil {
			c.Add(f, "Process "+sr.ProcessID+" names no deployment")
			continue
		}
		deployment, err := s.deployments.WithTx(tx).FindByID(ctx, *batch.DeploymentID)
		if err != nil {
			return notFoundAs(err, "Deployment not found: %s", *batch.DeploymentID)
		}
		if deployment.TemplateID == nil || *deployment.TemplateID != step.ApplicationTemplateID {
			c.Add(f, "Process "+sr.ProcessID+" does not run the application of step "+step.StepName)
			continue
		}

		app, err := applications.FindByID(ctx, step.ApplicationTemplateID)
		if err != nil {
			return notFoundAs(err, "Application template not found: %s", step.ApplicationTemplateID)
		}
		named := indexApplication(app)

		// Inputs an upstream step feeds are filled by the engine before launch.
		values := make(map[string]*string, len(batch.InputMappings))
		for _, m := range batch.InputMappings {
			if m.TemplateInputID != nil {
				values[*m.TemplateInputID] = m.Value
			}
		}
		for _, m := range step.UpstreamStepInputMappings {
			in, ok := named.inputs[m.StepInputName]
			if !ok {
				c.Add(f, "The application of step "+step.StepName+" no longer has an input named "+m.StepInputName)
				continue
			}
			if v := values[in.ID]; v != nil && *v != "" {
				c.Add(f, "Input "+m.StepInputName+" of process "+sr.ProcessID+" is fed by an upstream step and must be left empty")
			}
		}

		// Outputs a downstream step reads must be registered as data products.
		tracked := make(map[string]bool, len(batch.OutputMappings))
		for _, m := range batch.OutputMappings {
			if m.TemplateOutputID != nil && m.Value != nil && *m.Value != "" {
				tracked[*m.TemplateOutputID] = true
			}
		}
		for name := range readDownstream[step.ID] {
			out, ok := named.outputs[name]
			if !ok {
				c.Add(f, "The application of step "+step.StepName+" no longer has an output named "+name)
				continue
			}
			if !tracked[out.ID] {
				c.Add(f, "Output "+name+" of process "+sr.ProcessID+" is read by a downstream step and must be tracked ("+
					processmodel.TrackInPlace+" or a destination data product)")
			}
		}
	}
	return nil
}

// launched reports whether a process already carries the tasks a launch creates, the
// same test the launch service uses to refuse a second launch.
func (s *RunService) launched(ctx context.Context, tx *gorm.DB, processID string) (bool, error) {
	staging, err := s.stagingTasks.WithTx(tx).FindByProcessID(ctx, processID)
	if err != nil {
		return false, err
	}
	if len(staging) > 0 {
		return true, nil
	}
	submissions, err := s.submissionTasks.WithTx(tx).FindByProcessID(ctx, processID)
	return len(submissions) > 0, err
}
