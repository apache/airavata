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

// Package service holds the process vertical's business rules: submitting a run under
// the caller's own identity, and recording what happened to it.
package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/httpx"
	"github.com/apache/airavata/internal/permission"

	applicationdto "github.com/apache/airavata/api/application/dto"
	applicationmodel "github.com/apache/airavata/api/application/model"
	applicationrepo "github.com/apache/airavata/api/application/repository"
	computemodel "github.com/apache/airavata/api/compute/model"
	computesvc "github.com/apache/airavata/api/compute/service"
	iamrepo "github.com/apache/airavata/api/iam/repository"
	dto "github.com/apache/airavata/api/process/dto"
	model "github.com/apache/airavata/api/process/model"
	"github.com/apache/airavata/api/process/repository"
)

func notFoundAs(err error, format string, args ...any) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return httpx.NotFound(format, args...)
	}
	return err
}

// requireProcessRead loads a process and checks the caller may read it: its owner, or
// a holder of process:manage_any (ADMIN by default). Anonymous callers get 401.
func requireProcessRead(ctx context.Context, processes *repository.ProcessRepository, processID string) (*model.Process, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	proc, err := processes.FindByID(ctx, processID)
	if err != nil {
		return nil, notFoundAs(err, "Process not found: %s", processID)
	}
	if !proc.OwnedBy(principal.Name) && !principal.Can(permission.ProcessManageAny) {
		return nil, httpx.Forbidden("Access denied: you may only read your own processes")
	}
	return proc, nil
}

// ProcessService manages processes: individual runs, of whatever kind.
//
// Everything a run carries is managed from here. A batch process is written, read and
// deleted as a section of the process that owns it, never addressed on its own, so
// there is no service for it either — the API surface and the service surface say the
// same thing about what is a resource.
//
// Submitting is self-service and ownership is taken from the token. Reads are
// owner-scoped: a process, and everything recorded against it, is visible only to its
// owner and to holders of process:manage_any.
type ProcessService struct {
	db          *gorm.DB
	processes   *repository.ProcessRepository
	deployments *applicationrepo.BatchDeploymentRepository
	templates   *applicationrepo.TemplateRepository
	configs     *computesvc.ConfigAccess
	users       *iamrepo.UserRepository
	statuses    *StatusService
}

// NewProcessService returns a process service.
func NewProcessService(
	db *gorm.DB,
	processes *repository.ProcessRepository,
	deployments *applicationrepo.BatchDeploymentRepository,
	templates *applicationrepo.TemplateRepository,
	configs *computesvc.ConfigAccess,
	users *iamrepo.UserRepository,
	statuses *StatusService,
) *ProcessService {
	return &ProcessService{
		db:          db,
		processes:   processes,
		deployments: deployments,
		templates:   templates,
		configs:     configs,
		users:       users,
		statuses:    statuses,
	}
}

// List returns every process across every user. Needs process:list.
func (s *ProcessService) List(ctx context.Context) ([]dto.Response, error) {
	if _, err := auth.RequirePermission(ctx, permission.ProcessList); err != nil {
		return nil, err
	}
	found, err := s.processes.FindAll(ctx)
	if err != nil {
		return nil, err
	}
	return dto.ToResponses(found), nil
}

// ListMine returns the caller's own processes. Unlike the unfiltered listing it needs
// no platform role: it is what a user monitoring their own runs reads.
func (s *ProcessService) ListMine(ctx context.Context) ([]dto.Response, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	found, err := s.processes.FindByOwnerID(ctx, principal.Name)
	if err != nil {
		return nil, err
	}
	return dto.ToResponses(found), nil
}

// ListByDeployment returns the processes run against one deployment that the caller
// may see: all of them for a holder of process:manage_any, otherwise only the caller's own.
func (s *ProcessService) ListByDeployment(ctx context.Context, deploymentID string) ([]dto.Response, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	found, err := s.processes.FindByDeploymentID(ctx, deploymentID)
	if err != nil {
		return nil, err
	}
	if !principal.Can(permission.ProcessManageAny) {
		visible := found[:0]
		for i := range found {
			if found[i].OwnedBy(principal.Name) {
				visible = append(visible, found[i])
			}
		}
		found = visible
	}
	return dto.ToResponses(found), nil
}

// Get returns one process with every section it carries. Owner or process:manage_any.
func (s *ProcessService) Get(ctx context.Context, id string) (*dto.Response, error) {
	proc, err := requireProcessRead(ctx, s.processes, id)
	if err != nil {
		return nil, err
	}
	out := dto.ToResponse(proc)
	return &out, nil
}

// Create submits a process for the calling user.
//
// Any authenticated caller may submit for themselves — this is self-service, not an
// administrative operation — and the owner always comes from the token.
func (s *ProcessService) Create(ctx context.Context, req *dto.Request) (*dto.Response, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}

	var out dto.Response
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		processes, users := s.processes.WithTx(tx), s.users.WithTx(tx)

		owner, err := users.FindByID(ctx, principal.Name)
		if err != nil {
			return notFoundAs(err, "No user record found for authenticated principal: %s", principal.Name)
		}

		proc := &model.Process{OwnerID: &owner.ID, ProcessType: req.ProcessType}
		if err := processes.Save(ctx, proc); err != nil {
			return err
		}

		if req.BatchProcess != nil {
			batch, deployment, err := s.saveBatchProcess(ctx, tx, proc.ID, nil, req.BatchProcess)
			if err != nil {
				return err
			}
			if err := s.saveMappings(ctx, tx, batch.ID, deployment, req.BatchProcess); err != nil {
				return err
			}
		}

		// Recorded in the same transaction as the process itself, so a caller never
		// observes a process that exists but has no status yet.
		if _, err := s.statuses.RecordTx(ctx, tx, proc.ID, model.ProcessStatusTypeCreated, nil); err != nil {
			return err
		}

		// Read back rather than assembled from the request, so the response is the
		// stored row — including last_status_id, which the status write just set.
		return s.render(ctx, processes, proc.ID, &out)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Update is an administrative correction of a process: its deployment, the resources
// it asked for, or its template mappings.
//
// Two things are deliberately immutable. Ownership, because re-deriving it from the
// caller's token would reassign the process to whichever admin issued the request.
// And the process type, because the sections a process carries follow from it — a
// BATCH_JOB turned into something else would strand its batch process with no way to
// reach it.
func (s *ProcessService) Update(ctx context.Context, id string, req *dto.Request) (*dto.Response, error) {
	if _, err := auth.RequirePermission(ctx, permission.ProcessUpdate); err != nil {
		return nil, err
	}

	var out dto.Response
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		processes := s.processes.WithTx(tx)

		proc, err := processes.FindByID(ctx, id)
		if err != nil {
			return notFoundAs(err, "Process not found: %s", id)
		}
		if proc.ProcessType != nil && req.ProcessType != nil && *proc.ProcessType != *req.ProcessType {
			return httpx.Conflict("Process type cannot be changed: %s is a %s process", id, *proc.ProcessType)
		}

		if req.BatchProcess != nil {
			batch, deployment, err := s.saveBatchProcess(ctx, tx, proc.ID, proc.BatchProcess, req.BatchProcess)
			if err != nil {
				return err
			}
			if err := s.saveMappings(ctx, tx, batch.ID, deployment, req.BatchProcess); err != nil {
				return err
			}
		}
		return s.render(ctx, processes, proc.ID, &out)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete removes a process and everything it owns: its batch process and that
// section's resource request, its status history, its tasks and its mappings. Admin
// only.
func (s *ProcessService) Delete(ctx context.Context, id string) error {
	if _, err := auth.RequirePermission(ctx, permission.ProcessDelete); err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		processes := s.processes.WithTx(tx)
		proc, err := processes.FindByID(ctx, id)
		if err != nil {
			return notFoundAs(err, "Process not found: %s", id)
		}
		return processes.Delete(ctx, proc)
	})
}

// saveBatchProcess writes the batchProcess section, creating it on first write and
// mutating it afterwards.
//
// existing is the section already stored, or nil when there is none. Its ids are
// carried over rather than regenerated: a new BatchJobConfig id on every update would
// orphan the previous row, which is exactly what AfterDelete exists to prevent.
func (s *ProcessService) saveBatchProcess(
	ctx context.Context,
	tx *gorm.DB,
	processID string,
	existing *model.BatchJobProcess,
	req *dto.BatchProcessRequest,
) (*model.BatchJobProcess, *applicationmodel.BatchDeployment, error) {
	processes, deployments := s.processes.WithTx(tx), s.deployments.WithTx(tx)

	deployment, err := deployments.FindByID(ctx, req.DeploymentID)
	if err != nil {
		return nil, nil, notFoundAs(err, "Deployment not found: %s", req.DeploymentID)
	}
	clusterConfig, err := s.resolveClusterConfig(ctx, tx, req)
	if err != nil {
		return nil, nil, err
	}
	// A disabled config takes no new processes. An edit that keeps the config a
	// process already has is not a new one, so it is let through.
	if existing == nil || existing.SlurmClusterConfigID != clusterConfig.ID {
		if err := computesvc.RequireEnabled(clusterConfig.ID, clusterConfig.Disabled); err != nil {
			return nil, nil, err
		}
	}
	clusterConfigID := clusterConfig.ID

	batch := &model.BatchJobProcess{ProcessID: &processID}
	config := &applicationmodel.BatchJobConfig{}
	if existing != nil {
		batch.ID = existing.ID
		batch.BatchJobConfigID = existing.BatchJobConfigID
		if existing.BatchJobConfig != nil {
			config = existing.BatchJobConfig
		} else {
			config.ID = existing.BatchJobConfigID
		}
	}

	applicationdto.ApplyBatchJobConfigRequest(config, req.BatchJobConfig)
	if err := processes.SaveBatchJobConfig(ctx, config); err != nil {
		return nil, nil, err
	}

	dto.ApplyBatchProcessRequest(batch, req)
	batch.DeploymentID = &deployment.ID
	batch.SlurmClusterConfigID = clusterConfigID
	batch.BatchJobConfigID = config.ID
	if err := processes.SaveBatchProcess(ctx, batch); err != nil {
		return nil, nil, err
	}
	return batch, deployment, nil
}

// resolveClusterConfig authorises the cluster login config this run submits under.
//
// The config is authorised against the caller — this is the one place in a
// self-service submission where a caller supplies an identity to act under, so
// RequireUsable is what keeps them to their own configs and the ones shared with
// them. A deployment names the machine but no identity on it, so validation already
// rejects a request that names no config.
func (s *ProcessService) resolveClusterConfig(
	ctx context.Context,
	tx *gorm.DB,
	req *dto.BatchProcessRequest,
) (*computemodel.SlurmClusterConfig, error) {
	if req.SlurmClusterConfigID == nil || strings.TrimSpace(*req.SlurmClusterConfigID) == "" {
		return nil, httpx.BadRequest("Slurm cluster config id cannot be blank")
	}
	return s.configs.WithTx(tx).RequireUsable(ctx, *req.SlurmClusterConfigID)
}

// saveMappings replaces a batch process's template input and output mapping sets.
//
// The sets are part of the batchProcess section rather than of the process, so this
// runs after the section has been written and is keyed by its id. A process with no
// batch section carries no mappings at all — there is no field to send them in.
func (s *ProcessService) saveMappings(ctx context.Context, tx *gorm.DB, batchProcessID string, deployment *applicationmodel.BatchDeployment, req *dto.BatchProcessRequest) error {
	if err := s.checkMappingsBelong(ctx, tx, deployment, req); err != nil {
		return err
	}
	processes := s.processes.WithTx(tx)
	if err := processes.ReplaceInputMappings(ctx, batchProcessID, dto.ToInputMappingEntities(batchProcessID, req.InputMappings)); err != nil {
		return err
	}
	return processes.ReplaceOutputMappings(ctx, batchProcessID, dto.ToOutputMappingEntities(batchProcessID, req.OutputMappings))
}

// checkMappingsBelong checks every mapping id names a declaration on the deployment's
// template. Without it an unknown id surfaced as a 500 from the foreign key at insert,
// and an id belonging to another template was stored against a template that never
// declared it — the launch then failed on the cluster with no usable message. The
// deployment is the one saveBatchProcess resolved in this transaction, passed through
// rather than re-read.
func (s *ProcessService) checkMappingsBelong(ctx context.Context, tx *gorm.DB, deployment *applicationmodel.BatchDeployment, req *dto.BatchProcessRequest) error {
	if len(req.InputMappings) == 0 && len(req.OutputMappings) == 0 {
		return nil
	}

	declaredInputs := map[string]bool{}
	declaredOutputs := map[string]bool{}
	if deployment.TemplateID != nil {
		template, err := s.templates.WithTx(tx).FindByID(ctx, *deployment.TemplateID)
		if err != nil {
			return notFoundAs(err, "Template not found: %s", *deployment.TemplateID)
		}
		for _, in := range template.Inputs {
			declaredInputs[in.ID] = true
		}
		for _, out := range template.Outputs {
			declaredOutputs[out.ID] = true
		}
	}

	var c httpx.Constraints
	for i, m := range req.InputMappings {
		if !declaredInputs[m.TemplateInputID] {
			c.Add(fmt.Sprintf("batchProcess.inputMappings[%d].templateInputId", i),
				"The deployment's template has no input with id "+m.TemplateInputID)
		}
	}
	for i, m := range req.OutputMappings {
		if !declaredOutputs[m.TemplateOutputID] {
			c.Add(fmt.Sprintf("batchProcess.outputMappings[%d].templateOutputId", i),
				"The deployment's template has no output with id "+m.TemplateOutputID)
		}
	}
	if fields := c.Fields(); len(fields) > 0 {
		return httpx.Invalid(fields)
	}
	return nil
}

// render reloads a process and writes its response into out.
func (s *ProcessService) render(ctx context.Context, processes *repository.ProcessRepository, id string, out *dto.Response) error {
	stored, err := processes.FindByID(ctx, id)
	if err != nil {
		return err
	}
	*out = dto.ToResponse(stored)
	return nil
}
