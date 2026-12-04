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

package controller

import (
	"net/http"

	"github.com/apache/airavata/internal/httpx"

	"github.com/apache/airavata/api/data/service"
)

// AiravataDataStorageController serves /api/v1/airavata-data-storage/me: the caller's
// own storage on the Airavata host. There is no listing and no route by id — a user
// has at most one, and nobody else's is theirs to see.
type AiravataDataStorageController struct {
	svc *service.AiravataDataStorageService
}

// NewAiravataDataStorageController returns a handler delegating to svc.
func NewAiravataDataStorageController(svc *service.AiravataDataStorageService) *AiravataDataStorageController {
	return &AiravataDataStorageController{svc: svc}
}

// Register mounts the storage routes.
func (h *AiravataDataStorageController) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/airavata-data-storage/me", h.getMine)
	mux.HandleFunc("POST /api/v1/airavata-data-storage/me", h.createMine)
}

func (h *AiravataDataStorageController) getMine(w http.ResponseWriter, r *http.Request) {
	storage, err := h.svc.GetMine(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, storage)
}

func (h *AiravataDataStorageController) createMine(w http.ResponseWriter, r *http.Request) {
	storage, err := h.svc.CreateMine(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, storage)
}
