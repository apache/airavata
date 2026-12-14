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
import { useRouter } from "next/navigation";
import { Fragment, useMemo, useRef, useState } from "react";
import {
  CompositionBars,
  HydropathyPlot,
  LengthHistogram,
  ResidueLegend,
  SequenceLetters,
  SequenceStrip,
} from "@/components/FoldingViz";
import { Alert, Card, Field, PageHead, Tabs } from "@/components/ui";
import {
  addBatch,
  type CheckedSequence,
  defaultInference,
  defaultMsa,
  estimate,
  EXAMPLE_CSV,
  EXAMPLE_FASTA,
  featureMb,
  type FoldingModel,
  formatHours,
  formatMb,
  type InferenceStepConfig,
  maxResidues,
  MODEL_LABEL,
  type MsaStepConfig,
  MSA_SERVER,
  parseInput,
  type Partition,
  partition,
  partitionLabel,
  PARTITIONS,
} from "@/lib/folding";

type InputMode = "upload" | "paste";

const MODEL_BLURB: Record<FoldingModel, string> = {
  alphafold2: "DeepMind's JAX implementation. Monomer, pTM and multimer weights.",
  openfold: "PyTorch reimplementation, trainable, with lower memory use on long sequences.",
};

export default function NewFoldingBatchPage() {
  const router = useRouter();
  const [name, setName] = useState("");
  const [model, setModel] = useState<FoldingModel>("alphafold2");
  const [mode, setMode] = useState<InputMode>("upload");
  const [text, setText] = useState("");
  const [fileName, setFileName] = useState<string | null>(null);
  const [msa, setMsa] = useState<MsaStepConfig>(defaultMsa);
  const [inf, setInf] = useState<InferenceStepConfig>(defaultInference);
  const [submitting, setSubmitting] = useState(false);

  const parsed = useMemo(() => (text.trim() ? parseInput(text, fileName ?? undefined) : null), [text, fileName]);
  const all = parsed?.sequences ?? [];
  const valid = all.filter((s) => !s.issues.some((i) => i.level === "error"));
  const skipped = all.length - valid.length;
  const complexes = valid.filter((s) => s.chains.length > 1).length;

  const gpu = partition(inf.siteId);
  const limit = maxResidues(gpu?.gpuMemoryGb);
  const plan = useMemo(() => estimate(valid, msa, inf), [valid, msa, inf]);
  const msaSite = msa.method === "jackhmmer" ? partition(msa.siteId) : undefined;

  const loadText = (t: string, file: string | null) => {
    setText(t);
    setFileName(file);
    if (!name && file) setName(file.replace(/\.[^.]+$/, ""));
  };

  const problems: string[] = [];
  if (!name.trim()) problems.push("Name the batch.");
  if (valid.length === 0) problems.push("Add at least one valid sequence.");
  if (msa.method === "jackhmmer" && !msaSite) problems.push("Choose where the MSA search runs.");
  if (msaSite && !msaSite.databases.includes(msa.databases))
    problems.push(`${partitionLabel(msaSite)} does not have the ${msa.databases} databases.`);
  if (!gpu) problems.push("Choose where inference runs.");
  if (gpu && !gpu.params.includes(model)) problems.push(`${partitionLabel(gpu)} has no ${MODEL_LABEL[model]} weights.`);
  if (complexes > 0 && inf.preset !== "multimer")
    problems.push(`${complexes} input${complexes === 1 ? " is a complex" : "s are complexes"}; use the multimer preset to model chain interfaces.`);

  const blocking = problems.filter((p) => !p.includes("multimer preset"));

  const submit = () => {
    setSubmitting(true);
    const batch = addBatch({
      name: name.trim(),
      model,
      sourceFile: fileName,
      sequences: valid.map(({ id, description, chains }) => ({ id, description, chains })),
      msa: msa.method === "mmseqs2-server" ? { ...msa, siteId: "" } : msa,
      inference: inf,
    });
    router.push(`/folding/view/?id=${batch.batchId}`);
  };

  return (
    <div className="stack">
      <div>
        <Link href="/folding/" className="small muted">
          ← All batches
        </Link>
      </div>
      <PageHead
        title="New prediction batch"
        sub="Upload sequences, check them, then choose where the CPU-bound MSA search and the GPU-bound inference each run."
      />

      <Card title="1. Sequences">
        <div className="stack">
          <div className="form-grid">
            <Field label="Batch name">
              <input value={name} onChange={(e) => setName(e.target.value)} placeholder="kinase-panel-2026-12" />
            </Field>
          </div>
          <div className="field">
            <span>Model</span>
            <div className="choice-cards">
              {(Object.keys(MODEL_LABEL) as FoldingModel[]).map((m) => (
                <label key={m} className={`choice${model === m ? " on" : ""}`}>
                  <input type="radio" name="model" checked={model === m} onChange={() => setModel(m)} />
                  <strong>{MODEL_LABEL[m]}</strong>
                  <span className="small muted">{MODEL_BLURB[m]}</span>
                </label>
              ))}
            </div>
          </div>
          <Tabs<InputMode>
            tabs={[
              { key: "upload", label: "Upload file" },
              { key: "paste", label: "Paste" },
            ]}
            value={mode}
            onChange={setMode}
          />
          {mode === "upload" ? (
            <DropZone fileName={fileName} onFile={(t, f) => loadText(t, f)} />
          ) : (
            <textarea
              className="run-command"
              rows={10}
              value={text}
              onChange={(e) => {
                setText(e.target.value);
                setFileName(null);
              }}
              placeholder={">my_protein optional description\nMKTAYIAKQRQISFVKSHFSRQ...\n\nor CSV:\nid,sequence\nmy_protein,MKTAYIAKQRQISFVKSHFSRQ..."}
              spellCheck={false}
              autoCapitalize="off"
              autoCorrect="off"
            />
          )}
          <div className="row small">
            <span className="muted">Try an example:</span>
            <button className="small" onClick={() => loadText(EXAMPLE_FASTA, "examples.fasta")}>
              FASTA
            </button>
            <button className="small" onClick={() => loadText(EXAMPLE_CSV, "examples.csv")}>
              CSV
            </button>
            {text && (
              <button className="small" onClick={() => loadText("", null)}>
                Clear
              </button>
            )}
          </div>
          <p className="small muted" style={{ margin: 0 }}>
            FASTA: one record per protein. CSV: an <code>id,sequence</code> header (an optional{" "}
            <code>description</code> column too). Separate the chains of a complex with <code>:</code>, as in{" "}
            <code>CHAINA:CHAINB</code>.
          </p>
        </div>
      </Card>

      {parsed && (
        <SequencePreview
          sequences={all}
          fileErrors={parsed.fileErrors}
          format={parsed.format}
          limit={limit}
          gpuName={gpu?.gpuType}
          skipped={skipped}
        />
      )}

      <Card
        title={
          <div className="step-title">
            <span className="step-kind cpu">CPU</span>
            <h2>2. MSA search</h2>
          </div>
        }
        actions={<span className="small muted">builds each sequence's alignment and template features</span>}
      >
        <MsaFields value={msa} onChange={setMsa} />
      </Card>

      <Card
        title={
          <div className="step-title">
            <span className="step-kind gpu">GPU</span>
            <h2>3. Inference</h2>
          </div>
        }
        actions={<span className="small muted">runs the model on each sequence's features</span>}
      >
        <InferenceFields value={inf} onChange={setInf} model={model} complexes={complexes} tooLong={plan.tooLong} />
      </Card>

      <Card title="4. Plan">
        <div className="stack">
          <FlowDiagram
            count={valid.length}
            msa={msa}
            msaSite={msaSite}
            gpu={gpu}
            transferMb={plan.transferMb}
            model={model}
          />
          <div className="stat-row">
            <div className="stat">
              <span className="stat-label">MSA CPU-hours</span>
              <span className="stat-value">{msa.method === "mmseqs2-server" ? "—" : formatHours(plan.msaCpuHours).replace(/ h$/, "")}</span>
              <span className="small muted">{msa.method === "mmseqs2-server" ? "searched remotely" : `≈ ${formatHours(plan.msaWallHours)} wall`}</span>
            </div>
            <div className="stat">
              <span className="stat-label">GPU-hours</span>
              <span className="stat-value">{formatHours(plan.gpuHours).replace(/ h$/, "")}</span>
              <span className="small muted">≈ {formatHours(plan.inferenceWallHours)} on {inf.concurrency} GPU{inf.concurrency === 1 ? "" : "s"}</span>
            </div>
            <div className="stat">
              <span className="stat-label">Data moved</span>
              <span className="stat-value">{plan.transferMb ? formatMb(plan.transferMb) : "—"}</span>
              <span className="small muted">{plan.transferMb ? "MSAs + features to the GPU cluster" : "same cluster, no copy"}</span>
            </div>
            <div className="stat">
              <span className="stat-label">Longest input</span>
              <span className="stat-value">{plan.longest || "—"}</span>
              <span className="small muted">{limit ? `GPU limit ≈ ${limit}` : "residues"}</span>
            </div>
          </div>
          <p className="small muted" style={{ margin: 0 }}>
            Estimates are rough and exclude queue time. Inference for a sequence starts as soon as its own MSA is ready,
            so the two steps overlap across the batch.
          </p>
          {plan.tooLong.length > 0 && (
            <Alert kind="warn">
              {plan.tooLong.length} sequence{plan.tooLong.length === 1 ? "" : "s"} ({plan.tooLong.slice(0, 5).join(", ")}
              {plan.tooLong.length > 5 ? ", …" : ""}) exceed what one {gpu?.gpuType} holds and will fail with out of
              memory. Pick a larger GPU or remove them.
            </Alert>
          )}
          {problems.length > 0 && (
            <ul className="problems">
              {problems.map((p) => (
                <li key={p} className={blocking.includes(p) ? "error" : "warn"}>
                  {p}
                </li>
              ))}
            </ul>
          )}
          <div className="row">
            <button className="primary" disabled={blocking.length > 0 || submitting} onClick={submit}>
              {submitting ? "Submitting…" : `Submit ${valid.length || ""} sequence${valid.length === 1 ? "" : "s"}`}
            </button>
            {skipped > 0 && <span className="small muted">{skipped} with errors will be left out.</span>}
          </div>
        </div>
      </Card>
    </div>
  );
}

function DropZone({ fileName, onFile }: { fileName: string | null; onFile: (text: string, name: string) => void }) {
  const [over, setOver] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const input = useRef<HTMLInputElement>(null);

  const read = async (f: File | undefined) => {
    if (!f) return;
    setError(null);
    if (f.size > 20 * 1024 * 1024) {
      setError("That file is over 20 MB. Split the batch into smaller files.");
      return;
    }
    onFile(await f.text(), f.name);
  };

  return (
    <div
      className={`dropzone${over ? " over" : ""}`}
      onDragOver={(e) => {
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => {
        e.preventDefault();
        setOver(false);
        void read(e.dataTransfer.files[0]);
      }}
      onClick={() => input.current?.click()}
      role="button"
      tabIndex={0}
      onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && input.current?.click()}
    >
      <input
        ref={input}
        type="file"
        accept=".fasta,.fa,.faa,.fas,.csv,.tsv,.txt"
        hidden
        onChange={(e) => void read(e.target.files?.[0])}
      />
      <strong>{fileName ? fileName : "Drop a FASTA or CSV file here"}</strong>
      <span className="small muted">{fileName ? "Drop or click to replace" : "or click to choose · .fasta .fa .csv .tsv"}</span>
      {error && <span className="small fail-count">{error}</span>}
    </div>
  );
}

type PreviewFilter = "all" | "issues";

function SequencePreview({
  sequences,
  fileErrors,
  format,
  limit,
  gpuName,
  skipped,
}: {
  sequences: CheckedSequence[];
  fileErrors: string[];
  format: "fasta" | "csv";
  limit: number;
  gpuName?: string;
  skipped: number;
}) {
  const [open, setOpen] = useState<string | null>(null);
  const [filter, setFilter] = useState<PreviewFilter>("all");
  const withIssues = sequences.filter((s) => s.issues.length > 0);
  const lengths = sequences.map((s) => s.length);
  const total = lengths.reduce((a, b) => a + b, 0);
  const shown = (filter === "issues" ? withIssues : sequences).slice(0, 200);
  const longest = Math.max(1, ...lengths);

  return (
    <Card title="Preview" actions={<span className="small muted">read as {format.toUpperCase()}</span>}>
      <div className="stack">
        {fileErrors.length > 0 && (
          <Alert>
            {fileErrors.slice(0, 5).map((e) => (
              <div key={e}>{e}</div>
            ))}
            {fileErrors.length > 5 && <div>…and {fileErrors.length - 5} more.</div>}
          </Alert>
        )}
        <div className="stat-row">
          <div className="stat">
            <span className="stat-label">Sequences</span>
            <span className="stat-value">{sequences.length}</span>
          </div>
          <div className="stat">
            <span className="stat-label">Residues</span>
            <span className="stat-value">{total.toLocaleString()}</span>
          </div>
          <div className="stat">
            <span className="stat-label">Length</span>
            <span className="stat-value">
              {sequences.length ? `${Math.min(...lengths)}–${Math.max(...lengths)}` : "—"}
            </span>
          </div>
          <div className="stat">
            <span className="stat-label">Complexes</span>
            <span className="stat-value">{sequences.filter((s) => s.chains.length > 1).length}</span>
          </div>
          <div className="stat">
            <span className="stat-label">Will be skipped</span>
            <span className={`stat-value${skipped ? " fail-count" : ""}`}>{skipped}</span>
          </div>
        </div>
        {sequences.length > 1 && (
          <div className="stack tight">
            <span className="small muted">Length distribution{gpuName ? `, against one ${gpuName}` : ""}</span>
            <LengthHistogram lengths={lengths} limit={limit} />
          </div>
        )}
        <div className="row" style={{ justifyContent: "space-between", flexWrap: "wrap" }}>
          <Tabs<PreviewFilter>
            tabs={[
              { key: "all", label: <>All <span className="count">{sequences.length}</span></> },
              { key: "issues", label: <>Needs attention <span className="count">{withIssues.length}</span></> },
            ]}
            value={filter}
            onChange={setFilter}
          />
          <ResidueLegend />
        </div>
      </div>
      <div className="table-wrap preview-table">
        <table>
          <thead>
            <tr>
              <th>Id</th>
              <th>Length</th>
              <th style={{ width: "45%" }}>Sequence</th>
              <th>Checks</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((s) => {
              const isOpen = open === s.id;
              const errors = s.issues.filter((i) => i.level === "error");
              const over = limit > 0 && s.length > limit;
              return (
                <Fragment key={s.id + s.chains.join(":")}>
                  <tr className={`clickable${isOpen ? " open" : ""}`} onClick={() => setOpen(isOpen ? null : s.id)}>
                    <td>
                      <div className="stack tight">
                        <span className="nowrap">
                          <span className="caret">{isOpen ? "▾" : "▸"}</span> <strong>{s.id}</strong>
                        </span>
                        {s.description && <span className="small muted truncate">{s.description}</span>}
                      </div>
                    </td>
                    <td className="nowrap">
                      {s.length}
                      {s.chains.length > 1 && <span className="small muted"> · {s.chains.length} chains</span>}
                    </td>
                    <td>
                      <div style={{ width: `${Math.max(4, (s.length / longest) * 100)}%` }}>
                        <SequenceStrip chains={s.chains} />
                      </div>
                    </td>
                    <td>
                      {errors.length > 0 ? (
                        <span className="badge danger">{errors[0].text}</span>
                      ) : over ? (
                        <span className="badge warn">Too long for GPU</span>
                      ) : s.issues.length > 0 ? (
                        <span className="badge warn" title={s.issues.map((i) => i.text).join("\n")}>
                          {s.issues.length} warning{s.issues.length === 1 ? "" : "s"}
                        </span>
                      ) : (
                        <span className="badge ok">OK</span>
                      )}
                    </td>
                  </tr>
                  {isOpen && (
                    <tr className="detail">
                      <td colSpan={4}>
                        <SequenceDetail s={s} />
                      </td>
                    </tr>
                  )}
                </Fragment>
              );
            })}
          </tbody>
        </table>
        {(filter === "issues" ? withIssues : sequences).length > shown.length && (
          <div className="empty">Showing the first {shown.length}. All of them are checked and submitted.</div>
        )}
        {shown.length === 0 && <div className="empty">{filter === "issues" ? "Nothing needs attention." : "No sequences found."}</div>}
      </div>
    </Card>
  );
}

function SequenceDetail({ s }: { s: CheckedSequence }) {
  const joined = s.chains.join("");
  return (
    <div className="seq-detail">
      {s.issues.length > 0 && (
        <ul className="problems">
          {s.issues.map((i) => (
            <li key={i.text} className={i.level}>
              {i.text}
            </li>
          ))}
        </ul>
      )}
      <SequenceLetters chains={s.chains} />
      <div className="seq-charts">
        <div className="stack tight">
          <span className="small muted">Hydropathy (Kyte–Doolittle, window 9). Shaded: likely membrane-spanning.</span>
          <HydropathyPlot seq={joined} />
        </div>
        <div className="stack tight">
          <span className="small muted">Composition</span>
          <CompositionBars seq={joined} />
        </div>
      </div>
    </div>
  );
}

function siteOption(p: Partition, extra: string) {
  return (
    <option key={p.siteId} value={p.siteId}>
      {partitionLabel(p)} — {extra}
    </option>
  );
}

function MsaFields({ value, onChange }: { value: MsaStepConfig; onChange: (v: MsaStepConfig) => void }) {
  const set = <K extends keyof MsaStepConfig>(k: K, v: MsaStepConfig[K]) => onChange({ ...value, [k]: v });
  const site = partition(value.siteId);
  const cpuSites = PARTITIONS.filter((p) => p.kind === "cpu");
  const onServer = value.method === "mmseqs2-server";

  return (
    <div className="stack">
      <div className="choice-cards">
        <label className={`choice${!onServer ? " on" : ""}`}>
          <input type="radio" name="msa-method" checked={!onServer} onChange={() => onChange({ ...value, method: "jackhmmer", siteId: value.siteId || "campus-compute" })} />
          <strong>On a cluster</strong>
          <span className="small muted">jackhmmer and HHblits over databases staged on the cluster. Sequences stay in-house; costs CPU-hours.</span>
        </label>
        <label className={`choice${onServer ? " on" : ""}`}>
          <input type="radio" name="msa-method" checked={onServer} onChange={() => set("method", "mmseqs2-server")} />
          <strong>{MSA_SERVER.name}</strong>
          <span className="small muted">MMseqs2 against UniRef and environmental databases. Minutes per sequence, no allocation used.</span>
        </label>
      </div>

      {onServer ? (
        <Alert kind="warn">
          Sequences are sent to <code>{MSA_SERVER.url}</code>. Do not use the server for confidential or unpublished
          sequences. Template search is not available with the server.
        </Alert>
      ) : (
        <>
          <div className="form-grid">
            <Field label="Cluster and partition">
              <select value={value.siteId} onChange={(e) => set("siteId", e.target.value)}>
                {cpuSites.map((p) => siteOption(p, `${p.cpusPerNode} cores, ${p.memoryGb} GB`))}
              </select>
            </Field>
            <Field label="Databases" hint={site?.databasePath}>
              <select value={value.databases} onChange={(e) => set("databases", e.target.value as MsaStepConfig["databases"])}>
                <option value="full_dbs" disabled={!!site && !site.databases.includes("full_dbs")}>
                  Full (BFD, UniRef90, MGnify) — about 2.6 TB
                </option>
                <option value="reduced_dbs" disabled={!!site && !site.databases.includes("reduced_dbs")}>
                  Reduced (small BFD) — faster, slightly less accurate
                </option>
              </select>
            </Field>
            <Field label="CPUs per sequence">
              <input type="number" min={1} max={site?.cpusPerNode ?? 128} value={value.cpusPerTask} onChange={(e) => set("cpusPerTask", Number(e.target.value) || 1)} />
            </Field>
            <Field label="Memory per sequence" hint="GB">
              <input type="number" min={8} max={site?.memoryGb ?? 1024} value={value.memoryGb} onChange={(e) => set("memoryGb", Number(e.target.value) || 8)} />
            </Field>
            <Field label="Concurrent searches" hint="array tasks at once">
              <input type="number" min={1} max={256} value={value.concurrency} onChange={(e) => set("concurrency", Math.max(1, Number(e.target.value) || 1))} />
            </Field>
            <Field label="Wall time per sequence" hint="minutes">
              <input type="number" min={10} value={value.wallTimeMinutes} onChange={(e) => set("wallTimeMinutes", Number(e.target.value) || 60)} />
            </Field>
          </div>
          <label className="check small">
            <input type="checkbox" checked={value.templates} onChange={(e) => set("templates", e.target.checked)} />
            Search PDB templates (hmmsearch against pdb_seqres)
          </label>
          {site && (
            <p className="small muted" style={{ margin: 0 }}>
              Runs as a Slurm job array on <code>{site.host}</code>, partition <code>{site.partition}</code>. Queue wait
              right now ≈ {site.queueWaitMinutes} min.
            </p>
          )}
        </>
      )}
    </div>
  );
}

function InferenceFields({
  value,
  onChange,
  model,
  complexes,
  tooLong,
}: {
  value: InferenceStepConfig;
  onChange: (v: InferenceStepConfig) => void;
  model: FoldingModel;
  complexes: number;
  tooLong: string[];
}) {
  const set = <K extends keyof InferenceStepConfig>(k: K, v: InferenceStepConfig[K]) => onChange({ ...value, [k]: v });
  const gpus = PARTITIONS.filter((p) => p.kind === "gpu");
  const site = partition(value.siteId);

  return (
    <div className="stack">
      <div className="gpu-picker">
        {gpus.map((p) => {
          const hasParams = p.params.includes(model);
          return (
            <label key={p.siteId} className={`choice${value.siteId === p.siteId ? " on" : ""}${hasParams ? "" : " disabled"}`}>
              <input
                type="radio"
                name="gpu-site"
                checked={value.siteId === p.siteId}
                disabled={!hasParams}
                onChange={() => onChange({ ...value, siteId: p.siteId, concurrency: Math.min(value.concurrency, p.gpusPerNode ?? 1) })}
              />
              <strong>{p.gpuType}</strong>
              <span className="small">{partitionLabel(p)}</span>
              <span className="small muted">
                {hasParams
                  ? `${p.gpusPerNode} per node · fits ≈ ${maxResidues(p.gpuMemoryGb).toLocaleString()} residues · queue ≈ ${p.queueWaitMinutes} min`
                  : `No ${MODEL_LABEL[model]} weights here`}
              </span>
            </label>
          );
        })}
      </div>
      <div className="form-grid">
        <Field label="Model preset" hint={complexes > 0 ? `${complexes} complex${complexes === 1 ? "" : "es"} in batch` : undefined}>
          <select value={value.preset} onChange={(e) => set("preset", e.target.value as InferenceStepConfig["preset"])}>
            <option value="monomer">Monomer</option>
            <option value="monomer_ptm">Monomer with pTM and PAE</option>
            <option value="multimer">Multimer (complexes)</option>
          </select>
        </Field>
        <Field label="Models per sequence">
          <select value={value.numModels} onChange={(e) => set("numModels", Number(e.target.value))}>
            {[1, 2, 3, 4, 5].map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
        </Field>
        <Field label="Recycles">
          <select value={value.numRecycles} onChange={(e) => set("numRecycles", Number(e.target.value))}>
            {[1, 3, 6, 12, 20].map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
        </Field>
        <Field label="Amber relax">
          <select value={value.relax} onChange={(e) => set("relax", e.target.value as InferenceStepConfig["relax"])}>
            <option value="none">None</option>
            <option value="best">Best model only</option>
            <option value="all">All models</option>
          </select>
        </Field>
        <Field label="GPUs at once" hint={site ? `up to ${site.gpusPerNode} per node` : undefined}>
          <input type="number" min={1} max={64} value={value.concurrency} onChange={(e) => set("concurrency", Math.max(1, Number(e.target.value) || 1))} />
        </Field>
        <Field label="Queue order">
          <select value={value.order} onChange={(e) => set("order", e.target.value as InferenceStepConfig["order"])}>
            <option value="input">As MSAs finish</option>
            <option value="shortest-first">Shortest first</option>
            <option value="longest-first">Longest first</option>
          </select>
        </Field>
        <Field label="Wall time per sequence" hint="minutes">
          <input type="number" min={10} value={value.wallTimeMinutes} onChange={(e) => set("wallTimeMinutes", Number(e.target.value) || 60)} />
        </Field>
      </div>
      {tooLong.length > 0 && site && (
        <p className="small fail-count" style={{ margin: 0 }}>
          {tooLong.length} sequence{tooLong.length === 1 ? "" : "s"} too long for {site.gpuType}.
        </p>
      )}
    </div>
  );
}

function FlowDiagram({
  count,
  msa,
  msaSite,
  gpu,
  transferMb,
  model,
}: {
  count: number;
  msa: MsaStepConfig;
  msaSite?: Partition;
  gpu?: Partition;
  transferMb: number;
  model: FoldingModel;
}) {
  const server = msa.method === "mmseqs2-server";
  return (
    <ol className="flow" aria-label="Workflow">
      <li>
        <span className="flow-label">Input</span>
        <strong>
          {count} sequence{count === 1 ? "" : "s"}
        </strong>
        <span className="small muted">staged to the MSA site</span>
      </li>
      <li className="cpu">
        <span className="flow-label">Step 1 · CPU</span>
        <strong>MSA search</strong>
        <span className="small muted">
          {server ? MSA_SERVER.name : msaSite ? `${msaSite.clusterName} · ${msaSite.partition}` : "not chosen"}
        </span>
      </li>
      <li className={transferMb ? "" : "skipped"}>
        <span className="flow-label">Transfer</span>
        <strong>{transferMb ? formatMb(transferMb) : "None"}</strong>
        <span className="small muted">
          {transferMb ? `≈ ${formatMb(featureMb(300, msa))} per 300 residues` : "MSA and GPU on one cluster"}
        </span>
      </li>
      <li className="gpu">
        <span className="flow-label">Step 2 · GPU</span>
        <strong>{MODEL_LABEL[model]}</strong>
        <span className="small muted">{gpu ? `${gpu.clusterName} · ${gpu.gpuType}` : "not chosen"}</span>
      </li>
      <li>
        <span className="flow-label">Output</span>
        <strong>Structures</strong>
        <span className="small muted">PDB, pLDDT, PAE</span>
      </li>
    </ol>
  );
}
