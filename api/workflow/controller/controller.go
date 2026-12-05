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

// Package controller serves the workflow template and workflow run routes.
package controller

import (
	"net/http"

	"github.com/apache/airavata/internal/httpx"

	dto "github.com/apache/airavata/api/workflow/dto"
	"github.com/apache/airavata/api/workflow/service"
)

// TemplateController serves /api/v1/workflow-templates.
type TemplateController struct{ svc *service.TemplateService }

// NewTemplateController returns a handler delegating to svc.
func NewTemplateController(svc *service.TemplateService) *TemplateController {
	return &TemplateController{svc: svc}
}

// Register mounts the template routes.
func (h *TemplateController) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/workflow-templates", h.list)
	mux.HandleFunc("POST /api/v1/workflow-templates", h.create)
	mux.HandleFunc("GET /api/v1/workflow-templates/{workflowTemplateId}", h.get)
	mux.HandleFunc("PUT /api/v1/workflow-templates/{workflowTemplateId}", h.update)
	mux.HandleFunc("DELETE /api/v1/workflow-templates/{workflowTemplateId}", h.delete)
}

func (h *TemplateController) list(w http.ResponseWriter, r *http.Request) {
	found, err := h.svc.List(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, found)
}

func (h *TemplateController) get(w http.ResponseWriter, r *http.Request) {
	template, err := h.svc.Get(r.Context(), r.PathValue("workflowTemplateId"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, template)
}

func (h *TemplateController) create(w http.ResponseWriter, r *http.Request) {
	var req dto.TemplateRequest
	if err := httpx.Bind(r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	template, err := h.svc.Create(r.Context(), &req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, template)
}

func (h *TemplateController) update(w http.ResponseWriter, r *http.Request) {
	var req dto.TemplateRequest
	if err := httpx.Bind(r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	template, err := h.svc.Update(r.Context(), r.PathValue("workflowTemplateId"), &req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, template)
}

func (h *TemplateController) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("workflowTemplateId")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}

// RunController serves /api/v1/workflow-runs.
//
// There is no update: a run's inputs and processes are fixed when it is created, and
// its statuses are the engine's to change.
type RunController struct{ svc *service.RunService }

// NewRunController returns a handler delegating to svc.
func NewRunController(svc *service.RunService) *RunController {
	return &RunController{svc: svc}
}

// Register mounts the run routes.
func (h *RunController) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/workflow-runs", h.list)
	mux.HandleFunc("POST /api/v1/workflow-runs", h.create)
	mux.HandleFunc("GET /api/v1/workflow-runs/{workflowRunId}", h.get)
	mux.HandleFunc("DELETE /api/v1/workflow-runs/{workflowRunId}", h.delete)
	mux.HandleFunc("GET /api/v1/workflow-runs/{workflowRunId}/audits", h.audits)
	mux.HandleFunc("POST /api/v1/workflow-runs/{workflowRunId}/launch", h.launch)
}

// list returns the caller's runs, or only those of one template when
// workflowTemplateId is supplied.
func (h *RunController) list(w http.ResponseWriter, r *http.Request) {
	found, err := h.svc.List(r.Context(), r.URL.Query().Get("workflowTemplateId"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, found)
}

func (h *RunController) get(w http.ResponseWriter, r *http.Request) {
	run, err := h.svc.Get(r.Context(), r.PathValue("workflowRunId"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, run)
}

func (h *RunController) create(w http.ResponseWriter, r *http.Request) {
	var req dto.RunRequest
	if err := httpx.Bind(r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	run, err := h.svc.Create(r.Context(), &req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, run)
}

func (h *RunController) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("workflowRunId")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}

func (h *RunController) audits(w http.ResponseWriter, r *http.Request) {
	found, err := h.svc.Audits(r.Context(), r.PathValue("workflowRunId"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, found)
}

// launch starts a pending run by launching the steps that read no upstream output.
func (h *RunController) launch(w http.ResponseWriter, r *http.Request) {
	run, err := h.svc.Launch(r.Context(), r.PathValue("workflowRunId"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, run)
}
