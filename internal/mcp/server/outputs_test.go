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

import "testing"

const (
	stdoutID  = "c0000000-0000-0000-0000-000000000001"
	resultsID = "c0000000-0000-0000-0000-000000000002"
	partsID   = "c0000000-0000-0000-0000-000000000003"

	trackedProductID = "d0000000-0000-0000-0000-000000000001"
	chosenProductID  = "d0000000-0000-0000-0000-000000000002"
	removedProductID = "d0000000-0000-0000-0000-000000000003"
)

func outputsAPI() *fakeAPI {
	return &fakeAPI{
		outputs: []any{
			map[string]any{"outputId": stdoutID, "outputName": "stdout.txt", "outputType": "FILE"},
			map[string]any{"outputId": resultsID, "outputName": "results", "outputType": "DIRECTORY"},
			map[string]any{"outputId": partsID, "outputName": "parts", "outputType": "FILE_LIST"},
		},
		products: map[string]any{
			trackedProductID: map[string]any{"dataId": trackedProductID, "isFile": true, "dataStorageType": "HPC",
				"path": "/scratch/alice/" + processID + "/stdout.txt"},
			chosenProductID: map[string]any{"dataId": chosenProductID, "isFile": true, "dataStorageType": "SCP", "path": "/data/log.txt"},
		},
	}
}

// sentOutputs is the output mappings of the last created process, by output id.
func (h *harness) sentOutputs() map[string]any {
	h.t.Helper()
	out := map[string]any{}
	for _, m := range h.api.lastProcess["batchProcess"].(map[string]any)["outputMappings"].([]any) {
		m := m.(map[string]any)
		out[m["templateOutputId"].(string)] = m["value"]
	}
	return out
}

func (h *harness) wantOutputs(want map[string]any) {
	h.t.Helper()
	got := h.sentOutputs()
	if len(got) != len(want) {
		h.t.Errorf("output mappings = %v, want %v", got, want)
	}
	for id, v := range want {
		if got[id] != v {
			h.t.Errorf("output %s = %v, want %v", id, got[id], v)
		}
	}
}

func TestOutputsTrackedInPlace(t *testing.T) {
	for name, tc := range map[string]struct {
		outputs map[string]any
		stdout  string
	}{
		"by default":                {nil, "TRACK_IN_PLACE"},
		"when asked":                {map[string]any{"stdout.txt": "TRACK_IN_PLACE"}, "TRACK_IN_PLACE"},
		"unless a product is named": {map[string]any{"stdout.txt": chosenProductID}, chosenProductID},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarnessWith(t, outputsAPI(), writePolicy(), accept(nil))
			args := map[string]any{"application_id": templateID, "inputs": map[string]any{"steps": "5000"}}
			if tc.outputs != nil {
				args["outputs"] = tc.outputs
			}
			out := h.mustCall("plan_run", args)
			h.mustCall("launch_process", map[string]any{"proposal_handle": out["proposal_handle"]})
			h.wantOutputs(map[string]any{stdoutID: tc.stdout, resultsID: "TRACK_IN_PLACE"})
		})
	}
}

// A corrected run must not stage its output over the file the earlier run left.
func TestCorrectedRunTracksItsOwnOutputs(t *testing.T) {
	for name, tc := range map[string]struct{ earlier, want string }{
		"tracked in place":           {trackedProductID, "TRACK_IN_PLACE"},
		"tracked but never written":  {removedProductID, "TRACK_IN_PLACE"},
		"staged to a chosen product": {chosenProductID, chosenProductID},
	} {
		t.Run(name, func(t *testing.T) {
			api := outputsAPI()
			api.notebookState = "FAILED"
			api.batch = map[string]any{"batchProcessId": batchID, "deploymentId": deploymentID, "slurmClusterConfigId": configID,
				"batchJobConfig":   map[string]any{"batchJobConfigId": batchID, "wallTimeMinutes": 60, "allocation": "abc123", "nodes": 1, "cpus": 8, "gpus": 1, "partition": "gpu"},
				"batchJobStatuses": []any{map[string]any{"batchJobStatusId": batchID, "status": "TIME_LIMIT", "updatedAt": 1}},
				"inputMappings":    []any{},
				"outputMappings":   []any{map[string]any{"templateOutputMappingId": batchID, "templateOutputId": stdoutID, "value": tc.earlier}}}
			h := newHarnessWith(t, api, writePolicy(), accept(nil))
			out := h.mustCall("diagnose_process", map[string]any{"process_id": processID})
			handle, _ := out["corrected_proposal_handle"].(string)
			if handle == "" {
				t.Fatalf("no corrected proposal: %v", out)
			}
			h.mustCall("launch_process", map[string]any{"proposal_handle": handle})
			h.wantOutputs(map[string]any{stdoutID: tc.want})
		})
	}
}
