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

import { useEffect, useState } from "react";
import { Icon } from "@/components/Icons";
import { type BatchStatus, plddtBand, type SequenceStage, STAGE_LABEL, STAGE_TONE } from "@/lib/folding";

// useNow re-renders on an interval so simulated progress moves.
export function useNow(ms: number): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), ms);
    return () => clearInterval(id);
  }, [ms]);
  return now;
}

const BATCH_TONE: Record<BatchStatus, string> = {
  MSA: "info",
  INFERENCE: "info",
  COMPLETED: "ok",
  FAILED: "danger",
  PARTIAL: "warn",
  CANCELLED: "warn",
};

const BATCH_LABEL: Record<BatchStatus, string> = {
  MSA: "MSA SEARCH",
  INFERENCE: "INFERENCE",
  COMPLETED: "COMPLETED",
  FAILED: "FAILED",
  PARTIAL: "PARTLY FAILED",
  CANCELLED: "CANCELLED",
};

export function FoldingStatus({ status }: { status: BatchStatus }) {
  return <span className={`badge ${BATCH_TONE[status]}`}>{BATCH_LABEL[status]}</span>;
}

export function StageBadge({ stage, progress }: { stage: SequenceStage; progress: number }) {
  const running = stage === "msa-running" || stage === "inference-running" || stage === "transferring";
  return (
    <span className="stage">
      <span className={`badge ${STAGE_TONE[stage]}`}>{STAGE_LABEL[stage]}</span>
      {running && <ProgressBar value={progress} />}
    </span>
  );
}

export function ProgressBar({ value, tone }: { value: number; tone?: "ok" | "danger" }) {
  return (
    <span className="progress" role="progressbar" aria-valuenow={Math.round(value * 100)} aria-valuemin={0} aria-valuemax={100}>
      <span className={tone} style={{ width: `${Math.max(0, Math.min(1, value)) * 100}%` }} />
    </span>
  );
}

export function StepProgress({ done, failed = 0, total, where }: { done: number; failed?: number; total: number; where: string }) {
  return (
    <div className="stack tight step-progress">
      <span className="small nowrap">
        <strong>{done}</strong> / {total}
        {failed > 0 && <span className="fail-count"> · {failed} failed</span>}
      </span>
      <ProgressBar value={total ? (done + failed) / total : 0} tone={done + failed === total ? (failed ? "danger" : "ok") : undefined} />
      <span className="small muted truncate" title={where}>
        {where}
      </span>
    </div>
  );
}

export function PlddtChip({ value }: { value: number }) {
  const band = plddtBand(value);
  return (
    <span className="plddt-chip" title={band.label}>
      <i style={{ background: band.color }} />
      {value.toFixed(1)}
    </span>
  );
}

// ComingSoonHeader tops every structure prediction page: the section is a design
// mock-up of an extension that is still being built.
export function ComingSoonHeader() {
  return (
    <section className="coming-soon" aria-label="Feature status">
      <div className="coming-soon-icon" aria-hidden="true">
        <Icon name="fold" size={22} />
      </div>
      <div className="coming-soon-body">
        <div className="coming-soon-title">
          <strong>Structure prediction is on the way</strong>
          <span className="coming-soon-pill">Mock-up</span>
        </div>
        <p>
          This section previews how AlphaFold and OpenFold batches will work. Nothing here runs on a cluster yet:
          batches are simulated in your browser, run times are sped up, and the structures, pLDDT and PAE are
          synthetic.
        </p>
      </div>
    </section>
  );
}
