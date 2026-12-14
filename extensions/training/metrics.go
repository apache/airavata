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
	"fmt"
	"hash/fnv"
	"math"
	"regexp"
	"strconv"
	"time"

	appmodel "github.com/apache/airavata/api/application/model"
)

// GPUSample is one GPU's readings at one time. Each field is named for the DCGM field
// it carries, so a source backed by dcgm-exporter fills it without translation.
type GPUSample struct {
	Timestamp int64 `json:"timestamp"`
	// DCGM_FI_DEV_GPU_UTIL, percent.
	GPUUtil float64 `json:"gpuUtil"`
	// DCGM_FI_DEV_MEM_COPY_UTIL, percent.
	MemCopyUtil float64 `json:"memCopyUtil"`
	// DCGM_FI_DEV_FB_USED, MiB.
	FBUsedMiB float64 `json:"fbUsedMiB"`
	// DCGM_FI_DEV_GPU_TEMP, °C.
	TempC float64 `json:"tempC"`
	// DCGM_FI_DEV_POWER_USAGE, W.
	PowerW float64 `json:"powerW"`
	// DCGM_FI_DEV_SM_CLOCK, MHz.
	SMClockMHz float64 `json:"smClockMHz"`
	// DCGM_FI_PROF_PIPE_TENSOR_ACTIVE, as a percent rather than DCGM's ratio.
	TensorActive float64 `json:"tensorActive"`
}

// GPUMetrics is one GPU of a job, the rank that runs on it, its latest sample and the
// samples before it.
type GPUMetrics struct {
	Index int    `json:"index"`
	Rank  int    `json:"rank"`
	UUID  string `json:"uuid"`
	Name  string `json:"name"`
	// The rank's state: RUNNING, or what it ended as.
	TaskState string `json:"taskState"`
	// DCGM_FI_DEV_FB_FREE + DCGM_FI_DEV_FB_USED, MiB.
	FBTotalMiB float64 `json:"fbTotalMiB"`
	// DCGM_FI_DEV_POWER_MGMT_LIMIT, W.
	PowerLimitW float64 `json:"powerLimitW"`
	// DCGM_FI_DEV_XID_ERRORS: the last XID the GPU raised, 0 for none.
	XIDErrors int         `json:"xidErrors"`
	Latest    GPUSample   `json:"latest"`
	History   []GPUSample `json:"history"`
}

// NodeMetrics is the GPUs of one node a job holds.
type NodeMetrics struct {
	Hostname string       `json:"hostname"`
	GPUs     []GPUMetrics `json:"gpus"`
}

// MetricsTarget is the job whose GPUs a source samples.
type MetricsTarget struct {
	ProcessID   string
	Nodes       int
	GPUsPerNode int
	// When the job began running, in milliseconds since the epoch.
	StartedAt int64
}

// MetricsSource reads the GPU telemetry of a running job.
type MetricsSource interface {
	// Name says where readings come from, e.g. "mock" or "dcgm-exporter".
	Name() string
	// IntervalSeconds is how far apart samples are.
	IntervalSeconds() int
	Sample(ctx context.Context, target MetricsTarget, now time.Time) ([]NodeMetrics, error)
}

// TopologyOf reads the node and per-node GPU counts a job asked for. A config that
// names GPUs only in total spreads them over its nodes; one that names none at all, or
// only in a GRES the scheduler expands, is read as one GPU a node.
func TopologyOf(c *appmodel.BatchJobConfig) (nodes, gpusPerNode int) {
	nodes, gpusPerNode = 1, 0
	if c == nil {
		return 1, 1
	}
	if c.Nodes != nil && *c.Nodes > 0 {
		nodes = int(*c.Nodes)
	}
	switch {
	case c.GPUsPerNode != nil && *c.GPUsPerNode > 0:
		gpusPerNode = int(*c.GPUsPerNode)
	case c.GPUs != nil && *c.GPUs > 0:
		gpusPerNode = max(1, int(*c.GPUs)/nodes)
	case c.Gres != nil:
		gpusPerNode = gresGPUs(*c.Gres)
	}
	if gpusPerNode <= 0 {
		gpusPerNode = 1
	}
	return min(nodes, 64), min(gpusPerNode, 16)
}

var gresGPU = regexp.MustCompile(`gpu(?::[^:,]+)?:(\d+)`)

// gresGPUs reads the count out of a GRES such as "gpu:4" or "gpu:a100:4".
func gresGPUs(gres string) int {
	m := gresGPU.FindStringSubmatch(gres)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// MockMetrics stands in for DCGM until jobs export it. Its readings are a function of
// the process, the GPU and the sample time, so successive polls trace one smooth
// series rather than noise, and two viewers see the same numbers.
type MockMetrics struct {
	// Samples is how much history each GPU carries.
	Samples int
}

const (
	mockInterval   = 5 * time.Second
	mockFBTotal    = 81920
	mockPowerLimit = 400
	mockGPUName    = "NVIDIA A100-SXM4-80GB"
)

// Name implements MetricsSource.
func (MockMetrics) Name() string { return "mock" }

// IntervalSeconds implements MetricsSource.
func (MockMetrics) IntervalSeconds() int { return int(mockInterval / time.Second) }

// Sample implements MetricsSource.
func (m MockMetrics) Sample(_ context.Context, t MetricsTarget, now time.Time) ([]NodeMetrics, error) {
	samples := m.Samples
	if samples <= 0 {
		samples = 60
	}
	latest := now.Truncate(mockInterval)
	nodes := make([]NodeMetrics, 0, t.Nodes)
	for n := 0; n < t.Nodes; n++ {
		node := NodeMetrics{Hostname: fmt.Sprintf("gpu-node-%03d.hpc.example.edu", n+1)}
		for g := 0; g < t.GPUsPerNode; g++ {
			seed := mix(t.ProcessID, n, g)
			gpu := GPUMetrics{
				Index:       g,
				Rank:        n*t.GPUsPerNode + g,
				UUID:        fmt.Sprintf("GPU-%08x-%04x-%04x-%04x-%012x", seed>>32, (seed>>16)&0xffff, seed&0xffff, n, g),
				Name:        mockGPUName,
				TaskState:   "RUNNING",
				FBTotalMiB:  mockFBTotal,
				PowerLimitW: mockPowerLimit,
			}
			for i := samples - 1; i >= 0; i-- {
				at := latest.Add(-time.Duration(i) * mockInterval)
				if t.StartedAt > 0 && at.UnixMilli() < t.StartedAt {
					continue
				}
				gpu.History = append(gpu.History, mockSample(seed, at, t.StartedAt))
			}
			if len(gpu.History) == 0 {
				gpu.History = []GPUSample{mockSample(seed, latest, t.StartedAt)}
			}
			gpu.Latest = gpu.History[len(gpu.History)-1]
			node.GPUs = append(node.GPUs, gpu)
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

// mockSample is a training-shaped reading: a ramp while the job warms up, then high
// utilisation that dips every few minutes as an evaluation or checkpoint runs.
func mockSample(seed uint64, at time.Time, startedAt int64) GPUSample {
	sec := float64(at.Unix())
	phase := float64(seed%628) / 100
	base := 78 + float64(seed%15)

	util := base + 6*math.Sin(sec/40+phase) + 4*(jitter(seed, at)-0.5)
	if math.Mod(sec+float64(seed%300), 300) < 20 {
		util *= 0.35 // eval / checkpoint
	}
	if startedAt > 0 {
		if warm := float64(at.UnixMilli()-startedAt) / 60000; warm < 1 {
			util *= math.Max(0.05, warm)
		}
	}
	util = clamp(util, 0, 100)

	memFrac := 0.62 + float64(seed%20)/100 + 0.02*math.Sin(sec/90+phase)
	return GPUSample{
		Timestamp:    at.UnixMilli(),
		GPUUtil:      round1(util),
		MemCopyUtil:  round1(clamp(util*0.45+3*jitter(seed+1, at), 0, 100)),
		FBUsedMiB:    math.Round(mockFBTotal * clamp(memFrac, 0, 0.98)),
		TempC:        math.Round(38 + util*0.38 + 2*jitter(seed+2, at)),
		PowerW:       math.Round(clamp(70+util*3.1+10*jitter(seed+3, at), 0, mockPowerLimit)),
		SMClockMHz:   map[bool]float64{true: 1410, false: 210}[util > 10],
		TensorActive: round1(clamp(util*0.72+4*(jitter(seed+4, at)-0.5), 0, 100)),
	}
}

func mix(processID string, node, gpu int) uint64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s/%d/%d", processID, node, gpu)
	return h.Sum64()
}

// jitter is a value in [0, 1) fixed by the GPU and the sample time.
func jitter(seed uint64, at time.Time) float64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d/%d", seed, at.Unix())
	return float64(h.Sum64()%1000) / 1000
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func round1(v float64) float64 { return math.Round(v*10) / 10 }
