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
	"os"
	"path/filepath"
	"testing"
)

// The dashboard's path to an uploaded input: find or create the caller's storage,
// register a product on it, and upload the content, which lands under the storage's
// directory on this host and comes back on download.
func TestAiravataDataStorageUploadFlow(t *testing.T) {
	h := newHarness(t)

	if rec := h.do(http.MethodGet, "/api/v1/airavata-data-storage/me", tokenAlice, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("get before create = %d, want 404", rec.Code)
	}
	storage := h.mustDo(http.MethodPost, "/api/v1/airavata-data-storage/me", tokenAlice, nil, http.StatusCreated)
	storageID := storage["dataId"].(string)
	if _, leaked := storage["rootDirectory"]; leaked {
		t.Errorf("response exposes the host directory: %v", storage)
	}
	if rec := h.do(http.MethodPost, "/api/v1/airavata-data-storage/me", tokenAlice, nil); rec.Code != http.StatusConflict {
		t.Fatalf("second create = %d, want 409", rec.Code)
	}
	if got := h.mustDo(http.MethodGet, "/api/v1/airavata-data-storage/me", tokenAlice, nil, http.StatusOK); got["dataId"] != storageID {
		t.Fatalf("get = %v, want %s", got, storageID)
	}

	// Bob cannot register data on Alice's storage.
	body := map[string]any{
		"dataName": "input", "isFile": true, "path": "/uploads/../../etc/input.txt",
		"dataStorageId": storageID, "dataStorageType": "AIRAVATA",
	}
	if rec := h.do(http.MethodPost, "/api/v1/data-products", tokenBob, body); rec.Code != http.StatusForbidden {
		t.Fatalf("bob registering on alice's storage = %d, want 403", rec.Code)
	}

	// A path that climbs is clamped to the storage root rather than escaping it.
	product := h.mustDo(http.MethodPost, "/api/v1/data-products", tokenAlice, body, http.StatusCreated)
	if product["path"] != "etc/input.txt" {
		t.Fatalf("path = %v, want etc/input.txt", product["path"])
	}
	productID := product["dataId"].(string)

	if rec := h.upload(productID, tokenAlice, "hello"); rec.Code != http.StatusOK {
		t.Fatalf("upload = %d: %s", rec.Code, rec.Body.String())
	}
	onDisk := filepath.Join(h.cfg.AiravataDataStoragePath, "alice", "etc", "input.txt")
	if got, err := os.ReadFile(onDisk); err != nil || string(got) != "hello" {
		t.Fatalf("file on disk = %q, %v", got, err)
	}

	rec := h.download(productID, tokenAlice)
	if rec.Code != http.StatusOK || rec.Body.String() != "hello" {
		t.Fatalf("download = %d %q", rec.Code, rec.Body.String())
	}
	if rec := h.download(productID, tokenBob); rec.Code != http.StatusForbidden {
		t.Fatalf("bob download = %d, want 403", rec.Code)
	}
}

func TestAiravataDataStorageRequiresAuthentication(t *testing.T) {
	h := newHarness(t)
	if rec := h.do(http.MethodPost, "/api/v1/airavata-data-storage/me", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous create = %d, want 401", rec.Code)
	}
}
