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

// Package notebook launches notebook sessions over the linkspan extension. It is apart
// from package linkspan so internal/db can migrate and seed linkspan without importing
// the process services this is built on.
package notebook

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"

	applicationdto "github.com/apache/airavata/api/application/dto"
	appmodel "github.com/apache/airavata/api/application/model"
	applicationrepo "github.com/apache/airavata/api/application/repository"
	datadto "github.com/apache/airavata/api/data/dto"
	datamodel "github.com/apache/airavata/api/data/model"
	datasvc "github.com/apache/airavata/api/data/service"
	processdto "github.com/apache/airavata/api/process/dto"
	procmodel "github.com/apache/airavata/api/process/model"
	processsvc "github.com/apache/airavata/api/process/service"
	"github.com/apache/airavata/extensions/linkspan"
	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/common"
	"github.com/apache/airavata/internal/httpx"
)

// Service launches notebook sessions: BATCH_JOB processes of a deployment of
// the Jupyter Notebook template, whose job starts a Jupyter Server under Linkspan and
// links back to Airavata.
//
// The link secrets reach the job as the template's link_config FILE input. Each launch
// registers a data product on the caller's Airavata storage, creates the process with
// its input pointing at that product, issues the process its JupyterLinkConfig, writes
// the config's shell exports into the product, and launches. Input staging then copies
// the file into the job's work directory, where the deployment's run section sources
// it. The secrets so never appear in the submission script, which is logged and stored.
//
// Everything runs under the caller's own identity through the process and data
// services, so every rule a process is held to holds for a notebook session too.
type Service struct {
	links       *linkspan.LinkService
	deployments *applicationrepo.BatchDeploymentRepository
	templates   *applicationrepo.TemplateRepository
	process     *processsvc.ProcessService
	status      *processsvc.StatusService
	launch      *processsvc.LaunchService
	storages    *datasvc.AiravataDataStorageService
	products    *datasvc.DataProductService
	transfer    *datasvc.DataTransferService
	templateID  string
}

// NewService returns a notebook service over the template templateID, or the
// seeded Jupyter Notebook template when it is empty.
func NewService(
	links *linkspan.LinkService,
	deployments *applicationrepo.BatchDeploymentRepository,
	templates *applicationrepo.TemplateRepository,
	process *processsvc.ProcessService,
	status *processsvc.StatusService,
	launch *processsvc.LaunchService,
	storages *datasvc.AiravataDataStorageService,
	products *datasvc.DataProductService,
	transfer *datasvc.DataTransferService,
	templateID string,
) *Service {
	if strings.TrimSpace(templateID) == "" {
		templateID = linkspan.DefaultNotebookTemplateID
	}
	return &Service{
		links: links, deployments: deployments, templates: templates,
		process: process, status: status, launch: launch,
		storages: storages, products: products, transfer: transfer,
		templateID: templateID,
	}
}

// NotebookTemplateResponse names the template notebook sessions are deployments of.
type NotebookTemplateResponse struct {
	TemplateID string `json:"templateId"`
}

// LaunchNotebookRequest asks for a notebook session: where it runs and with what.
type LaunchNotebookRequest struct {
	DeploymentID         string                                `json:"deploymentId"`
	SlurmClusterConfigID string                                `json:"slurmClusterConfigId"`
	BaseWorkDir          *string                               `json:"baseWorkDir"`
	BatchJobConfig       *applicationdto.BatchJobConfigRequest `json:"batchJobConfig"`
}

// Validate implements httpx.Validator.
func (r *LaunchNotebookRequest) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("deploymentId", "Deployment id cannot be blank", r.DeploymentID)
	c.NotBlank("slurmClusterConfigId", "Slurm cluster config id cannot be blank", r.SlurmClusterConfigID)
	if r.BatchJobConfig == nil {
		c.Add("batchJobConfig", "Batch job config cannot be null")
	} else {
		c.Nested("batchJobConfig", r.BatchJobConfig)
	}
	return c.Fields()
}

// LaunchNotebookResponse is the process a notebook session runs as, with its latest
// status: FAILED, with the reason as StatusLog, when the launch was refused after the
// process was created.
type LaunchNotebookResponse struct {
	ProcessID string  `json:"processId"`
	Status    *string `json:"status"`
	StatusLog *string `json:"statusLog"`
}

// Template names the template notebook sessions are deployments of.
func (s *Service) Template(ctx context.Context) (*NotebookTemplateResponse, error) {
	if _, err := auth.RequireAuthenticated(ctx); err != nil {
		return nil, err
	}
	return &NotebookTemplateResponse{TemplateID: s.templateID}, nil
}

// Launch creates and launches a notebook session for the caller.
//
// A failure before the process exists fails the request and leaves at most an unused
// data product behind. Once the process exists, a failure is recorded on it as FAILED
// with the reason as its log, as a training attempt's is, and the response says so: the
// process is there to inspect either way.
func (s *Service) Launch(ctx context.Context, req *LaunchNotebookRequest) (*LaunchNotebookResponse, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	template, input, err := s.linkConfigInput(ctx, req.DeploymentID)
	if err != nil {
		return nil, err
	}
	product, err := s.registerLinkConfig(ctx, principal.Name)
	if err != nil {
		return nil, err
	}

	batchJob := procmodel.ProcessTypeBatchJob
	configID := req.SlurmClusterConfigID
	proc, err := s.process.Create(ctx, &processdto.Request{ProcessType: &batchJob, BatchProcess: &processdto.BatchProcessRequest{
		DeploymentID:         req.DeploymentID,
		SlurmClusterConfigID: &configID,
		BaseWorkDir:          req.BaseWorkDir,
		BatchJobConfig:       req.BatchJobConfig,
		InputMappings:        []processdto.InputMapping{{TemplateInputID: input.ID, Value: &product.DataID}},
		OutputMappings:       stdStreamOutputs(template),
	}})
	if err != nil {
		s.discard(ctx, product.DataID)
		return nil, err
	}

	if err := s.provision(ctx, proc.ProcessID, product.DataID); err != nil {
		return s.failed(ctx, proc.ProcessID, "Issuing the link config failed: "+err.Error())
	}
	if _, err := s.launch.LaunchProcess(ctx, proc.ProcessID); err != nil {
		slog.Warn("Notebook session failed to launch", "processId", proc.ProcessID, "error", err)
		return s.failed(ctx, proc.ProcessID, "Launch failed: "+err.Error())
	}
	slog.Info("Launched notebook session", "processId", proc.ProcessID, "deploymentId", req.DeploymentID)
	out := &LaunchNotebookResponse{ProcessID: proc.ProcessID}
	statuses, err := s.status.ListForProcess(ctx, proc.ProcessID)
	if err != nil {
		return nil, err
	}
	if n := len(statuses); n > 0 && statuses[n-1].Status != nil {
		status := string(*statuses[n-1].Status)
		out.Status, out.StatusLog = &status, statuses[n-1].Log
	}
	return out, nil
}

// provision issues the process its link config and writes it into the data product its
// link_config input points at.
func (s *Service) provision(ctx context.Context, processID, productID string) error {
	issued, err := s.links.IssueJupyterLinkConfig(ctx, processID)
	if err != nil {
		return err
	}
	_, err = s.transfer.Upload(ctx, productID, strings.NewReader(issued.EnvFile()))
	return err
}

// failed records the process FAILED with reason and answers with it.
func (s *Service) failed(ctx context.Context, processID, reason string) (*LaunchNotebookResponse, error) {
	if _, err := s.status.Record(ctx, processID, procmodel.ProcessStatusTypeFailed, &reason); err != nil {
		return nil, fmt.Errorf("%s; recording it on process %s also failed: %w", reason, processID, err)
	}
	status := string(procmodel.ProcessStatusTypeFailed)
	return &LaunchNotebookResponse{ProcessID: processID, Status: &status, StatusLog: &reason}, nil
}

// registerLinkConfig registers the data product a session's link config is written
// to, on the caller's Airavata storage, which it creates if they have none yet. The
// path is unique per launch, so a session never overwrites another's config.
func (s *Service) registerLinkConfig(ctx context.Context, userID string) (*datadto.DataProductResponse, error) {
	storage, err := s.storages.Get(ctx, userID)
	if err != nil {
		var httpErr *httpx.Error
		if !errors.As(err, &httpErr) || httpErr.Status != http.StatusNotFound {
			return nil, err
		}
		if storage, err = s.storages.Create(ctx, userID); err != nil {
			// A concurrent launch may have made it first.
			if storage, err = s.storages.Get(ctx, userID); err != nil {
				return nil, err
			}
		}
	}
	name := "Notebook link config"
	description := "Linkspan link secrets for a notebook session. Do not share."
	isFile := true
	path := "notebooks/" + uuid.NewString() + "/" + linkspan.LinkConfigInput
	storageType := datamodel.DataStorageTypeAiravata
	return s.products.Create(ctx, &datadto.DataProductRequest{
		DataName:        &name,
		DataDescription: &description,
		IsFile:          &isFile,
		Path:            &path,
		DataStorageID:   storage.ID,
		DataStorageType: &storageType,
	})
}

// discard removes a link config product no process came to use.
func (s *Service) discard(ctx context.Context, productID string) {
	if err := s.products.Delete(ctx, productID); err != nil {
		slog.Warn("Failed to remove unused notebook link config", "dataProductId", productID, "error", err)
	}
}

// stdStreamOutputs maps the template's stdout.txt and stderr.txt FILE outputs, where it
// declares them, to be tracked in place: launching registers a data product at each
// file in the work directory, so the job's output can be read even when it failed. A
// template that declares neither still launches, without them.
func stdStreamOutputs(template *appmodel.Template) []processdto.OutputMapping {
	trackInPlace := procmodel.TrackInPlace
	var mappings []processdto.OutputMapping
	for i := range template.Outputs {
		out := &template.Outputs[i]
		if out.OutputName == nil || out.OutputType == nil || *out.OutputType != appmodel.TemplateOutputTypeFile {
			continue
		}
		if name := *out.OutputName; name == linkspan.StdoutOutput || name == linkspan.StderrOutput {
			mappings = append(mappings, processdto.OutputMapping{TemplateOutputID: out.ID, Value: &trackInPlace})
		}
	}
	return mappings
}

// linkConfigInput checks the deployment is one of the notebook template and returns the
// template with its link_config input.
func (s *Service) linkConfigInput(ctx context.Context, deploymentID string) (*appmodel.Template, *appmodel.TemplateInput, error) {
	deployment, err := s.deployments.FindByID(ctx, deploymentID)
	if err != nil {
		return nil, nil, common.NotFoundAs(err, "Deployment %s not found", deploymentID)
	}
	if deployment.TemplateID == nil || *deployment.TemplateID != s.templateID {
		return nil, nil, httpx.BadRequest("Deployment %s is not a deployment of the notebook template %s", deploymentID, s.templateID)
	}
	template, err := s.templates.FindByID(ctx, s.templateID)
	if err != nil {
		return nil, nil, common.NotFoundAs(err, "Notebook template %s not found", s.templateID)
	}
	for i := range template.Inputs {
		in := &template.Inputs[i]
		if in.InputName != nil && *in.InputName == linkspan.LinkConfigInput {
			if in.InputType == nil || *in.InputType != appmodel.TemplateInputTypeFile {
				return nil, nil, httpx.Conflict("Notebook template %s declares %s, but not as a FILE input", s.templateID, linkspan.LinkConfigInput)
			}
			return template, in, nil
		}
	}
	return nil, nil, httpx.Conflict("Notebook template %s declares no %s input", s.templateID, linkspan.LinkConfigInput)
}
