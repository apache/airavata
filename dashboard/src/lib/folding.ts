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

// Structure prediction (AlphaFold / OpenFold) — a mock of the extension's dashboard.
//
// A batch runs in two workflow steps on possibly different clusters:
//   1. MSA: CPU bound. jackhmmer/hhblits over the genetic databases on a CPU partition,
//      or MMseqs2 against a remote MSA server.
//   2. Inference: GPU bound. The model runs on each sequence's features on a GPU
//      partition. When the two steps run on different clusters, each sequence's MSA and
//      features are copied across before its inference starts.
//
// Nothing here talks to the server yet. Batches live in this browser's localStorage and
// their progress is simulated from the time they were submitted, so the pages behave as
// they will once the extension's API exists. Structures, pLDDT and PAE are synthetic.

export type FoldingModel = "alphafold2" | "openfold";
export type MsaMethod = "jackhmmer" | "mmseqs2-server";
export type MsaDatabases = "full_dbs" | "reduced_dbs";
export type ModelPreset = "monomer" | "monomer_ptm" | "multimer";
export type RelaxMode = "none" | "best" | "all";

export const MODEL_LABEL: Record<FoldingModel, string> = {
  alphafold2: "AlphaFold 2",
  openfold: "OpenFold",
};

export const MSA_METHOD_LABEL: Record<MsaMethod, string> = {
  jackhmmer: "jackhmmer + hhblits on a cluster",
  "mmseqs2-server": "MMseqs2 MSA server",
};

// ---------------------------------------------------------------------------------
// Input parsing and validation

export interface ParsedSequence {
  id: string;
  description: string;
  // One entry per chain. Chains are separated by ":" in the input, the ColabFold
  // convention for complexes.
  chains: string[];
}

export interface SequenceIssue {
  level: "error" | "warn";
  text: string;
}

export interface CheckedSequence extends ParsedSequence {
  length: number;
  issues: SequenceIssue[];
}

export interface ParseResult {
  format: "fasta" | "csv";
  sequences: CheckedSequence[];
  // Problems with the file itself rather than one sequence.
  fileErrors: string[];
}

const STANDARD = new Set("ACDEFGHIKLMNPQRSTVWY");
const AMBIGUOUS = new Set("XBZUO");

export const MIN_LENGTH = 16;

// detectFormat treats text starting with ">" as FASTA and anything else as CSV.
export function detectFormat(text: string, fileName?: string): "fasta" | "csv" {
  if (fileName && /\.(csv|tsv)$/i.test(fileName)) return "csv";
  if (fileName && /\.(fa|fasta|faa|fas)$/i.test(fileName)) return "fasta";
  return text.trimStart().startsWith(">") ? "fasta" : "csv";
}

export function parseInput(text: string, fileName?: string): ParseResult {
  const format = detectFormat(text, fileName);
  const { sequences, fileErrors } = format === "fasta" ? parseFasta(text) : parseCsv(text);
  return { format, sequences: check(sequences), fileErrors };
}

function parseFasta(text: string): { sequences: ParsedSequence[]; fileErrors: string[] } {
  const sequences: ParsedSequence[] = [];
  const fileErrors: string[] = [];
  let current: { header: string; body: string[] } | null = null;
  const flush = () => {
    if (!current) return;
    const [id, ...rest] = current.header.trim().split(/\s+/);
    sequences.push({
      id: id || `seq_${sequences.length + 1}`,
      description: rest.join(" "),
      chains: splitChains(current.body.join("")),
    });
  };
  text.split(/\r?\n/).forEach((line, i) => {
    if (line.startsWith(">")) {
      flush();
      current = { header: line.slice(1), body: [] };
    } else if (line.trim()) {
      if (!current) fileErrors.push(`Line ${i + 1}: sequence data before the first ">" header.`);
      else current.body.push(line.trim());
    }
  });
  flush();
  return { sequences, fileErrors };
}

function parseCsv(text: string): { sequences: ParsedSequence[]; fileErrors: string[] } {
  const fileErrors: string[] = [];
  const lines = text.split(/\r?\n/).filter((l) => l.trim() && !l.trimStart().startsWith("#"));
  if (lines.length === 0) return { sequences: [], fileErrors };
  const delim = lines[0].includes("\t") && !lines[0].includes(",") ? "\t" : ",";
  const cells = (l: string) => l.split(delim).map((c) => c.trim().replace(/^"(.*)"$/, "$1"));

  const head = cells(lines[0]).map((h) => h.toLowerCase());
  const seqCol = head.findIndex((h) => ["sequence", "seq", "aa_sequence", "protein_sequence"].includes(h));
  const idCol = head.findIndex((h) => ["id", "name", "seq_id", "identifier", "jobname", "job_name"].includes(h));
  const descCol = head.findIndex((h) => ["description", "desc", "notes"].includes(h));
  const hasHeader = seqCol >= 0;
  if (!hasHeader && cells(lines[0]).length < 2) {
    fileErrors.push('CSV needs an "id,sequence" header, or two columns: id then sequence.');
    return { sequences: [], fileErrors };
  }
  const si = hasHeader ? seqCol : 1;
  const ii = hasHeader ? idCol : 0;

  const sequences = (hasHeader ? lines.slice(1) : lines).flatMap((line, n) => {
    const row = cells(line);
    const seq = row[si] ?? "";
    if (!seq) {
      fileErrors.push(`Row ${n + (hasHeader ? 2 : 1)}: no sequence.`);
      return [];
    }
    return [
      {
        id: (ii >= 0 && row[ii]) || `seq_${n + 1}`,
        description: descCol >= 0 ? row[descCol] ?? "" : "",
        chains: splitChains(seq),
      },
    ];
  });
  return { sequences, fileErrors };
}

function splitChains(raw: string): string[] {
  return raw
    .toUpperCase()
    .replace(/\s+/g, "")
    .replace(/\*$/, "")
    .split(":")
    .filter(Boolean);
}

function check(sequences: ParsedSequence[]): CheckedSequence[] {
  const idCount = new Map<string, number>();
  const seqFirst = new Map<string, string>();
  sequences.forEach((s) => idCount.set(s.id, (idCount.get(s.id) ?? 0) + 1));

  return sequences.map((s) => {
    const issues: SequenceIssue[] = [];
    const joined = s.chains.join("");
    const length = joined.length;

    if (length === 0) issues.push({ level: "error", text: "Empty sequence." });
    const bad = [...new Set(joined)].filter((c) => !STANDARD.has(c) && !AMBIGUOUS.has(c));
    if (bad.length) issues.push({ level: "error", text: `Invalid characters: ${bad.join(" ")}` });
    const ambiguous = [...new Set(joined)].filter((c) => AMBIGUOUS.has(c));
    if (ambiguous.length)
      issues.push({ level: "warn", text: `Non-standard residues ${ambiguous.join(" ")} are folded as X (unknown).` });
    if (length > 0 && /^[ACGTUN]+$/.test(joined))
      issues.push({ level: "error", text: "Looks like a nucleotide sequence; these models fold proteins." });
    s.chains.forEach((c, i) => {
      if (c.length > 0 && c.length < MIN_LENGTH)
        issues.push({
          level: "warn",
          text: `${s.chains.length > 1 ? `Chain ${chainLetter(i)}` : "Sequence"} is ${c.length} residues; MSAs for very short sequences are shallow.`,
        });
    });
    if ((idCount.get(s.id) ?? 0) > 1) issues.push({ level: "error", text: `Duplicate id "${s.id}".` });
    if (!/^[A-Za-z0-9._-]+$/.test(s.id))
      issues.push({ level: "warn", text: "Id has characters other than letters, digits, . _ -; they are replaced in output file names." });
    const key = s.chains.join(":");
    const first = seqFirst.get(key);
    if (first) issues.push({ level: "warn", text: `Same sequence as ${first}; its MSA is reused.` });
    else seqFirst.set(key, s.id);

    return { ...s, length, issues };
  });
}

export function chainLetter(i: number): string {
  return String.fromCharCode(65 + (i % 26));
}

// ---------------------------------------------------------------------------------
// Residue properties, for previews

export type ResidueClass = "hydrophobic" | "aromatic" | "polar" | "positive" | "negative" | "special" | "unknown";

const CLASS_OF: Record<string, ResidueClass> = {};
for (const c of "AVLIM") CLASS_OF[c] = "hydrophobic";
for (const c of "FWY") CLASS_OF[c] = "aromatic";
for (const c of "STNQC") CLASS_OF[c] = "polar";
for (const c of "KRH") CLASS_OF[c] = "positive";
for (const c of "DE") CLASS_OF[c] = "negative";
for (const c of "GP") CLASS_OF[c] = "special";

export function residueClass(c: string): ResidueClass {
  return CLASS_OF[c] ?? "unknown";
}

export const RESIDUE_CLASS_LABEL: Record<ResidueClass, string> = {
  hydrophobic: "Hydrophobic (A V L I M)",
  aromatic: "Aromatic (F W Y)",
  polar: "Polar (S T N Q C)",
  positive: "Positive (K R H)",
  negative: "Negative (D E)",
  special: "Gly / Pro",
  unknown: "Unknown",
};

const KYTE_DOOLITTLE: Record<string, number> = {
  A: 1.8, R: -4.5, N: -3.5, D: -3.5, C: 2.5, Q: -3.5, E: -3.5, G: -0.4, H: -3.2, I: 4.5,
  L: 3.8, K: -3.9, M: 1.9, F: 2.8, P: -1.6, S: -0.8, T: -0.7, W: -0.9, Y: -1.3, V: 4.2,
};

// hydropathy is the Kyte–Doolittle score averaged over a sliding window, one value per
// residue.
export function hydropathy(seq: string, window = 9): number[] {
  const half = Math.floor(window / 2);
  return [...seq].map((_, i) => {
    let sum = 0;
    let n = 0;
    for (let j = Math.max(0, i - half); j <= Math.min(seq.length - 1, i + half); j++) {
      sum += KYTE_DOOLITTLE[seq[j]] ?? 0;
      n++;
    }
    return sum / n;
  });
}

export function composition(seq: string): { residue: string; count: number }[] {
  const counts = new Map<string, number>();
  for (const c of seq) counts.set(c, (counts.get(c) ?? 0) + 1);
  return [...counts.entries()].map(([residue, count]) => ({ residue, count })).sort((a, b) => b.count - a.count);
}

// ---------------------------------------------------------------------------------
// Where the steps run (mock sites; the real extension reads clusters and partitions)

export interface Partition {
  siteId: string;
  clusterName: string;
  host: string;
  partition: string;
  kind: "cpu" | "gpu";
  cpusPerNode: number;
  memoryGb: number;
  gpuType?: string;
  gpuMemoryGb?: number;
  gpusPerNode?: number;
  // Relative speed of one GPU, A100 = 1.
  gpuSpeed?: number;
  // Genetic databases staged on the cluster's shared file system.
  databases: MsaDatabases[];
  databasePath?: string;
  // Model weights staged for inference.
  params: FoldingModel[];
  queueWaitMinutes: number;
}

export const PARTITIONS: Partition[] = [
  {
    siteId: "campus-compute",
    clusterName: "Campus HPC",
    host: "login.hpc.example.edu",
    partition: "compute",
    kind: "cpu",
    cpusPerNode: 128,
    memoryGb: 256,
    databases: ["full_dbs", "reduced_dbs"],
    databasePath: "/shared/alphafold/databases",
    params: [],
    queueWaitMinutes: 4,
  },
  {
    siteId: "campus-highmem",
    clusterName: "Campus HPC",
    host: "login.hpc.example.edu",
    partition: "highmem",
    kind: "cpu",
    cpusPerNode: 64,
    memoryGb: 1024,
    databases: ["full_dbs", "reduced_dbs"],
    databasePath: "/shared/alphafold/databases",
    params: [],
    queueWaitMinutes: 22,
  },
  {
    siteId: "campus-gpu-a100",
    clusterName: "Campus HPC",
    host: "login.hpc.example.edu",
    partition: "gpu-a100",
    kind: "gpu",
    cpusPerNode: 64,
    memoryGb: 512,
    gpuType: "A100 80GB",
    gpuMemoryGb: 80,
    gpusPerNode: 4,
    gpuSpeed: 1,
    databases: ["full_dbs", "reduced_dbs"],
    databasePath: "/shared/alphafold/databases",
    params: ["alphafold2", "openfold"],
    queueWaitMinutes: 35,
  },
  {
    siteId: "campus-gpu-v100",
    clusterName: "Campus HPC",
    host: "login.hpc.example.edu",
    partition: "gpu-v100",
    kind: "gpu",
    cpusPerNode: 40,
    memoryGb: 384,
    gpuType: "V100 32GB",
    gpuMemoryGb: 32,
    gpusPerNode: 4,
    gpuSpeed: 0.45,
    databases: ["full_dbs", "reduced_dbs"],
    databasePath: "/shared/alphafold/databases",
    params: ["alphafold2"],
    queueWaitMinutes: 6,
  },
  {
    siteId: "nrp-h100",
    clusterName: "Regional GPU cluster",
    host: "gpu.cluster.example.org",
    partition: "h100",
    kind: "gpu",
    cpusPerNode: 96,
    memoryGb: 1024,
    gpuType: "H100 80GB",
    gpuMemoryGb: 80,
    gpusPerNode: 8,
    gpuSpeed: 1.8,
    databases: [],
    params: ["alphafold2", "openfold"],
    queueWaitMinutes: 12,
  },
  {
    siteId: "nrp-l40s",
    clusterName: "Regional GPU cluster",
    host: "gpu.cluster.example.org",
    partition: "l40s",
    kind: "gpu",
    cpusPerNode: 64,
    memoryGb: 512,
    gpuType: "L40S 48GB",
    gpuMemoryGb: 48,
    gpusPerNode: 4,
    gpuSpeed: 0.8,
    databases: [],
    params: ["alphafold2", "openfold"],
    queueWaitMinutes: 3,
  },
  {
    siteId: "lab-cpu",
    clusterName: "Lab cluster",
    host: "lab.example.edu",
    partition: "cpu",
    kind: "cpu",
    cpusPerNode: 32,
    memoryGb: 128,
    databases: ["reduced_dbs"],
    databasePath: "/data/af2db",
    params: [],
    queueWaitMinutes: 0,
  },
];

// The MMseqs2 server is a remote service rather than a partition: no CPU hours are
// charged, but sequences leave the institution.
export const MSA_SERVER = { name: "MMseqs2 MSA server", url: "https://msa.example.org" };

export function partition(siteId: string): Partition | undefined {
  return PARTITIONS.find((p) => p.siteId === siteId);
}

export function partitionLabel(p: Partition): string {
  return `${p.clusterName} · ${p.partition}`;
}

// maxResidues is the longest input (all chains together) that fits one GPU's memory,
// with unified memory off. Rough figures from the AlphaFold 2 and OpenFold docs.
export function maxResidues(gpuMemoryGb: number | undefined): number {
  if (!gpuMemoryGb) return 0;
  if (gpuMemoryGb >= 80) return 4000;
  if (gpuMemoryGb >= 48) return 3000;
  if (gpuMemoryGb >= 40) return 2600;
  if (gpuMemoryGb >= 32) return 2000;
  return 1200;
}

// ---------------------------------------------------------------------------------
// Batch configuration

export interface MsaStepConfig {
  method: MsaMethod;
  // The CPU partition, for jackhmmer. Empty for the MSA server.
  siteId: string;
  databases: MsaDatabases;
  cpusPerTask: number;
  memoryGb: number;
  wallTimeMinutes: number;
  // How many sequences search at once, as tasks of one job array.
  concurrency: number;
  // Template search with hmmsearch against PDB seqres / pdb70.
  templates: boolean;
}

export interface InferenceStepConfig {
  siteId: string;
  preset: ModelPreset;
  numModels: number;
  numRecycles: number;
  relax: RelaxMode;
  // How many GPUs predict at once; each holds one sequence.
  concurrency: number;
  wallTimeMinutes: number;
  // Order of the sequences in the GPU queue.
  order: "input" | "shortest-first" | "longest-first";
}

export interface FoldingBatch {
  batchId: string;
  name: string;
  model: FoldingModel;
  createdAt: number;
  cancelledAt: number | null;
  sourceFile: string | null;
  sequences: ParsedSequence[];
  msa: MsaStepConfig;
  inference: InferenceStepConfig;
}

export function defaultMsa(): MsaStepConfig {
  return {
    method: "jackhmmer",
    siteId: "campus-compute",
    databases: "full_dbs",
    cpusPerTask: 8,
    memoryGb: 64,
    wallTimeMinutes: 240,
    concurrency: 8,
    templates: true,
  };
}

export function defaultInference(): InferenceStepConfig {
  return {
    siteId: "campus-gpu-a100",
    preset: "monomer_ptm",
    numModels: 5,
    numRecycles: 3,
    relax: "best",
    concurrency: 4,
    wallTimeMinutes: 120,
    order: "input",
  };
}

// ---------------------------------------------------------------------------------
// Estimates for the plan shown before submitting

export interface PlanEstimate {
  msaCpuHours: number;
  msaWallHours: number;
  gpuHours: number;
  inferenceWallHours: number;
  transferMb: number;
  tooLong: string[];
  longest: number;
}

export function msaMinutes(length: number, msa: MsaStepConfig): number {
  if (msa.method === "mmseqs2-server") return 2 + length / 400;
  const base = msa.databases === "full_dbs" ? 75 : 25;
  return base * (0.5 + length / 500) * (8 / Math.max(1, msa.cpusPerTask)) ** 0.5 + (msa.templates ? 6 : 0);
}

export function inferenceMinutes(length: number, inf: InferenceStepConfig, gpuSpeed = 1): number {
  const perModel = 0.6 + 7 * (length / 1000) ** 2 * (inf.numRecycles + 1) / 4;
  const relax = inf.relax === "none" ? 0 : (inf.relax === "best" ? 1 : inf.numModels) * (0.5 + length / 800);
  return (perModel * inf.numModels) / gpuSpeed + relax;
}

// featureMb is the size of one sequence's MSAs and features, which are copied to the
// GPU cluster when it is not the cluster that searched.
export function featureMb(length: number, msa: MsaStepConfig): number {
  return Math.round((msa.databases === "full_dbs" ? 0.6 : 0.25) * length + 5);
}

export function estimate(
  sequences: CheckedSequence[],
  msa: MsaStepConfig,
  inf: InferenceStepConfig,
): PlanEstimate {
  const gpu = partition(inf.siteId);
  const limit = maxResidues(gpu?.gpuMemoryGb);
  const unique = uniqueBySequence(sequences);
  const msaMin = unique.map((s) => msaMinutes(s.length, msa));
  const infMin = sequences.map((s) => inferenceMinutes(s.length, inf, gpu?.gpuSpeed));
  const sum = (a: number[]) => a.reduce((x, y) => x + y, 0);
  const sameCluster = msa.method === "jackhmmer" && partition(msa.siteId)?.host === gpu?.host;
  return {
    msaCpuHours: msa.method === "mmseqs2-server" ? 0 : (sum(msaMin) * msa.cpusPerTask) / 60,
    msaWallHours: sum(msaMin) / Math.max(1, msa.method === "mmseqs2-server" ? 4 : msa.concurrency) / 60,
    gpuHours: sum(infMin) / 60,
    inferenceWallHours: sum(infMin) / Math.max(1, inf.concurrency) / 60,
    transferMb: sameCluster ? 0 : sum(sequences.map((s) => featureMb(s.length, msa))),
    tooLong: limit ? sequences.filter((s) => s.length > limit).map((s) => s.id) : [],
    longest: Math.max(0, ...sequences.map((s) => s.length)),
  };
}

function uniqueBySequence<T extends ParsedSequence>(sequences: T[]): T[] {
  const seen = new Set<string>();
  return sequences.filter((s) => {
    const k = s.chains.join(":");
    if (seen.has(k)) return false;
    seen.add(k);
    return true;
  });
}

// ---------------------------------------------------------------------------------
// Simulated progress
//
// The mock runs the plan at a much faster clock so a batch moves while you watch: a
// minute of estimated work takes SIM_SCALE milliseconds, so an hour takes three minutes.

const SIM_SCALE = 3000;
const SIM_QUEUE_MS = 5000;
const SIM_TRANSFER_MS = 3000;

export type SequenceStage =
  | "msa-queued"
  | "msa-running"
  | "transferring"
  | "gpu-queued"
  | "inference-running"
  | "completed"
  | "failed"
  | "cancelled";

export const STAGE_LABEL: Record<SequenceStage, string> = {
  "msa-queued": "MSA queued",
  "msa-running": "Searching MSA",
  transferring: "Copying features",
  "gpu-queued": "GPU queued",
  "inference-running": "Predicting",
  completed: "Completed",
  failed: "Failed",
  cancelled: "Cancelled",
};

export const STAGE_TONE: Record<SequenceStage, string> = {
  "msa-queued": "",
  "msa-running": "info",
  transferring: "info",
  "gpu-queued": "",
  "inference-running": "info",
  completed: "ok",
  failed: "danger",
  cancelled: "warn",
};

export interface SequenceRun {
  index: number;
  id: string;
  length: number;
  chains: number;
  stage: SequenceStage;
  msaStart: number;
  msaEnd: number;
  readyAt: number;
  infStart: number;
  infEnd: number;
  // Shares the MSA of an earlier sequence with the same chains.
  msaReusedFrom: string | null;
  error: string | null;
  // 0..1 through the current stage.
  progress: number;
  result: PredictionSummary | null;
}

export interface PredictionSummary {
  meanPlddt: number;
  ptm: number;
  iptm: number | null;
  rankedModel: string;
  msaDepth: number;
}

export type BatchStatus = "MSA" | "INFERENCE" | "COMPLETED" | "FAILED" | "PARTIAL" | "CANCELLED";

export interface BatchProgress {
  status: BatchStatus;
  runs: SequenceRun[];
  msaDone: number;
  inferenceDone: number;
  failed: number;
  msaStepState: "pending" | "running" | "done" | "cancelled";
  transferStepState: "pending" | "running" | "done" | "skipped" | "cancelled";
  inferenceStepState: "pending" | "running" | "done" | "failed" | "cancelled";
  finishedAt: number | null;
}

export function simulate(batch: FoldingBatch, now: number): BatchProgress {
  const gpu = partition(batch.inference.siteId);
  const limit = maxResidues(gpu?.gpuMemoryGb);
  const sameCluster = batch.msa.method === "jackhmmer" && partition(batch.msa.siteId)?.host === gpu?.host;
  const transferMs = sameCluster ? 0 : SIM_TRANSFER_MS;
  const t0 = batch.createdAt + SIM_QUEUE_MS;

  // MSA: one task per distinct sequence across `concurrency` slots, in input order.
  const msaSlots = new Array(Math.max(1, batch.msa.method === "mmseqs2-server" ? 4 : batch.msa.concurrency)).fill(t0);
  const msaFor = new Map<string, { start: number; end: number; owner: string }>();
  const runs: SequenceRun[] = batch.sequences.map((s, index) => {
    const length = s.chains.join("").length;
    const key = s.chains.join(":");
    let m = msaFor.get(key);
    let reused: string | null = null;
    if (m) reused = m.owner;
    else {
      const slot = msaSlots.indexOf(Math.min(...msaSlots));
      const start = msaSlots[slot];
      const end = start + msaMinutes(length, batch.msa) * SIM_SCALE;
      msaSlots[slot] = end;
      m = { start, end, owner: s.id };
      msaFor.set(key, m);
    }
    return {
      index,
      id: s.id,
      length,
      chains: s.chains.length,
      stage: "msa-queued",
      msaStart: m.start,
      msaEnd: m.end,
      readyAt: m.end + transferMs,
      infStart: 0,
      infEnd: 0,
      msaReusedFrom: reused,
      error: null,
      progress: 0,
      result: null,
    };
  });

  // Inference: each sequence takes a GPU once its features arrive, in the chosen order.
  const order = [...runs].sort((a, b) => {
    if (batch.inference.order === "shortest-first") return a.length - b.length || a.readyAt - b.readyAt;
    if (batch.inference.order === "longest-first") return b.length - a.length || a.readyAt - b.readyAt;
    return a.readyAt - b.readyAt || a.index - b.index;
  });
  const gpuSlots = new Array(Math.max(1, batch.inference.concurrency)).fill(0);
  for (const r of order) {
    const slot = gpuSlots.indexOf(Math.min(...gpuSlots));
    const start = Math.max(gpuSlots[slot], r.readyAt);
    const oom = limit > 0 && r.length > limit;
    // An out-of-memory run fails a little way into its first model.
    const dur = oom ? 1500 : inferenceMinutes(r.length, batch.inference, gpu?.gpuSpeed) * SIM_SCALE;
    r.infStart = start;
    r.infEnd = start + dur;
    if (oom) r.error = `CUDA out of memory: ${r.length} residues does not fit one ${gpu?.gpuType} (about ${limit} max).`;
    gpuSlots[slot] = r.infEnd;
  }

  const cut = batch.cancelledAt ?? Infinity;
  for (const r of runs) {
    const at = Math.min(now, cut);
    const frac = (a: number, b: number) => (b > a ? Math.min(1, Math.max(0, (at - a) / (b - a))) : 1);
    if (at >= r.infEnd) {
      r.stage = r.error ? "failed" : "completed";
      r.progress = 1;
    } else if (at >= r.infStart) {
      r.stage = "inference-running";
      r.progress = frac(r.infStart, r.infEnd);
    } else if (at >= r.readyAt) r.stage = "gpu-queued";
    else if (at >= r.msaEnd) {
      r.stage = "transferring";
      r.progress = frac(r.msaEnd, r.readyAt);
    } else if (at >= r.msaStart) {
      r.stage = "msa-running";
      r.progress = frac(r.msaStart, r.msaEnd);
    } else r.stage = "msa-queued";
    if (batch.cancelledAt && !["completed", "failed"].includes(r.stage)) r.stage = "cancelled";
    if (r.stage === "completed") r.result = summarize(batch, r);
    if (r.stage !== "failed") r.error = null;
  }

  const msaDone = runs.filter((r) => Math.min(now, cut) >= r.msaEnd).length;
  const inferenceDone = runs.filter((r) => r.stage === "completed").length;
  const failed = runs.filter((r) => r.stage === "failed").length;
  const allDone = runs.every((r) => r.stage === "completed" || r.stage === "failed");
  const anyInference = runs.some((r) => ["inference-running", "gpu-queued", "completed", "failed"].includes(r.stage));
  const anyTransfer = runs.some((r) => r.stage === "transferring");
  const allReady = runs.every((r) => Math.min(now, cut) >= r.readyAt);

  let status: BatchStatus;
  if (batch.cancelledAt && !allDone) status = "CANCELLED";
  else if (allDone) status = failed === 0 ? "COMPLETED" : inferenceDone === 0 ? "FAILED" : "PARTIAL";
  else status = anyInference ? "INFERENCE" : "MSA";

  const cancelled = status === "CANCELLED";
  return {
    status,
    runs,
    msaDone,
    inferenceDone,
    failed,
    msaStepState: msaDone === runs.length ? "done" : cancelled ? "cancelled" : now > t0 ? "running" : "pending",
    transferStepState: sameCluster
      ? "skipped"
      : allReady
        ? "done"
        : cancelled
          ? "cancelled"
          : anyTransfer || runs.some((r) => Math.min(now, cut) >= r.readyAt)
            ? "running"
            : "pending",
    inferenceStepState: allDone
      ? failed === runs.length
        ? "failed"
        : "done"
      : cancelled
        ? "cancelled"
        : anyInference
          ? "running"
          : "pending",
    finishedAt: allDone ? Math.max(...runs.map((r) => r.infEnd)) : cancelled ? batch.cancelledAt : null,
  };
}

function summarize(batch: FoldingBatch, r: SequenceRun): PredictionSummary {
  const s = batch.sequences[r.index];
  const pred = predict(s.chains, batch.inference.numModels, seedOf(batch.batchId + s.id));
  const multimer = s.chains.length > 1 && batch.inference.preset === "multimer";
  const rand = mulberry32(seedOf(s.id + "depth"));
  return {
    meanPlddt: pred.meanPlddt,
    ptm: pred.ptm,
    iptm: multimer ? Math.max(0.2, Math.min(0.95, pred.ptm - 0.05 - rand() * 0.15)) : null,
    rankedModel: `model_${pred.bestModel}_${batch.inference.preset === "multimer" ? "multimer_v3_pred_0" : batch.inference.preset === "monomer_ptm" ? "ptm" : ""}`.replace(/_$/, ""),
    msaDepth: Math.round((batch.msa.databases === "full_dbs" ? 4000 : 1500) * (0.2 + rand())),
  };
}

// ---------------------------------------------------------------------------------
// Mock storage

const STORE_KEY = "folding-batches-v1";

export function loadBatches(): FoldingBatch[] {
  try {
    const raw = localStorage.getItem(STORE_KEY);
    if (raw) return JSON.parse(raw) as FoldingBatch[];
  } catch {}
  const seeded = seedBatches();
  saveBatches(seeded);
  return seeded;
}

export function saveBatches(batches: FoldingBatch[]) {
  try {
    localStorage.setItem(STORE_KEY, JSON.stringify(batches));
  } catch {}
}

export function getBatch(id: string): FoldingBatch | undefined {
  return loadBatches().find((b) => b.batchId === id);
}

export function addBatch(b: Omit<FoldingBatch, "batchId" | "createdAt" | "cancelledAt">): FoldingBatch {
  const batch: FoldingBatch = { ...b, batchId: newId(), createdAt: Date.now(), cancelledAt: null };
  saveBatches([batch, ...loadBatches()]);
  return batch;
}

export function updateBatch(id: string, patch: Partial<FoldingBatch>) {
  saveBatches(loadBatches().map((b) => (b.batchId === id ? { ...b, ...patch } : b)));
}

export function deleteBatch(id: string) {
  saveBatches(loadBatches().filter((b) => b.batchId !== id));
}

export function resetBatches() {
  saveBatches(seedBatches());
}

function newId(): string {
  try {
    return crypto.randomUUID();
  } catch {
    return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
  }
}

export const EXAMPLE_FASTA = `>ubiquitin Human ubiquitin
MQIFVKTLTGKTITLEVEPSDTIENVKAKIQDKEGIPPDQQRLIFAGKQLEDGRTLSDYNIQKESTLHLVLRLRGG
>gfp Green fluorescent protein
MSKGEELFTGVVPILVELDGDVNGHKFSVSGEGEGDATYGKLTLKFICTTGKLPVPWPTLVTTFSYGVQCFSRYPDHMKQ
HDFFKSAMPEGYVQERTIFFKDDGNYKTRAEVKFEGDTLVNRIELKGIDFKEDGNILGHKLEYNYNSHNVYIMADKQKNG
IKVNFKIRHNIEDGSVQLADHYQQNTPIGDGPVLLPDNHYLSTQSALSKDPNEKRDHMVLLEFVTAAGITHGMDELYK
>lysozyme Hen egg-white lysozyme
KVFGRCELAAAMKRHGLDNYRGYSLGNWVCAAKFESNFNTQATNRNTDGSTDYGILQINSRWWCNDGRTPGSRNLCNIPC
SALLSSDITASVNCAKKIVSDGNGMNAWVAWRNRCKGTDVQAWIRGCRL
>insulin_dimer Insulin A and B chains
GIVEQCCTSICSLYQLENYCN:FVNQHLCGSHLVEALYLVCGERGFFYTPKT
>trp_cage Trp-cage miniprotein
NLYIQWLKDGGPSSGRPPPS
`;

export const EXAMPLE_CSV = `id,sequence,description
ubiquitin,MQIFVKTLTGKTITLEVEPSDTIENVKAKIQDKEGIPPDQQRLIFAGKQLEDGRTLSDYNIQKESTLHLVLRLRGG,Human ubiquitin
lysozyme,KVFGRCELAAAMKRHGLDNYRGYSLGNWVCAAKFESNFNTQATNRNTDGSTDYGILQINSRWWCNDGRTPGSRNLCNIPCSALLSSDITASVNCAKKIVSDGNGMNAWVAWRNRCKGTDVQAWIRGCRL,Hen egg-white lysozyme
insulin_dimer,GIVEQCCTSICSLYQLENYCN:FVNQHLCGSHLVEALYLVCGERGFFYTPKT,Insulin A and B chains
`;

function seedBatches(): FoldingBatch[] {
  const now = Date.now();
  const parsed = parseInput(EXAMPLE_FASTA).sequences.map(({ id, description, chains }) => ({ id, description, chains }));
  const rand = mulberry32(7);
  const aa = "ACDEFGHIKLMNPQRSTVWY";
  const designs: ParsedSequence[] = Array.from({ length: 12 }, (_, i) => ({
    id: `binder_${String(i + 1).padStart(3, "0")}`,
    description: "De novo binder design",
    chains: [Array.from({ length: 60 + Math.floor(rand() * 90) }, () => aa[Math.floor(rand() * 20)]).join("")],
  }));
  return [
    {
      batchId: "demo-designs",
      name: "Binder designs, round 3",
      model: "openfold",
      createdAt: now - 8_000,
      cancelledAt: null,
      sourceFile: "round3_designs.csv",
      sequences: designs,
      msa: { ...defaultMsa(), method: "mmseqs2-server", siteId: "", templates: false },
      inference: { ...defaultInference(), siteId: "nrp-l40s", numModels: 2, relax: "none", concurrency: 4 },
    },
    {
      batchId: "demo-benchmarks",
      name: "Benchmark proteins",
      model: "alphafold2",
      createdAt: now - 3 * 3600_000,
      cancelledAt: null,
      sourceFile: "benchmarks.fasta",
      sequences: parsed,
      msa: defaultMsa(),
      inference: { ...defaultInference(), siteId: "nrp-h100", preset: "multimer" },
    },
  ];
}

// ---------------------------------------------------------------------------------
// Synthetic predictions: a Cα trace, per-residue pLDDT and the PAE matrix.

export interface Prediction {
  // One [x, y, z] per residue, all chains in order.
  coords: [number, number, number][];
  chainOf: number[];
  residues: string;
  secondary: ("H" | "E" | "C")[];
  plddt: number[];
  pae: Float32Array;
  meanPlddt: number;
  ptm: number;
  bestModel: number;
}

export function seedOf(s: string): number {
  let h = 2166136261;
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 16777619);
  return h >>> 0;
}

export function mulberry32(seed: number) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

type V3 = [number, number, number];
const add = (a: V3, b: V3): V3 => [a[0] + b[0], a[1] + b[1], a[2] + b[2]];
const scale = (a: V3, k: number): V3 => [a[0] * k, a[1] * k, a[2] * k];
const len3 = (a: V3) => Math.hypot(a[0], a[1], a[2]);
const norm = (a: V3): V3 => scale(a, 1 / (len3(a) || 1));
const cross = (a: V3, b: V3): V3 => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];

function randomUnit(rand: () => number): V3 {
  const z = rand() * 2 - 1;
  const t = rand() * Math.PI * 2;
  const r = Math.sqrt(1 - z * z);
  return [r * Math.cos(t), r * Math.sin(t), z];
}

// secondaryStructure assigns helix, strand and coil segments, biased by the residues:
// prolines and glycines break helices and favour loops.
function secondaryStructure(seq: string, rand: () => number): ("H" | "E" | "C")[] {
  const out: ("H" | "E" | "C")[] = [];
  let prev: "H" | "E" | "C" = "C";
  while (out.length < seq.length) {
    const i = out.length;
    const window = seq.slice(i, i + 8);
    const breakers = (window.match(/[PG]/g) ?? []).length;
    let kind: "H" | "E" | "C";
    if (prev !== "C" || i < 2) kind = "C";
    else if (breakers >= 2) kind = "C";
    else kind = rand() < 0.58 ? "H" : "E";
    const n = kind === "H" ? 8 + Math.floor(rand() * 12) : kind === "E" ? 4 + Math.floor(rand() * 5) : 2 + Math.floor(rand() * 5);
    for (let k = 0; k < n && out.length < seq.length; k++) out.push(kind);
    prev = kind;
  }
  // Termini are loops.
  for (let k = 0; k < Math.min(3, out.length); k++) {
    out[k] = "C";
    out[out.length - 1 - k] = "C";
  }
  return out;
}

function traceChain(seq: string, ss: ("H" | "E" | "C")[], rand: () => number, origin: V3): V3[] {
  const coords: V3[] = [];
  let pos: V3 = origin;
  let dir: V3 = randomUnit(rand);
  let i = 0;
  while (i < seq.length) {
    const kind = ss[i];
    let j = i;
    while (j < seq.length && ss[j] === kind) j++;
    const n = j - i;
    const up = norm(cross(dir, Math.abs(dir[0]) < 0.9 ? [1, 0, 0] : [0, 1, 0]));
    const side = cross(dir, up);
    for (let k = 0; k < n; k++) {
      let p: V3;
      if (kind === "H") {
        const a = (k * 100 * Math.PI) / 180;
        p = add(add(pos, scale(dir, 1.5 * k)), add(scale(up, 2.3 * Math.cos(a)), scale(side, 2.3 * Math.sin(a))));
      } else if (kind === "E") {
        p = add(add(pos, scale(dir, 3.3 * k)), scale(up, k % 2 ? 0.9 : -0.9));
      } else {
        const here = k === 0 ? pos : coords[coords.length - 1];
        const centre = coords.length ? scale(coords.reduce((a, c) => add(a, c), [0, 0, 0] as V3), 1 / coords.length) : here;
        dir = norm(add(add(dir, scale(randomUnit(rand), 0.6)), scale(norm(add(centre, scale(here, -1))), 0.35)));
        p = add(k === 0 ? pos : coords[coords.length - 1], scale(dir, 3.8));
      }
      coords.push(p);
    }
    const last = coords[coords.length - 1];
    pos = add(last, scale(dir, 3.8));
    // Turn back toward the chain's centre so the fold stays compact.
    const centre = scale(coords.reduce((s, c) => add(s, c), [0, 0, 0] as V3), 1 / coords.length);
    const home = norm(add(centre, scale(pos, -1)));
    dir = norm(add(add(scale(dir, -0.8), scale(home, coords.length > 12 ? 1.3 : 0.4)), scale(randomUnit(rand), 0.6)));
    i = j;
  }
  return coords;
}

const predictionCache = new Map<string, Prediction>();

export function predict(chains: string[], numModels: number, seed: number): Prediction {
  const key = `${seed}:${chains.join(":")}`;
  const hit = predictionCache.get(key);
  if (hit) return hit;

  const rand = mulberry32(seed);
  const coords: V3[] = [];
  const chainOf: number[] = [];
  const secondary: ("H" | "E" | "C")[] = [];
  const plddt: number[] = [];
  const quality = 0.88 + rand() * 0.12;

  chains.forEach((seq, ci) => {
    const ss = secondaryStructure(seq, rand);
    const origin: V3 = ci === 0 ? [0, 0, 0] : scale(randomUnit(rand), 14 + Math.sqrt(seq.length) * 2);
    coords.push(...traceChain(seq, ss, rand, origin));
    secondary.push(...ss);
    // Confidence: structured segments score high, loops lower, termini and long loops
    // lowest; then smoothed.
    let loopRun = 0;
    const raw = ss.map((s, k) => {
      loopRun = s === "C" ? loopRun + 1 : 0;
      const base = s === "H" ? 93 : s === "E" ? 88 : 80 - Math.min(28, loopRun * 2);
      const edge = Math.min(k, seq.length - 1 - k);
      const terminus = edge < 5 ? (5 - edge) * 4 : 0;
      return base * quality + (rand() - 0.5) * 10 - terminus;
    });
    raw.forEach((_, k) => {
      const w = raw.slice(Math.max(0, k - 2), k + 3);
      plddt.push(Math.max(18, Math.min(98.5, w.reduce((a, b) => a + b, 0) / w.length)));
      chainOf.push(ci);
    });
  });

  // PAE: low within a domain, higher between domains and chains, high on anything
  // touching a low-confidence residue.
  const n = coords.length;
  const domainOf: number[] = [];
  let d = 0;
  let nextCut = 90 + Math.floor(rand() * 120);
  for (let k = 0; k < n; k++) {
    if (k > 0 && chainOf[k] !== chainOf[k - 1]) d++;
    if (k >= nextCut) {
      d++;
      nextCut = k + 90 + Math.floor(rand() * 120);
    }
    domainOf.push(d);
  }
  const pae = new Float32Array(n * n);
  for (let a = 0; a < n; a++) {
    for (let b = 0; b < n; b++) {
      const conf = Math.min(plddt[a], plddt[b]);
      let e = domainOf[a] === domainOf[b] ? 1.5 + Math.min(6, Math.abs(a - b) / 25) : chainOf[a] === chainOf[b] ? 14 : 11;
      e += Math.max(0, 70 - conf) * 0.45;
      pae[a * n + b] = Math.min(31.75, e);
    }
  }

  const meanPlddt = plddt.reduce((x, y) => x + y, 0) / Math.max(1, n);
  const pred: Prediction = {
    coords,
    chainOf,
    residues: chains.join(""),
    secondary,
    plddt,
    pae,
    meanPlddt,
    ptm: Math.max(0.2, Math.min(0.95, meanPlddt / 100 - 0.05 + (rand() - 0.5) * 0.08)),
    bestModel: 1 + Math.floor(rand() * Math.max(1, numModels)),
  };
  predictionCache.set(key, pred);
  return pred;
}

export function plddtBand(v: number): { label: string; color: string } {
  if (v >= 90) return { label: "Very high (pLDDT ≥ 90)", color: "#0053d6" };
  if (v >= 70) return { label: "Confident (70–90)", color: "#65cbf3" };
  if (v >= 50) return { label: "Low (50–70)", color: "#ffdb13" };
  return { label: "Very low (< 50)", color: "#ff7d45" };
}

export const PLDDT_BANDS = [95, 80, 60, 30].map(plddtBand);

const THREE = new Map(
  Object.entries({
    A: "ALA", R: "ARG", N: "ASN", D: "ASP", C: "CYS", Q: "GLN", E: "GLU", G: "GLY", H: "HIS", I: "ILE",
    L: "LEU", K: "LYS", M: "MET", F: "PHE", P: "PRO", S: "SER", T: "THR", W: "TRP", Y: "TYR", V: "VAL",
  }),
);

// toPdb writes the Cα trace as a PDB file with pLDDT in the B-factor column, as
// AlphaFold's own output does.
export function toPdb(name: string, p: Prediction): string {
  const lines = [`HEADER    MOCK PREDICTION                                   ${name.slice(0, 20)}`, "REMARK   1 SYNTHETIC CA TRACE FROM THE AIRAVATA DASHBOARD MOCK"];
  let resSeq = 0;
  p.coords.forEach((c, i) => {
    if (i > 0 && p.chainOf[i] !== p.chainOf[i - 1]) {
      lines.push("TER");
      resSeq = 0;
    }
    resSeq++;
    const res = THREE.get(p.residues[i]) ?? "UNK";
    const f = (v: number) => v.toFixed(3).padStart(8);
    lines.push(
      `ATOM  ${String(i + 1).padStart(5)}  CA  ${res} ${chainLetter(p.chainOf[i])}${String(resSeq).padStart(4)}    ${f(c[0])}${f(c[1])}${f(c[2])}  1.00${p.plddt[i].toFixed(2).padStart(6)}           C`,
    );
  });
  lines.push("TER", "END");
  return lines.join("\n") + "\n";
}

export function download(name: string, text: string, type = "text/plain") {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function formatHours(h: number): string {
  if (h <= 0) return "0";
  if (h < 1) return `${Math.max(1, Math.round(h * 60))} min`;
  if (h < 48) return `${h.toFixed(1)} h`;
  return `${(h / 24).toFixed(1)} d`;
}

export function formatMb(mb: number): string {
  return mb >= 1024 ? `${(mb / 1024).toFixed(1)} GB` : `${Math.round(mb)} MB`;
}
