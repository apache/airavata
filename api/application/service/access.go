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

	"gorm.io/gorm"

	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/httpx"
	"github.com/apache/airavata/internal/permission"

	model "github.com/apache/airavata/api/application/model"
	"github.com/apache/airavata/api/application/repository"
	iamrepo "github.com/apache/airavata/api/iam/repository"
)

// Access answers what the calling principal may do with a template or a deployment, for
// this package and for the services that run or reference them.
//
// What a user registers is private to them until an administrator makes it public.
// Something the caller may not read is reported as not found, so its existence is not
// disclosed.
type Access struct {
	templates   *repository.TemplateRepository
	deployments *repository.BatchDeploymentRepository
}

// NewAccess returns a checker over the template and deployment tables.
func NewAccess(templates *repository.TemplateRepository, deployments *repository.BatchDeploymentRepository) *Access {
	return &Access{templates: templates, deployments: deployments}
}

// WithTx returns a checker bound to tx.
func (a *Access) WithTx(tx *gorm.DB) *Access {
	return &Access{templates: a.templates.WithTx(tx), deployments: a.deployments.WithTx(tx)}
}

// RequireTemplate loads a template the caller may read: a public one, their own, one
// they own a deployment of, or any for a holder of template:manage. A deployment keeps
// its template readable so that making the template private does not break it.
func (a *Access) RequireTemplate(ctx context.Context, id string) (*model.Template, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	template, err := a.templates.FindByID(ctx, id)
	if err != nil {
		return nil, notFoundAs(err, "Template not found: %s", id)
	}
	if template.Public || template.OwnedBy(principal.Name) || principal.Can(permission.TemplateManage) {
		return template, nil
	}
	deployed, err := a.templates.DeployedBy(ctx, id, principal.Name)
	if err != nil {
		return nil, err
	}
	if !deployed {
		return nil, httpx.NotFound("Template not found: %s", id)
	}
	return template, nil
}

// RequireDeployment loads a deployment the caller may read and run: a public one, their
// own, or any for a holder of deployment:manage.
func (a *Access) RequireDeployment(ctx context.Context, id string) (*model.BatchDeployment, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	deployment, err := a.deployments.FindByID(ctx, id)
	if err != nil {
		return nil, notFoundAs(err, "Deployment not found: %s", id)
	}
	if !deployment.Public && !deployment.OwnedBy(principal.Name) && !principal.Can(permission.DeploymentManage) {
		return nil, httpx.NotFound("Deployment not found: %s", id)
	}
	return deployment, nil
}

// requireEditableTemplate loads a template the caller may change or delete.
//
// A holder of template:manage may always. The owner may only while nobody else relies on
// it: a template's defaults end up in the script of every run, which is submitted under
// the runner's own cluster login, so an owner who could edit one that others run could
// run commands as them.
func (a *Access) requireEditableTemplate(ctx context.Context, id string) (*model.Template, error) {
	template, err := a.RequireTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	principal := auth.FromContext(ctx)
	if principal.Can(permission.TemplateManage) {
		return template, nil
	}
	if !template.OwnedBy(principal.Name) {
		return nil, httpx.Forbidden("Access denied: only the owner of template %s or an administrator may change it", id)
	}
	if template.Public {
		return nil, httpx.Forbidden("Access denied: template %s is public, so only an administrator may change it", id)
	}
	used, err := a.templates.UsedByOthers(ctx, id, principal.Name)
	if err != nil {
		return nil, err
	}
	if used {
		return nil, httpx.Forbidden("Access denied: other users have deployed or run template %s, so only an administrator may change it", id)
	}
	return template, nil
}

// requireEditableDeployment is requireEditableTemplate for a deployment, whose run
// section is the script itself.
func (a *Access) requireEditableDeployment(ctx context.Context, id string) (*model.BatchDeployment, error) {
	deployment, err := a.RequireDeployment(ctx, id)
	if err != nil {
		return nil, err
	}
	principal := auth.FromContext(ctx)
	if principal.Can(permission.DeploymentManage) {
		return deployment, nil
	}
	if !deployment.OwnedBy(principal.Name) {
		return nil, httpx.Forbidden("Access denied: only the owner of deployment %s or an administrator may change it", id)
	}
	if deployment.Public {
		return nil, httpx.Forbidden("Access denied: deployment %s is public, so only an administrator may change it", id)
	}
	used, err := a.deployments.UsedByOthers(ctx, id, principal.Name)
	if err != nil {
		return nil, err
	}
	if used {
		return nil, httpx.Forbidden("Access denied: other users have run deployment %s, so only an administrator may change it", id)
	}
	return deployment, nil
}

// requireOwnerRecord returns the caller's user id, refusing a caller with no user record,
// who cannot own anything.
func requireOwnerRecord(ctx context.Context, users *iamrepo.UserRepository) (*string, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	owner, err := users.FindByID(ctx, principal.Name)
	if err != nil {
		return nil, notFoundAs(err, "No user record found for authenticated principal: %s", principal.Name)
	}
	return &owner.ID, nil
}
