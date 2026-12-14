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
	"reflect"
	"testing"
	"time"

	appmodel "github.com/apache/airavata/api/application/model"
)

func i32(v int32) *int32   { return &v }
func str(v string) *string { return &v }

func TestTopologyOf(t *testing.T) {
	for _, tc := range []struct {
		name           string
		config         *appmodel.BatchJobConfig
		nodes, perNode int
	}{
		{"none", nil, 1, 1},
		{"per node", &appmodel.BatchJobConfig{Nodes: i32(2), GPUsPerNode: i32(4)}, 2, 4},
		{"total spread over nodes", &appmodel.BatchJobConfig{Nodes: i32(2), GPUs: i32(8)}, 2, 4},
		{"gres", &appmodel.BatchJobConfig{Gres: str("gpu:a100:8")}, 1, 8},
		{"bare gres", &appmodel.BatchJobConfig{Gres: str("gpu:2")}, 1, 2},
		{"no gpus named", &appmodel.BatchJobConfig{Nodes: i32(3)}, 3, 1},
	} {
		nodes, perNode := TopologyOf(tc.config)
		if nodes != tc.nodes || perNode != tc.perNode {
			t.Errorf("%s: topology = %d×%d, want %d×%d", tc.name, nodes, perNode, tc.nodes, tc.perNode)
		}
	}
}

// Two polls at the same moment read the same values, and a later poll's history
// overlaps the earlier one's, so the series the dashboard draws is continuous.
func TestMockMetricsAreStableAcrossPolls(t *testing.T) {
	m := MockMetrics{Samples: 10}
	target := MetricsTarget{ProcessID: "p", Nodes: 2, GPUsPerNode: 4}
	now := time.Unix(1_800_000_000, 0)

	a, _ := m.Sample(context.Background(), target, now)
	b, _ := m.Sample(context.Background(), target, now)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("two samples at the same time differ")
	}
	if len(a) != 2 || len(a[0].GPUs) != 4 || a[1].GPUs[3].Rank != 7 {
		t.Fatalf("topology = %d nodes, ranks up to %d, want 2×4 with rank 7 last", len(a), a[1].GPUs[3].Rank)
	}
	later, _ := m.Sample(context.Background(), target, now.Add(5*time.Second))
	if got, want := later[0].GPUs[0].History[8], a[0].GPUs[0].History[9]; got != want {
		t.Errorf("history shifted by one sample does not overlap: %+v vs %+v", got, want)
	}
	for _, s := range a[0].GPUs[0].History {
		if s.GPUUtil < 0 || s.GPUUtil > 100 || s.FBUsedMiB > mockFBTotal || s.PowerW > mockPowerLimit {
			t.Errorf("sample out of range: %+v", s)
		}
	}
}

// A job that began running moments ago has no history from before it started.
func TestMockMetricsStartAtTheJob(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	nodes, _ := MockMetrics{Samples: 60}.Sample(context.Background(),
		MetricsTarget{ProcessID: "p", Nodes: 1, GPUsPerNode: 1, StartedAt: now.Add(-12 * time.Second).UnixMilli()}, now)
	if n := len(nodes[0].GPUs[0].History); n != 3 {
		t.Errorf("history = %d samples, want 3", n)
	}
}
