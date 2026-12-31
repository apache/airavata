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

package server_test

import (
	"net/http"
	"testing"
)

const (
	templatesPath   = "/api/v1/application-templates"
	deploymentsPath = "/api/v1/slurm-deployments"
)

func (h *harness) wantStatus(method, path, token string, body any, want int) {
	h.t.Helper()
	if rec := h.do(method, path, token, body); rec.Code != want {
		h.t.Errorf("%s %s as %s = %d, want %d\n%s", method, path, token, rec.Code, want, rec.Body.String())
	}
}

func (h *harness) registerApp(token, clusterID string) (template, deployment map[string]any) {
	h.t.Helper()
	template = h.mustDo(http.MethodPost, templatesPath, token, map[string]any{"templateName": "app"}, http.StatusCreated)
	deployment = h.mustDo(http.MethodPost, deploymentsPath, token, deploymentOf(template, clusterID), http.StatusCreated)
	return template, deployment
}

func deploymentOf(template map[string]any, clusterID string) map[string]any {
	return map[string]any{"templateId": template["templateId"], "slurmRunSection": "run", "slurmClusterId": clusterID,
		"defaultBatchJobConfig": map[string]any{"wallTimeMinutes": 60, "allocation": "A"}}
}

func runOf(deployment map[string]any, configID string) map[string]any {
	return map[string]any{"processType": "BATCH_JOB", "batchProcess": map[string]any{
		"deploymentId": deployment["deploymentId"], "slurmClusterConfigId": configID,
		"batchJobConfig": map[string]any{"wallTimeMinutes": 60, "allocation": "A"}}}
}

func (h *harness) lists(path, token, key, id string) bool {
	h.t.Helper()
	for _, row := range h.list(path, token) {
		if row[key] == id {
			return true
		}
	}
	return false
}

// A user registers, edits, runs and deletes an application with no admin involved, and
// nobody but an admin sees it.
func TestUserRegisteredApplicationIsPrivate(t *testing.T) {
	h := newHarness(t)
	configID, clusterID := h.seedClusterConfig(tokenAlice, "alices")
	bobConfig, _ := h.seedClusterConfig(tokenBob, "bobs")
	template, deployment := h.registerApp(tokenAlice, clusterID)
	tid, did := template["templateId"].(string), deployment["deploymentId"].(string)
	for _, r := range []map[string]any{template, deployment} {
		if r["ownerId"] != "alice" || r["public"] != false {
			t.Errorf("ownerId = %v, public = %v; want alice, false", r["ownerId"], r["public"])
		}
	}

	for token, visible := range map[string]bool{tokenAlice: true, tokenAdmin: true, tokenBob: false} {
		want := http.StatusNotFound
		if visible {
			want = http.StatusOK
		}
		h.wantStatus(http.MethodGet, templatesPath+"/"+tid, token, nil, want)
		h.wantStatus(http.MethodGet, deploymentsPath+"/"+did, token, nil, want)
		if h.lists(templatesPath, token, "templateId", tid) != visible {
			t.Errorf("%s lists the template = %v, want %v", token, !visible, visible)
		}
		for _, path := range []string{deploymentsPath, deploymentsPath + "?templateId=" + tid} {
			if h.lists(path, token, "deploymentId", did) != visible {
				t.Errorf("%s sees the deployment in %s = %v, want %v", token, path, !visible, visible)
			}
		}
	}

	// Bob cannot reach it by id through any other route either.
	h.wantStatus(http.MethodPost, deploymentsPath, tokenBob, deploymentOf(template, clusterID), http.StatusNotFound)
	h.wantStatus(http.MethodPost, "/api/v1/processes", tokenBob, runOf(deployment, bobConfig), http.StatusNotFound)
	h.wantStatus(http.MethodPost, "/api/v1/workflow-templates", tokenBob, map[string]any{"name": "w", "version": "1",
		"steps": []any{map[string]any{"stepName": "s", "applicationTemplateId": tid}}}, http.StatusBadRequest)
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		h.wantStatus(method, templatesPath+"/"+tid, tokenBob, map[string]any{"templateName": "x"}, http.StatusNotFound)
		h.wantStatus(method, deploymentsPath+"/"+did, tokenBob, deploymentOf(template, clusterID), http.StatusNotFound)
	}

	h.wantStatus(http.MethodPut, templatesPath+"/"+tid, tokenAlice, map[string]any{"templateName": "renamed"}, http.StatusOK)
	h.wantStatus(http.MethodPut, deploymentsPath+"/"+did, tokenAlice, deploymentOf(template, clusterID), http.StatusOK)
	h.wantStatus(http.MethodPost, "/api/v1/processes", tokenAlice, runOf(deployment, configID), http.StatusCreated)
	// Her own run does not lock her out of editing.
	h.wantStatus(http.MethodPut, deploymentsPath+"/"+did, tokenAlice, deploymentOf(template, clusterID), http.StatusOK)

	template, deployment = h.registerApp(tokenAlice, clusterID)
	h.wantStatus(http.MethodDelete, deploymentsPath+"/"+deployment["deploymentId"].(string), tokenAlice, nil, http.StatusNoContent)
	h.wantStatus(http.MethodDelete, templatesPath+"/"+template["templateId"].(string), tokenAlice, nil, http.StatusNoContent)

	h.wantStatus(http.MethodPost, templatesPath, "", map[string]any{"templateName": "x"}, http.StatusUnauthorized)
	h.wantStatus(http.MethodPost, deploymentsPath, "", deploymentOf(template, clusterID), http.StatusUnauthorized)
}

// Only an admin publishes, template first. What is public, or was run by someone else
// while it was, can no longer be changed by its owner: it runs under other people's logins.
func TestAdminPublishesApplications(t *testing.T) {
	h := newHarness(t)
	clusterID := h.seedCluster("shared")
	bobConfig, _ := h.seedClusterConfig(tokenBob, "bobs")
	template, deployment := h.registerApp(tokenAlice, clusterID)
	tpath := templatesPath + "/" + template["templateId"].(string)
	dpath := deploymentsPath + "/" + deployment["deploymentId"].(string)
	public, private := map[string]any{"public": true}, map[string]any{"public": false}

	h.wantStatus(http.MethodPut, tpath+"/visibility", tokenAlice, public, http.StatusForbidden)
	h.wantStatus(http.MethodPut, dpath+"/visibility", tokenAlice, public, http.StatusForbidden)
	h.wantStatus(http.MethodPut, dpath+"/visibility", tokenAdmin, public, http.StatusConflict)
	h.wantStatus(http.MethodPut, tpath+"/visibility", tokenAdmin, map[string]any{}, http.StatusBadRequest)
	h.publish(template)
	h.wantStatus(http.MethodGet, tpath, tokenBob, nil, http.StatusOK)
	h.wantStatus(http.MethodGet, dpath, tokenBob, nil, http.StatusNotFound)
	h.publish(deployment)
	h.wantStatus(http.MethodGet, dpath, tokenBob, nil, http.StatusOK)

	edit := deploymentOf(template, clusterID)
	name := map[string]any{"templateName": "x"}
	lockedForOwner := func(when string) {
		t.Helper()
		t.Log(when)
		h.wantStatus(http.MethodPut, tpath, tokenAlice, name, http.StatusForbidden)
		h.wantStatus(http.MethodPut, dpath, tokenAlice, edit, http.StatusForbidden)
		h.wantStatus(http.MethodDelete, dpath, tokenAlice, nil, http.StatusForbidden)
	}
	lockedForOwner("while public")
	h.wantStatus(http.MethodPut, dpath, tokenBob, edit, http.StatusForbidden)
	h.wantStatus(http.MethodPut, tpath, tokenAdmin, name, http.StatusOK)
	h.wantStatus(http.MethodPut, dpath, tokenAdmin, edit, http.StatusOK)
	if got := h.mustDo(http.MethodGet, dpath, tokenAdmin, nil, http.StatusOK); got["public"] != true || got["ownerId"] != "alice" {
		t.Errorf("an admin's edit changed ownership or visibility: %v", got)
	}
	secret, _ := h.registerApp(tokenAlice, clusterID)
	h.wantStatus(http.MethodPut, dpath, tokenAdmin, deploymentOf(secret, clusterID), http.StatusConflict)

	proc := h.mustDo(http.MethodPost, "/api/v1/processes", tokenBob, runOf(deployment, bobConfig), http.StatusCreated)
	h.wantStatus(http.MethodPut, tpath+"/visibility", tokenAdmin, private, http.StatusConflict)
	h.mustDo(http.MethodPut, dpath+"/visibility", tokenAdmin, private, http.StatusOK)
	h.mustDo(http.MethodPut, tpath+"/visibility", tokenAdmin, private, http.StatusOK)
	lockedForOwner("private again, after bob ran it")
	h.wantStatus(http.MethodPost, "/api/v1/processes/"+proc["processId"].(string)+"/launch", tokenBob, nil, http.StatusNotFound)
}

// A user deploys a public template privately, and keeps reading it when it is unpublished.
func TestPrivateDeploymentOfPublicTemplate(t *testing.T) {
	h := newHarness(t)
	clusterID := h.seedCluster("shared")
	template := h.mustDo(http.MethodPost, templatesPath, tokenAlice, map[string]any{"templateName": "app"}, http.StatusCreated)
	tpath := templatesPath + "/" + template["templateId"].(string)
	h.publish(template)
	deployment := h.mustDo(http.MethodPost, deploymentsPath, tokenBob, deploymentOf(template, clusterID), http.StatusCreated)
	h.wantStatus(http.MethodGet, deploymentsPath+"/"+deployment["deploymentId"].(string), tokenAlice, nil, http.StatusNotFound)

	h.mustDo(http.MethodPut, tpath+"/visibility", tokenAdmin, map[string]any{"public": false}, http.StatusOK)
	h.wantStatus(http.MethodGet, tpath, tokenBob, nil, http.StatusOK)
	if !h.lists(templatesPath, tokenBob, "templateId", template["templateId"].(string)) {
		t.Error("bob no longer lists the template he deployed")
	}
	h.wantStatus(http.MethodPut, tpath, tokenAlice, map[string]any{"templateName": "x"}, http.StatusForbidden)
}

// A template a workflow uses is a conflict to delete, not a server fault.
func TestTemplateInWorkflowCannotBeDeleted(t *testing.T) {
	h := newHarness(t)
	template := h.mustDo(http.MethodPost, templatesPath, tokenAlice, map[string]any{"templateName": "app"}, http.StatusCreated)
	h.mustDo(http.MethodPost, "/api/v1/workflow-templates", tokenAlice, map[string]any{"name": "w", "version": "1",
		"steps": []any{map[string]any{"stepName": "s", "applicationTemplateId": template["templateId"]}}}, http.StatusCreated)
	h.wantStatus(http.MethodDelete, templatesPath+"/"+template["templateId"].(string), tokenAlice, nil, http.StatusConflict)
}
