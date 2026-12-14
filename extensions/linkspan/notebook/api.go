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

package notebook

import (
	"net/http"

	"github.com/apache/airavata/internal/httpx"
)

// Controller serves /api/v1/notebooks: launching notebook sessions. Opening
// one is the link controller's jupyter-server and jupyter routes, by process id.
type Controller struct{ svc *Service }

// NewController returns a handler delegating to svc.
func NewController(svc *Service) *Controller {
	return &Controller{svc: svc}
}

// Register mounts the notebook routes.
func (h *Controller) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/notebooks/template", h.template)
	mux.HandleFunc("POST /api/v1/notebooks", h.launch)
}

func (h *Controller) template(w http.ResponseWriter, r *http.Request) {
	resp, err := h.svc.Template(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// launch answers 202, as the process launch does: the process is created and launched,
// and running its job is later work. A launch refused after the process was created is
// answered 202 too, with the process FAILED and the reason in statusLog.
func (h *Controller) launch(w http.ResponseWriter, r *http.Request) {
	var req LaunchNotebookRequest
	if err := httpx.Bind(r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	resp, err := h.svc.Launch(r.Context(), &req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, resp)
}
