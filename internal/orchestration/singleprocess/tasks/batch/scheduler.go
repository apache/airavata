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

package batch

import (
	"context"
	"errors"

	model "github.com/apache/airavata/api/process/model"
	"github.com/apache/airavata/internal/orchestration/singleprocess/execution"
)

// Scheduler carries out the cluster-side work of a batch task: rendering a
// process's submission, placing it on its cluster and stopping the job again.
//
// Slurm over SSH is the only implementation today. The batch tasks depend on
// this contract rather than on Slurm directly so that another backend, such as
// Kubernetes, can place the same process without changing the workflow.
type Scheduler interface {
	// Prepare renders the submission artifact for the process (a Slurm script
	// today) without touching the cluster. It is recorded on the job submission
	// task before Submit runs, so a failed placement still leaves the text that
	// was attempted behind.
	Prepare(ctx context.Context, req PrepareRequest) (artifact string, err error)

	// Submit places a prepared artifact on the cluster and returns the
	// scheduler's id for the resulting job.
	//
	// The error wraps ErrJobIDUnreadable when the scheduler accepted the
	// submission but its id could not be read: the job may be running, so the
	// caller records the submission as failed rather than assuming nothing
	// happened.
	Submit(ctx context.Context, req SubmitRequest) (jobID string, err error)

	// Cancel stops the job with the given scheduler id. A job the scheduler no
	// longer holds is not an error.
	Cancel(ctx context.Context, req CancelRequest) error
}

// PrepareRequest is everything a scheduler needs to render a submission.
type PrepareRequest struct {
	// Process is the batch process being submitted.
	Process *model.Process

	// GlobalJobConfigs are the deployment-wide job settings (mail user, ...).
	GlobalJobConfigs *execution.GlobalJobConfigs
}

// SubmitRequest is everything a scheduler needs to place a prepared
// submission.
type SubmitRequest struct {
	// Process is the batch process being submitted.
	Process *model.Process

	// WorkingDir is the directory on the cluster the job is placed in. It
	// already exists.
	WorkingDir string

	// Artifact is the text Prepare rendered.
	Artifact string
}

// CancelRequest is everything a scheduler needs to stop a submitted job.
type CancelRequest struct {
	// Process is the batch process whose job is cancelled.
	Process *model.Process

	// JobID is the scheduler's id for the job, as Submit returned it.
	JobID string
}

// ErrJobIDUnreadable reports that a scheduler accepted a submission but the
// job id could not be read back from what it printed.
var ErrJobIDUnreadable = errors.New("scheduler accepted the submission but announced no job id")
