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

// Package service holds the application vertical's business rules: templates and the
// batch deployments that bind them to a cluster.
package service

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/httpx"
	"github.com/apache/airavata/internal/permission"

	dto "github.com/apache/airavata/api/application/dto"
	model "github.com/apache/airavata/api/application/model"
	"github.com/apache/airavata/api/application/repository"
	computerepo "github.com/apache/airavata/api/compute/repository"
	iamrepo "github.com/apache/airavata/api/iam/repository"
)

func notFoundAs(err error, format string, args ...any) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return httpx.NotFound(format, args...)
	}
	return err
}

// TemplateService manages application templates and their owned declarations.
//
// Any signed-in caller may register one, which stays private to them until an
// administrator makes it public; Access holds the rules. A template describes an application's
// contract independently of where it runs, so its declarations are replaced wholesale
// on update rather than patched.
type TemplateService struct {
	db          *gorm.DB
	templates   *repository.TemplateRepository
	deployments *repository.BatchDeploymentRepository
	users       *iamrepo.UserRepository
	access      *Access
}

// NewTemplateService returns a template service.
func NewTemplateService(db *gorm.DB, templates *repository.TemplateRepository, deployments *repository.BatchDeploymentRepository, users *iamrepo.UserRepository) *TemplateService {
	return &TemplateService{db: db, templates: templates, deployments: deployments, users: users, access: NewAccess(templates, deployments)}
}

// List returns the templates the caller may read; every one for a holder of
// template:manage.
func (s *TemplateService) List(ctx context.Context) ([]dto.TemplateResponse, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	var templates []model.Template
	if principal.Can(permission.TemplateManage) {
		templates, err = s.templates.FindAll(ctx)
	} else {
		templates, err = s.templates.FindVisibleTo(ctx, principal.Name)
	}
	if err != nil {
		return nil, err
	}
	out := make([]dto.TemplateResponse, 0, len(templates))
	for i := range templates {
		out = append(out, dto.ToTemplateResponse(&templates[i]))
	}
	return out, nil
}

// Get returns one template.
func (s *TemplateService) Get(ctx context.Context, id string) (*dto.TemplateResponse, error) {
	template, err := s.access.RequireTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	out := dto.ToTemplateResponse(template)
	return &out, nil
}

// Create registers a private template, owned by the caller, with its declarations.
func (s *TemplateService) Create(ctx context.Context, req *dto.TemplateRequest) (*dto.TemplateResponse, error) {
	owner, err := requireOwnerRecord(ctx, s.users)
	if err != nil {
		return nil, err
	}

	var out dto.TemplateResponse
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		templates := s.templates.WithTx(tx)

		name := req.TemplateName
		template := &model.Template{TemplateName: &name, TemplateDescription: req.TemplateDescription, OwnerID: owner}
		if err := templates.SaveTemplate(ctx, template); err != nil {
			return err
		}
		if err := templates.ReplaceChildren(ctx, template.ID, dto.ToInputEntities(req.Inputs), dto.ToOutputEntities(req.Outputs)); err != nil {
			return err
		}

		saved, err := templates.FindByID(ctx, template.ID)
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

// Update replaces a template's fields and its declaration set.
func (s *TemplateService) Update(ctx context.Context, id string, req *dto.TemplateRequest) (*dto.TemplateResponse, error) {
	var out dto.TemplateResponse
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		templates := s.templates.WithTx(tx)

		template, err := s.access.WithTx(tx).requireEditableTemplate(ctx, id)
		if err != nil {
			return err
		}

		name := req.TemplateName
		template.TemplateName = &name
		template.TemplateDescription = req.TemplateDescription
		if err := templates.SaveTemplate(ctx, template); err != nil {
			return err
		}
		if err := templates.ReplaceChildren(ctx, template.ID, dto.ToInputEntities(req.Inputs), dto.ToOutputEntities(req.Outputs)); err != nil {
			return err
		}

		saved, err := templates.FindByID(ctx, template.ID)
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

// Delete removes a template, refusing while it still has deployments.
//
// Deployments outlive individual template edits and are managed through their own
// endpoints, so removing the template out from under them is rejected rather than
// cascaded.
func (s *TemplateService) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		templates, deployments := s.templates.WithTx(tx), s.deployments.WithTx(tx)

		template, err := s.access.WithTx(tx).requireEditableTemplate(ctx, id)
		if err != nil {
			return err
		}
		deployed, err := deployments.ExistsByTemplateID(ctx, id)
		if err != nil {
			return err
		}
		if deployed {
			return httpx.Conflict("Template has deployments and cannot be deleted: %s", id)
		}
		inWorkflow, err := templates.UsedByWorkflows(ctx, id)
		if err != nil {
			return err
		}
		if inWorkflow {
			return httpx.Conflict("Template is a step of a workflow template and cannot be deleted: %s", id)
		}
		return templates.Delete(ctx, template)
	})
}

// SetPublic opens a template to every user or makes it private again. Needs
// template:manage. A template with public deployments stays public, since nobody else
// could launch them without reading it.
func (s *TemplateService) SetPublic(ctx context.Context, id string, public bool) (*dto.TemplateResponse, error) {
	if _, err := auth.RequirePermission(ctx, permission.TemplateManage); err != nil {
		return nil, err
	}
	var out dto.TemplateResponse
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		templates := s.templates.WithTx(tx)
		template, err := templates.FindByID(ctx, id)
		if err != nil {
			return notFoundAs(err, "Template not found: %s", id)
		}
		if !public {
			deployed, err := s.deployments.WithTx(tx).ExistsPublicByTemplateID(ctx, id)
			if err != nil {
				return err
			}
			if deployed {
				return httpx.Conflict("Template %s has public deployments; make those private first", id)
			}
		}
		if err := templates.SetPublic(ctx, template, public); err != nil {
			return err
		}
		template.Public = public
		out = dto.ToTemplateResponse(template)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// BatchDeploymentService manages deployments: a template made runnable somewhere. Like a
// template, one is private to whoever registered it until an administrator makes it public.
type BatchDeploymentService struct {
	db          *gorm.DB
	deployments *repository.BatchDeploymentRepository
	clusters    *computerepo.SlurmClusterRepository
	users       *iamrepo.UserRepository
	access      *Access
}

// NewBatchDeploymentService returns a deployment service.
func NewBatchDeploymentService(
	db *gorm.DB,
	deployments *repository.BatchDeploymentRepository,
	templates *repository.TemplateRepository,
	clusters *computerepo.SlurmClusterRepository,
	users *iamrepo.UserRepository,
) *BatchDeploymentService {
	return &BatchDeploymentService{db: db, deployments: deployments, clusters: clusters, users: users, access: NewAccess(templates, deployments)}
}

// List returns the deployments the caller may use, or only those of templateID when it is
// non-empty; every one for a holder of deployment:manage. Anonymous callers get 401.
func (s *BatchDeploymentService) List(ctx context.Context, templateID string) ([]dto.BatchDeploymentResponse, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	var found []model.BatchDeployment
	switch {
	case !principal.Can(permission.DeploymentManage):
		found, err = s.deployments.FindVisibleTo(ctx, principal.Name, templateID)
	case templateID == "":
		found, err = s.deployments.FindAll(ctx)
	default:
		found, err = s.deployments.FindByTemplateID(ctx, templateID)
	}
	if err != nil {
		return nil, err
	}
	out := make([]dto.BatchDeploymentResponse, 0, len(found))
	for i := range found {
		out = append(out, dto.ToBatchDeploymentResponse(&found[i]))
	}
	return out, nil
}

// Get returns one deployment.
func (s *BatchDeploymentService) Get(ctx context.Context, id string) (*dto.BatchDeploymentResponse, error) {
	deployment, err := s.access.RequireDeployment(ctx, id)
	if err != nil {
		return nil, err
	}
	out := dto.ToBatchDeploymentResponse(deployment)
	return &out, nil
}

// Create registers a private deployment, owned by the caller, of a template they may
// read, and the resource request it owns.
func (s *BatchDeploymentService) Create(ctx context.Context, req *dto.BatchDeploymentRequest) (*dto.BatchDeploymentResponse, error) {
	owner, err := requireOwnerRecord(ctx, s.users)
	if err != nil {
		return nil, err
	}

	var out dto.BatchDeploymentResponse
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		deployments := s.deployments.WithTx(tx)

		template, cluster, err := s.resolveReferences(ctx, tx, req)
		if err != nil {
			return err
		}

		config := &model.BatchJobConfig{}
		dto.ApplyBatchJobConfigRequest(config, req.DefaultBatchJobConfig)
		if err := deployments.SaveConfig(ctx, config); err != nil {
			return err
		}

		deployment := &model.BatchDeployment{
			OwnerID:                 owner,
			TemplateID:              &template.ID,
			ClusterID:               cluster,
			SlurmRunSection:         req.SlurmRunSection,
			DefaultBatchJobConfigID: config.ID,
			DefaultBatchJobConfig:   config,
		}
		if err := deployments.Save(ctx, deployment); err != nil {
			return err
		}
		out = dto.ToBatchDeploymentResponse(deployment)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Update changes a deployment, mutating its owned config in place so the config row
// survives the edit rather than being replaced.
func (s *BatchDeploymentService) Update(ctx context.Context, id string, req *dto.BatchDeploymentRequest) (*dto.BatchDeploymentResponse, error) {
	var out dto.BatchDeploymentResponse
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		deployments := s.deployments.WithTx(tx)

		deployment, err := s.access.WithTx(tx).requireEditableDeployment(ctx, id)
		if err != nil {
			return err
		}
		template, cluster, err := s.resolveReferences(ctx, tx, req)
		if err != nil {
			return err
		}

		if deployment.Public && !template.Public {
			return httpx.Conflict("Deployment %s is public, so its template must be too: %s", id, template.ID)
		}

		config := deployment.DefaultBatchJobConfig
		if config == nil {
			config = &model.BatchJobConfig{ID: deployment.DefaultBatchJobConfigID}
		}
		dto.ApplyBatchJobConfigRequest(config, req.DefaultBatchJobConfig)
		if err := deployments.SaveConfig(ctx, config); err != nil {
			return err
		}

		deployment.TemplateID = &template.ID
		deployment.ClusterID = cluster
		deployment.SlurmRunSection = req.SlurmRunSection
		deployment.DefaultBatchJobConfigID = config.ID
		deployment.DefaultBatchJobConfig = config

		if err := deployments.Save(ctx, deployment); err != nil {
			return err
		}
		out = dto.ToBatchDeploymentResponse(deployment)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete removes a deployment and its owned config.
func (s *BatchDeploymentService) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		deployments := s.deployments.WithTx(tx)

		deployment, err := s.access.WithTx(tx).requireEditableDeployment(ctx, id)
		if err != nil {
			return err
		}
		runs, err := deployments.CountProcesses(ctx, deployment.ID)
		if err != nil {
			return err
		}
		if runs > 0 {
			return httpx.Conflict("Deployment %s has %d process(es) run against it and cannot be deleted", deployment.ID, runs)
		}
		return deployments.Delete(ctx, deployment)
	})
}

// SetPublic opens a deployment to every user or makes it private again. Needs
// deployment:manage. Its template has to be public first: a run needs to read both.
func (s *BatchDeploymentService) SetPublic(ctx context.Context, id string, public bool) (*dto.BatchDeploymentResponse, error) {
	if _, err := auth.RequirePermission(ctx, permission.DeploymentManage); err != nil {
		return nil, err
	}
	var out dto.BatchDeploymentResponse
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		deployments := s.deployments.WithTx(tx)
		deployment, err := deployments.FindByID(ctx, id)
		if err != nil {
			return notFoundAs(err, "Deployment not found: %s", id)
		}
		if public && deployment.TemplateID != nil {
			template, err := s.access.templates.WithTx(tx).FindByID(ctx, *deployment.TemplateID)
			if err != nil {
				return notFoundAs(err, "Template not found: %s", *deployment.TemplateID)
			}
			if !template.Public {
				return httpx.Conflict("Template %s is private; make it public before its deployment", template.ID)
			}
		}
		if err := deployments.SetPublic(ctx, deployment, public); err != nil {
			return err
		}
		deployment.Public = public
		out = dto.ToBatchDeploymentResponse(deployment)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// resolveReferences looks up the template and the optional cluster a deployment
// request names.
//
// The cluster is the optional one: an absent or blank id is legitimate and leaves the
// deployment unbound to a cluster, while an id that is supplied but unknown is an
// error. Conflating those would let a typo silently unbind a deployment.
func (s *BatchDeploymentService) resolveReferences(ctx context.Context, tx *gorm.DB, req *dto.BatchDeploymentRequest) (*model.Template, *string, error) {
	template, err := s.access.WithTx(tx).RequireTemplate(ctx, req.TemplateID)
	if err != nil {
		return nil, nil, err
	}

	var clusterID *string
	if req.SlurmClusterID != nil && strings.TrimSpace(*req.SlurmClusterID) != "" {
		cluster, err := s.clusters.WithTx(tx).FindByID(ctx, *req.SlurmClusterID)
		if err != nil {
			return nil, nil, notFoundAs(err, "Slurm cluster not found: %s", *req.SlurmClusterID)
		}
		clusterID = &cluster.ID
	}

	return template, clusterID, nil
}
