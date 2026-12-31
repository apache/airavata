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
	"encoding/json"
	"net/http"
	"testing"
	"time"

	procmodel "github.com/apache/airavata/api/process/model"
	trainingmodel "github.com/apache/airavata/extensions/training/model"
)

// seedTrainingDeployment deploys the seeded bash runner template on a cluster alice
// holds a config for, and returns the deployment and config ids.
func (h *harness) seedTrainingDeployment() (deploymentID, configID string) {
	h.t.Helper()
	configID, clusterID := h.seedClusterConfig(tokenAlice, "gpu-cluster")
	deployment := h.mustDo(http.MethodPost, "/api/v1/slurm-deployments", tokenAdmin, map[string]any{
		"templateId":            trainingmodel.DefaultTemplateID,
		"slurmRunSection":       "{{ inputs.run_command[0] }}",
		"slurmClusterId":        clusterID,
		"defaultBatchJobConfig": map[string]any{"wallTimeMinutes": 60, "allocation": "DEFAULT"},
	}, http.StatusCreated)
	h.publish(deployment)
	return deployment["deploymentId"].(string), configID
}

func trainingBody(deploymentID, configID string) map[string]any {
	return map[string]any{
		"name":                 "llama-ft",
		"runCommand":           "torchrun --nproc_per_node=4 train.py \\\n  --epochs 3",
		"deploymentId":         deploymentID,
		"slurmClusterConfigId": configID,
		"batchJobConfig": map[string]any{
			"wallTimeMinutes": 120, "allocation": "ALLOC", "nodes": 2, "gpusPerNode": 4,
		},
	}
}

func TestTrainingTemplateIsSeeded(t *testing.T) {
	h := newHarness(t)
	got := h.mustDo(http.MethodGet, "/api/v1/training-runs/template", tokenAlice, nil, http.StatusOK)
	if got["templateId"] != trainingmodel.DefaultTemplateID {
		t.Errorf("templateId = %v, want %s", got["templateId"], trainingmodel.DefaultTemplateID)
	}
	tmpl := h.mustDo(http.MethodGet, "/api/v1/application-templates/"+trainingmodel.DefaultTemplateID, tokenAlice, nil, http.StatusOK)
	inputs, _ := tmpl["inputs"].([]any)
	if len(inputs) != 1 || inputs[0].(map[string]any)["inputName"] != trainingmodel.RunCommandInput {
		t.Errorf("seeded template inputs = %v, want one %s input", tmpl["inputs"], trainingmodel.RunCommandInput)
	}
}

// A training run submits its command as the run_command input of a process, and a
// retry of a failed attempt submits a second process cloned from the first.
func TestTrainingRunRetrySubmitsANewProcess(t *testing.T) {
	h := newHarness(t)
	deploymentID, configID := h.seedTrainingDeployment()

	run := h.mustDo(http.MethodPost, "/api/v1/training-runs", tokenAlice, trainingBody(deploymentID, configID), http.StatusCreated)
	runPath := "/api/v1/training-runs/" + run["trainingRunId"].(string)
	attempts := run["attempts"].([]any)
	if len(attempts) != 1 {
		t.Fatalf("attempts = %d, want 1", len(attempts))
	}
	if run["nodes"] != float64(2) || run["gpusPerNode"] != float64(4) {
		t.Errorf("topology = %v×%v, want 2×4", run["nodes"], run["gpusPerNode"])
	}
	first := attempts[0].(map[string]any)["processId"].(string)

	// The process carries the command as the template's input.
	proc := h.mustDo(http.MethodGet, "/api/v1/processes/"+first, tokenAlice, nil, http.StatusOK)
	mappings := proc["batchProcess"].(map[string]any)["inputMappings"].([]any)
	var value struct{ Value string }
	if err := json.Unmarshal([]byte(mappings[0].(map[string]any)["value"].(string)), &value); err != nil {
		t.Fatalf("decode mapping: %v", err)
	}
	if value.Value != "torchrun --nproc_per_node=4 train.py \\\n  --epochs 3" {
		t.Errorf("run_command mapping = %q", value.Value)
	}

	// Only a failed attempt is retried.
	if run["status"] != string(procmodel.ProcessStatusTypeFailed) {
		h.mustDo(http.MethodPost, "/api/v1/processes/"+first+"/statuses", tokenAdmin,
			map[string]any{"status": "FAILED", "log": "NCCL timeout"}, http.StatusCreated)
	}
	if rec := h.do(http.MethodPost, runPath+"/retry", tokenBob, nil); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("retry by another user: status = %d, want 403", rec.Code)
	}
	retried := h.mustDo(http.MethodPost, runPath+"/retry", tokenAlice, nil, http.StatusAccepted)
	attempts = retried["attempts"].([]any)
	if len(attempts) != 2 {
		t.Fatalf("after retry, attempts = %d, want 2", len(attempts))
	}
	second := attempts[1].(map[string]any)
	if second["processId"] == first || second["attempt"] != float64(2) {
		t.Errorf("second attempt = %v, want a new process numbered 2", second)
	}
	clone := h.mustDo(http.MethodGet, "/api/v1/processes/"+second["processId"].(string), tokenAlice, nil, http.StatusOK)
	cfg := clone["batchProcess"].(map[string]any)["batchJobConfig"].(map[string]any)
	if cfg["gpusPerNode"] != float64(4) || cfg["allocation"] != "ALLOC" {
		t.Errorf("cloned resources = %v, want the first attempt's", cfg)
	}

	// Others cannot read the run; its metrics are empty while nothing runs.
	if rec := h.do(http.MethodGet, runPath, tokenBob, nil); rec.Code != http.StatusForbidden {
		t.Errorf("read by another user: status = %d, want 403", rec.Code)
	}
	metrics := h.mustDo(http.MethodGet, runPath+"/gpu-metrics?attempt=1", tokenAlice, nil, http.StatusOK)
	if metrics["live"] != false || metrics["source"] != "mock" {
		t.Errorf("metrics of a job not running = %v", metrics)
	}

	// Once the retried job runs, every GPU it asked for reports.
	secondID := second["processId"].(string)
	running, now := procmodel.ProcessStatusTypeRunning, time.Now().UnixMilli()
	if err := h.db.Create(&procmodel.ProcessStatus{ProcessID: &secondID, Status: &running, Timestamp: &now}).Error; err != nil {
		t.Fatalf("record running: %v", err)
	}
	metrics = h.mustDo(http.MethodGet, runPath+"/gpu-metrics", tokenAlice, nil, http.StatusOK)
	nodes, _ := metrics["nodes"].([]any)
	if metrics["live"] != true || len(nodes) != 2 || len(nodes[0].(map[string]any)["gpus"].([]any)) != 4 {
		t.Errorf("metrics of the running job = live %v, %d nodes", metrics["live"], len(nodes))
	}
	if got := h.mustDo(http.MethodGet, runPath, tokenAlice, nil, http.StatusOK); got["retryable"] != false {
		t.Errorf("a running run is retryable")
	}
	if rec := h.do(http.MethodPost, runPath+"/retry", tokenAlice, nil); rec.Code != http.StatusConflict {
		t.Errorf("retry of a running run: status = %d, want 409", rec.Code)
	}
	if rec := h.do(http.MethodPost, runPath+"/continue", tokenAlice, nil); rec.Code != http.StatusConflict {
		t.Errorf("continue of a running run: status = %d, want 409", rec.Code)
	}

	// Once it completes, the run continues with a third process; a completed run is not
	// retried.
	completed, later := procmodel.ProcessStatusTypeCompleted, now+1
	if err := h.db.Create(&procmodel.ProcessStatus{ProcessID: &secondID, Status: &completed, Timestamp: &later}).Error; err != nil {
		t.Fatalf("record completed: %v", err)
	}
	done := h.mustDo(http.MethodGet, runPath, tokenAlice, nil, http.StatusOK)
	if done["continuable"] != true || done["retryable"] != false {
		t.Errorf("completed run: continuable %v, retryable %v, want true, false", done["continuable"], done["retryable"])
	}
	if rec := h.do(http.MethodPost, runPath+"/retry", tokenAlice, nil); rec.Code != http.StatusConflict {
		t.Errorf("retry of a completed run: status = %d, want 409", rec.Code)
	}
	if rec := h.do(http.MethodPost, runPath+"/continue", tokenBob, nil); rec.Code != http.StatusForbidden {
		t.Errorf("continue by another user: status = %d, want 403", rec.Code)
	}
	continued := h.mustDo(http.MethodPost, runPath+"/continue", tokenAlice, nil, http.StatusAccepted)
	if attempts := continued["attempts"].([]any); len(attempts) != 3 || attempts[2].(map[string]any)["processId"] == secondID {
		t.Errorf("after continue, attempts = %v, want a third, new process", attempts)
	}
}

// Editing a run's command changes what the next attempt submits; the attempts already
// submitted keep the command they ran.
func TestTrainingRunEditCommand(t *testing.T) {
	h := newHarness(t)
	deploymentID, configID := h.seedTrainingDeployment()
	run := h.mustDo(http.MethodPost, "/api/v1/training-runs", tokenAlice, trainingBody(deploymentID, configID), http.StatusCreated)
	runPath := "/api/v1/training-runs/" + run["trainingRunId"].(string)
	first := run["attempts"].([]any)[0].(map[string]any)
	original := "torchrun --nproc_per_node=4 train.py \\\n  --epochs 3"
	if first["runCommand"] != original {
		t.Errorf("attempt 1 runCommand = %v, want the submitted command", first["runCommand"])
	}

	edited := "torchrun --nproc_per_node=4 train.py --epochs 5 --resume"
	if rec := h.do(http.MethodPatch, runPath, tokenBob, map[string]any{"runCommand": edited}); rec.Code != http.StatusForbidden {
		t.Errorf("edit by another user: status = %d, want 403", rec.Code)
	}
	if rec := h.do(http.MethodPatch, runPath, tokenAlice, map[string]any{"runCommand": "  "}); rec.Code != http.StatusBadRequest {
		t.Errorf("blank command: status = %d, want 400", rec.Code)
	}
	got := h.mustDo(http.MethodPatch, runPath, tokenAlice, map[string]any{"runCommand": edited}, http.StatusOK)
	if got["runCommand"] != edited {
		t.Errorf("runCommand after edit = %v", got["runCommand"])
	}
	if a := got["attempts"].([]any)[0].(map[string]any); a["runCommand"] != original {
		t.Errorf("attempt 1 runCommand after edit = %v, want unchanged", a["runCommand"])
	}

	if got["status"] != string(procmodel.ProcessStatusTypeFailed) {
		h.mustDo(http.MethodPost, "/api/v1/processes/"+first["processId"].(string)+"/statuses", tokenAdmin,
			map[string]any{"status": "FAILED", "log": "OOM"}, http.StatusCreated)
	}
	retried := h.mustDo(http.MethodPost, runPath+"/retry", tokenAlice, nil, http.StatusAccepted)
	second := retried["attempts"].([]any)[1].(map[string]any)
	if second["runCommand"] != edited {
		t.Errorf("attempt 2 runCommand = %v, want the edited command", second["runCommand"])
	}
}

// A retry may change the resources, work root and command of the attempt it clones;
// what it leaves out is cloned as before.
func TestTrainingRunRetryWithChanges(t *testing.T) {
	h := newHarness(t)
	deploymentID, configID := h.seedTrainingDeployment()
	run := h.mustDo(http.MethodPost, "/api/v1/training-runs", tokenAlice, trainingBody(deploymentID, configID), http.StatusCreated)
	runPath := "/api/v1/training-runs/" + run["trainingRunId"].(string)
	first := run["attempts"].([]any)[0].(map[string]any)["processId"].(string)
	if run["status"] != string(procmodel.ProcessStatusTypeFailed) {
		h.mustDo(http.MethodPost, "/api/v1/processes/"+first+"/statuses", tokenAdmin,
			map[string]any{"status": "FAILED", "log": "OOM"}, http.StatusCreated)
	}

	if rec := h.do(http.MethodPost, runPath+"/retry", tokenAlice, map[string]any{"runCommand": " "}); rec.Code != http.StatusBadRequest {
		t.Errorf("retry with a blank command: status = %d, want 400", rec.Code)
	}
	changed := "python train.py --batch-size 8"
	retried := h.mustDo(http.MethodPost, runPath+"/retry", tokenAlice, map[string]any{
		"baseWorkDir":    "/scratch/jdoe/runs",
		"runCommand":     changed,
		"batchJobConfig": map[string]any{"wallTimeMinutes": 240, "allocation": "ALLOC2", "nodes": 1, "gpusPerNode": 8},
	}, http.StatusAccepted)
	if retried["runCommand"] != changed || retried["nodes"] != float64(1) || retried["gpusPerNode"] != float64(8) {
		t.Errorf("after retry with changes: command %v, topology %v×%v", retried["runCommand"], retried["nodes"], retried["gpusPerNode"])
	}
	second := retried["attempts"].([]any)[1].(map[string]any)
	if second["runCommand"] != changed {
		t.Errorf("attempt 2 runCommand = %v, want %q", second["runCommand"], changed)
	}
	clone := h.mustDo(http.MethodGet, "/api/v1/processes/"+second["processId"].(string), tokenAlice, nil, http.StatusOK)
	bp := clone["batchProcess"].(map[string]any)
	cfg := bp["batchJobConfig"].(map[string]any)
	if cfg["allocation"] != "ALLOC2" || cfg["wallTimeMinutes"] != float64(240) {
		t.Errorf("attempt 2 resources = %v, want the changed ones", cfg)
	}
	if bp["baseWorkDir"] != "/scratch/jdoe/runs" || bp["slurmClusterConfigId"] != configID {
		t.Errorf("attempt 2 work root %v, config %v; want the changed root and the same config", bp["baseWorkDir"], bp["slurmClusterConfigId"])
	}
}

// A deployment of some other template is not a training deployment.
func TestTrainingRunRequiresATrainingDeployment(t *testing.T) {
	h := newHarness(t)
	configID, clusterID := h.seedClusterConfig(tokenAlice, "other")
	tmpl := h.mustDo(http.MethodPost, "/api/v1/application-templates", tokenAdmin,
		map[string]any{"templateName": "other"}, http.StatusCreated)
	h.publish(tmpl)
	deployment := h.mustDo(http.MethodPost, "/api/v1/slurm-deployments", tokenAdmin, map[string]any{
		"templateId": tmpl["templateId"], "slurmRunSection": "run", "slurmClusterId": clusterID,
		"defaultBatchJobConfig": map[string]any{"wallTimeMinutes": 60, "allocation": "DEFAULT"},
	}, http.StatusCreated)
	h.publish(deployment)
	rec := h.do(http.MethodPost, "/api/v1/training-runs", tokenAlice, trainingBody(deployment["deploymentId"].(string), configID))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	body := trainingBody(deployment["deploymentId"].(string), configID)
	body["runCommand"] = "  "
	if rec := h.do(http.MethodPost, "/api/v1/training-runs", tokenAlice, body); rec.Code != http.StatusBadRequest || firstFieldError(t, rec) != "runCommand" {
		t.Errorf("blank command: status = %d: %s", rec.Code, rec.Body.String())
	}
}

// Cancelling a run cancels its latest attempt's process. The harness has no workflow
// backend, so stopping the job fails here, but the attempt is already flagged and
// CANCELLING; once it is CANCELLED the run can be cancelled no more.
func TestTrainingRunCancelCancelsTheLatestAttempt(t *testing.T) {
	h := newHarness(t)
	deploymentID, configID := h.seedTrainingDeployment()

	run := h.mustDo(http.MethodPost, "/api/v1/training-runs", tokenAlice, trainingBody(deploymentID, configID), http.StatusCreated)
	runPath := "/api/v1/training-runs/" + run["trainingRunId"].(string)
	processID := run["attempts"].([]any)[0].(map[string]any)["processId"].(string)
	if run["cancellable"] != true {
		t.Errorf("a run whose attempt has not finished is not cancellable")
	}

	if rec := h.do(http.MethodPost, runPath+"/cancel", tokenBob, nil); rec.Code != http.StatusForbidden {
		t.Errorf("cancel by another user: status = %d, want 403", rec.Code)
	}
	if rec := h.do(http.MethodPost, "/api/v1/training-runs/no-such-run/cancel", tokenAlice, nil); rec.Code != http.StatusNotFound {
		t.Errorf("cancel unknown run: status = %d, want 404", rec.Code)
	}

	h.do(http.MethodPost, runPath+"/cancel", tokenAlice, nil)
	proc := h.mustDo(http.MethodGet, "/api/v1/processes/"+processID, tokenAlice, nil, http.StatusOK)
	if proc["cancelRequestedAt"] == nil {
		t.Errorf("attempt process cancelRequestedAt = nil, want it set")
	}
	got := h.mustDo(http.MethodGet, runPath, tokenAlice, nil, http.StatusOK)
	if got["status"] != "CANCELLING" || got["cancellable"] != true || got["retryable"] != false {
		t.Errorf("cancelling run: status %v, cancellable %v, retryable %v", got["status"], got["cancellable"], got["retryable"])
	}

	cancelled, now := procmodel.ProcessStatusTypeCancelled, time.Now().UnixMilli()
	if err := h.db.Create(&procmodel.ProcessStatus{ProcessID: &processID, Status: &cancelled, Timestamp: &now}).Error; err != nil {
		t.Fatalf("record cancelled: %v", err)
	}
	if got := h.mustDo(http.MethodGet, runPath, tokenAlice, nil, http.StatusOK); got["cancellable"] != false {
		t.Errorf("a cancelled run is cancellable")
	}
	if rec := h.do(http.MethodPost, runPath+"/cancel", tokenAlice, nil); rec.Code != http.StatusConflict {
		t.Errorf("cancel of a cancelled run: status = %d, want 409", rec.Code)
	}

	// A cancelled run is retried as a new process; the cancelled one stays cancelled.
	if got := h.mustDo(http.MethodGet, runPath, tokenAlice, nil, http.StatusOK); got["retryable"] != true {
		t.Errorf("a cancelled run is not retryable")
	}
	retried := h.mustDo(http.MethodPost, runPath+"/retry", tokenAlice, nil, http.StatusAccepted)
	attempts := retried["attempts"].([]any)
	if len(attempts) != 2 || attempts[1].(map[string]any)["processId"] == processID {
		t.Fatalf("after retry, attempts = %v, want a second, new process", attempts)
	}
	if attempts[0].(map[string]any)["status"] != "CANCELLED" {
		t.Errorf("cancelled attempt status after retry = %v, want CANCELLED", attempts[0].(map[string]any)["status"])
	}
}

// Logs are read from the cluster, which the harness has none of, so this covers what is
// decided before a connection is opened: who may read, which logs exist, and that an
// attempt with no job yet has none.
func TestTrainingRunLogsBeforeTheCluster(t *testing.T) {
	h := newHarness(t)
	deploymentID, configID := h.seedTrainingDeployment()
	run := h.mustDo(http.MethodPost, "/api/v1/training-runs", tokenAlice, trainingBody(deploymentID, configID), http.StatusCreated)
	runPath := "/api/v1/training-runs/" + run["trainingRunId"].(string)

	for _, path := range []string{runPath + "/logs/stdout", runPath + "/logs/stderr/download"} {
		if rec := h.do(http.MethodGet, path, tokenAlice, nil); rec.Code != http.StatusConflict {
			t.Errorf("GET %s with no job yet: status = %d, want 409", path, rec.Code)
		}
		if rec := h.do(http.MethodGet, path, tokenBob, nil); rec.Code != http.StatusForbidden {
			t.Errorf("GET %s as another user: status = %d, want 403", path, rec.Code)
		}
		if rec := h.do(http.MethodGet, path, "", nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s anonymously: status = %d, want 401", path, rec.Code)
		}
	}
	for path, want := range map[string]int{
		runPath + "/logs/syslog":                    http.StatusNotFound,
		runPath + "/logs/stdout?attempt=9":          http.StatusNotFound,
		runPath + "/logs/stdout?attempt=0":          http.StatusBadRequest,
		runPath + "/logs/stdout?offset=-5":          http.StatusBadRequest,
		runPath + "/logs/stdout?limit=lots":         http.StatusBadRequest,
		"/api/v1/training-runs/no-such/logs/stdout": http.StatusNotFound,
	} {
		if rec := h.do(http.MethodGet, path, tokenAlice, nil); rec.Code != want {
			t.Errorf("GET %s: status = %d, want %d", path, rec.Code, want)
		}
	}
}
