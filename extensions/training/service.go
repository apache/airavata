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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	applicationdto "github.com/apache/airavata/api/application/dto"
	appmodel "github.com/apache/airavata/api/application/model"
	applicationrepo "github.com/apache/airavata/api/application/repository"
	processdto "github.com/apache/airavata/api/process/dto"
	procmodel "github.com/apache/airavata/api/process/model"
	processrepo "github.com/apache/airavata/api/process/repository"
	processsvc "github.com/apache/airavata/api/process/service"
	runmodel "github.com/apache/airavata/extensions/training/model"
	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/common"
	"github.com/apache/airavata/internal/httpx"
	"github.com/apache/airavata/internal/permission"
)

// Service runs model trainings as processes of a bash runner template's deployments.
//
// A training run is the user's command; each attempt at it is an ordinary BATCH_JOB
// process, created and launched through the process services under the caller's own
// identity, so every rule a process is held to — a usable, enabled cluster config, an
// owner-only launch — holds for training too. A retry does not restart the failed
// process's workflow, as the process retry does: it submits a new process cloned from
// the failed one, which gets a clean work directory and a fresh job.
type Service struct {
	runs        *Repository
	processes   *processrepo.ProcessRepository
	statuses    *processrepo.StatusRepository
	deployments *applicationrepo.BatchDeploymentRepository
	templates   *applicationrepo.TemplateRepository
	process     *processsvc.ProcessService
	status      *processsvc.StatusService
	launch      *processsvc.LaunchService
	metrics     MetricsSource
	logs        LogSource
	templateID  string

	// retrying holds a lock per run, so two retries of one failure arriving together
	// submit one process, not two.
	retrying sync.Map
}

// NewService returns a training service over the template templateID, or the seeded
// bash runner when it is empty.
func NewService(
	runs *Repository,
	processes *processrepo.ProcessRepository,
	statuses *processrepo.StatusRepository,
	deployments *applicationrepo.BatchDeploymentRepository,
	templates *applicationrepo.TemplateRepository,
	process *processsvc.ProcessService,
	status *processsvc.StatusService,
	launch *processsvc.LaunchService,
	metrics MetricsSource,
	logs LogSource,
	templateID string,
) *Service {
	if strings.TrimSpace(templateID) == "" {
		templateID = runmodel.DefaultTemplateID
	}
	return &Service{
		runs: runs, processes: processes, statuses: statuses, deployments: deployments,
		templates: templates, process: process, status: status, launch: launch,
		metrics: metrics, logs: logs, templateID: templateID,
	}
}

// Template names the template training runs are deployments of.
func (s *Service) Template(ctx context.Context) (*TemplateResponse, error) {
	if _, err := auth.RequireAuthenticated(ctx); err != nil {
		return nil, err
	}
	return &TemplateResponse{TemplateID: s.templateID}, nil
}

// Create records a training run and submits and launches its first attempt.
//
// A launch that fails leaves the attempt FAILED with the reason as its log rather than
// failing the request: the run exists either way, and its retry is how it goes on.
func (s *Service) Create(ctx context.Context, req *CreateRequest) (*Response, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	runCommandInput, err := s.runCommandInput(ctx, req.DeploymentID)
	if err != nil {
		return nil, err
	}
	onTimeLimit := runmodel.TimeLimitActionNone
	if req.OnTimeLimit != nil {
		onTimeLimit = *req.OnTimeLimit
	}
	run := &runmodel.TrainingRun{
		OwnerID:     principal.Name,
		Name:        strings.TrimSpace(req.Name),
		RunCommand:  req.RunCommand,
		OnTimeLimit: onTimeLimit,
		CreatedAt:   time.Now().UnixMilli(),
	}
	if err := s.runs.Create(ctx, run); err != nil {
		return nil, err
	}
	configID := req.SlurmClusterConfigID
	if err := s.submit(ctx, run, 1, &processdto.BatchProcessRequest{
		DeploymentID:         req.DeploymentID,
		SlurmClusterConfigID: &configID,
		BaseWorkDir:          req.BaseWorkDir,
		BatchJobConfig:       req.BatchJobConfig,
		InputMappings:        []processdto.InputMapping{runCommandMapping(runCommandInput, run.RunCommand)},
	}); err != nil {
		// Nothing was submitted, so there is no run to keep.
		if delErr := s.runs.Delete(ctx, run); delErr != nil {
			slog.Error("Failed to remove training run whose submission failed", "trainingRunId", run.ID, "error", delErr)
		}
		return nil, err
	}
	return s.Get(ctx, run.ID)
}

// Update replaces a run's command, its time limit preset, or both. Attempts already
// submitted keep their command, since a process's inputs are fixed once it exists; the
// next retry or continue submits the new one. Owner only, as resubmitting is.
func (s *Service) Update(ctx context.Context, id string, req *UpdateRequest) (*Response, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	// The resubmit lock, so a retry under way submits either the old command or the new
	// one, never a run read before the edit landed.
	lock, _ := s.retrying.LoadOrStore(id, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()

	run, err := s.runs.FindByID(ctx, id)
	if err != nil {
		return nil, common.NotFoundAs(err, "Training run %s not found", id)
	}
	if !run.OwnedBy(principal.Name) {
		return nil, httpx.Forbidden("Only the owner of training run %s can edit it", id)
	}
	if req.RunCommand != nil {
		if err := s.runs.UpdateRunCommand(ctx, id, *req.RunCommand); err != nil {
			return nil, err
		}
		slog.Info("Edited training run command", "trainingRunId", id)
	}
	if req.OnTimeLimit != nil {
		if err := s.runs.UpdateOnTimeLimit(ctx, id, *req.OnTimeLimit); err != nil {
			return nil, err
		}
		slog.Info("Edited training run time limit preset", "trainingRunId", id, "onTimeLimit", *req.OnTimeLimit)
	}
	return s.Get(ctx, id)
}

// Retry submits a new attempt of a run whose latest attempt failed or was cancelled,
// cloned from it: the same deployment, cluster config, work root, resources and command.
// Owner only. A cancelled attempt stays cancelled; the retry is a new process, which the
// cancellation of the old one does not touch.
//
// changes, when given, override what is cloned: see ResubmitRequest.
func (s *Service) Retry(ctx context.Context, id string, changes *ResubmitRequest) (*Response, error) {
	return s.resubmit(ctx, id, "retry", changes, procmodel.ProcessStatusTypeFailed, procmodel.ProcessStatusTypeCancelled)
}

// retryableStatuses are the states of a latest attempt that Retry accepts.
var retryableStatuses = map[string]bool{
	string(procmodel.ProcessStatusTypeFailed):    true,
	string(procmodel.ProcessStatusTypeCancelled): true,
}

// Continue submits a new attempt of a run whose latest attempt completed, cloned from
// it as Retry does: the next leg of a training that checkpoints and resumes, or another
// pass over the same command. Owner only. changes override what is cloned, as for Retry.
func (s *Service) Continue(ctx context.Context, id string, changes *ResubmitRequest) (*Response, error) {
	return s.resubmit(ctx, id, "continue", changes, procmodel.ProcessStatusTypeCompleted)
}

// Cancel cancels a run's latest attempt: the process cancellation stops its workflows
// and its job, and nothing new starts for it. Earlier attempts have all ended — a new one
// is only submitted once the last has — so the latest is the only one to stop. Owner
// only, as retry and continue are.
func (s *Service) Cancel(ctx context.Context, id string) (*Response, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	// The resubmit lock, so a cancel cannot land on an attempt that a concurrent retry
	// is about to supersede.
	lock, _ := s.retrying.LoadOrStore(id, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()

	run, err := s.runs.FindByID(ctx, id)
	if err != nil {
		return nil, common.NotFoundAs(err, "Training run %s not found", id)
	}
	if !run.OwnedBy(principal.Name) {
		return nil, httpx.Forbidden("Only the owner of training run %s can cancel it", id)
	}
	if len(run.Attempts) == 0 {
		return nil, httpx.Conflict("Training run %s has no attempt to cancel", id)
	}
	last := run.Attempts[len(run.Attempts)-1]
	if _, err := s.launch.CancelProcess(ctx, last.ProcessID); err != nil {
		return nil, err
	}
	slog.Info("Cancelled training run", "trainingRunId", id, "attempt", last.Attempt, "processId", last.ProcessID)
	return s.Get(ctx, id)
}

// resubmit submits attempt n+1 of a run, cloned from attempt n with changes applied,
// provided attempt n ended in one of want. verb names the operation in errors and logs.
func (s *Service) resubmit(ctx context.Context, id string, verb string, changes *ResubmitRequest, want ...procmodel.ProcessStatusType) (*Response, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	// One lock for both operations: they race over the same next attempt number.
	lock, _ := s.retrying.LoadOrStore(id, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()

	run, err := s.runs.FindByID(ctx, id)
	if err != nil {
		return nil, common.NotFoundAs(err, "Training run %s not found", id)
	}
	if !run.OwnedBy(principal.Name) {
		return nil, httpx.Forbidden("Only the owner of training run %s can %s it", id, verb)
	}
	if err := s.resubmitLocked(ctx, run, verb, changes, want...); err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// resubmitLocked is resubmit once the run's lock is held and the caller is known to be
// allowed to resubmit it. ctx must carry a principal the process services accept as
// the run's owner. With no want, the latest attempt's status is not checked: the
// caller has decided by other means that it has ended. Nil changes clone the attempt
// as it was.
func (s *Service) resubmitLocked(ctx context.Context, run *runmodel.TrainingRun, verb string, changes *ResubmitRequest, want ...procmodel.ProcessStatusType) error {
	if changes == nil {
		changes = &ResubmitRequest{}
	}
	id := run.ID
	if len(run.Attempts) == 0 {
		return httpx.Conflict("Training run %s has no attempt to %s", id, verb)
	}
	last := run.Attempts[len(run.Attempts)-1]
	if len(want) > 0 {
		status, err := s.latestStatus(ctx, last.ProcessID)
		if err != nil {
			return err
		}
		if status == nil || status.Status == nil || !slices.Contains(want, *status.Status) {
			return httpx.Conflict("Training run %s can only %s once its latest attempt is %s", id, verb, joinStatuses(want))
		}
	}
	previous, err := s.processes.FindByID(ctx, last.ProcessID)
	if err != nil {
		return common.NotFoundAs(err, "Process %s of training run %s not found", last.ProcessID, id)
	}
	if previous.BatchProcess == nil || previous.BatchProcess.DeploymentID == nil || previous.BatchProcess.BatchJobConfig == nil {
		return httpx.Conflict("Process %s of training run %s carries no batch job to clone", last.ProcessID, id)
	}
	bp := previous.BatchProcess
	runCommandInput, err := s.runCommandInput(ctx, *bp.DeploymentID)
	if err != nil {
		return err
	}
	configID, baseWorkDir, jobConfig := bp.SlurmClusterConfigID, bp.BaseWorkDir, configRequest(bp.BatchJobConfig)
	if changes.SlurmClusterConfigID != nil {
		configID = strings.TrimSpace(*changes.SlurmClusterConfigID)
	}
	if changes.BaseWorkDir != nil {
		if dir := strings.TrimSpace(*changes.BaseWorkDir); dir != "" {
			baseWorkDir = &dir
		} else {
			baseWorkDir = nil
		}
	}
	if changes.BatchJobConfig != nil {
		jobConfig = changes.BatchJobConfig
	}
	command := run.RunCommand
	if changes.RunCommand != nil {
		command = *changes.RunCommand
	}
	// Output mappings are not carried over: a tracked output was swapped for the data
	// product it registered when the previous attempt launched, and a second attempt
	// collecting into that product would overwrite it.
	if err := s.submit(ctx, run, last.Attempt+1, &processdto.BatchProcessRequest{
		DeploymentID:         *bp.DeploymentID,
		SlurmClusterConfigID: &configID,
		BaseWorkDir:          baseWorkDir,
		BatchJobConfig:       jobConfig,
		InputMappings:        []processdto.InputMapping{runCommandMapping(runCommandInput, command)},
	}); err != nil {
		return err
	}
	// The run's command is what later attempts submit, so a changed one is kept, once
	// the process carrying it exists.
	if command != run.RunCommand {
		if err := s.runs.UpdateRunCommand(ctx, id, command); err != nil {
			return err
		}
	}
	slog.Info("Resubmitted training run", "trainingRunId", id, "operation", verb, "attempt", last.Attempt+1)
	return nil
}

// submit creates and launches the process for attempt n of run.
func (s *Service) submit(ctx context.Context, run *runmodel.TrainingRun, n int32, batch *processdto.BatchProcessRequest) error {
	batchJob := procmodel.ProcessTypeBatchJob
	proc, err := s.process.Create(ctx, &processdto.Request{ProcessType: &batchJob, BatchProcess: batch})
	if err != nil {
		return err
	}
	if err := s.runs.CreateAttempt(ctx, &runmodel.TrainingRunAttempt{
		ProcessID:     proc.ProcessID,
		TrainingRunID: run.ID,
		Attempt:       n,
		CreatedAt:     time.Now().UnixMilli(),
	}); err != nil {
		return err
	}
	if _, err := s.launch.LaunchProcess(ctx, proc.ProcessID); err != nil {
		slog.Warn("Training attempt failed to launch", "trainingRunId", run.ID, "processId", proc.ProcessID, "error", err)
		reason := "Launch failed: " + err.Error()
		if _, recErr := s.status.Record(ctx, proc.ProcessID, procmodel.ProcessStatusTypeFailed, &reason); recErr != nil {
			return errors.Join(err, recErr)
		}
	}
	return nil
}

// runCommandInput checks the deployment is one of the training template and returns
// the template's run command input.
func (s *Service) runCommandInput(ctx context.Context, deploymentID string) (*appmodel.TemplateInput, error) {
	deployment, err := s.deployments.FindByID(ctx, deploymentID)
	if err != nil {
		return nil, common.NotFoundAs(err, "Deployment %s not found", deploymentID)
	}
	if deployment.TemplateID == nil || *deployment.TemplateID != s.templateID {
		return nil, httpx.BadRequest("Deployment %s is not a deployment of the training template %s", deploymentID, s.templateID)
	}
	template, err := s.templates.FindByID(ctx, s.templateID)
	if err != nil {
		return nil, common.NotFoundAs(err, "Training template %s not found", s.templateID)
	}
	for i := range template.Inputs {
		if in := &template.Inputs[i]; in.InputName != nil && *in.InputName == runmodel.RunCommandInput {
			return in, nil
		}
	}
	return nil, httpx.Conflict("Training template %s declares no %s input", s.templateID, runmodel.RunCommandInput)
}

// ListMine returns the caller's runs, newest first.
func (s *Service) ListMine(ctx context.Context) ([]Response, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	runs, err := s.runs.FindByOwnerID(ctx, principal.Name)
	if err != nil {
		return nil, err
	}
	out := make([]Response, 0, len(runs))
	for i := range runs {
		resp, err := s.render(ctx, &runs[i])
		if err != nil {
			return nil, err
		}
		out = append(out, *resp)
	}
	return out, nil
}

// Get returns one run. Its owner or a holder of process:manage_any.
func (s *Service) Get(ctx context.Context, id string) (*Response, error) {
	run, err := s.readable(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.render(ctx, run)
}

// Metrics returns the GPU telemetry of an attempt's job: the latest attempt's when
// attempt is 0. A job that is not running has none.
func (s *Service) Metrics(ctx context.Context, id string, attempt int32) (*MetricsResponse, error) {
	run, err := s.readable(ctx, id)
	if err != nil {
		return nil, err
	}
	target, err := attemptOf(run, attempt)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := &MetricsResponse{
		TrainingRunID:   id,
		ProcessID:       target.ProcessID,
		Attempt:         target.Attempt,
		Source:          s.metrics.Name(),
		IntervalSeconds: s.metrics.IntervalSeconds(),
		SampledAt:       now.UnixMilli(),
		Nodes:           []NodeMetrics{},
	}
	statuses, err := s.statuses.FindByProcessID(ctx, target.ProcessID)
	if err != nil {
		return nil, err
	}
	if len(statuses) == 0 || !isStatus(&statuses[len(statuses)-1], procmodel.ProcessStatusTypeRunning) {
		return out, nil
	}
	proc, err := s.processes.FindByID(ctx, target.ProcessID)
	if err != nil {
		return nil, err
	}
	var config *appmodel.BatchJobConfig
	if proc.BatchProcess != nil {
		config = proc.BatchProcess.BatchJobConfig
	}
	nodes, perNode := TopologyOf(config)
	var startedAt int64
	if t := firstRunning(statuses); t != nil {
		startedAt = *t
	}
	sampled, err := s.metrics.Sample(ctx, MetricsTarget{ProcessID: target.ProcessID, Nodes: nodes, GPUsPerNode: perNode, StartedAt: startedAt}, now)
	if err != nil {
		return nil, err
	}
	out.Live, out.Nodes = true, sampled
	return out, nil
}

// attemptOf returns attempt n of a run, or its latest when n is 0.
func attemptOf(run *runmodel.TrainingRun, n int32) (runmodel.TrainingRunAttempt, error) {
	if len(run.Attempts) == 0 {
		return runmodel.TrainingRunAttempt{}, httpx.NotFound("Training run %s has no attempts", run.ID)
	}
	if n <= 0 {
		return run.Attempts[len(run.Attempts)-1], nil
	}
	for _, a := range run.Attempts {
		if a.Attempt == n {
			return a, nil
		}
	}
	return runmodel.TrainingRunAttempt{}, httpx.NotFound("Training run %s has no attempt %d", run.ID, n)
}

func (s *Service) readable(ctx context.Context, id string) (*runmodel.TrainingRun, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	run, err := s.runs.FindByID(ctx, id)
	if err != nil {
		return nil, common.NotFoundAs(err, "Training run %s not found", id)
	}
	if !run.OwnedBy(principal.Name) && !principal.Can(permission.ProcessManageAny) {
		return nil, httpx.Forbidden("Access denied: you may only read your own training runs")
	}
	return run, nil
}

func (s *Service) render(ctx context.Context, run *runmodel.TrainingRun) (*Response, error) {
	out := &Response{
		TrainingRunID: run.ID,
		Name:          run.Name,
		UserID:        run.OwnerID,
		RunCommand:    run.RunCommand,
		OnTimeLimit:   run.OnTimeLimit,
		CreatedAt:     run.CreatedAt,
		Attempts:      make([]AttemptResponse, 0, len(run.Attempts)),
	}
	for i, a := range run.Attempts {
		statuses, err := s.statuses.FindByProcessID(ctx, a.ProcessID)
		if err != nil {
			return nil, err
		}
		attempt := AttemptResponse{Attempt: a.Attempt, ProcessID: a.ProcessID, CreatedAt: a.CreatedAt, StartedAt: firstRunning(statuses)}
		if n := len(statuses); n > 0 {
			latest := statuses[n-1]
			if latest.Status != nil {
				status := string(*latest.Status)
				attempt.Status = &status
			}
			attempt.StatusLog, attempt.StatusTimestamp = latest.Log, latest.Timestamp
		}
		proc, err := s.processes.FindByID(ctx, a.ProcessID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		if proc != nil && proc.BatchProcess != nil {
			bp := proc.BatchProcess
			attempt.JobID = bp.JobID
			if n := len(bp.BatchJobStatuses); n > 0 {
				scheduler := string(bp.BatchJobStatuses[n-1].Status)
				attempt.SchedulerStatus = &scheduler
			}
			attempt.RunCommand = mappedCommand(bp.InputMappings)
			if i == len(run.Attempts)-1 {
				out.DeploymentID = bp.DeploymentID
				configID := bp.SlurmClusterConfigID
				out.SlurmClusterConfigID = &configID
				out.BaseWorkDir = bp.BaseWorkDir
				out.BatchJobConfig = applicationdto.ToBatchJobConfigResponse(bp.BatchJobConfig)
				out.Nodes, out.GPUsPerNode = TopologyOf(bp.BatchJobConfig)
			}
		}
		out.Attempts = append(out.Attempts, attempt)
	}
	if n := len(out.Attempts); n > 0 {
		out.Status = out.Attempts[n-1].Status
		out.Retryable = out.Status != nil && retryableStatuses[*out.Status]
		out.Continuable = out.Status != nil && *out.Status == string(procmodel.ProcessStatusTypeCompleted)
		out.Cancellable = out.Status != nil && *out.Status != string(procmodel.ProcessStatusTypeCompleted) &&
			*out.Status != string(procmodel.ProcessStatusTypeCancelled)
	}
	return out, nil
}

func (s *Service) latestStatus(ctx context.Context, processID string) (*procmodel.ProcessStatus, error) {
	statuses, err := s.statuses.FindByProcessID(ctx, processID)
	if err != nil || len(statuses) == 0 {
		return nil, err
	}
	return &statuses[len(statuses)-1], nil
}

// joinStatuses names statuses for an error: "FAILED or CANCELLED".
func joinStatuses(statuses []procmodel.ProcessStatusType) string {
	names := make([]string, len(statuses))
	for i, st := range statuses {
		names[i] = string(st)
	}
	return strings.Join(names, " or ")
}

func isStatus(s *procmodel.ProcessStatus, want procmodel.ProcessStatusType) bool {
	return s.Status != nil && *s.Status == want
}

// firstRunning is when a process was first recorded RUNNING, if it has been.
func firstRunning(statuses []procmodel.ProcessStatus) *int64 {
	for i := range statuses {
		if isStatus(&statuses[i], procmodel.ProcessStatusTypeRunning) {
			return statuses[i].Timestamp
		}
	}
	return nil
}

// runCommandMapping is the run command as the input's mapping value, the
// {"value": "..."} document a scalar input carries.
func runCommandMapping(input *appmodel.TemplateInput, command string) processdto.InputMapping {
	raw, _ := json.Marshal(map[string]string{"value": command})
	value := string(raw)
	return processdto.InputMapping{TemplateInputID: input.ID, Value: &value}
}

// mappedCommand reads the command back out of a training process's inputs. A training
// process has the one input, the run command, so the single scalar mapping is it.
func mappedCommand(mappings []*procmodel.TemplateInputMapping) *string {
	for _, m := range mappings {
		if m == nil || m.Value == nil {
			continue
		}
		var doc struct {
			Value *string `json:"value"`
		}
		if json.Unmarshal([]byte(*m.Value), &doc) == nil && doc.Value != nil {
			return doc.Value
		}
	}
	return nil
}

// configRequest copies a stored resource request back into the form a new process
// asks with.
func configRequest(c *appmodel.BatchJobConfig) *applicationdto.BatchJobConfigRequest {
	if c == nil {
		return nil
	}
	wall := c.WallTimeMinutes
	return &applicationdto.BatchJobConfigRequest{
		WallTimeMinutes: &wall,
		Allocation:      c.Allocation,
		CPUs:            c.CPUs,
		Mem:             c.Mem,
		MemPerCPU:       c.MemPerCPU,
		NtasksPerNode:   c.NtasksPerNode,
		CPUsPerTask:     c.CPUsPerTask,
		Nodes:           c.Nodes,
		Ntasks:          c.Ntasks,
		Gres:            c.Gres,
		GPUs:            c.GPUs,
		MemPerGPU:       c.MemPerGPU,
		CPUsPerGPU:      c.CPUsPerGPU,
		GPUsPerNode:     c.GPUsPerNode,
		Constraints:     c.Constraints,
		Partition:       c.Partition,
		QOS:             c.QOS,
		Exclude:         c.Exclude,
	}
}

// Logs reads a chunk of an attempt's stdout or stderr from its cluster: the latest
// attempt's when attempt is 0, from offset, or its last limit bytes when offset is
// negative. Its owner or a holder of process:manage_any, as reading the run is.
//
// A caller following a running job reads from nextOffset each time; live says whether
// there may be more to come.
func (s *Service) Logs(ctx context.Context, id string, attempt int32, stream LogStream, offset, limit int64) (*LogResponse, error) {
	target, proc, err := s.logTarget(ctx, id, attempt, stream)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = DefaultLogChunk
	}
	limit = min(limit, MaxLogChunk)
	chunk, err := s.logs.Read(ctx, LogTarget{Process: proc, Stream: stream}, offset, limit)
	if err != nil {
		return nil, logError(err, id, target.Attempt)
	}
	live, err := s.attemptLive(ctx, proc.ID)
	if err != nil {
		return nil, err
	}
	return &LogResponse{
		TrainingRunID: id, Attempt: target.Attempt, ProcessID: proc.ID, Stream: stream,
		Path: chunk.Path, Exists: chunk.Exists, Size: chunk.Size,
		Offset: chunk.Offset, NextOffset: chunk.NextOffset, Data: chunk.Data, Live: live,
	}, nil
}

// LogDownload resolves an attempt's log for download and returns its file name and a
// function that copies the whole file to w. The resolution happens up front so a
// missing run or a job never submitted is answered with a proper status before any of
// the file is written.
func (s *Service) LogDownload(ctx context.Context, id string, attempt int32, stream LogStream) (string, func(w io.Writer) error, error) {
	target, proc, err := s.logTarget(ctx, id, attempt, stream)
	if err != nil {
		return "", nil, err
	}
	logTarget := LogTarget{Process: proc, Stream: stream}
	if _, err := s.logs.Path(ctx, logTarget); err != nil {
		return "", nil, logError(err, id, target.Attempt)
	}
	name := fmt.Sprintf("training-%s-attempt-%d-%s", id, target.Attempt, stream.FileName())
	return name, func(w io.Writer) error { return s.logs.Copy(ctx, logTarget, w) }, nil
}

func (s *Service) logTarget(ctx context.Context, id string, attempt int32, stream LogStream) (runmodel.TrainingRunAttempt, *procmodel.Process, error) {
	run, err := s.readable(ctx, id)
	if err != nil {
		return runmodel.TrainingRunAttempt{}, nil, err
	}
	target, err := attemptOf(run, attempt)
	if err != nil {
		return runmodel.TrainingRunAttempt{}, nil, err
	}
	proc, err := s.processes.FindByID(ctx, target.ProcessID)
	if err != nil {
		return runmodel.TrainingRunAttempt{}, nil, common.NotFoundAs(err, "Process %s of training run %s not found", target.ProcessID, id)
	}
	// Slurm creates the files only once it has the job, so an attempt that never got a
	// job id has nothing to read, and no reason to open a connection to find that out.
	if proc.BatchProcess == nil || proc.BatchProcess.JobID == nil || *proc.BatchProcess.JobID == "" {
		return runmodel.TrainingRunAttempt{}, nil, httpx.Conflict("Attempt %d of training run %s has no job yet, so it has no %s", target.Attempt, id, stream.FileName())
	}
	return target, proc, nil
}

// attemptLive says whether an attempt's job may still write to its logs: it has not
// reached a final status.
func (s *Service) attemptLive(ctx context.Context, processID string) (bool, error) {
	latest, err := s.latestStatus(ctx, processID)
	if err != nil || latest == nil || latest.Status == nil {
		return latest != nil, err
	}
	switch *latest.Status {
	case procmodel.ProcessStatusTypeCompleted, procmodel.ProcessStatusTypeFailed, procmodel.ProcessStatusTypeCancelled:
		return false, nil
	}
	return true, nil
}

func logError(err error, id string, attempt int32) error {
	if errors.Is(err, ErrNoLogs) {
		return httpx.Conflict("Attempt %d of training run %s has no logs: %v", attempt, id, err)
	}
	// Anything else is the cluster failing to answer: the head node unreachable, the
	// login refused.
	return &httpx.Error{Status: http.StatusBadGateway,
		Message: fmt.Sprintf("Reading the logs of attempt %d of training run %s failed", attempt, id), Err: err}
}
