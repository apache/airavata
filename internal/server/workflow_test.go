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
	"strings"
	"testing"
)

// workflowApps holds two application templates chained by a workflow: search writes an
// alignment that fold reads.
type workflowApps struct {
	search, fold                     map[string]any // the application templates as created
	searchDeployment, foldDeployment string
	configID                         string
}

func (h *harness) seedWorkflowApps(token string) workflowApps {
	h.t.Helper()
	search := h.mustDo(http.MethodPost, "/api/v1/application-templates", tokenAdmin, map[string]any{
		"templateName": "search",
		"inputs":       []any{map[string]any{"inputName": "sequence", "inputType": "FILE", "required": true}},
		"outputs":      []any{map[string]any{"outputName": "alignment", "outputType": "FILE"}},
	}, http.StatusCreated)
	fold := h.mustDo(http.MethodPost, "/api/v1/application-templates", tokenAdmin, map[string]any{
		"templateName": "fold",
		"inputs": []any{
			map[string]any{"inputName": "alignments", "inputType": "FILE_LIST", "required": true},
			map[string]any{"inputName": "num_models", "inputType": "INTEGER", "required": true},
		},
		"outputs": []any{map[string]any{"outputName": "model", "outputType": "FILE"}},
	}, http.StatusCreated)

	configID, clusterID := h.seedClusterConfig(token, "workflow-config")
	deploy := func(templateID any) string {
		d := h.mustDo(http.MethodPost, "/api/v1/slurm-deployments", tokenAdmin, map[string]any{
			"templateId": templateID, "slurmRunSection": "run", "slurmClusterId": clusterID,
			"defaultBatchJobConfig": map[string]any{"wallTimeMinutes": 60, "allocation": "DEFAULT"},
		}, http.StatusCreated)
		return d["deploymentId"].(string)
	}
	return workflowApps{
		search: search, fold: fold,
		searchDeployment: deploy(search["templateId"]), foldDeployment: deploy(fold["templateId"]),
		configID: configID,
	}
}

// declID returns the id of the named input or output of an application template.
func declID(app map[string]any, kind, name string) string {
	for _, d := range app[kind].([]any) {
		m := d.(map[string]any)
		if m["inputName"] == name || m["outputName"] == name {
			if id, ok := m["inputId"].(string); ok {
				return id
			}
			return m["outputId"].(string)
		}
	}
	return ""
}

func workflowBody(apps workflowApps, version string) map[string]any {
	return map[string]any{
		"name": "fold-pipeline", "version": version, "description": "search then fold",
		"workflowInputs":  []any{map[string]any{"inputName": "sequence", "inputType": "FILE", "isRequired": true}},
		"workflowOutputs": []any{map[string]any{"outputName": "structure", "outputType": "FILE"}},
		"steps": []any{
			map[string]any{
				"stepName": "search", "applicationTemplateId": apps.search["templateId"],
				"workflowInputMappings": []any{map[string]any{"stepInputName": "sequence", "workflowInputName": "sequence"}},
			},
			map[string]any{
				"stepName": "fold", "applicationTemplateId": apps.fold["templateId"],
				"upstreamStepInputMappings": []any{map[string]any{
					"stepInputName": "alignments", "upstreamStepName": "search", "upstreamOutputName": "alignment",
				}},
				"constantInputMappings":  []any{map[string]any{"stepInputName": "num_models", "constantValue": `{"value":"5"}`}},
				"workflowOutputMappings": []any{map[string]any{"stepOutputName": "model", "workflowOutputName": "structure"}},
			},
		},
	}
}

// steps returns a template response's step ids by name.
func stepIDs(template map[string]any) map[string]string {
	out := map[string]string{}
	for _, s := range template["steps"].([]any) {
		m := s.(map[string]any)
		out[m["stepName"].(string)] = m["id"].(string)
	}
	return out
}

func (h *harness) seedStepProcess(token, deploymentID, configID string, outputMappings []any) string {
	h.t.Helper()
	proc := h.mustDo(http.MethodPost, "/api/v1/processes", token, map[string]any{
		"processType": "BATCH_JOB",
		"batchProcess": map[string]any{
			"deploymentId": deploymentID, "slurmClusterConfigId": configID,
			"batchJobConfig": map[string]any{"wallTimeMinutes": 60, "allocation": "ALLOC"},
			"outputMappings": outputMappings,
		},
	}, http.StatusCreated)
	return proc["processId"].(string)
}

func TestWorkflowTemplateRoundTripsAndIsPrivate(t *testing.T) {
	h := newHarness(t)
	apps := h.seedWorkflowApps(tokenAlice)

	created := h.mustDo(http.MethodPost, "/api/v1/workflow-templates", tokenAlice, workflowBody(apps, "1"), http.StatusCreated)
	path := "/api/v1/workflow-templates/" + created["id"].(string)
	if created["ownerId"] != "alice" || len(created["steps"].([]any)) != 2 {
		t.Fatalf("created = %v", created)
	}

	// Mappings come back with the ids they resolve to and the names they were given.
	ids := stepIDs(created)
	var fold map[string]any
	for _, s := range created["steps"].([]any) {
		if s.(map[string]any)["stepName"] == "fold" {
			fold = s.(map[string]any)
		}
	}
	up := fold["upstreamStepInputMappings"].([]any)[0].(map[string]any)
	if up["upstreamStepId"] != ids["search"] || up["upstreamStepName"] != "search" {
		t.Errorf("upstream mapping = %v, want search by id and name", up)
	}

	// What was read back can be sent back as an update.
	got := h.mustDo(http.MethodGet, path, tokenAlice, nil, http.StatusOK)
	got["description"] = "edited"
	updated := h.mustDo(http.MethodPut, path, tokenAlice, got, http.StatusOK)
	if updated["description"] != "edited" || len(updated["steps"].([]any)) != 2 {
		t.Errorf("updated = %v", updated)
	}

	// Private to alice, readable by an admin.
	if rec := h.do(http.MethodGet, path, tokenBob, nil); rec.Code != http.StatusForbidden {
		t.Errorf("read by bob: status = %d, want 403", rec.Code)
	}
	if got := h.list("/api/v1/workflow-templates", tokenBob); len(got) != 0 {
		t.Errorf("bob lists %d templates, want 0", len(got))
	}
	h.mustDo(http.MethodGet, path, tokenAdmin, nil, http.StatusOK)

	// A version is unique per owner and name; another version is a new template.
	if rec := h.do(http.MethodPost, "/api/v1/workflow-templates", tokenAlice, workflowBody(apps, "1")); rec.Code != http.StatusConflict {
		t.Errorf("duplicate version: status = %d, want 409", rec.Code)
	}
	h.mustDo(http.MethodPost, "/api/v1/workflow-templates", tokenAlice, workflowBody(apps, "2"), http.StatusCreated)
	if got := h.list("/api/v1/workflow-templates", tokenAlice); len(got) != 2 {
		t.Errorf("alice lists %d templates, want 2", len(got))
	}
}

func TestWorkflowTemplateGraphIsChecked(t *testing.T) {
	h := newHarness(t)
	apps := h.seedWorkflowApps(tokenAlice)

	step := func(body map[string]any, name string) map[string]any {
		for _, s := range body["steps"].([]any) {
			if s.(map[string]any)["stepName"] == name {
				return s.(map[string]any)
			}
		}
		return nil
	}
	cases := []struct {
		name    string
		mutate  func(map[string]any)
		field   string
		message string
	}{
		{"cycle", func(b map[string]any) {
			step(b, "search")["upstreamStepInputMappings"] = []any{map[string]any{
				"stepInputName": "sequence", "upstreamStepName": "fold", "upstreamOutputName": "model",
			}}
			step(b, "search")["workflowInputMappings"] = []any{}
		}, "steps", "cycle"},
		{"unknown upstream step", func(b map[string]any) {
			step(b, "fold")["upstreamStepInputMappings"].([]any)[0].(map[string]any)["upstreamStepName"] = "nope"
		}, "steps[1].upstreamStepInputMappings[0].upstreamStepName", "No step"},
		{"input mapped twice", func(b map[string]any) {
			step(b, "fold")["constantInputMappings"] = []any{
				map[string]any{"stepInputName": "num_models", "constantValue": `{"value":"5"}`},
				map[string]any{"stepInputName": "alignments", "constantValue": `{"value":"x"}`},
			}
		}, "steps[1].constantInputMappings[1].stepInputName", "more than once"},
		{"malformed constant", func(b map[string]any) {
			step(b, "fold")["constantInputMappings"].([]any)[0].(map[string]any)["constantValue"] = "5"
		}, "steps[1].constantInputMappings[0].constantValue", "JSON document"},
		{"unmapped workflow output", func(b map[string]any) {
			step(b, "fold")["workflowOutputMappings"] = []any{}
		}, "workflowOutputs[0].outputName", "No step output"},
		{"unknown step input", func(b map[string]any) {
			step(b, "fold")["constantInputMappings"].([]any)[0].(map[string]any)["stepInputName"] = "nope"
		}, "steps[1].constantInputMappings[0].stepInputName", "no input named nope"},
		{"unmapped required input", func(b map[string]any) {
			step(b, "fold")["constantInputMappings"] = []any{}
		}, "steps[1].stepName", "num_models"},
		{"workflow input type mismatch", func(b map[string]any) {
			b["workflowInputs"].([]any)[0].(map[string]any)["inputType"] = "STRING"
		}, "steps[0].workflowInputMappings[0]", "cannot feed"},
		{"unknown application", func(b map[string]any) {
			step(b, "fold")["applicationTemplateId"] = "missing"
		}, "steps[1].applicationTemplateId", "No application template"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := workflowBody(apps, "1")
			tc.mutate(body)
			rec := h.do(http.MethodPost, "/api/v1/workflow-templates", tokenAlice, body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400\n%s", rec.Code, rec.Body.String())
			}
			if got := firstFieldError(t, rec); got != tc.field {
				t.Errorf("field = %q, want %q\n%s", got, tc.field, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tc.message) {
				t.Errorf("body does not mention %q: %s", tc.message, rec.Body.String())
			}
		})
	}

	// FILE feeds FILE_LIST, but nothing feeds a scalar.
	body := workflowBody(apps, "1")
	step(body, "fold")["upstreamStepInputMappings"].([]any)[0].(map[string]any)["stepInputName"] = "num_models"
	step(body, "fold")["constantInputMappings"].([]any)[0].(map[string]any)["stepInputName"] = "alignments"
	if rec := h.do(http.MethodPost, "/api/v1/workflow-templates", tokenAlice, body); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "cannot feed input num_models") {
		t.Errorf("FILE into INTEGER: status = %d\n%s", rec.Code, rec.Body.String())
	}
}

func TestWorkflowRunChecksItsProcesses(t *testing.T) {
	h := newHarness(t)
	apps := h.seedWorkflowApps(tokenAlice)
	template := h.mustDo(http.MethodPost, "/api/v1/workflow-templates", tokenAlice, workflowBody(apps, "1"), http.StatusCreated)
	templatePath := "/api/v1/workflow-templates/" + template["id"].(string)
	ids := stepIDs(template)
	sequenceID := template["workflowInputs"].([]any)[0].(map[string]any)["id"].(string)

	tracked := []any{map[string]any{"templateOutputId": declID(apps.search, "outputs", "alignment"), "value": "TRACK_IN_PLACE"}}
	foldProc := h.seedStepProcess(tokenAlice, apps.foldDeployment, apps.configID, nil)
	runBody := func(searchProc, foldProc string) map[string]any {
		return map[string]any{
			"workflowTemplateId": template["id"],
			"inputs":             []any{map[string]any{"workflowInputId": sequenceID, "value": `{"value":"dp-001"}`}},
			"stepRuns": []any{
				map[string]any{"workflowStepId": ids["search"], "processId": searchProc},
				map[string]any{"workflowStepId": ids["fold"], "processId": foldProc},
			},
		}
	}

	// The alignment fold reads must be tracked by the search process.
	untracked := h.seedStepProcess(tokenAlice, apps.searchDeployment, apps.configID, nil)
	rec := h.do(http.MethodPost, "/api/v1/workflow-runs", tokenAlice, runBody(untracked, foldProc))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "must be tracked") {
		t.Errorf("untracked output: status = %d\n%s", rec.Code, rec.Body.String())
	}

	// Processes must be swapped onto the right steps, and be the caller's.
	searchProc := h.seedStepProcess(tokenAlice, apps.searchDeployment, apps.configID, tracked)
	if rec := h.do(http.MethodPost, "/api/v1/workflow-runs", tokenAlice, runBody(foldProc, searchProc)); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "does not run the application") {
		t.Errorf("processes swapped: status = %d\n%s", rec.Code, rec.Body.String())
	}
	// A login on the deployment's cluster, which a process must use.
	h.mustDo(http.MethodPost, "/api/v1/slurm-cluster-configs/"+apps.configID+"/shares", tokenAlice,
		map[string]any{"principalType": "USER", "principalId": "bob", "permission": "READ"}, http.StatusCreated)
	bobsProc := h.seedStepProcess(tokenBob, apps.foldDeployment, apps.configID, nil)
	if rec := h.do(http.MethodPost, "/api/v1/workflow-runs", tokenAlice, runBody(searchProc, bobsProc)); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "is not yours") {
		t.Errorf("bob's process: status = %d\n%s", rec.Code, rec.Body.String())
	}

	// A required input without a value, and a step without a process.
	incomplete := runBody(searchProc, foldProc)
	incomplete["inputs"] = []any{}
	incomplete["stepRuns"] = incomplete["stepRuns"].([]any)[:1]
	rec = h.do(http.MethodPost, "/api/v1/workflow-runs", tokenAlice, incomplete)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "sequence has no value") ||
		!strings.Contains(rec.Body.String(), "fold has no process") {
		t.Errorf("incomplete run: status = %d\n%s", rec.Code, rec.Body.String())
	}

	// Bob cannot start a run of alice's template.
	if rec := h.do(http.MethodPost, "/api/v1/workflow-runs", tokenBob, runBody(searchProc, foldProc)); rec.Code != http.StatusForbidden {
		t.Errorf("run by bob: status = %d, want 403", rec.Code)
	}

	run := h.mustDo(http.MethodPost, "/api/v1/workflow-runs", tokenAlice, runBody(searchProc, foldProc), http.StatusCreated)
	runPath := "/api/v1/workflow-runs/" + run["id"].(string)
	if run["status"] != "PENDING" || len(run["stepRuns"].([]any)) != 2 {
		t.Fatalf("run = %v", run)
	}
	for _, s := range run["stepRuns"].([]any) {
		if s.(map[string]any)["status"] != "PENDING" {
			t.Errorf("step run = %v, want PENDING", s)
		}
	}
	audits := h.list(runPath+"/audits", tokenAlice)
	if len(audits) != 1 || audits[0]["runStatus"] != "PENDING" {
		t.Errorf("audits = %v, want the run's creation", audits)
	}
	if rec := h.do(http.MethodGet, runPath, tokenBob, nil); rec.Code != http.StatusForbidden {
		t.Errorf("read by bob: status = %d, want 403", rec.Code)
	}
	if got := h.list("/api/v1/workflow-runs?workflowTemplateId="+template["id"].(string), tokenAlice); len(got) != 1 {
		t.Errorf("alice lists %d runs of the template, want 1", len(got))
	}

	// A process carries out one step of one run.
	if rec := h.do(http.MethodPost, "/api/v1/workflow-runs", tokenAlice, runBody(searchProc, foldProc)); rec.Code != http.StatusConflict {
		t.Errorf("processes reused: status = %d, want 409", rec.Code)
	}

	// A template with runs is frozen, and its processes cannot be deleted.
	if rec := h.do(http.MethodPut, templatePath, tokenAlice, workflowBody(apps, "1")); rec.Code != http.StatusConflict {
		t.Errorf("update with runs: status = %d, want 409", rec.Code)
	}
	if rec := h.do(http.MethodDelete, templatePath, tokenAlice, nil); rec.Code != http.StatusConflict {
		t.Errorf("delete with runs: status = %d, want 409", rec.Code)
	}

	// Deleting the run keeps its processes and frees the template.
	h.mustDo(http.MethodDelete, runPath, tokenAlice, nil, http.StatusNoContent)
	h.mustDo(http.MethodGet, "/api/v1/processes/"+searchProc, tokenAlice, nil, http.StatusOK)
	h.mustDo(http.MethodDelete, templatePath, tokenAlice, nil, http.StatusNoContent)
	h.mustDo(http.MethodGet, templatePath, tokenAlice, nil, http.StatusNotFound)
}
