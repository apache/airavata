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
	"strings"

	applicationdto "github.com/apache/airavata/api/application/dto"
	runmodel "github.com/apache/airavata/extensions/training/model"
	"github.com/apache/airavata/internal/httpx"
)

// CreateRequest submits a training run: the command and where and with what it runs.
type CreateRequest struct {
	Name                 string                                `json:"name"`
	RunCommand           string                                `json:"runCommand"`
	DeploymentID         string                                `json:"deploymentId"`
	SlurmClusterConfigID string                                `json:"slurmClusterConfigId"`
	BaseWorkDir          *string                               `json:"baseWorkDir"`
	BatchJobConfig       *applicationdto.BatchJobConfigRequest `json:"batchJobConfig"`
	// OnTimeLimit is NONE (the default) or RESUBMIT.
	OnTimeLimit *runmodel.TimeLimitAction `json:"onTimeLimit"`
}

// Validate implements httpx.Validator.
func (r *CreateRequest) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("name", "Name cannot be blank", r.Name)
	c.NotBlank("runCommand", "Run command cannot be blank", strings.TrimSpace(r.RunCommand))
	c.NotBlank("deploymentId", "Deployment id cannot be blank", r.DeploymentID)
	c.NotBlank("slurmClusterConfigId", "Slurm cluster config id cannot be blank", r.SlurmClusterConfigID)
	if r.BatchJobConfig == nil {
		c.Add("batchJobConfig", "Batch job config cannot be null")
	} else {
		c.Nested("batchJobConfig", r.BatchJobConfig)
	}
	validateTimeLimitAction(&c, r.OnTimeLimit)
	return c.Fields()
}

// UpdateRequest edits a run. Each field is optional, and one left out is unchanged. A
// new command is what its next attempts run; attempts already submitted keep the
// command they were submitted with.
type UpdateRequest struct {
	RunCommand  *string                   `json:"runCommand"`
	OnTimeLimit *runmodel.TimeLimitAction `json:"onTimeLimit"`
}

// Validate implements httpx.Validator.
func (r *UpdateRequest) Validate() []httpx.FieldError {
	var c httpx.Constraints
	if r.RunCommand == nil && r.OnTimeLimit == nil {
		c.Add("runCommand", "Nothing to update: give runCommand or onTimeLimit")
	}
	if r.RunCommand != nil {
		c.NotBlank("runCommand", "Run command cannot be blank", strings.TrimSpace(*r.RunCommand))
	}
	validateTimeLimitAction(&c, r.OnTimeLimit)
	return c.Fields()
}

func validateTimeLimitAction(c *httpx.Constraints, action *runmodel.TimeLimitAction) {
	if action != nil && !action.Valid() {
		c.Add("onTimeLimit", "On time limit must be NONE or RESUBMIT")
	}
}

// ResubmitRequest is what a retry or continue changes from the attempt it clones. Every
// field is optional, and an absent body or field keeps the previous attempt's value.
type ResubmitRequest struct {
	// SlurmClusterConfigID is the login the new attempt runs as. It must be on the
	// deployment's cluster, as at creation.
	SlurmClusterConfigID *string `json:"slurmClusterConfigId"`
	// BaseWorkDir replaces the work root; a blank one falls back to the cluster
	// config's.
	BaseWorkDir *string `json:"baseWorkDir"`
	// BatchJobConfig replaces the resources as a whole.
	BatchJobConfig *applicationdto.BatchJobConfigRequest `json:"batchJobConfig"`
	// RunCommand becomes the run's command, as an edit of the run would.
	RunCommand *string `json:"runCommand"`
}

// Validate implements httpx.Validator.
func (r *ResubmitRequest) Validate() []httpx.FieldError {
	var c httpx.Constraints
	if r.SlurmClusterConfigID != nil {
		c.NotBlank("slurmClusterConfigId", "Slurm cluster config id cannot be blank", *r.SlurmClusterConfigID)
	}
	if r.RunCommand != nil {
		c.NotBlank("runCommand", "Run command cannot be blank", strings.TrimSpace(*r.RunCommand))
	}
	if r.BatchJobConfig != nil {
		c.Nested("batchJobConfig", r.BatchJobConfig)
	}
	return c.Fields()
}

// TemplateResponse names the template training runs are deployments of.
type TemplateResponse struct {
	TemplateID string `json:"templateId"`
}

// AttemptResponse is one process submitted for a run, with where it stands.
type AttemptResponse struct {
	Attempt   int32  `json:"attempt"`
	ProcessID string `json:"processId"`
	CreatedAt int64  `json:"createdAt"`
	// The process's latest status and its log, if any.
	Status          *string `json:"status"`
	StatusLog       *string `json:"statusLog"`
	StatusTimestamp *int64  `json:"statusTimestamp"`
	// When the process was first recorded RUNNING, if it has been.
	StartedAt       *int64  `json:"startedAt"`
	JobID           *string `json:"jobId"`
	SchedulerStatus *string `json:"schedulerStatus"`
	// RunCommand is the command this attempt was submitted with, which differs from
	// the run's when the run was edited after it.
	RunCommand *string `json:"runCommand"`
}

// LogResponse is one read of an attempt's stdout or stderr.
type LogResponse struct {
	TrainingRunID string    `json:"trainingRunId"`
	Attempt       int32     `json:"attempt"`
	ProcessID     string    `json:"processId"`
	Stream        LogStream `json:"stream"`
	// Path is the file on the cluster.
	Path string `json:"path"`
	// Exists is false until the job starts and Slurm creates the file.
	Exists bool `json:"exists"`
	// Size is the file's size in bytes when it was read.
	Size int64 `json:"size"`
	// Offset is the byte Data starts at; NextOffset is where to read from next.
	Offset     int64  `json:"offset"`
	NextOffset int64  `json:"nextOffset"`
	Data       string `json:"data"`
	// Live is true while the attempt has not finished, so the log may still grow.
	Live bool `json:"live"`
}

// Response is a training run, its attempts oldest first, and what its latest attempt
// runs with.
type Response struct {
	TrainingRunID string `json:"trainingRunId"`
	Name          string `json:"name"`
	UserID        string `json:"userId"`
	// RunCommand is what the next retry or continue submits.
	RunCommand string `json:"runCommand"`
	// OnTimeLimit is what happens when an attempt's job reaches its time limit: NONE
	// or RESUBMIT.
	OnTimeLimit runmodel.TimeLimitAction `json:"onTimeLimit"`
	CreatedAt   int64                    `json:"createdAt"`
	Status      *string                  `json:"status"`
	// Retryable is true when the latest attempt failed or was cancelled, so a retry
	// would be accepted.
	Retryable bool `json:"retryable"`
	// Continuable is true when the latest attempt completed, so a continue would be
	// accepted.
	Continuable bool `json:"continuable"`
	// Cancellable is true while the latest attempt has neither completed nor been
	// cancelled, so a cancel would be accepted. A CANCELLING attempt stays cancellable:
	// asking again reruns a cancellation that failed.
	Cancellable bool `json:"cancellable"`

	DeploymentID         *string                                `json:"deploymentId"`
	SlurmClusterConfigID *string                                `json:"slurmClusterConfigId"`
	BaseWorkDir          *string                                `json:"baseWorkDir"`
	BatchJobConfig       *applicationdto.BatchJobConfigResponse `json:"batchJobConfig"`
	// The node and per-node GPU counts the latest attempt asked for.
	Nodes       int `json:"nodes"`
	GPUsPerNode int `json:"gpusPerNode"`

	Attempts []AttemptResponse `json:"attempts"`
}

// MetricsResponse is the GPU telemetry of one attempt's job.
type MetricsResponse struct {
	TrainingRunID string `json:"trainingRunId"`
	ProcessID     string `json:"processId"`
	Attempt       int32  `json:"attempt"`
	// Source says where readings come from; "mock" until jobs export DCGM.
	Source          string `json:"source"`
	IntervalSeconds int    `json:"intervalSeconds"`
	// Live is true while the job runs. A job that is not running has no readings.
	Live      bool          `json:"live"`
	SampledAt int64         `json:"sampledAt"`
	Nodes     []NodeMetrics `json:"nodes"`
}
