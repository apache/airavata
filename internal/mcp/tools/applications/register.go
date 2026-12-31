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

package applications

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/apache/airavata/internal/mcp/client"
	"github.com/apache/airavata/internal/mcp/confirm"
	"github.com/apache/airavata/internal/mcp/estimate"
	tk "github.com/apache/airavata/internal/mcp/tools/toolkit"
)

type registeredOut struct {
	ID      string   `json:"id"`
	Created []string `json:"created,omitempty"`
	Message string   `json:"message"`
}

type registerIn struct {
	ProposalHandle string `json:"proposal_handle" jsonschema:"handle from draft_application or convert_sbatch_script"`
}

func prepareApplication(d *tk.Deps) tk.Prepare[registerIn, registeredOut] {
	return func(ctx context.Context, principal string, in registerIn) (*tk.Proposal[registeredOut], error) {
		payload, err := d.Store.Get(principal, AppKind, in.ProposalHandle)
		if err != nil {
			return nil, err
		}
		p := payload.(*AppProposal)
		return &tk.Proposal[registeredOut]{Message: p.Describe(), Run: func(ctx context.Context, _ confirm.Values) (registeredOut, []string, error) {
			return registerApplication(ctx, d, principal, in.ProposalHandle)
		}}, nil
	}
}

func registerApplication(ctx context.Context, d *tk.Deps, principal, handle string) (registeredOut, []string, error) {
	claim, err := d.Store.Claim(principal, AppKind, handle)
	if err != nil {
		return registeredOut{}, nil, err
	}
	p := claim.Payload.(*AppProposal)
	var created []string
	templateID := claim.Progress["template_id"]
	if templateID == "" {
		t, err := client.JSON[client.TemplateResponse](d.API.CreateApplicationTemplateWithResponse(ctx, p.TemplateRequest()))
		if err != nil {
			claim.Release()
			return registeredOut{}, nil, err
		}
		templateID = t.TemplateId.String()
		claim.Record("template_id", templateID)
	}
	created = append(created, templateID)
	tid, _ := client.ParseUUID("template_id", templateID)
	for i, dep := range p.Deployments {
		key := fmt.Sprintf("deployment_%d", i)
		if id := claim.Progress[key]; id != "" {
			created = append(created, id)
			continue
		}
		body, err := DeploymentRequest(tid, dep)
		if err != nil {
			claim.Release()
			return registeredOut{}, created, err
		}
		r, err := client.JSON[client.BatchDeploymentResponse](d.API.CreateBatchDeploymentWithResponse(ctx, body))
		if err != nil {
			claim.Release()
			return registeredOut{}, created, fmt.Errorf("template %s was created, but deployment %d on %s failed (calling register_application again with the same handle resumes): %w", templateID, i+1, dep.ClusterName, err)
		}
		claim.Record(key, r.DeploymentId.String())
		created = append(created, r.DeploymentId.String())
	}
	claim.Finish()
	return registeredOut{ID: templateID, Created: created, Message: "Application registered, private to you. Run it with plan_run. An admin can make it public."}, created, nil
}

type updateDeploymentIn struct {
	DeploymentID string            `json:"deployment_id"`
	RunSection   *string           `json:"run_section,omitempty"`
	Resources    *estimate.Request `json:"default_resources,omitempty" jsonschema:"fields given here replace the deployment's defaults"`
}

func prepareDeployment(d *tk.Deps) tk.Prepare[updateDeploymentIn, registeredOut] {
	return func(ctx context.Context, _ string, in updateDeploymentIn) (*tk.Proposal[registeredOut], error) {
		cur, err := d.Deployment(ctx, in.DeploymentID)
		if err != nil {
			return nil, tk.NotFound(err, "deployment", in.DeploymentID)
		}
		if cur.TemplateId == nil || cur.SlurmClusterId == nil {
			return nil, errors.New("the deployment names no template or cluster")
		}
		draft := DeploymentDraft{ClusterID: cur.SlurmClusterId.String(),
			RunSection: cur.SlurmRunSection, Job: estimate.FromResponse(cur.DefaultBatchJobConfig)}
		var changes []string
		if in.RunSection != nil && *in.RunSection != draft.RunSection {
			changes = append(changes, "run section:\n--- old\n"+draft.RunSection+"\n+++ new\n"+*in.RunSection)
			draft.RunSection = *in.RunSection
		}
		if in.Resources != nil {
			before := draft.Job
			draft.Job = draft.Job.Overlay(*in.Resources)
			changes = append(changes, fmt.Sprintf("default resources: walltime %d -> %d min, cores %d -> %d, GPUs %d -> %d, allocation %s -> %s, partition %s -> %s",
				before.WallTimeMinutes, draft.Job.WallTimeMinutes, before.Cores(), draft.Job.Cores(), before.GPUs(), draft.Job.GPUs(), before.Allocation, draft.Job.Allocation,
				tk.Str(before.Partition), tk.Str(draft.Job.Partition)))
		}
		if len(changes) == 0 {
			return nil, errors.New("no fields to change were given")
		}
		tmpl, err := d.Template(ctx, cur.TemplateId.String())
		if err != nil {
			return nil, err
		}
		check := &AppProposal{Name: tk.Str(tmpl.TemplateName), Deployments: []DeploymentDraft{draft}}
		for _, ti := range tmpl.Inputs {
			check.Inputs = append(check.Inputs, InputDraft{Name: ti.InputName, Type: string(ti.InputType)})
		}
		check.Validate(ctx, d)
		if len(check.Problems) > 0 {
			return nil, fmt.Errorf("the updated deployment is not valid: %s", strings.Join(check.Problems, "; "))
		}
		body, err := DeploymentRequest(*cur.TemplateId, check.Deployments[0])
		if err != nil {
			return nil, err
		}
		msg := fmt.Sprintf("Update the deployment of %s on %s (%s). Every future run of it is affected.\n%s",
			check.Name, check.Deployments[0].ClusterName, in.DeploymentID, strings.Join(changes, "\n"))
		return &tk.Proposal[registeredOut]{Message: msg, Run: func(ctx context.Context, _ confirm.Values) (registeredOut, []string, error) {
			if _, err := client.JSON[client.BatchDeploymentResponse](d.API.UpdateBatchDeploymentWithResponse(ctx, cur.DeploymentId, body)); err != nil {
				return registeredOut{}, nil, err
			}
			return registeredOut{ID: in.DeploymentID, Message: "Deployment updated."}, []string{in.DeploymentID}, nil
		}}, nil
	}
}
