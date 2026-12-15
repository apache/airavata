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
import { useProducts, ValueField, WorkflowGraph } from "@/components/WorkflowParts";
import { Alert, Card, Field, PageHead } from "@/components/ui";
import { api } from "@/lib/api";
import { useAction, useResource } from "@/lib/hooks";
import {
  INPUT_TYPES,
  OUTPUT_TYPES,
  type InputType,
  type OutputType,
  type Template,
  type TemplateInput,
  type WorkflowRun,
  type WorkflowTemplate,
} from "@/lib/types";
import {
  type Draft,
  type DraftStep,
  draftFrom,
  emptyDraft,
  emptyStep,
  feeds,
  newKey,
  problems,
  type Source,
  toRequest,
} from "@/lib/workflows";

export default function WorkflowEditPage() {
  return (
    <Suspense fallback={<div className="muted">Loading…</div>}>
      <Editor />
    </Suspense>
  );
}

// nextVersion suggests the version after v: the next integer when v is one, else blank.
const nextVersion = (v: string) => (/^\d+$/.test(v) ? String(Number(v) + 1) : "");

// Editor creates a workflow (no query), edits one (?id=), or copies one as a new
// version (?from=). A version with runs cannot be changed, so editing one saves a new
// version instead.
function Editor() {
  const params = useSearchParams();
  const router = useRouter();
  const id = params.get("id");
  const from = params.get("from");
  const sourceId = id ?? from;

  const apps = useResource(() => api.get<Template[]>("/api/v1/application-templates"));
  const products = useProducts();
  const saved = useResource(
    async () => (sourceId ? api.get<WorkflowTemplate>(`/api/v1/workflow-templates/${sourceId}`) : null),
    [sourceId],
  );
  const runs = useResource(
    async () => (id ? api.get<WorkflowRun[]>(`/api/v1/workflow-runs?workflowTemplateId=${id}`) : []),
    [id],
  );
  const hasRuns = (runs.data?.length ?? 0) > 0;
  const asNewVersion = !id || hasRuns;

  const [draft, setDraft] = useState<Draft | null>(sourceId ? null : emptyDraft());
  useEffect(() => {
    if (!saved.data || draft) return;
    const d = draftFrom(saved.data);
    setDraft(from ? { ...d, version: nextVersion(d.version) } : d);
  }, [saved.data, draft, from]);
  // Editing a version with runs turns into saving a new one, so suggest its version.
  const [bumped, setBumped] = useState(false);
  useEffect(() => {
    if (id && hasRuns && draft && !bumped) {
      setBumped(true);
      setDraft({ ...draft, version: nextVersion(draft.version) });
    }
  }, [id, hasRuns, draft, bumped]);

  const app = useMemo(() => {
    const m = new Map(apps.data?.map((t) => [t.templateId, t]));
    return (appId: string) => m.get(appId);
  }, [apps.data]);

  const save = useAction(async () => {
    if (!draft) return;
    const body = toRequest(draft, app);
    if (asNewVersion) await api.post<WorkflowTemplate>("/api/v1/workflow-templates", body);
    else await api.put<WorkflowTemplate>(`/api/v1/workflow-templates/${id}`, body);
    router.push("/workflows/");
  });

  if (!draft)
    return (
      <div className="stack">
        <Alert>{saved.error}</Alert>
        <div className="muted">Loading…</div>
      </div>
    );

  const set = (patch: Partial<Draft>) => setDraft((d) => (d ? { ...d, ...patch } : d));
  const setStep = (key: string, patch: Partial<DraftStep>) =>
    setDraft((d) => (d ? { ...d, steps: d.steps.map((s) => (s.key === key ? { ...s, ...patch } : s)) } : d));
  const issues = apps.data ? problems(draft, app) : [];

  const title = id ? `Edit ${saved.data?.name ?? "workflow"}` : from ? `New version of ${saved.data?.name ?? "workflow"}` : "New workflow";

  return (
    <div className="stack">
      <PageHead
        title={title}
        sub="Add the steps, then say where each step input gets its value: an earlier step's output, a workflow input given at run time, a constant, or the step's own process."
      >
        <Link href="/workflows/" className="btn">
          Back to workflows
        </Link>
      </PageHead>
      <Alert>{apps.error || saved.error || products.error}</Alert>
      {id && hasRuns && (
        <Alert kind="info">
          This version has runs, so it can no longer change. Saving creates a new version; the runs keep pointing at
          this one.
        </Alert>
      )}

      <Card title="Before you start">
        <ul className="small" style={{ margin: 0, paddingLeft: 18, display: "grid", gap: 4 }}>
          <li>
            Each step runs an <Link href="/applications/">application template</Link>. To run the workflow, every step&apos;s
            application needs a deployment on a cluster you have a login for.
          </li>
          <li>
            Every required application input without a default must be fed here: by an earlier step, a workflow input or a
            constant. Optional inputs can be left to each run, which sets them on the step&apos;s process.
          </li>
          <li>
            An output feeds an input of a compatible type: FILE feeds FILE or FILE_LIST, FILE_LIST feeds FILE_LIST,
            DIRECTORY feeds DIRECTORY. Steps run once every step they read from has completed.
          </li>
        </ul>
      </Card>

      <Card title="1. Workflow">
        <div className="form-grid">
          <Field label="Name">
            <input value={draft.name} onChange={(e) => set({ name: e.target.value })} placeholder="structure-pipeline" />
          </Field>
          <Field label="Version" hint="name and version together are unique">
            <input value={draft.version} onChange={(e) => set({ version: e.target.value })} />
          </Field>
          <Field label="Description">
            <input value={draft.description} onChange={(e) => set({ description: e.target.value })} />
          </Field>
        </div>
      </Card>

      <Card
        title="2. Workflow inputs"
        actions={
          <button
            className="small"
            onClick={() =>
              set({
                inputs: [
                  ...draft.inputs,
                  {
                    key: newKey(),
                    inputName: "",
                    displayName: null,
                    inputDescription: null,
                    inputType: "FILE",
                    isRequired: true,
                    defaultValue: null,
                    defaultValues: [],
                  },
                ],
              })
            }
          >
            Add input
          </button>
        }
      >
        {draft.inputs.length === 0 ? (
          <span className="muted small">
            Values the user gives when starting a run, such as the input sequence. A step input can take one.
          </span>
        ) : (
          <div className="stack">
            {draft.inputs.map((i) => {
              const patch = (p: Partial<typeof i>) =>
                set({ inputs: draft.inputs.map((x) => (x.key === i.key ? { ...x, ...p } : x)) });
              return (
                <div key={i.key} className="form-grid" style={{ alignItems: "end" }}>
                  <Field label="Name">
                    <input value={i.inputName} onChange={(e) => patch({ inputName: e.target.value })} />
                  </Field>
                  <Field label="Display name">
                    <input value={i.displayName ?? ""} onChange={(e) => patch({ displayName: e.target.value || null })} />
                  </Field>
                  <Field label="Type">
                    <select
                      value={i.inputType ?? ""}
                      onChange={(e) => patch({ inputType: e.target.value as InputType, defaultValues: [] })}
                    >
                      {INPUT_TYPES.map((t) => (
                        <option key={t}>{t}</option>
                      ))}
                    </select>
                  </Field>
                  <Field label="Default" hint="optional">
                    <ValueField
                      type={i.inputType}
                      values={i.defaultValues}
                      onChange={(v) => patch({ defaultValues: v })}
                      products={products.data ?? []}
                      onUploaded={products.reload}
                      placeholder="No default"
                    />
                  </Field>
                  <Field label="Description">
                    <input
                      value={i.inputDescription ?? ""}
                      onChange={(e) => patch({ inputDescription: e.target.value || null })}
                    />
                  </Field>
                  <div className="row" style={{ paddingBottom: 6 }}>
                    <label className="row small" style={{ gap: 6 }}>
                      <input type="checkbox" checked={i.isRequired} onChange={(e) => patch({ isRequired: e.target.checked })} />
                      Required
                    </label>
                    <button
                      className="small danger"
                      onClick={() =>
                        setDraft({
                          ...draft,
                          inputs: draft.inputs.filter((x) => x.key !== i.key),
                          steps: draft.steps.map((s) => ({ ...s, sources: dropSources(s.sources, (src) => src.kind === "workflow" && src.inputKey === i.key) })),
                        })
                      }
                    >
                      Remove
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </Card>

      <Card
        title="3. Steps"
        actions={
          <button className="small" onClick={() => set({ steps: [...draft.steps, emptyStep(draft.steps.length + 1)] })}>
            Add step
          </button>
        }
      >
        <div className="stack">
          <WorkflowGraph
            nodes={draft.steps.map((s) => ({
              key: s.key,
              name: s.stepName || "(unnamed)",
              sub: app(s.applicationTemplateId)?.templateName ?? null,
              upstream: Object.values(s.sources).flatMap((src) => (src.kind === "upstream" ? [src.stepKey] : [])),
            }))}
            onSelect={(key) => document.getElementById(`step-${key}`)?.scrollIntoView({ behavior: "smooth", block: "start" })}
          />
          {draft.steps.map((s) => (
            <StepEditor
              key={s.key}
              step={s}
              draft={draft}
              apps={apps.data ?? []}
              app={app}
              products={products}
              onChange={(patch) => setStep(s.key, patch)}
              onDraft={setDraft}
            />
          ))}
        </div>
      </Card>

      <Card
        title="4. Workflow outputs"
        actions={
          <button
            className="small"
            onClick={() =>
              set({
                outputs: [
                  ...draft.outputs,
                  { key: newKey(), outputName: "", displayName: null, outputDescription: null, outputType: "FILE" },
                ],
              })
            }
          >
            Add output
          </button>
        }
      >
        {draft.outputs.length === 0 ? (
          <span className="muted small">
            The results of the whole workflow. Each is published by exactly one step output, chosen in the step above.
          </span>
        ) : (
          <div className="stack">
            {draft.outputs.map((o) => {
              const patch = (p: Partial<typeof o>) =>
                set({ outputs: draft.outputs.map((x) => (x.key === o.key ? { ...x, ...p } : x)) });
              const source = draft.steps.flatMap((s) =>
                Object.entries(s.publishes)
                  .filter(([, k]) => k === o.key)
                  .map(([out]) => `${s.stepName}.${out}`),
              );
              return (
                <div key={o.key} className="form-grid" style={{ alignItems: "end" }}>
                  <Field label="Name">
                    <input value={o.outputName} onChange={(e) => patch({ outputName: e.target.value })} />
                  </Field>
                  <Field label="Display name">
                    <input value={o.displayName ?? ""} onChange={(e) => patch({ displayName: e.target.value || null })} />
                  </Field>
                  <Field label="Type">
                    <select value={o.outputType ?? ""} onChange={(e) => patch({ outputType: e.target.value as OutputType })}>
                      {OUTPUT_TYPES.map((t) => (
                        <option key={t}>{t}</option>
                      ))}
                    </select>
                  </Field>
                  <Field label="Description">
                    <input
                      value={o.outputDescription ?? ""}
                      onChange={(e) => patch({ outputDescription: e.target.value || null })}
                    />
                  </Field>
                  <div className="row" style={{ paddingBottom: 6 }}>
                    <span className="small muted">{source.length ? `from ${source.join(", ")}` : "not published yet"}</span>
                    <button
                      className="small danger"
                      onClick={() =>
                        setDraft({
                          ...draft,
                          outputs: draft.outputs.filter((x) => x.key !== o.key),
                          steps: draft.steps.map((s) => ({
                            ...s,
                            publishes: Object.fromEntries(Object.entries(s.publishes).filter(([, k]) => k !== o.key)),
                          })),
                        })
                      }
                    >
                      Remove
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </Card>

      {issues.length > 0 && (
        <Alert kind="warn">
          <strong>Before saving:</strong>
          <ul style={{ margin: "4px 0 0", paddingLeft: 18 }}>
            {issues.map((p) => (
              <li key={p}>{p}</li>
            ))}
          </ul>
        </Alert>
      )}
      <Alert>{save.error}</Alert>
      <div className="row">
        <button className="primary" disabled={save.busy || issues.length > 0 || !apps.data} onClick={() => void save.run()}>
          {save.busy ? "Saving…" : asNewVersion ? (id || from ? "Save as new version" : "Register workflow") : "Save changes"}
        </button>
        <Link href="/workflows/" className="btn">
          Cancel
        </Link>
      </div>
    </div>
  );
}

const dropSources = (sources: Record<string, Source>, drop: (s: Source) => boolean) =>
  Object.fromEntries(Object.entries(sources).filter(([, s]) => !drop(s)));

type SourceKind = Source["kind"];

// StepEditor edits one step: its name and application, the source of each of the
// application's inputs, and which of its outputs are published as workflow outputs.
function StepEditor({
  step,
  draft,
  apps,
  app,
  products,
  onChange,
  onDraft,
}: {
  step: DraftStep;
  draft: Draft;
  apps: Template[];
  app: (id: string) => Template | undefined;
  products: ReturnType<typeof useProducts>;
  onChange: (patch: Partial<DraftStep>) => void;
  onDraft: (d: Draft) => void;
}) {
  const application = app(step.applicationTemplateId);
  const setSource = (input: string, src: Source) => onChange({ sources: { ...step.sources, [input]: src } });

  // The outputs of other steps that can feed input i.
  const upstreamChoices = (i: TemplateInput) =>
    draft.steps
      .filter((s) => s.key !== step.key)
      .flatMap((s) =>
        (app(s.applicationTemplateId)?.outputs ?? [])
          .filter((o) => feeds(o.outputType, i.inputType))
          .map((o) => ({ stepKey: s.key, output: o.outputName, label: `${s.stepName || "(unnamed)"} → ${o.outputName}` })),
      );
  const workflowChoices = (i: TemplateInput) => draft.inputs.filter((w) => w.inputType === i.inputType);

  const chooseKind = (i: TemplateInput, kind: SourceKind) => {
    if (kind === "process") return onChange({ sources: dropSources(step.sources, (s) => s === step.sources[i.inputName]) });
    if (kind === "upstream") {
      const first = upstreamChoices(i)[0];
      return setSource(i.inputName, { kind, stepKey: first?.stepKey ?? "", output: first?.output ?? "" });
    }
    if (kind === "workflow") {
      const match = workflowChoices(i).find((w) => w.inputName === i.inputName) ?? workflowChoices(i)[0];
      if (match) return setSource(i.inputName, { kind, inputKey: match.key });
      // No workflow input of this type yet: declare one after the step input.
      const key = newKey();
      onDraft({
        ...draft,
        inputs: [
          ...draft.inputs,
          {
            key,
            inputName: uniqueName(i.inputName, draft.inputs.map((x) => x.inputName)),
            displayName: i.displayName,
            inputDescription: i.inputDescription,
            inputType: i.inputType,
            isRequired: i.required,
            defaultValue: null,
            defaultValues: [],
          },
        ],
        steps: draft.steps.map((s) =>
          s.key === step.key ? { ...s, sources: { ...s.sources, [i.inputName]: { kind, inputKey: key } } } : s,
        ),
      });
      return;
    }
    setSource(i.inputName, { kind: "constant", values: [] });
  };

  return (
    <div id={`step-${step.key}`} className="card" style={{ boxShadow: "none" }}>
      <div className="card-head">
        <h3 style={{ margin: 0 }}>{step.stepName || "(unnamed step)"}</h3>
        <span className="spacer" />
        <button
          className="small danger"
          onClick={() =>
            onDraft({
              ...draft,
              steps: draft.steps
                .filter((s) => s.key !== step.key)
                .map((s) => ({ ...s, sources: dropSources(s.sources, (src) => src.kind === "upstream" && src.stepKey === step.key) })),
            })
          }
        >
          Remove step
        </button>
      </div>
      <div className="card-body stack">
        <div className="form-grid">
          <Field label="Step name" hint="unique in this workflow">
            <input value={step.stepName} onChange={(e) => onChange({ stepName: e.target.value })} />
          </Field>
          <Field label="Application">
            <select
              value={step.applicationTemplateId}
              onChange={(e) => {
                // Another application has other inputs and outputs: start its mappings over,
                // and drop what other steps read from this one.
                onDraft({
                  ...draft,
                  steps: draft.steps.map((s) =>
                    s.key === step.key
                      ? { ...s, applicationTemplateId: e.target.value, sources: {}, publishes: {} }
                      : { ...s, sources: dropSources(s.sources, (src) => src.kind === "upstream" && src.stepKey === step.key) },
                  ),
                });
              }}
            >
              <option value="">Select an application…</option>
              {apps.map((t) => (
                <option key={t.templateId} value={t.templateId}>
                  {t.templateName ?? t.templateId}
                </option>
              ))}
            </select>
          </Field>
          <Field label="Description">
            <input value={step.stepDescription} onChange={(e) => onChange({ stepDescription: e.target.value })} />
          </Field>
        </div>

        {application && (
          <>
            <h4 style={{ margin: "4px 0 0" }}>Inputs</h4>
            {application.inputs.length === 0 ? (
              <span className="muted small">This application takes no inputs.</span>
            ) : (
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>Input</th>
                      <th>Gets its value from</th>
                      <th style={{ width: "40%" }}></th>
                    </tr>
                  </thead>
                  <tbody>
                    {application.inputs.map((i) => {
                      const src = step.sources[i.inputName] ?? { kind: "process" as const };
                      const mustMap = i.required && !i.defaultValue;
                      return (
                        <tr key={i.inputName}>
                          <td>
                            <strong>{i.displayName || i.inputName}</strong>
                            <div className="small muted">
                              {i.inputType}
                              {mustMap ? " · required" : i.required ? " · has a default" : " · optional"}
                            </div>
                          </td>
                          <td>
                            <select value={src.kind} onChange={(e) => chooseKind(i, e.target.value as SourceKind)}>
                              <option value="process" disabled={mustMap}>
                                {mustMap ? "Must be mapped" : "Set on each run's process"}
                              </option>
                              <option value="upstream" disabled={upstreamChoices(i).length === 0}>
                                An earlier step&apos;s output
                              </option>
                              <option value="workflow">A workflow input</option>
                              <option value="constant">A constant</option>
                            </select>
                          </td>
                          <td>
                            {src.kind === "upstream" && (
                              <select
                                value={`${src.stepKey}|${src.output}`}
                                onChange={(e) => {
                                  const [stepKey, output] = e.target.value.split("|");
                                  setSource(i.inputName, { kind: "upstream", stepKey, output });
                                }}
                              >
                                {upstreamChoices(i).map((c) => (
                                  <option key={`${c.stepKey}|${c.output}`} value={`${c.stepKey}|${c.output}`}>
                                    {c.label}
                                  </option>
                                ))}
                              </select>
                            )}
                            {src.kind === "workflow" && (
                              <select
                                value={src.inputKey}
                                onChange={(e) => setSource(i.inputName, { kind: "workflow", inputKey: e.target.value })}
                              >
                                {workflowChoices(i).map((w) => (
                                  <option key={w.key} value={w.key}>
                                    {w.inputName || "(unnamed)"}
                                  </option>
                                ))}
                              </select>
                            )}
                            {src.kind === "constant" && (
                              <ValueField
                                type={i.inputType}
                                values={src.values}
                                onChange={(values) => setSource(i.inputName, { kind: "constant", values })}
                                products={products.data ?? []}
                                onUploaded={products.reload}
                              />
                            )}
                            {src.kind === "process" && (
                              <span className="small muted">
                                {i.defaultValue ? `Default: ${i.defaultValue}` : "Chosen when the run is started"}
                              </span>
                            )}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}

            <h4 style={{ margin: "4px 0 0" }}>Outputs</h4>
            {application.outputs.length === 0 ? (
              <span className="muted small">This application declares no outputs.</span>
            ) : (
              <div className="form-grid">
                {application.outputs.map((o) => {
                  const readers = draft.steps.filter((s) =>
                    Object.values(s.sources).some((src) => src.kind === "upstream" && src.stepKey === step.key && src.output === o.outputName),
                  );
                  return (
                    <Field
                      key={o.outputName}
                      label={o.displayName || o.outputName}
                      hint={[o.outputType, readers.length ? `read by ${readers.map((r) => r.stepName).join(", ")}` : null]
                        .filter(Boolean)
                        .join(" · ")}
                    >
                      <select
                        value={step.publishes[o.outputName] ?? ""}
                        onChange={(e) => onChange({ publishes: { ...step.publishes, [o.outputName]: e.target.value } })}
                      >
                        <option value="">Not a workflow output</option>
                        {draft.outputs
                          .filter((w) => w.outputType === o.outputType)
                          .map((w) => (
                            <option key={w.key} value={w.key}>
                              Publish as {w.outputName || "(unnamed)"}
                            </option>
                          ))}
                      </select>
                    </Field>
                  );
                })}
              </div>
            )}
          </>
        )}
      </div>
    </div>
  );
}

// uniqueName returns base, or base with a number after it, whichever is not yet taken.
function uniqueName(base: string, taken: string[]): string {
  if (!taken.includes(base)) return base;
  for (let n = 2; ; n++) if (!taken.includes(`${base}${n}`)) return `${base}${n}`;
}
