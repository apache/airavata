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
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/apache/airavata/extensions/linkspan"
	trainingmodel "github.com/apache/airavata/extensions/training/model"
)

// notebookRunSection is what an administrator deploys the notebook template with: it
// sources the staged link config and runs Linkspan with a Jupyter workflow.
const notebookRunSection = `. ./link_config || exit 1
cat > workflow.yaml <<EOF
tasks:
  - on: start
    steps:
      - name: Jupyter
        action: jupyter.sessions.start
        params:
          root_dir: {{ work_dir }}
          addr: 127.0.0.1:${CS_JUPYTER_PORT}
EOF
"$HOME/.cybershuttle/bin/linkspan" --port "$CS_CONTROL_PORT" --workflow workflow.yaml \
  --tunnel-enable --tunnel-mode=link --tunnel-link-args="--url $CS_LINK_URL"`

func (h *harness) seedNotebookDeployment() (deploymentID, configID string) {
	h.t.Helper()
	configID, clusterID := h.seedClusterConfig(tokenAlice, "notebook-cluster")
	deployment := h.mustDo(http.MethodPost, "/api/v1/slurm-deployments", tokenAdmin, map[string]any{
		"templateId":            linkspan.DefaultNotebookTemplateID,
		"slurmRunSection":       notebookRunSection,
		"slurmClusterId":        clusterID,
		"defaultBatchJobConfig": map[string]any{"wallTimeMinutes": 60, "allocation": "DEFAULT"},
	}, http.StatusCreated)
	h.publish(deployment)
	return deployment["deploymentId"].(string), configID
}

func TestNotebookTemplateIsSeeded(t *testing.T) {
	h := newHarness(t)
	got := h.mustDo(http.MethodGet, "/api/v1/notebooks/template", tokenAlice, nil, http.StatusOK)
	if got["templateId"] != linkspan.DefaultNotebookTemplateID {
		t.Errorf("templateId = %v, want %s", got["templateId"], linkspan.DefaultNotebookTemplateID)
	}
	tmpl := h.mustDo(http.MethodGet, "/api/v1/application-templates/"+linkspan.DefaultNotebookTemplateID, tokenAlice, nil, http.StatusOK)
	inputs, _ := tmpl["inputs"].([]any)
	if len(inputs) != 1 {
		t.Fatalf("seeded template inputs = %v, want one", tmpl["inputs"])
	}
	in := inputs[0].(map[string]any)
	if in["inputName"] != linkspan.LinkConfigInput || in["inputType"] != "FILE" {
		t.Errorf("seeded input = %v, want a FILE named %s", in, linkspan.LinkConfigInput)
	}
	outputs, _ := tmpl["outputs"].([]any)
	names := map[string]any{}
	for _, o := range outputs {
		out := o.(map[string]any)
		names[out["outputName"].(string)] = out["outputType"]
	}
	if len(names) != 2 || names[linkspan.StdoutOutput] != "FILE" || names[linkspan.StderrOutput] != "FILE" {
		t.Errorf("seeded outputs = %v, want FILE outputs %s and %s", tmpl["outputs"], linkspan.StdoutOutput, linkspan.StderrOutput)
	}
}

// Launching a notebook session creates a process whose link_config input is a data
// product on the caller's Airavata storage holding the link secrets issued to that
// process, readable only by the server.
func TestNotebookLaunchUploadsLinkConfig(t *testing.T) {
	h := newHarness(t)
	deploymentID, configID := h.seedNotebookDeployment()

	launched := h.mustDo(http.MethodPost, "/api/v1/notebooks", tokenAlice, map[string]any{
		"deploymentId":         deploymentID,
		"slurmClusterConfigId": configID,
		"batchJobConfig":       map[string]any{"wallTimeMinutes": 120, "allocation": "ALLOC"},
	}, http.StatusAccepted)
	processID, _ := launched["processId"].(string)
	if processID == "" {
		t.Fatalf("launch response = %v, want a processId", launched)
	}

	proc := h.mustDo(http.MethodGet, "/api/v1/processes/"+processID, tokenAlice, nil, http.StatusOK)
	mappings := proc["batchProcess"].(map[string]any)["inputMappings"].([]any)
	if len(mappings) != 1 {
		t.Fatalf("input mappings = %v, want the link config", mappings)
	}
	productID := mappings[0].(map[string]any)["value"].(string)

	// stdout.txt and stderr.txt are tracked in place: launching registered a product at
	// each in the work directory.
	outputs := proc["batchProcess"].(map[string]any)["outputMappings"].([]any)
	if len(outputs) != 2 {
		t.Fatalf("output mappings = %v, want stdout.txt and stderr.txt", outputs)
	}
	for _, o := range outputs {
		value, _ := o.(map[string]any)["value"].(string)
		if value == "" || value == "TRACK_IN_PLACE" {
			t.Errorf("output mapping = %v, want it pointing at a registered product", o)
			continue
		}
		out := h.mustDo(http.MethodGet, "/api/v1/data-products/"+value, tokenAlice, nil, http.StatusOK)
		if path, _ := out["path"].(string); !strings.HasSuffix(path, "/"+linkspan.StdoutOutput) && !strings.HasSuffix(path, "/"+linkspan.StderrOutput) {
			t.Errorf("output product path = %v, want the work directory's stdout.txt or stderr.txt", out["path"])
		}
	}

	product := h.mustDo(http.MethodGet, "/api/v1/data-products/"+productID, tokenAlice, nil, http.StatusOK)
	if product["dataStorageType"] != "AIRAVATA" || product["provisionStatus"] != "PROVISIONED" {
		t.Errorf("link config product = %v, want a provisioned AIRAVATA product", product)
	}

	rec := h.download(productID, tokenAlice)
	if rec.Code != http.StatusOK {
		t.Fatalf("download link config: status = %d: %s", rec.Code, rec.Body.String())
	}
	env := parseExports(t, rec.Body.String())
	for _, name := range []string{"CS_LINK_URL", "CS_CONTROL_PORT", "CS_JUPYTER_PORT", "LINKSPAN_LINK_TOKEN", "JUPYTER_TOKEN"} {
		if env[name] == "" {
			t.Errorf("link config is missing %s:\n%s", name, rec.Body.String())
		}
	}
	if want := "wss://airavata.example.org/api/v1/processes/" + processID + "/link"; env["CS_LINK_URL"] != want {
		t.Errorf("CS_LINK_URL = %q, want %q", env["CS_LINK_URL"], want)
	}
	if !h.svcs.Link.Authenticate(context.Background(), processID, env["LINKSPAN_LINK_TOKEN"]) {
		t.Errorf("the uploaded link token does not open process %s's link", processID)
	}

	// The file at rest is the server's alone.
	storage, err := h.svcs.AiravataDataStorage.Get(context.Background(), product["ownerId"].(string))
	if err != nil {
		t.Fatalf("alice's storage: %v", err)
	}
	full, err := storage.Resolve(product["path"].(string))
	if err != nil {
		t.Fatalf("resolve link config: %v", err)
	}
	if info, err := os.Stat(full); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("link config on disk: %v, mode %v, want 0600", err, info.Mode().Perm())
	}

	// The owner gets the Jupyter token the job was handed; nobody else does.
	access := h.mustDo(http.MethodGet, "/api/v1/processes/"+processID+"/jupyter-server", tokenAlice, nil, http.StatusOK)
	if access["token"] != env["JUPYTER_TOKEN"] {
		t.Errorf("jupyter-server token = %v, want the uploaded JUPYTER_TOKEN", access["token"])
	}
	if code := h.status(http.MethodGet, "/api/v1/processes/"+processID+"/jupyter-server", tokenBob, nil); code != http.StatusForbidden {
		t.Errorf("jupyter-server for another user: status = %d, want 403", code)
	}
}

func TestNotebookLaunchRefusesOtherTemplates(t *testing.T) {
	h := newHarness(t)
	configID, clusterID := h.seedClusterConfig(tokenAlice, "bash-cluster")
	deployment := h.mustDo(http.MethodPost, "/api/v1/slurm-deployments", tokenAdmin, map[string]any{
		"templateId":            trainingmodel.DefaultTemplateID,
		"slurmRunSection":       "{{ inputs.run_command[0] }}",
		"slurmClusterId":        clusterID,
		"defaultBatchJobConfig": map[string]any{"wallTimeMinutes": 60, "allocation": "DEFAULT"},
	}, http.StatusCreated)
	h.publish(deployment)
	code := h.status(http.MethodPost, "/api/v1/notebooks", tokenAlice, map[string]any{
		"deploymentId":         deployment["deploymentId"],
		"slurmClusterConfigId": configID,
		"batchJobConfig":       map[string]any{"wallTimeMinutes": 60, "allocation": "ALLOC"},
	})
	if code != http.StatusBadRequest {
		t.Errorf("launch on a bash runner deployment: status = %d, want 400", code)
	}
}

// parseExports reads the export lines of a link config, unquoting single-quoted values.
func parseExports(t *testing.T, body string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, line := range strings.Split(body, "\n") {
		rest, ok := strings.CutPrefix(line, "export ")
		if !ok {
			continue
		}
		name, value, _ := strings.Cut(rest, "=")
		out[name] = strings.ReplaceAll(strings.Trim(value, "'"), `'\''`, "'")
	}
	return out
}
