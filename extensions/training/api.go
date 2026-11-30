package training

import (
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
	mux.HandleFunc("POST /api/v1/training-runs/{trainingRunId}/retry", h.retry)
	mux.HandleFunc("POST /api/v1/training-runs/{trainingRunId}/continue", h.continueRun)
	mux.HandleFunc("POST /api/v1/training-runs/{trainingRunId}/cancel", h.cancel)
	mux.HandleFunc("GET /api/v1/training-runs/{trainingRunId}/gpu-metrics", h.metrics)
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

// retry answers 202, as the process launch does: the new attempt is submitted, and
// running it is later work.
func (h *Controller) retry(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusAccepted)(h.svc.Retry(r.Context(), r.PathValue("trainingRunId")))
}

// continueRun answers 202, as retry does.
func (h *Controller) continueRun(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusAccepted)(h.svc.Continue(r.Context(), r.PathValue("trainingRunId")))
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
