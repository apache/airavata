/*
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

"use client";

import { useState } from "react";
import { api } from "@/lib/api";
import { useResource } from "@/lib/hooks";
import type { GpuMetrics, GpuMetricsResponse, GpuSample, NodeMetrics } from "@/lib/training";
import type { ProcessStatusType } from "@/lib/types";
import { Alert, StatusBadge, Tabs } from "./ui";

// Thermal thresholds for an A100-class part: throttling starts in the high 80s.
const HOT_C = 80;
const CRITICAL_C = 88;

const gib = (mib: number) => (mib / 1024).toFixed(1);
const pct = (v: number) => `${Math.round(v)}%`;

function thermal(tempC: number): { tone: "" | "warn" | "danger"; label: string } {
  if (tempC >= CRITICAL_C) return { tone: "danger", label: "Throttling risk" };
  if (tempC >= HOT_C) return { tone: "warn", label: "Hot" };
  return { tone: "", label: "Normal" };
}

const mean = (xs: number[]) => (xs.length ? xs.reduce((a, b) => a + b, 0) / xs.length : 0);

// GpuTelemetry shows the DCGM readings of every GPU an attempt's job holds, polling
// while the job runs. status is the attempt's process status, which says whether there
// is anything to read.
export function GpuTelemetry({
  runId,
  attempt,
  status,
}: {
  runId: string;
  attempt: number;
  status: ProcessStatusType | null | undefined;
}) {
  const running = status === "RUNNING";
  const metrics = useResource(
    () => api.get<GpuMetricsResponse>(`/api/v1/training-runs/${runId}/gpu-metrics?attempt=${attempt}`),
    [runId, attempt, running],
    running ? 5000 : undefined,
  );
  const [view, setView] = useState<"cards" | "table">("cards");
  const m = metrics.data;

  if (metrics.error) return <Alert>{metrics.error}</Alert>;
  if (!m) return <div className="empty">Loading GPU telemetry…</div>;
  if (!m.live || m.nodes.length === 0)
    return (
      <div className="empty">
        {status === "COMPLETED" || status === "FAILED"
          ? "This job is no longer running. GPU telemetry is read live from the job while it runs."
          : "Waiting for the job to start. GPU telemetry appears here once it runs."}
      </div>
    );

  const gpus = m.nodes.flatMap((n) => n.gpus.map((g) => ({ node: n, gpu: g })));
  const running_ = gpus.filter((x) => x.gpu.taskState === "RUNNING").length;
  const fbUsed = gpus.reduce((a, x) => a + x.gpu.latest.fbUsedMiB, 0);
  const fbTotal = gpus.reduce((a, x) => a + x.gpu.fbTotalMiB, 0);
  const maxTemp = Math.max(...gpus.map((x) => x.gpu.latest.tempC));

  return (
    <div className="stack">
      <div className="row gpu-meta">
        {m.source === "mock" && (
          <span className="badge warn" title="Readings are simulated until jobs export DCGM">
            Simulated data
          </span>
        )}
        <span className="small muted">
          {m.nodes.length} node{m.nodes.length === 1 ? "" : "s"} · {gpus.length} GPU{gpus.length === 1 ? "" : "s"} · sampled
          every {m.intervalSeconds}s · updated {new Date(m.sampledAt).toLocaleTimeString()}
        </span>
        <span className="spacer" />
        <Tabs
          value={view}
          onChange={setView}
          tabs={[
            { key: "cards", label: "GPUs" },
            { key: "table", label: "Table" },
          ]}
        />
      </div>

      <div className="stat-row">
        <Stat label="Ranks running" value={`${running_} / ${gpus.length}`} />
        <Stat label="Mean GPU util" value={pct(mean(gpus.map((x) => x.gpu.latest.gpuUtil)))} hint="DCGM_FI_DEV_GPU_UTIL" />
        <Stat
          label="Mean tensor active"
          value={pct(mean(gpus.map((x) => x.gpu.latest.tensorActive)))}
          hint="DCGM_FI_PROF_PIPE_TENSOR_ACTIVE"
        />
        <Stat label="Framebuffer" value={`${gib(fbUsed)} / ${gib(fbTotal)} GiB`} hint="DCGM_FI_DEV_FB_USED" />
        <Stat
          label="Total power"
          value={`${(gpus.reduce((a, x) => a + x.gpu.latest.powerW, 0) / 1000).toFixed(2)} kW`}
          hint="DCGM_FI_DEV_POWER_USAGE"
        />
        <Stat label="Hottest GPU" value={`${maxTemp} °C`} hint="DCGM_FI_DEV_GPU_TEMP" tone={thermal(maxTemp)} />
      </div>

      {view === "cards" ? (
        <div className="gpu-nodes">
          {m.nodes.map((n) => (
            <NodeGpus key={n.hostname} node={n} />
          ))}
        </div>
      ) : (
        <GpuTable rows={gpus} />
      )}
    </div>
  );
}

function Stat({
  label,
  value,
  hint,
  tone,
}: {
  label: string;
  value: string;
  hint?: string;
  tone?: { tone: string; label: string };
}) {
  return (
    <div className="stat" title={hint}>
      <span className="stat-label">{label}</span>
      <span className="stat-value">{value}</span>
      {tone && tone.tone && <span className={`badge ${tone.tone}`}>{tone.label}</span>}
    </div>
  );
}

function NodeGpus({ node }: { node: NodeMetrics }) {
  return (
    <section className="gpu-node">
      <div className="gpu-node-head">
        <code title={node.hostname}>{node.hostname.split(".")[0]}</code>
        <span className="small muted">
          {node.gpus.length === 1
            ? `rank ${node.gpus[0].rank}`
            : `ranks ${node.gpus[0]?.rank}–${node.gpus[node.gpus.length - 1]?.rank}`}
        </span>
      </div>
      <div className="gpu-grid">
        {node.gpus.map((g) => (
          <GpuCard key={g.uuid} gpu={g} />
        ))}
      </div>
    </section>
  );
}

function GpuCard({ gpu }: { gpu: GpuMetrics }) {
  const s = gpu.latest;
  const heat = thermal(s.tempC);
  return (
    <div className="gpu-card">
      <div className="gpu-card-head">
        <strong>GPU {gpu.index}</strong>
        <span className="small muted">rank {gpu.rank}</span>
        <span className="spacer" />
        <StatusBadge status={gpu.taskState} />
      </div>
      <div className="small muted truncate" title={`${gpu.name} · ${gpu.uuid}`}>
        {gpu.name}
      </div>

      <div className="gpu-util">
        <span className="gpu-util-value">{pct(s.gpuUtil)}</span>
        <span className="small muted">GPU util</span>
      </div>
      <Sparkline samples={gpu.history} />

      <Meter label="Memory" field="DCGM_FI_DEV_FB_USED" value={s.fbUsedMiB} max={gpu.fbTotalMiB}>
        {gib(s.fbUsedMiB)} / {gib(gpu.fbTotalMiB)} GiB
      </Meter>
      <Meter label="Tensor active" field="DCGM_FI_PROF_PIPE_TENSOR_ACTIVE" value={s.tensorActive} max={100}>
        {pct(s.tensorActive)}
      </Meter>
      <Meter label="Mem copy util" field="DCGM_FI_DEV_MEM_COPY_UTIL" value={s.memCopyUtil} max={100}>
        {pct(s.memCopyUtil)}
      </Meter>
      <Meter label="Power" field="DCGM_FI_DEV_POWER_USAGE" value={s.powerW} max={gpu.powerLimitW}>
        {s.powerW} / {gpu.powerLimitW} W
      </Meter>

      <dl className="gpu-facts">
        <div title="DCGM_FI_DEV_GPU_TEMP">
          <dt>Temp</dt>
          <dd>
            {s.tempC} °C {heat.tone && <span className={`badge ${heat.tone}`}>{heat.label}</span>}
          </dd>
        </div>
        <div title="DCGM_FI_DEV_SM_CLOCK">
          <dt>SM clock</dt>
          <dd>{s.smClockMHz} MHz</dd>
        </div>
        <div title="DCGM_FI_DEV_XID_ERRORS">
          <dt>XID</dt>
          <dd>{gpu.xidErrors ? <span className="badge danger">{gpu.xidErrors}</span> : "none"}</dd>
        </div>
      </dl>
    </div>
  );
}

function Meter({
  label,
  field,
  value,
  max,
  children,
}: {
  label: string;
  field: string;
  value: number;
  max: number;
  children: React.ReactNode;
}) {
  const frac = max > 0 ? Math.max(0, Math.min(1, value / max)) : 0;
  return (
    <div className="meter" title={field}>
      <div className="meter-label">
        <span>{label}</span>
        <span className="mono">{children}</span>
      </div>
      <div className="meter-track" role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={max} aria-valuenow={value}>
        <div className="meter-fill" style={{ width: `${frac * 100}%` }} />
      </div>
    </div>
  );
}

// Sparkline draws GPU utilisation over the sampled history on a fixed 0–100 scale, so
// two GPUs' lines compare by eye. Hovering reads out the nearest sample.
function Sparkline({ samples }: { samples: GpuSample[] }) {
  const [hover, setHover] = useState<number | null>(null);
  const W = 240;
  const H = 44;
  const PAD = 3;
  if (samples.length === 0) return null;
  const x = (i: number) => (samples.length === 1 ? W / 2 : (i / (samples.length - 1)) * W);
  const y = (v: number) => PAD + (1 - v / 100) * (H - 2 * PAD);
  const points = samples.map((s, i) => `${x(i).toFixed(1)},${y(s.gpuUtil).toFixed(1)}`).join(" ");
  const h = hover !== null ? samples[hover] : null;

  return (
    <div className="spark">
      <svg
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="none"
        role="img"
        aria-label={`GPU utilisation over the last ${samples.length} samples`}
        onMouseMove={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          const i = Math.round(((e.clientX - r.left) / r.width) * (samples.length - 1));
          setHover(Math.max(0, Math.min(samples.length - 1, i)));
        }}
        onMouseLeave={() => setHover(null)}
      >
        <line x1={0} x2={W} y1={y(50)} y2={y(50)} className="spark-grid" />
        <polyline points={points} className="spark-line" vectorEffect="non-scaling-stroke" />
        {h && hover !== null && (
          <>
            <line x1={x(hover)} x2={x(hover)} y1={0} y2={H} className="spark-cursor" vectorEffect="non-scaling-stroke" />
            <circle cx={x(hover)} cy={y(h.gpuUtil)} r={3} className="spark-dot" />
          </>
        )}
      </svg>
      <div className="spark-readout small muted">
        {h ? (
          <>
            <span className="mono">{pct(h.gpuUtil)}</span> at {new Date(h.timestamp).toLocaleTimeString()}
          </>
        ) : (
          <>last {Math.round((samples[samples.length - 1].timestamp - samples[0].timestamp) / 60000) || "<1"} min</>
        )}
      </div>
    </div>
  );
}

function GpuTable({ rows }: { rows: { node: NodeMetrics; gpu: GpuMetrics }[] }) {
  return (
    <div className="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Rank</th>
            <th>Node</th>
            <th>GPU</th>
            <th>State</th>
            <th title="DCGM_FI_DEV_GPU_UTIL">Util</th>
            <th title="DCGM_FI_PROF_PIPE_TENSOR_ACTIVE">Tensor</th>
            <th title="DCGM_FI_DEV_FB_USED">Memory (GiB)</th>
            <th title="DCGM_FI_DEV_POWER_USAGE">Power (W)</th>
            <th title="DCGM_FI_DEV_GPU_TEMP">Temp (°C)</th>
            <th title="DCGM_FI_DEV_SM_CLOCK">SM clock (MHz)</th>
          </tr>
        </thead>
        <tbody>
          {rows.map(({ node, gpu }) => (
            <tr key={gpu.uuid}>
              <td className="mono">{gpu.rank}</td>
              <td>
                <code>{node.hostname.split(".")[0]}</code>
              </td>
              <td className="mono">{gpu.index}</td>
              <td>
                <StatusBadge status={gpu.taskState} />
              </td>
              <td className="mono">{pct(gpu.latest.gpuUtil)}</td>
              <td className="mono">{pct(gpu.latest.tensorActive)}</td>
              <td className="mono">
                {gib(gpu.latest.fbUsedMiB)} / {gib(gpu.fbTotalMiB)}
              </td>
              <td className="mono">{gpu.latest.powerW}</td>
              <td className="mono">
                {gpu.latest.tempC} {thermal(gpu.latest.tempC).tone && <span className={`badge ${thermal(gpu.latest.tempC).tone}`}>{thermal(gpu.latest.tempC).label}</span>}
              </td>
              <td className="mono">{gpu.latest.smClockMHz}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
