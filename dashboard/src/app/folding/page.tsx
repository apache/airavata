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
import { useEffect, useMemo, useState } from "react";
import { FoldingStatus, StepProgress, useNow } from "@/components/FoldingParts";
import { Card, formatTime, PageHead, Table } from "@/components/ui";
import {
  type FoldingBatch,
  loadBatches,
  MODEL_LABEL,
  MSA_SERVER,
  partition,
  partitionLabel,
  resetBatches,
  simulate,
} from "@/lib/folding";

export default function FoldingBatchesPage() {
  const [batches, setBatches] = useState<FoldingBatch[]>();
  const now = useNow(1000);
  useEffect(() => setBatches(loadBatches()), []);

  const rows = useMemo(
    () => (batches ?? []).map((b) => ({ batch: b, progress: simulate(b, now) })),
    [batches, now],
  );
  const predicted = rows.reduce((n, r) => n + r.progress.inferenceDone, 0);
  const active = rows.filter((r) => r.progress.status === "MSA" || r.progress.status === "INFERENCE").length;

  return (
    <div className="stack">
      <PageHead
        title="Structure prediction"
        sub="Batch protein structure prediction with AlphaFold 2 or OpenFold. Each batch runs its MSA search on CPUs and its inference on GPUs, on clusters you choose."
      >
        <button
          onClick={() => {
            resetBatches();
            setBatches(loadBatches());
          }}
          title="Replace the batches in this browser with the demo batches"
        >
          Reset demo data
        </button>
        <Link href="/folding/new/" className="btn primary">
          New batch
        </Link>
      </PageHead>
      <div className="stat-row">
        <div className="stat">
          <span className="stat-label">Batches</span>
          <span className="stat-value">{rows.length}</span>
        </div>
        <div className="stat">
          <span className="stat-label">Running</span>
          <span className="stat-value">{active}</span>
        </div>
        <div className="stat">
          <span className="stat-label">Structures predicted</span>
          <span className="stat-value">{predicted}</span>
        </div>
      </div>
      <Card flush>
        <Table
          rows={batches && rows}
          rowKey={(r) => r.batch.batchId}
          empty="No batches yet. Upload a FASTA or CSV of sequences to predict their structures."
          columns={[
            {
              header: "Batch",
              cell: ({ batch }) => (
                <div className="stack tight">
                  <Link href={`/folding/view/?id=${batch.batchId}`}>{batch.name}</Link>
                  <span className="small muted">
                    {MODEL_LABEL[batch.model]} · {batch.sequences.length} sequence{batch.sequences.length === 1 ? "" : "s"}
                  </span>
                </div>
              ),
            },
            { header: "Status", cell: ({ progress }) => <FoldingStatus status={progress.status} /> },
            {
              header: "1 · MSA (CPU)",
              cell: ({ batch, progress }) => (
                <StepProgress
                  done={progress.msaDone}
                  total={batch.sequences.length}
                  where={
                    batch.msa.method === "mmseqs2-server"
                      ? MSA_SERVER.name
                      : (partition(batch.msa.siteId) && partitionLabel(partition(batch.msa.siteId)!)) ?? batch.msa.siteId
                  }
                />
              ),
            },
            {
              header: "2 · Inference (GPU)",
              cell: ({ batch, progress }) => {
                const p = partition(batch.inference.siteId);
                return (
                  <StepProgress
                    done={progress.inferenceDone}
                    failed={progress.failed}
                    total={batch.sequences.length}
                    where={p ? `${partitionLabel(p)} · ${p.gpuType}` : batch.inference.siteId}
                  />
                );
              },
            },
            { header: "Submitted", cell: ({ batch }) => <span className="small nowrap">{formatTime(batch.createdAt)}</span> },
            {
              header: "",
              className: "actions",
              cell: ({ batch, progress }) => (
                <Link href={`/folding/view/?id=${batch.batchId}`} className="btn small">
                  {progress.inferenceDone > 0 ? "View structures" : "Monitor"}
                </Link>
              ),
            },
          ]}
        />
      </Card>
    </div>
  );
}
