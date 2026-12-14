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
	"errors"
	"log/slog"
	"slices"
	"sync"

	"gorm.io/gorm"

	procmodel "github.com/apache/airavata/api/process/model"
	runmodel "github.com/apache/airavata/extensions/training/model"
	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/orchestration/singleprocess/events"
)

// Subscribe registers the training service's handlers on the process event bus. It is
// called once at startup.
func (s *Service) Subscribe(bus *events.Bus) {
	bus.Subscribe(events.ProcessCompleted, "training.onProcessEnded", s.onProcessEnded)
	bus.Subscribe(events.ProcessFailed, "training.onProcessEnded", s.onProcessEnded)
}

// onProcessEnded applies a run's time limit preset when one of its attempts ends. A job
// stopped at its time limit still goes through job completion, which marks the process
// COMPLETED when its outputs stage back and fails otherwise, so both events are watched
// and the job's own history decides whether it timed out.
//
// Events can arrive twice, so only the run's latest attempt is acted on: once the next
// attempt is submitted, a repeat of the event finds it superseded and does nothing.
func (s *Service) onProcessEnded(ctx context.Context, e events.Event) error {
	run, err := s.runs.FindByAttemptProcessID(ctx, e.ProcessID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil // Not a training attempt.
	}
	if err != nil {
		return err
	}
	if run.OnTimeLimit != runmodel.TimeLimitActionResubmit {
		return nil
	}

	// The resubmit lock, so this cannot race the owner's own retry, continue or cancel.
	lock, _ := s.retrying.LoadOrStore(run.ID, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()

	// Read again under the lock: the preset or the attempts may have changed meanwhile.
	run, err = s.runs.FindByID(ctx, run.ID)
	if err != nil {
		return err
	}
	if run.OnTimeLimit != runmodel.TimeLimitActionResubmit || len(run.Attempts) == 0 {
		return nil
	}
	last := run.Attempts[len(run.Attempts)-1]
	if last.ProcessID != e.ProcessID {
		return nil
	}

	proc, err := s.processes.FindByID(ctx, e.ProcessID)
	if err != nil {
		return err
	}
	if proc.CancelRequested() || !reachedTimeLimit(proc) {
		return nil
	}

	// No request is behind this, so the attempt is submitted as the run's owner, as it
	// would be had they pressed retry themselves.
	ctx = auth.WithPrincipal(ctx, &auth.Principal{Name: run.OwnerID})
	if err := s.resubmitLocked(ctx, run, "resubmit after time limit", nil); err != nil {
		return err
	}
	slog.Info("Resubmitted training run after its job reached the time limit",
		"trainingRunId", run.ID, "previousAttempt", last.Attempt, "processId", e.ProcessID)
	return nil
}

// reachedTimeLimit reports whether the scheduler stopped a process's job for reaching
// its time limit.
func reachedTimeLimit(proc *procmodel.Process) bool {
	if proc.BatchProcess == nil {
		return false
	}
	return slices.ContainsFunc(proc.BatchProcess.BatchJobStatuses, func(st *procmodel.BatchJobStatus) bool {
		return st != nil && st.Status == procmodel.BatchJobStatusTimeLimit
	})
}
