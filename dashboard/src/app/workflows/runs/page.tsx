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
import { Suspense, useMemo, useState } from "react";
import { WorkflowGraph } from "@/components/WorkflowParts";
import { Alert, Card, ConfirmButton, formatTime, PageHead, StatusBadge, Table } from "@/components/ui";
import { api, errorText } from "@/lib/api";
import { useResource } from "@/lib/hooks";
import type { Process, Template, WorkflowRun, WorkflowRunAudit, WorkflowTemplate } from "@/lib/types";
import { decodeValue, stepOrder } from "@/lib/workflows";

const POLL_MS = 10_000;

export default function WorkflowRunViewPage() {
  return (
    <Suspense fallback={<div className="muted">Loading…</div>}>
      <RunView />
    </Suspense>
  );
}

// RunView monitors one run (?id=): its steps as a graph and a table, the values it was
// given, where its workflow outputs ended up, and its change history.
function RunView() {
  const id = useSearchParams().get("id") ?? "";
  const router = useRouter();
  const run = useResource(() => api.get<WorkflowRun>(`/api/v1/workflow-runs/${id}`), [id], POLL_MS);
  const audits = useResource(() => api.get<WorkflowRunAudit[]>(`/api/v1/workflow-runs/${id}/audits`), [id], POLL_MS);
  const templateId = run.data?.workflowTemplateId;
  const template = useResource(
    async () => (templateId ? api.get<WorkflowTemplate>(`/api/v1/workflow-templates/${templateId}`) : null),
    [templateId],
  );
  const apps = useResource(() => api.get<Template[]>("/api/v1/application-templates"));
  // The processes of the steps, to read where finished outputs went.
  const processIds = run.data?.stepRuns.map((s) => s.processId).join(",") ?? "";
  const processes = useResource(
    async () => {
      const ids = processIds ? processIds.split(",") : [];
      const loaded = await Promise.all(ids.map((p) => api.get<Process>(`/api/v1/processes/${p}`).catch(() => null)));
      return new Map(loaded.filter((p): p is Process => !!p).map((p) => [p.processId, p]));
    },
    [processIds],
    POLL_MS,
  );
  const [error, setError] = useState<string | null>(null);

  const r = run.data;
  const t = template.data;
  const appName = useMemo(() => {
    const m = new Map(apps.data?.map((a) => [a.templateId, a.templateName ?? a.templateId]));
    return (appId: string) => m.get(appId) ?? appId;
  }, [apps.data]);
  const stepById = useMemo(() => new Map(t?.steps.map((s) => [s.id!, s])), [t]);
  const stepRunByStep = useMemo(() => new Map(r?.stepRuns.map((s) => [s.workflowStepId, s])), [r]);
  const stepNameOfRun = useMemo(() => {
    const m = new Map(r?.stepRuns.map((s) => [s.id, stepById.get(s.workflowStepId)?.stepName ?? s.workflowStepId]));
    return (stepRunId: string) => m.get(stepRunId) ?? stepRunId;
  }, [r, stepById]);

  // A step audit row records the status the step left; the status it moved to is the
  // next row of the same step, or the step's current status.
  const history = useMemo(() => {
    const rows = audits.data ?? [];
    return rows.map((a, i) => {
      if (!a.workflowStepRunId) return { ...a, subject: "Run", from: null as string | null, to: a.runStatus as string | null };
      const next = rows.slice(i + 1).find((b) => b.workflowStepRunId === a.workflowStepRunId);
      const current = r?.stepRuns.find((s) => s.id === a.workflowStepRunId)?.status ?? null;
      return { ...a, subject: `Step ${stepNameOfRun(a.workflowStepRunId)}`, from: a.stepRunStatus as string | null, to: next?.stepRunStatus ?? current };
    });
  }, [audits.data, r, stepNameOfRun]);

  if (!r)
    return (
      <div className="stack">
        <Alert>{run.error}</Alert>
        <div className="muted">Loading…</div>
      </div>
    );

  const ordered = t ? stepOrder(t) : [];
  const notStarted = r.status === "PENDING" && r.stepRuns.every((s) => s.status === "PENDING");

  // Where a workflow output ended up: the data product id its step's process registered
  // for the step output, once the step has completed.
  const outputValue = (stepId: string, outputName: string): string | null => {
    const step = stepById.get(stepId);
    const sr = stepRunByStep.get(stepId);
    const proc = sr ? processes.data?.get(sr.processId) : undefined;
    const outputId = apps.data
      ?.find((a) => a.templateId === step?.applicationTemplateId)
      ?.outputs.find((o) => o.outputName === outputName)?.outputId;
    const mapping = proc?.batchProcess?.outputMappings.find((m) => m.templateOutputId === outputId);
    return mapping?.value ?? null;
  };

  return (
    <div className="stack">
      <PageHead title={`Run ${r.id.slice(0, 8)}`} sub={t ? `${t.name} v${t.version}` : undefined}>
        <Link href="/workflows/" className="btn">
          Back to workflows
        </Link>
        {r.status === "PENDING" && (
          <button
            className="primary"
            onClick={async () => {
              setError(null);
              try {
                await api.post(`/api/v1/workflow-runs/${r.id}/launch`, {});
                await Promise.all([run.reload(), audits.reload()]);
              } catch (e) {
                setError(errorText(e));
              }
            }}
          >
            Launch
          </button>
        )}
        {r.status !== "RUNNING" && (
          <ConfirmButton
            confirmText="Delete run?"
            onConfirm={async () => {
              setError(null);
              try {
                await api.del(`/api/v1/workflow-runs/${r.id}`);
                router.push("/workflows/");
              } catch (e) {
                setError(errorText(e));
              }
            }}
          >
            Delete
          </ConfirmButton>
        )}
      </PageHead>
      <Alert>{run.error || template.error || audits.error || error}</Alert>
      {notStarted && (
        <Alert kind="info">
          The run has not been launched. Launch starts the steps that read no other step's output; the engine launches each
          remaining step once the steps it reads from have completed. Do not launch its processes from the Processes page.
        </Alert>
      )}

      <Card title="Summary">
        <dl className="kv">
          <dt>Status</dt>
          <dd>
            <StatusBadge status={r.status} />
          </dd>
          <dt>Workflow</dt>
          <dd>{t ? <Link href={`/workflows/edit/?id=${t.id}`}>{`${t.name} v${t.version}`}</Link> : <code>{r.workflowTemplateId}</code>}</dd>
          <dt>Steps done</dt>
          <dd>
            {r.stepRuns.filter((s) => s.status === "COMPLETED").length} / {r.stepRuns.length}
          </dd>
          <dt>Created</dt>
          <dd>{formatTime(r.createdAt)}</dd>
          <dt>Run id</dt>
          <dd>
            <code>{r.id}</code>
          </dd>
        </dl>
      </Card>

      <Card title="Steps">
        <div className="stack">
          {t && (
            <WorkflowGraph
              nodes={ordered.map((s) => ({
                key: s.id!,
                name: s.stepName,
                sub: appName(s.applicationTemplateId),
                upstream: s.upstreamStepInputMappings.map((m) => m.upstreamStepId ?? ""),
                status: stepRunByStep.get(s.id!)?.status,
              }))}
            />
          )}
          <Table
            rows={t ? ordered : undefined}
            rowKey={(s) => s.id!}
            empty="This workflow has no steps."
            columns={[
              { header: "Step", cell: (s) => <strong>{s.stepName}</strong> },
              { header: "Application", cell: (s) => appName(s.applicationTemplateId) },
              { header: "Status", cell: (s) => <StatusBadge status={stepRunByStep.get(s.id!)?.status} /> },
              {
                header: "Process",
                cell: (s) => {
                  const p = stepRunByStep.get(s.id!)?.processId;
                  return p ? (
                    <Link href={`/processes/view/?id=${p}`}>
                      <code>{p.slice(0, 8)}</code>
                    </Link>
                  ) : (
                    <span className="muted">—</span>
                  );
                },
              },
              { header: "Reason", cell: (s) => <span className="small">{stepRunByStep.get(s.id!)?.reason ?? ""}</span> },
              { header: "Launched", cell: (s) => <span className="small">{formatTime(stepRunByStep.get(s.id!)?.launchedAt)}</span> },
              { header: "Ended", cell: (s) => <span className="small">{formatTime(stepRunByStep.get(s.id!)?.endedAt)}</span> },
            ]}
          />
        </div>
      </Card>

      {t && t.workflowInputs.length > 0 && (
        <Card title="Inputs" flush>
          <Table
            rows={t.workflowInputs}
            rowKey={(i) => i.id!}
            empty=""
            columns={[
              { header: "Input", cell: (i) => i.displayName || i.inputName },
              { header: "Type", cell: (i) => i.inputType },
              {
                header: "Value",
                cell: (i) => {
                  const given = r.inputs.find((x) => x.workflowInputId === i.id)?.value;
                  const doc = given ?? i.defaultValue;
                  if (!doc) return <span className="muted">—</span>;
                  return (
                    <span>
                      <code>{decodeValue(doc).join(", ")}</code>
                      {!given && <span className="small muted"> (default)</span>}
                    </span>
                  );
                },
              },
            ]}
          />
        </Card>
      )}

      {t && t.workflowOutputs.length > 0 && (
        <Card title="Outputs" flush>
          <Table
            rows={t.workflowOutputs}
            rowKey={(o) => o.id!}
            empty=""
            columns={[
              { header: "Output", cell: (o) => o.displayName || o.outputName },
              { header: "Type", cell: (o) => o.outputType },
              {
                header: "From",
                cell: (o) => {
                  const src = t.steps.flatMap((s) => s.workflowOutputMappings.filter((m) => m.workflowOutputName === o.outputName).map((m) => ({ s, m })))[0];
                  return src ? `${src.s.stepName} → ${src.m.stepOutputName}` : "—";
                },
              },
              {
                header: "Data product",
                cell: (o) => {
                  const src = t.steps.flatMap((s) => s.workflowOutputMappings.filter((m) => m.workflowOutputName === o.outputName).map((m) => ({ s, m })))[0];
                  if (!src) return <span className="muted">—</span>;
                  const done = stepRunByStep.get(src.s.id!)?.status === "COMPLETED";
                  const value = outputValue(src.s.id!, src.m.stepOutputName);
                  if (!done) return <span className="muted small">when {src.s.stepName} completes</span>;
                  if (!value) return <span className="muted small">not collected</span>;
                  return (
                    <Link href="/data/">
                      <code>{value}</code>
                    </Link>
                  );
                },
              },
              {
                header: "",
                className: "actions",
                cell: (o) => {
                  const src = t.steps.flatMap((s) => s.workflowOutputMappings.filter((m) => m.workflowOutputName === o.outputName).map((m) => ({ s, m })))[0];
                  if (!src || stepRunByStep.get(src.s.id!)?.status !== "COMPLETED") return null;
                  const value = outputValue(src.s.id!, src.m.stepOutputName);
                  if (!value) return null;
                  const dir = o.outputType === "DIRECTORY";
                  return (
                    <button
                      className="small"
                      title={dir ? "Downloads the directory as a zip archive" : undefined}
                      onClick={async () => {
                        setError(null);
                        try {
                          await api.download(`/api/v1/data-products/${value}/content`, dir ? `${o.outputName}.zip` : o.outputName);
                        } catch (e) {
                          setError(errorText(e));
                        }
                      }}
                    >
                      {dir ? "Download .zip" : "Download"}
                    </button>
                  );
                },
              },
            ]}
          />
        </Card>
      )}

      <Card title="History" flush>
        <Table
          rows={audits.data ? history : undefined}
          rowKey={(a) => a.id}
          empty="No changes recorded."
          columns={[
            { header: "When", cell: (a) => <span className="small">{formatTime(a.timestamp)}</span> },
            { header: "What", cell: (a) => a.subject },
            {
              header: "Change",
              cell: (a) => (
                <span className="row" style={{ gap: 6 }}>
                  {a.from && (
                    <>
                      <StatusBadge status={a.from} />→
                    </>
                  )}
                  <StatusBadge status={a.to} />
                </span>
              ),
            },
            { header: "Reason", cell: (a) => <span className="small">{a.reason ?? ""}</span> },
          ]}
        />
      </Card>
    </div>
  );
}
