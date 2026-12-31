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

package server

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func planNotebook(t *testing.T, h *harness) string {
	t.Helper()
	out := h.mustCall("plan_notebook", map[string]any{"resources": map[string]any{"wall_time_minutes": 90}})
	handle, _ := out["proposal_handle"].(string)
	if handle == "" || !strings.Contains(out["next"].(string), "launch_notebook") {
		t.Fatalf("plan_notebook returned %v", out)
	}
	return handle
}

func (h *harness) mustFail(name string, args map[string]any, want string) {
	h.t.Helper()
	res, err := h.call(name, args)
	if err != nil {
		h.t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(text(res), want) {
		h.t.Errorf("%s returned %q, want an error mentioning %q", name, text(res), want)
	}
}

func TestLaunchNotebook(t *testing.T) {
	h := newHarness(t, writePolicy(), accept(map[string]any{"wall_time_minutes": 120}))
	handle := planNotebook(t, h)
	h.mustFail("launch_process", map[string]any{"proposal_handle": handle}, "unknown or expired")

	out := h.mustCall("launch_notebook", map[string]any{"proposal_handle": handle})
	if url, _ := out["open_url"].(string); out["process_id"] != processID || !strings.HasSuffix(url, "/dashboard/notebooks/?process="+processID) {
		t.Errorf("launch returned %v", out)
	}
	body := h.api.lastNotebook
	if body["deploymentId"] != notebookDeploymentID || body["slurmClusterConfigId"] != configID {
		t.Errorf("launch request = %v", body)
	}
	if wt := body["batchJobConfig"].(map[string]any)["wallTimeMinutes"]; wt != 120.0 {
		t.Errorf("walltime = %v, want the confirmed 120", wt)
	}
	h.mustFail("launch_notebook", map[string]any{"proposal_handle": handle}, "already carried out")
	if h.api.notebooks != 1 || h.api.creates != 0 {
		t.Errorf("notebooks=%d creates=%d, want 1 and 0", h.api.notebooks, h.api.creates)
	}
}

func TestLaunchNotebookFailures(t *testing.T) {
	h := newHarness(t, writePolicy(), accept(nil))

	// A clear refusal created nothing, so the same handle works again.
	h.api.notebookStatus = 400
	args := map[string]any{"proposal_handle": planNotebook(t, h)}
	h.mustFail("launch_notebook", args, "refused")
	h.api.notebookStatus = 0
	h.mustCall("launch_notebook", args)

	// A server error may have left a session running, so the handle is spent.
	h.api.notebookStatus = 502
	args = map[string]any{"proposal_handle": planNotebook(t, h)}
	h.mustFail("launch_notebook", args, "may have started")
	h.mustFail("launch_notebook", args, "already carried out")

	h.api.notebookStatus, h.api.notebookState = 0, "FAILED"
	h.mustFail("launch_notebook", map[string]any{"proposal_handle": planNotebook(t, h)}, "failed to launch: the log")
}

func TestPlanRunRefusesNotebooks(t *testing.T) {
	h := newHarness(t, writePolicy(), nil)
	h.mustFail("plan_run", map[string]any{"application_id": notebookTemplateID}, "use plan_notebook")
	h.mustFail("plan_notebook", map[string]any{"deployment_id": deploymentID}, "not a notebook deployment")
}

func TestNotebookPlanKeepsLocalCaps(t *testing.T) {
	pol := writePolicy()
	pol.File.Limits.MaxWalltimeMinutes = 30
	newHarness(t, pol, nil).mustFail("plan_notebook", map[string]any{}, "local cap")
}

func TestNotebookSessionStatus(t *testing.T) {
	h := newHarness(t, writePolicy(), nil)
	args := map[string]any{"process_id": processID}
	if out := h.mustCall("get_notebook_session", args); out["linked"] != false || out["open_url"] == nil {
		t.Errorf("starting session = %v", out)
	}

	h.api.linked = true
	res, err := h.call("get_notebook_session", args)
	if err != nil || res.IsError {
		t.Fatalf("%v %s", err, text(res))
	}
	if !strings.Contains(text(res), `"linked":true`) || strings.Contains(text(res), jupyterToken) {
		t.Errorf("linked session = %s", text(res))
	}

	h.api.notebookState = "FAILED"
	if out := h.mustCall("get_notebook_session", args); out["linked"] != false || out["open_url"] != nil {
		t.Errorf("ended session = %v", out)
	}
}

func TestCancelProcess(t *testing.T) {
	action, asked := "decline", ""
	h := newHarness(t, writePolicy(), func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		asked = req.Params.Message
		return &mcp.ElicitResult{Action: action}, nil
	})
	args := map[string]any{"process_id": processID}
	h.mustFail("cancel_process", args, "declined")
	if h.api.cancels != 0 {
		t.Error("a declined cancellation was sent")
	}
	for _, want := range []string{"Stop notebook session " + processID, "expanse", "4242", "unsaved work"} {
		if !strings.Contains(asked, want) {
			t.Errorf("confirmation %q does not mention %q", asked, want)
		}
	}

	action = "accept"
	if out := h.mustCall("cancel_process", args); out["process_id"] != processID || h.api.cancels != 1 {
		t.Errorf("cancel = %v after %d requests", out, h.api.cancels)
	}

	h.api.notebookState = "COMPLETED"
	h.mustFail("cancel_process", args, "nothing to cancel")
	if h.api.cancels != 1 {
		t.Error("a finished run was cancelled")
	}
}
