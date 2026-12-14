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

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useMemo, useState } from "react";
import { FoldingStatus, PlddtChip, ProgressBar, StageBadge, useNow } from "@/components/FoldingParts";
import { type ColorMode, PaeHeatmap, PlddtLegend, PlddtPlot, StructureViewer } from "@/components/FoldingViz";
import { Alert, Card, ConfirmButton, formatTime, PageHead, Tabs } from "@/components/ui";
import {
  type BatchProgress,
  deleteBatch,
  download,
  type FoldingBatch,
  getBatch,
  MODEL_LABEL,
  MSA_METHOD_LABEL,
  MSA_SERVER,
  partition,
  partitionLabel,
  predict,
  seedOf,
  type SequenceRun,
  toPdb,
  updateBatch,
  simulate,
} from "@/lib/folding";

export default function FoldingBatchPage() {
  return (
    <Suspense fallback={<div className="muted">Loading…</div>}>
      <FoldingBatchView />
    </Suspense>
  );
}

function duration(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${s % 60}s`;
  return `${Math.floor(m / 60)}h ${m % 60}m`;
}

type RunFilter = "all" | "done" | "active" | "failed";

function FoldingBatchView() {
  const id = useSearchParams().get("id") ?? "";
  const router = useRouter();
  const [batch, setBatch] = useState<FoldingBatch | null | undefined>();
  const now = useNow(1000);
  const [selected, setSelected] = useState<string | null>(null);
  const [filter, setFilter] = useState<RunFilter>("all");

  useEffect(() => setBatch(getBatch(id) ?? null), [id]);
  const progress = useMemo(() => (batch ? simulate(batch, now) : null), [batch, now]);

  // Open the first finished structure once one exists.
  const firstDone = progress?.runs.find((r) => r.stage === "completed")?.id ?? null;
  useEffect(() => {
    if (!selected && firstDone) setSelected(firstDone);
  }, [selected, firstDone]);

  if (batch === undefined) return <div className="muted">Loading…</div>;
  if (batch === null || !progress)
    return (
      <div className="stack">
        <Alert>No batch with that id in this browser.</Alert>
        <div>
          <Link href="/folding/">← All batches</Link>
        </div>
      </div>
    );

  const running = progress.status === "MSA" || progress.status === "INFERENCE";
  const msaSite = batch.msa.method === "jackhmmer" ? partition(batch.msa.siteId) : undefined;
  const gpu = partition(batch.inference.siteId);
  const runs = progress.runs.filter((r) =>
    filter === "done"
      ? r.stage === "completed"
      : filter === "failed"
        ? r.stage === "failed"
        : filter === "active"
          ? !["completed", "failed", "cancelled"].includes(r.stage)
          : true,
  );
  const selectedRun = progress.runs.find((r) => r.id === selected && r.stage === "completed");

  const exportCsv = () => {
    const rows = [
      "id,length,chains,status,mean_plddt,ptm,iptm,ranked_0,msa_depth,error",
      ...progress.runs.map((r) =>
        [
          r.id,
          r.length,
          r.chains,
          r.stage,
          r.result?.meanPlddt.toFixed(2) ?? "",
          r.result?.ptm.toFixed(3) ?? "",
          r.result?.iptm?.toFixed(3) ?? "",
          r.result?.rankedModel ?? "",
          r.result?.msaDepth ?? "",
          r.error ? `"${r.error.replace(/"/g, '""')}"` : "",
        ].join(","),
      ),
    ];
    download(`${batch.name.replace(/[^\w.-]+/g, "_")}_summary.csv`, rows.join("\n") + "\n", "text/csv");
  };

  return (
    <div className="stack">
      <div>
        <Link href="/folding/" className="small muted">
          ← All batches
        </Link>
      </div>
      <PageHead title={batch.name} sub={`${MODEL_LABEL[batch.model]} · ${batch.sequences.length} sequences${batch.sourceFile ? ` from ${batch.sourceFile}` : ""}`}>
        <FoldingStatus status={progress.status} />
        {progress.inferenceDone > 0 && (
          <button className="small" onClick={exportCsv}>
            Download summary CSV
          </button>
        )}
        {running ? (
          <ConfirmButton
            confirmText="Cancel batch?"
            onConfirm={() => {
              updateBatch(batch.batchId, { cancelledAt: Date.now() });
              setBatch(getBatch(batch.batchId) ?? null);
            }}
          >
            Cancel
          </ConfirmButton>
        ) : (
          <ConfirmButton
            confirmText="Delete batch?"
            onConfirm={() => {
              deleteBatch(batch.batchId);
              router.push("/folding/");
            }}
          >
            Delete
          </ConfirmButton>
        )}
      </PageHead>

      <Card flush>
        <div className="summary">
          <dl className="facts">
            <div>
              <dt>Submitted</dt>
              <dd>{formatTime(batch.createdAt)}</dd>
            </div>
            <div>
              <dt>{progress.finishedAt ? "Took" : "Running for"}</dt>
              <dd>{duration((progress.finishedAt ?? now) - batch.createdAt)}</dd>
            </div>
            <div>
              <dt>Predicted</dt>
              <dd>
                {progress.inferenceDone} / {progress.runs.length}
              </dd>
            </div>
            <div>
              <dt>Failed</dt>
              <dd className={progress.failed ? "fail-count" : undefined}>{progress.failed}</dd>
            </div>
          </dl>
          <BatchStepper progress={progress} />
        </div>
      </Card>

      <div className="io-grid">
        <Card
          title={
            <div className="step-title">
              <span className="step-kind cpu">CPU</span>
              <h2>Step 1 · MSA search</h2>
            </div>
          }
          actions={<span className="small muted">{progress.msaDone} / {progress.runs.length}</span>}
        >
          <div className="stack">
            <ProgressBar value={progress.msaDone / Math.max(1, progress.runs.length)} tone={progress.msaDone === progress.runs.length ? "ok" : undefined} />
            <dl className="kv">
              <dt>Where</dt>
              <dd>{batch.msa.method === "mmseqs2-server" ? <code>{MSA_SERVER.url}</code> : msaSite ? `${partitionLabel(msaSite)} (${msaSite.host})` : batch.msa.siteId}</dd>
              <dt>Method</dt>
              <dd>{MSA_METHOD_LABEL[batch.msa.method]}</dd>
              {batch.msa.method === "jackhmmer" && (
                <>
                  <dt>Databases</dt>
                  <dd>
                    <code>{batch.msa.databases}</code>
                    {batch.msa.templates && " · PDB templates"}
                  </dd>
                  <dt>Per sequence</dt>
                  <dd>
                    {batch.msa.cpusPerTask} CPUs, {batch.msa.memoryGb} GB, {batch.msa.concurrency} at once
                  </dd>
                </>
              )}
            </dl>
          </div>
        </Card>
        <Card
          title={
            <div className="step-title">
              <span className="step-kind gpu">GPU</span>
              <h2>Step 2 · Inference</h2>
            </div>
          }
          actions={
            <span className="small muted">
              {progress.inferenceDone} / {progress.runs.length}
            </span>
          }
        >
          <div className="stack">
            <ProgressBar
              value={(progress.inferenceDone + progress.failed) / Math.max(1, progress.runs.length)}
              tone={progress.inferenceDone + progress.failed === progress.runs.length ? (progress.failed ? "danger" : "ok") : undefined}
            />
            <dl className="kv">
              <dt>Where</dt>
              <dd>{gpu ? `${partitionLabel(gpu)} (${gpu.host})` : batch.inference.siteId}</dd>
              <dt>GPU</dt>
              <dd>
                {gpu?.gpuType}, {batch.inference.concurrency} at once
              </dd>
              <dt>Preset</dt>
              <dd>
                <code>{batch.inference.preset}</code> · {batch.inference.numModels} model{batch.inference.numModels === 1 ? "" : "s"} ·{" "}
                {batch.inference.numRecycles} recycles · relax {batch.inference.relax}
              </dd>
            </dl>
          </div>
        </Card>
      </div>

      <Card
        flush
        title="Sequences"
        actions={
          <Tabs<RunFilter>
            tabs={[
              { key: "all", label: <>All <span className="count">{progress.runs.length}</span></> },
              { key: "active", label: <>In progress <span className="count">{progress.runs.length - progress.inferenceDone - progress.failed}</span></> },
              { key: "done", label: <>Completed <span className="count">{progress.inferenceDone}</span></> },
              { key: "failed", label: <>Failed <span className="count">{progress.failed}</span></> },
            ]}
            value={filter}
            onChange={setFilter}
          />
        }
      >
        <RunTable runs={runs} selected={selected} onSelect={setSelected} />
      </Card>

      {selectedRun ? (
        <StructureCard batch={batch} run={selectedRun} runs={progress.runs} onSelect={setSelected} />
      ) : (
        <Card title="Structure">
          <div className="empty">
            {progress.inferenceDone === 0
              ? running
                ? "Structures appear here as each sequence finishes inference."
                : "No structures were predicted."
              : "Select a completed sequence to view its structure."}
          </div>
        </Card>
      )}
    </div>
  );
}

function BatchStepper({ progress }: { progress: BatchProgress }) {
  const cls = (s: string) =>
    s === "done" ? "done" : s === "running" ? "running" : s === "failed" ? "failed" : s === "cancelled" ? "cancelled" : "pending";
  const steps: { label: string; sub: string; state: string }[] = [
    { label: "Staged", sub: "sequences uploaded", state: "done" },
    { label: "MSA search", sub: `${progress.msaDone}/${progress.runs.length} on CPU`, state: progress.msaStepState },
    {
      label: "Transfer",
      sub: progress.transferStepState === "skipped" ? "same cluster" : "features to GPU site",
      state: progress.transferStepState === "skipped" ? "done" : progress.transferStepState,
    },
    {
      label: "Inference",
      sub: `${progress.inferenceDone}/${progress.runs.length} on GPU`,
      state: progress.inferenceStepState,
    },
    {
      label: "Done",
      sub: progress.status === "PARTIAL" ? `${progress.failed} failed` : "",
      state: progress.finishedAt && progress.status !== "CANCELLED" ? (progress.status === "FAILED" ? "failed" : "done") : "pending",
    },
  ];
  return (
    <ol className="stepper">
      {steps.map((s, i) => (
        <li key={s.label} className={cls(s.state)}>
          <span className="marker">{s.state === "done" ? "✓" : s.state === "failed" ? "!" : i + 1}</span>
          <span className="step-text">
            <span className="step-label">{s.label}</span>
            {s.sub && <span className="small muted">{s.sub}</span>}
          </span>
        </li>
      ))}
    </ol>
  );
}

function RunTable({ runs, selected, onSelect }: { runs: SequenceRun[]; selected: string | null; onSelect: (id: string) => void }) {
  if (runs.length === 0) return <div className="empty">Nothing here.</div>;
  return (
    <div className="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Sequence</th>
            <th>Length</th>
            <th>Stage</th>
            <th>MSA depth</th>
            <th>Mean pLDDT</th>
            <th>pTM / ipTM</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {runs.map((r) => (
            <tr key={r.id} className={r.id === selected ? "selected" : undefined}>
              <td>
                <div className="stack tight">
                  <strong>{r.id}</strong>
                  {r.msaReusedFrom && <span className="small muted">reuses MSA of {r.msaReusedFrom}</span>}
                  {r.error && <span className="small fail-count">{r.error}</span>}
                </div>
              </td>
              <td className="nowrap">
                {r.length}
                {r.chains > 1 && <span className="small muted"> · {r.chains} chains</span>}
              </td>
              <td>
                <StageBadge stage={r.stage} progress={r.progress} />
              </td>
              <td className="small">{r.result ? r.result.msaDepth.toLocaleString() : <span className="muted">—</span>}</td>
              <td>{r.result ? <PlddtChip value={r.result.meanPlddt} /> : <span className="muted">—</span>}</td>
              <td className="small nowrap">
                {r.result ? (
                  <>
                    {r.result.ptm.toFixed(2)}
                    {r.result.iptm != null && <> / {r.result.iptm.toFixed(2)}</>}
                  </>
                ) : (
                  <span className="muted">—</span>
                )}
              </td>
              <td className="actions">
                {r.stage === "completed" && (
                  <button className={`small${r.id === selected ? " primary" : ""}`} onClick={() => onSelect(r.id)}>
                    {r.id === selected ? "Viewing" : "View"}
                  </button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function StructureCard({
  batch,
  run,
  runs,
  onSelect,
}: {
  batch: FoldingBatch;
  run: SequenceRun;
  runs: SequenceRun[];
  onSelect: (id: string) => void;
}) {
  const seq = batch.sequences[run.index];
  const prediction = useMemo(
    () => predict(seq.chains, batch.inference.numModels, seedOf(batch.batchId + seq.id)),
    [seq, batch.batchId, batch.inference.numModels],
  );
  const [mode, setMode] = useState<ColorMode>("plddt");
  const [hover, setHover] = useState<number | null>(null);
  const done = runs.filter((r) => r.stage === "completed");
  const multichain = seq.chains.length > 1;
  const fileBase = `${seq.id}_${run.result?.rankedModel ?? "ranked_0"}`;

  return (
    <Card
      title={
        <div className="row">
          <h2>Structure</h2>
          <select value={run.id} onChange={(e) => onSelect(e.target.value)} aria-label="Sequence">
            {done.map((r) => (
              <option key={r.id} value={r.id}>
                {r.id}
              </option>
            ))}
          </select>
        </div>
      }
      actions={
        <div className="row">
          <Tabs<ColorMode>
            tabs={[
              { key: "plddt", label: "pLDDT" },
              ...(multichain ? [{ key: "chain" as const, label: "Chain" }] : []),
              { key: "rainbow", label: "N→C" },
            ]}
            value={mode}
            onChange={setMode}
          />
          <button className="small" onClick={() => download(`${fileBase}.pdb`, toPdb(seq.id, prediction), "chemical/x-pdb")}>
            Download PDB
          </button>
        </div>
      }
    >
      <div className="structure-grid">
        <div className="stack tight">
          <StructureViewer prediction={prediction} mode={mode} highlight={hover} onHover={setHover} />
          {mode === "plddt" ? (
            <PlddtLegend />
          ) : (
            <span className="small muted">
              {mode === "chain" ? "Coloured by chain." : "Coloured from N-terminus (blue) to C-terminus (red)."}
            </span>
          )}
        </div>
        <div className="stack">
          <div className="stat-row">
            <div className="stat">
              <span className="stat-label">Mean pLDDT</span>
              <span className="stat-value">{prediction.meanPlddt.toFixed(1)}</span>
            </div>
            <div className="stat">
              <span className="stat-label">pTM</span>
              <span className="stat-value">{run.result?.ptm.toFixed(2)}</span>
            </div>
            {run.result?.iptm != null && (
              <div className="stat">
                <span className="stat-label">ipTM</span>
                <span className="stat-value">{run.result.iptm.toFixed(2)}</span>
              </div>
            )}
            <div className="stat">
              <span className="stat-label">Ranked first</span>
              <span className="stat-value">model {prediction.bestModel}</span>
              <span className="small muted mono truncate" title={run.result?.rankedModel}>
                {run.result?.rankedModel}
              </span>
            </div>
          </div>
          <div className="stack tight">
            <span className="small muted">
              Per-residue confidence{hover != null ? ` · residue ${hover + 1}: ${prediction.plddt[hover].toFixed(1)}` : ""}
            </span>
            <PlddtPlot prediction={prediction} highlight={hover} onHover={setHover} />
          </div>
          <div className="stack tight">
            <span className="small muted">Predicted aligned error</span>
            <PaeHeatmap prediction={prediction} />
          </div>
        </div>
      </div>
    </Card>
  );
}
