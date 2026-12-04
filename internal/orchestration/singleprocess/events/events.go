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

// Package events tells whoever subscribed when a process reaches a point in its life
// that code outside orchestration may want to act on: its batch job started, the
// process completed, the process failed. Extensions subscribe handlers to a Bus at
// startup; orchestration publishes to it as it records each of those points.
//
// Delivery is in memory and best-effort. Each handler runs in a goroutine of its own,
// after the change it is told about has been recorded, so a slow or failing handler
// never holds up or fails the process. Nothing is persisted: an event published while
// the server stops is lost, and the same point can be published twice (the scheduler
// can send the same job email twice), so a handler should be idempotent and should
// read the process's recorded state rather than trust the event alone.
package events

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

// Type names what happened to a process.
type Type string

const (
	// JobStatusChanged is published when the scheduler reports a process's batch job status changed
	// running, as the process is marked RUNNING.
	JobStatusChanged Type = "JOB_STATUS_CHANGED"
	// ProcessCompleted is published once a process is marked COMPLETED, its outputs
	// staged back.
	ProcessCompleted Type = "PROCESS_COMPLETED"
	// ProcessFailed is published when a workflow carrying out a process — its job
	// submission or its job completion — ends in failure. A workflow stopped because
	// the process was cancelled is not a failure and publishes nothing. A failed process
	// can be retried, so one process can publish ProcessFailed more than once.
	ProcessFailed Type = "PROCESS_FAILED"
)

// Event is one point in the life of a process.
type Event struct {
	Type      Type
	ProcessID string
	Time      time.Time
}

// Handler acts on an event. Its context is not cancelled when the code that published
// the event returns. An error it returns is logged, nothing more.
type Handler func(ctx context.Context, e Event) error

type subscription struct {
	name    string
	handler Handler
}

// Bus delivers each published event to the handlers subscribed to its type. The zero
// value is not usable; use NewBus. A nil *Bus is: publishing to it does nothing, so
// code built without one (tests, mostly) need not check.
type Bus struct {
	mu       sync.RWMutex
	handlers map[Type][]subscription
	inFlight sync.WaitGroup
}

// NewBus returns a bus with no subscribers.
func NewBus() *Bus {
	return &Bus{handlers: map[Type][]subscription{}}
}

// Subscribe adds handler for events of type t. name identifies the handler in logs —
// "training.onJobStarted", say. Handlers are meant to be subscribed at startup, before
// anything is published, though subscribing later is safe.
func (b *Bus) Subscribe(t Type, name string, handler Handler) {
	if handler == nil {
		panic(fmt.Sprintf("events: nil handler %q subscribed to %s", name, t))
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.handlers[t] = append(b.handlers[t], subscription{name: name, handler: handler})
}

// Publish hands e to every handler subscribed to its type and returns without waiting
// for them. An event without a time is stamped now.
func (b *Bus) Publish(ctx context.Context, e Event) {
	if b == nil {
		return
	}
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	b.mu.RLock()
	subs := b.handlers[e.Type]
	b.mu.RUnlock()

	// The publisher's context ends when the activity or request does, which is usually
	// before the handler does.
	ctx = context.WithoutCancel(ctx)
	for _, s := range subs {
		b.inFlight.Add(1)
		go b.deliver(ctx, s, e)
	}
}

// Wait blocks until every handler started so far has returned. For tests and for
// shutdown; publishing goes on regardless.
func (b *Bus) Wait() {
	if b == nil {
		return
	}
	b.inFlight.Wait()
}

func (b *Bus) deliver(ctx context.Context, s subscription, e Event) {
	defer b.inFlight.Done()
	defer func() {
		if r := recover(); r != nil {
			slog.Error("Process event handler panicked", "handler", s.name, "event", e.Type,
				"processId", e.ProcessID, "panic", r, "stack", string(debug.Stack()))
		}
	}()
	if err := s.handler(ctx, e); err != nil {
		slog.Error("Process event handler failed", "handler", s.name, "event", e.Type,
			"processId", e.ProcessID, "error", err)
	}
}
