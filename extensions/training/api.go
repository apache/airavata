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

package training

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/apache/airavata/internal/httpx"
)

// Controller serves /api/v1/training-runs.
type Controller struct{ svc *Service }

// NewController returns a handler delegating to svc.
func NewController(svc *Service) *Controller { return &Controller{svc: svc} }

// Register mounts the training routes. The literal /template and /me segments are
// more specific than {trainingRunId}, so the mux prefers them.
func (h *Controller) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/training-runs/template", h.template)
	mux.HandleFunc("GET /api/v1/training-runs/me", h.listMine)
	mux.HandleFunc("POST /api/v1/training-runs", h.create)
	mux.HandleFunc("GET /api/v1/training-runs/{trainingRunId}", h.get)
	mux.HandleFunc("PATCH /api/v1/training-runs/{trainingRunId}", h.update)
	mux.HandleFunc("POST /api/v1/training-runs/{trainingRunId}/retry", h.retry)
	mux.HandleFunc("POST /api/v1/training-runs/{trainingRunId}/continue", h.continueRun)
	mux.HandleFunc("POST /api/v1/training-runs/{trainingRunId}/cancel", h.cancel)
	mux.HandleFunc("GET /api/v1/training-runs/{trainingRunId}/gpu-metrics", h.metrics)
	mux.HandleFunc("GET /api/v1/training-runs/{trainingRunId}/logs/{stream}", h.logs)
	mux.HandleFunc("GET /api/v1/training-runs/{trainingRunId}/logs/{stream}/download", h.downloadLog)
}

func (h *Controller) template(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK)(h.svc.Template(r.Context()))
}

func (h *Controller) listMine(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK)(h.svc.ListMine(r.Context()))
}

// create answers 201: the run is created, and its first attempt launched.
func (h *Controller) create(w http.ResponseWriter, r *http.Request) {
	var req CreateRequest
	if err := httpx.Bind(r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	respond(w, r, http.StatusCreated)(h.svc.Create(r.Context(), &req))
}

func (h *Controller) get(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK)(h.svc.Get(r.Context(), r.PathValue("trainingRunId")))
}

func (h *Controller) update(w http.ResponseWriter, r *http.Request) {
	var req UpdateRequest
	if err := httpx.Bind(r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	respond(w, r, http.StatusOK)(h.svc.Update(r.Context(), r.PathValue("trainingRunId"), &req))
}

// retry answers 202, as the process launch does: the new attempt is submitted, and
// running it is later work. Its body, which may be empty, holds changes from the
// previous attempt.
func (h *Controller) retry(w http.ResponseWriter, r *http.Request) {
	changes, err := bindResubmit(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	respond(w, r, http.StatusAccepted)(h.svc.Retry(r.Context(), r.PathValue("trainingRunId"), changes))
}

// continueRun answers 202, as retry does.
func (h *Controller) continueRun(w http.ResponseWriter, r *http.Request) {
	changes, err := bindResubmit(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	respond(w, r, http.StatusAccepted)(h.svc.Continue(r.Context(), r.PathValue("trainingRunId"), changes))
}

// bindResubmit reads a retry's or continue's changes. No body asks for none, so a
// plain POST clones the previous attempt as it was.
func bindResubmit(r *http.Request) (*ResubmitRequest, error) {
	var req ResubmitRequest
	if r.Body == nil {
		return &req, nil
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		if errors.Is(err, io.EOF) {
			return &req, nil
		}
		return nil, httpx.BadRequest("Malformed JSON request body")
	}
	if fields := req.Validate(); len(fields) > 0 {
		return nil, httpx.Invalid(fields)
	}
	return &req, nil
}

// cancel answers 202, as the process cancel does: no new work starts from now on, and
// stopping the job on the cluster is later work.
func (h *Controller) cancel(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusAccepted)(h.svc.Cancel(r.Context(), r.PathValue("trainingRunId")))
}

// metrics reads ?attempt=n, or the latest attempt without it.
func (h *Controller) metrics(w http.ResponseWriter, r *http.Request) {
	var attempt int64
	if raw := r.URL.Query().Get("attempt"); raw != "" {
		var err error
		if attempt, err = strconv.ParseInt(raw, 10, 32); err != nil || attempt < 1 {
			httpx.WriteError(w, r, httpx.BadRequest("attempt must be a positive integer"))
			return
		}
	}
	respond(w, r, http.StatusOK)(h.svc.Metrics(r.Context(), r.PathValue("trainingRunId"), int32(attempt)))
}

// logs reads ?attempt=n (the latest without it), ?offset=o (the tail without it) and
// ?limit=bytes.
func (h *Controller) logs(w http.ResponseWriter, r *http.Request) {
	stream, attempt, err := logParams(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	offset, limit := int64(-1), int64(0)
	for name, dst := range map[string]*int64{"offset": &offset, "limit": &limit} {
		if raw := r.URL.Query().Get(name); raw != "" {
			v, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || v < 0 {
				httpx.WriteError(w, r, httpx.BadRequest("%s must be a non-negative integer", name))
				return
			}
			*dst = v
		}
	}
	respond(w, r, http.StatusOK)(h.svc.Logs(r.Context(), r.PathValue("trainingRunId"), attempt, stream, offset, limit))
}

// downloadLog streams the whole log as a text attachment. Once the first byte is
// written the status is fixed, so a connection that fails part way through ends the
// body early rather than turning into an error response.
func (h *Controller) downloadLog(w http.ResponseWriter, r *http.Request) {
	stream, attempt, err := logParams(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	name, copyTo, err := h.svc.LogDownload(r.Context(), r.PathValue("trainingRunId"), attempt, stream)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Header().Set("Cache-Control", "no-store")
	if err := copyTo(w); err != nil {
		slog.Error("Failed to stream training log", "trainingRunId", r.PathValue("trainingRunId"), "stream", stream, "error", err)
	}
}

func logParams(r *http.Request) (LogStream, int32, error) {
	stream, ok := ParseLogStream(r.PathValue("stream"))
	if !ok {
		return "", 0, httpx.NotFound("No log %q: the logs are stdout and stderr", r.PathValue("stream"))
	}
	var attempt int64
	if raw := r.URL.Query().Get("attempt"); raw != "" {
		var err error
		if attempt, err = strconv.ParseInt(raw, 10, 32); err != nil || attempt < 1 {
			return "", 0, httpx.BadRequest("attempt must be a positive integer")
		}
	}
	return stream, int32(attempt), nil
}

// respond writes a service call's result: respond(w, r, 200)(svc.Get(ctx, id)).
func respond(w http.ResponseWriter, r *http.Request, status int) func(any, error) {
	return func(v any, err error) {
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		httpx.WriteJSON(w, status, v)
	}
}
