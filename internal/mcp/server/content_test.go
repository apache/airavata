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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	logID     = "e0000000-0000-0000-0000-000000000001"
	bigID     = "e0000000-0000-0000-0000-000000000002"
	binaryID  = "e0000000-0000-0000-0000-000000000003"
	dirID     = "e0000000-0000-0000-0000-000000000004"
	secretID  = "e0000000-0000-0000-0000-000000000005"
	brokenID  = "e0000000-0000-0000-0000-000000000006"
	missingID = "e0000000-0000-0000-0000-000000000007"
)

func contentAPI() *fakeAPI {
	f := &fakeAPI{products: map[string]any{}, content: map[string]string{
		logID:    "1\n2\n3\n",
		bigID:    "START" + strings.Repeat("x", 100<<10) + "END",
		binaryID: "\x00\x01",
		dirID:    "PK zip",
		secretID: "JUPYTER_TOKEN=" + jupyterToken,
	}}
	for id, p := range map[string]string{logID: "/w/stdout.txt", bigID: "/w/big.txt", binaryID: "/w/a.bin", dirID: "/w/results",
		secretID: "notebooks/x/link_config", brokenID: "/w/broken.txt"} {
		f.products[id] = map[string]any{"dataId": id, "dataName": filepath.Base(p), "path": p, "isFile": id != dirID,
			"dataStorageType": "HPC", "ownerId": "cilogon:alice"}
	}
	return f
}

func (h *harness) wantError(name string, args map[string]any, want string) {
	h.t.Helper()
	res, err := h.call(name, args)
	if err != nil {
		h.t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(text(res), want) {
		h.t.Errorf("%s %v: got %q, want an error mentioning %q", name, args, text(res), want)
	}
	if strings.Contains(text(res), jupyterToken) {
		h.t.Errorf("%s leaked the Jupyter token", name)
	}
}

func TestReadDataProduct(t *testing.T) {
	h := newHarnessWith(t, contentAPI(), writePolicy(), nil)
	out := h.mustCall("read_data_product", map[string]any{"data_product_id": logID})
	if out["untrusted_content"] != "1\n2\n3\n" || out["truncated"] != false {
		t.Errorf("read returned %v", out)
	}

	head := h.mustCall("read_data_product", map[string]any{"data_product_id": bigID})
	if c := head["untrusted_content"].(string); len(c) != 32<<10 || !strings.HasPrefix(c, "START") || head["truncated"] != true {
		t.Errorf("head: %d bytes, truncated %v", len(c), head["truncated"])
	}
	tail := h.mustCall("read_data_product", map[string]any{"data_product_id": bigID, "tail": true})
	if c := tail["untrusted_content"].(string); len(c) != 32<<10 || !strings.HasSuffix(c, "xEND") || tail["truncated"] != true {
		t.Errorf("tail: %d bytes, truncated %v", len(c), tail["truncated"])
	}

	for id, want := range map[string]string{binaryID: "binary file", dirID: "is a directory", secretID: "link secrets",
		brokenID: "could not read it", missingID: "was not found"} {
		h.wantError("read_data_product", map[string]any{"data_product_id": id}, want)
	}
}

func TestDownloadDataProduct(t *testing.T) {
	h := newHarnessWith(t, contentAPI(), writePolicy(), accept(nil))
	dir := t.TempDir()

	for id, name := range map[string]string{logID: "stdout.txt", bigID: "big.txt", dirID: "results.zip"} {
		out := h.mustCall("download_data_product", map[string]any{"data_product_id": id, "save_to": dir})
		want := filepath.Join(dir, name)
		got, err := os.ReadFile(want)
		if err != nil || string(got) != h.api.content[id] || out["saved_to"] != want {
			t.Errorf("download of %s: %v, saved to %v", name, err, out["saved_to"])
		}
	}

	existing := filepath.Join(dir, "stdout.txt")
	h.wantError("download_data_product", map[string]any{"data_product_id": bigID, "save_to": existing}, "already exists")
	if got, _ := os.ReadFile(existing); string(got) != h.api.content[logID] {
		t.Error("an existing file was overwritten")
	}
	h.wantError("download_data_product", map[string]any{"data_product_id": logID, "save_to": "out.txt"}, "absolute path")
	h.wantError("download_data_product", map[string]any{"data_product_id": logID, "save_to": filepath.Join(dir, "no", "out.txt")}, "does not exist")
	h.wantError("download_data_product", map[string]any{"data_product_id": secretID, "save_to": dir}, "link secrets")
	h.wantError("download_data_product", map[string]any{"data_product_id": brokenID, "save_to": dir}, "could not read it")
	if entries, _ := os.ReadDir(dir); len(entries) != 3 {
		t.Errorf("refused or failed downloads left files behind: %v", entries)
	}
}

func TestInterruptedContentIsAnError(t *testing.T) {
	api := contentAPI()
	api.cutShort = true
	h := newHarnessWith(t, api, writePolicy(), accept(nil))
	dir := t.TempDir()
	h.wantError("read_data_product", map[string]any{"data_product_id": bigID, "tail": true}, "EOF")
	h.wantError("download_data_product", map[string]any{"data_product_id": bigID, "save_to": dir}, "EOF")
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("a partial download was left behind: %v", entries)
	}
}

func TestLockdownWithholdsOthersContent(t *testing.T) {
	api := contentAPI()
	api.products[logID].(map[string]any)["ownerId"] = "cilogon:mallory"
	pol := writePolicy()
	pol.Lockdown = true
	h := newHarnessWith(t, api, pol, nil)
	h.wantError("read_data_product", map[string]any{"data_product_id": logID}, "lockdown")
	h.mustCall("read_data_product", map[string]any{"data_product_id": bigID})
}
