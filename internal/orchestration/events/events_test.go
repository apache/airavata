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

package events

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestPublishReachesOnlyHandlersOfItsType(t *testing.T) {
	b := NewBus()
	var mu sync.Mutex
	got := map[string][]Event{}
	record := func(name string) Handler {
		return func(_ context.Context, e Event) error {
			mu.Lock()
			defer mu.Unlock()
			got[name] = append(got[name], e)
			return nil
		}
	}
	b.Subscribe(ProcessCompleted, "a", record("a"))
	b.Subscribe(ProcessCompleted, "b", record("b"))
	b.Subscribe(ProcessFailed, "c", record("c"))

	b.Publish(context.Background(), Event{Type: ProcessCompleted, ProcessID: "p1"})
	b.Wait()

	if len(got["a"]) != 1 || len(got["b"]) != 1 {
		t.Fatalf("completed handlers got %v, want one event each", got)
	}
	if len(got["c"]) != 0 {
		t.Errorf("failed handler got %v, want nothing", got["c"])
	}
	if e := got["a"][0]; e.ProcessID != "p1" || e.Time.IsZero() {
		t.Errorf("event = %+v, want process p1 stamped with a time", e)
	}
}

func TestFailingAndPanickingHandlersDoNotStopOthers(t *testing.T) {
	b := NewBus()
	var ran bool
	b.Subscribe(ProcessFailed, "err", func(context.Context, Event) error { return errors.New("boom") })
	b.Subscribe(ProcessFailed, "panic", func(context.Context, Event) error { panic("boom") })
	b.Subscribe(ProcessFailed, "ok", func(context.Context, Event) error { ran = true; return nil })

	b.Publish(context.Background(), Event{Type: ProcessFailed})
	b.Wait()
	if !ran {
		t.Error("handler alongside failing ones did not run")
	}
}

func TestNilBusIsANoOp(t *testing.T) {
	var b *Bus
	b.Publish(context.Background(), Event{Type: ProcessCompleted})
	b.Wait()
}
