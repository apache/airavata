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
import { useMemo, useState } from "react";
import { Alert, Card, ConfirmButton, formatTime, PageHead, StatusBadge, Table, Tabs } from "@/components/ui";
import { api, errorText } from "@/lib/api";
import { type Resource, useResource } from "@/lib/hooks";
import type { Template, WorkflowRun, WorkflowTemplate } from "@/lib/types";

const POLL_MS = 10_000;

type Tab = "templates" | "runs";

export default function WorkflowsPage() {
  const [tab, setTab] = useState<Tab>("templates");
  const templates = useResource(() => api.get<WorkflowTemplate[]>("/api/v1/workflow-templates"));
  return (
    <div className="stack">
      <PageHead
        title="Workflows"
        sub="Chain applications so one step's output becomes a later step's input. Register a workflow once, then run it."
      >
        <Link href="/workflows/edit/" className="btn primary">
          New workflow
        </Link>
      </PageHead>
      <Tabs
        value={tab}
        onChange={setTab}
        tabs={[
          { key: "templates", label: "Workflows" },
          { key: "runs", label: "Runs" },
        ]}
      />
      {tab === "templates" ? (
        <Templates templates={templates} />
      ) : (
        <Runs templates={templates.data} />
      )}
    </div>
  );
}

function Templates({ templates }: { templates: Resource<WorkflowTemplate[]> }) {
  const apps = useResource(() => api.get<Template[]>("/api/v1/application-templates"));
  const appName = useMemo(() => {
    const m = new Map(apps.data?.map((t) => [t.templateId, t.templateName ?? t.templateId]));
    return (id: string) => m.get(id) ?? id;
  }, [apps.data]);
  const [error, setError] = useState<string | null>(null);
  const rows = useMemo(
    () => [...(templates.data ?? [])].sort((a, b) => a.name.localeCompare(b.name) || b.createdAt - a.createdAt),
    [templates.data],
  );

  return (
    <>
      <Alert>{templates.error || error}</Alert>
      <Card flush>
        <Table
          rows={templates.data ? rows : undefined}
          rowKey={(t) => t.id}
          empty="No workflows yet. Create one to chain applications together."
          columns={[
            {
              header: "Workflow",
              cell: (t) => (
                <div>
                  <Link href={`/workflows/edit/?id=${t.id}`}>
                    <strong>{t.name}</strong>
                  </Link>
                  {t.description && <div className="small muted">{t.description}</div>}
                </div>
              ),
            },
            { header: "Version", cell: (t) => <span className="chip">v{t.version}</span> },
            {
              header: "Steps",
              cell: (t) => <span className="small">{t.steps.map((s) => `${s.stepName} (${appName(s.applicationTemplateId)})`).join(" · ")}</span>,
            },
            { header: "Inputs", cell: (t) => t.workflowInputs.map((i) => i.inputName).join(", ") || <span className="muted">—</span> },
            { header: "Created", cell: (t) => <span className="small">{formatTime(t.createdAt)}</span> },
            {
              header: "",
              className: "actions",
              cell: (t) => (
                <div className="row" style={{ justifyContent: "flex-end" }}>
                  <Link href={`/workflows/run/?id=${t.id}`} className="btn small primary">
                    Run
                  </Link>
                  <Link href={`/workflows/edit/?id=${t.id}`} className="btn small">
                    Edit
                  </Link>
                  <Link href={`/workflows/edit/?from=${t.id}`} className="btn small" title="Copy this workflow as a new version">
                    New version
                  </Link>
                  <ConfirmButton
                    onConfirm={async () => {
                      setError(null);
                      try {
                        await api.del(`/api/v1/workflow-templates/${t.id}`);
                        await templates.reload();
                      } catch (e) {
                        setError(errorText(e));
                      }
                    }}
                  >
                    Delete
                  </ConfirmButton>
                </div>
              ),
            },
          ]}
        />
      </Card>
    </>
  );
}

function Runs({ templates }: { templates: WorkflowTemplate[] | undefined }) {
  const runs = useResource(() => api.get<WorkflowRun[]>("/api/v1/workflow-runs"), [], POLL_MS);
  const [error, setError] = useState<string | null>(null);
  const template = useMemo(() => {
    const m = new Map(templates?.map((t) => [t.id, t]));
    return (id: string) => m.get(id);
  }, [templates]);

  return (
    <>
      <Alert>{runs.error || error}</Alert>
      <Card flush>
        <Table
          rows={runs.data}
          rowKey={(r) => r.id}
          empty="No runs yet. Start one from a workflow's Run button."
          columns={[
            {
              header: "Run",
              cell: (r) => (
                <Link href={`/workflows/runs/?id=${r.id}`}>
                  <code>{r.id.slice(0, 8)}</code>
                </Link>
              ),
            },
            {
              header: "Workflow",
              cell: (r) => {
                const t = template(r.workflowTemplateId);
                return t ? `${t.name} v${t.version}` : <code>{r.workflowTemplateId.slice(0, 8)}</code>;
              },
            },
            { header: "Status", cell: (r) => <StatusBadge status={r.status} /> },
            {
              header: "Steps done",
              cell: (r) => `${r.stepRuns.filter((s) => s.status === "COMPLETED").length} / ${r.stepRuns.length}`,
            },
            { header: "Created", cell: (r) => <span className="small">{formatTime(r.createdAt)}</span> },
            {
              header: "",
              className: "actions",
              cell: (r) => (
                <div className="row" style={{ justifyContent: "flex-end" }}>
                  <Link href={`/workflows/runs/?id=${r.id}`} className="btn small">
                    Monitor
                  </Link>
                  {r.status !== "RUNNING" && (
                    <ConfirmButton
                      onConfirm={async () => {
                        setError(null);
                        try {
                          await api.del(`/api/v1/workflow-runs/${r.id}`);
                          await runs.reload();
                        } catch (e) {
                          setError(errorText(e));
                        }
                      }}
                    >
                      Delete
                    </ConfirmButton>
                  )}
                </div>
              ),
            },
          ]}
        />
      </Card>
    </>
  );
}
