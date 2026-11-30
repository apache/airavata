"use client";

import Link from "next/link";
import { Alert, Card, formatTime, PageHead, StatusBadge, Table } from "@/components/ui";
import { api } from "@/lib/api";
import { useResource } from "@/lib/hooks";
import type { TrainingRun } from "@/lib/training";

const POLL_MS = 10_000;

export default function TrainingRunsPage() {
  const runs = useResource(() => api.get<TrainingRun[]>("/api/v1/training-runs/me"), [], POLL_MS);

  return (
    <div className="stack">
      <PageHead title="Model training" sub="Multi-GPU training jobs and their attempts. This list refreshes every 10 seconds.">
        <Link href="/training/new/" className="btn primary">
          New training run
        </Link>
      </PageHead>
      <Alert>{runs.error}</Alert>
      <Card flush>
        <Table
          rows={runs.data}
          rowKey={(r) => r.trainingRunId}
          empty="No training runs yet. Submit one to train on a cluster's GPUs."
          columns={[
            {
              header: "Run",
              cell: (r) => <Link href={`/training/view/?id=${r.trainingRunId}`}>{r.name}</Link>,
            },
            { header: "Status", cell: (r) => <StatusBadge status={r.status} /> },
            {
              header: "GPUs",
              cell: (r) => (
                <span className="small nowrap">
                  {r.nodes} × {r.gpusPerNode}
                </span>
              ),
            },
            {
              header: "Attempts",
              cell: (r) => <span className="small">{r.attempts.length}</span>,
            },
            {
              header: "Job ID",
              cell: (r) => r.attempts[r.attempts.length - 1]?.jobId ?? <span className="muted">—</span>,
            },
            { header: "Created", cell: (r) => <span className="small">{formatTime(r.createdAt)}</span> },
            {
              header: "",
              className: "actions",
              cell: (r) => (
                <div className="row" style={{ justifyContent: "flex-end" }}>
                  <Link href={`/training/view/?id=${r.trainingRunId}`} className={`btn small${r.retryable ? " primary" : ""}`}>
                    {r.retryable ? "Review & retry" : r.continuable ? "Review & continue" : "Monitor"}
                  </Link>
                </div>
              ),
            },
          ]}
        />
      </Card>
    </div>
  );
}
