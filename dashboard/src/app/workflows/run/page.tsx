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
import {
  type BatchJobConfigDraft,
  BatchJobConfigFields,
  draftFrom,
  toBatchJobConfig,
} from "@/components/BatchJobConfigFields";
import { useProducts, ValueField, WorkflowGraph } from "@/components/WorkflowParts";
import { Alert, Card, Field, PageHead, strOrNull } from "@/components/ui";
import { api, errorText } from "@/lib/api";
import { useResource } from "@/lib/hooks";
import type {
  BatchDeployment,
  Process,
  SlurmCluster,
  SlurmClusterConfig,
  Template,
  WorkflowRun,
  WorkflowStep,
  WorkflowTemplate,
} from "@/lib/types";
import { badInteger, decodeValue, encodeValue, isSet, processValue, readDownstream, stepOrder } from "@/lib/workflows";

export default function WorkflowRunPage() {
  return (
    <Suspense fallback={<div className="muted">Loading…</div>}>
      <RunWizard />
    </Suspense>
  );
}

// What the user chooses for one step's process.
interface StepDraft {
  deploymentId: string;
  configId: string;
  baseWorkDir: string;
  jobConfig: BatchJobConfigDraft;
  // Values of the inputs the workflow leaves to the process, by application input name.
  inputs: Record<string, string[]>;
  // Where each output goes, by application output name: a data product id,
  // TRACK_IN_PLACE, or "" for not collected.
  outputs: Record<string, string>;
}

const TRACK = "TRACK_IN_PLACE";

// RunWizard starts a run of one workflow version (?id=). Each step is carried out by a
// process of its own, so the wizard creates one per step — on a deployment of the step's
// application, with the inputs an upstream step feeds left empty and the outputs a later
// step reads tracked — and then records the run with the workflow input values.
function RunWizard() {
  const id = useSearchParams().get("id") ?? "";
  const router = useRouter();

  const template = useResource(() => api.get<WorkflowTemplate>(`/api/v1/workflow-templates/${id}`), [id]);
  const apps = useResource(() => api.get<Template[]>("/api/v1/application-templates"));
  const deployments = useResource(() => api.get<BatchDeployment[]>("/api/v1/slurm-deployments"));
  const clusters = useResource(() => api.get<SlurmCluster[]>("/api/v1/slurm-clusters"));
  const configs = useResource(async () => {
    const [mine, shared] = await Promise.all([
      api.get<SlurmClusterConfig[]>("/api/v1/slurm-cluster-configs/me"),
      api.get<SlurmClusterConfig[]>("/api/v1/slurm-cluster-configs/shared-with-me"),
    ]);
    return [...mine, ...shared];
  });
  const products = useProducts();

  const t = template.data;
  const steps = useMemo(() => (t ? stepOrder(t) : []), [t]);
  const downstream = useMemo(() => (t ? readDownstream(t) : new Map<string, Set<string>>()), [t]);
  const app = useMemo(() => {
    const m = new Map(apps.data?.map((a) => [a.templateId, a]));
    return (appId: string) => m.get(appId);
  }, [apps.data]);
  const deploymentsOf = (s: WorkflowStep) => (deployments.data ?? []).filter((d) => d.templateId === s.applicationTemplateId);
  const configsFor = (d?: BatchDeployment) =>
    (configs.data ?? []).filter((c) => !c.disabled && (!d?.slurmClusterId || c.slurmClusterId === d.slurmClusterId));
  const clusterOf = (d?: BatchDeployment) => clusters.data?.find((c) => c.slurmClusterId === d?.slurmClusterId);

  const [runInputs, setRunInputs] = useState<Record<string, string[]>>({});
  const [drafts, setDrafts] = useState<Record<string, StepDraft>>({});
  // Processes already created for steps, by step id, kept across a failed attempt so a
  // retry reuses them rather than creating more.
  const [created, setCreated] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Each step starts on its application's only deployment and the only login that fits,
  // when there is just one, with the deployment's resource defaults.
  useEffect(() => {
    if (!t || !deployments.data || !configs.data || !apps.data) return;
    setDrafts((current) => {
      const next = { ...current };
      for (const s of t.steps) {
        if (next[s.id!]) continue;
        const ds = deploymentsOf(s);
        const d = ds.length === 1 ? ds[0] : undefined;
        const cs = configsFor(d);
        next[s.id!] = {
          deploymentId: d?.deploymentId ?? "",
          configId: d && cs.length === 1 ? cs[0].slurmClusterConfigId : "",
          baseWorkDir: "",
          jobConfig: draftFrom(d?.defaultBatchJobConfig),
          inputs: {},
          outputs: defaultOutputs(s),
        };
      }
      return next;
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [t, deployments.data, configs.data, apps.data]);

  // Outputs a later step reads must be tracked, and outputs published as workflow
  // outputs are worth keeping, so both start tracked in place.
  function defaultOutputs(s: WorkflowStep): Record<string, string> {
    const out: Record<string, string> = {};
    const read = downstream.get(s.id!) ?? new Set();
    const published = new Set(s.workflowOutputMappings.map((m) => m.stepOutputName));
    for (const o of app(s.applicationTemplateId)?.outputs ?? [])
      if (read.has(o.outputName) || (published.has(o.outputName) && (o.outputType === "FILE" || o.outputType === "DIRECTORY"))) out[o.outputName] = TRACK;
    return out;
  }

  const setStep = (stepId: string, patch: Partial<StepDraft>) =>
    setDrafts((d) => ({ ...d, [stepId]: { ...d[stepId], ...patch } }));

  if (!t)
    return (
      <div className="stack">
        <Alert>{template.error}</Alert>
        <div className="muted">Loading…</div>
      </div>
    );

  // The run's value document for a workflow input: what the user gave, or its default.
  const workflowValue = (inputId: string): string | null => {
    const given = runInputs[inputId];
    const input = t.workflowInputs.find((i) => i.id === inputId);
    if (given && isSet(given)) return encodeValue(input?.inputType ?? null, given);
    return input?.defaultValue ?? null;
  };

  const missing: string[] = [];
  for (const i of t.workflowInputs) {
    if (i.isRequired && !workflowValue(i.id!)) missing.push(`Give a value for workflow input ${i.displayName || i.inputName}.`);
    if (badInteger(i.inputType, runInputs[i.id!] && isSet(runInputs[i.id!]) ? runInputs[i.id!] : decodeValue(i.defaultValue)))
      missing.push(`Workflow input ${i.displayName || i.inputName} must be a whole number.`);
  }
  for (const s of steps) {
    if (created[s.id!]) continue;
    const d = drafts[s.id!];
    if (!app(s.applicationTemplateId)) missing.push(`Step ${s.stepName}: its application no longer exists.`);
    else if (deploymentsOf(s).length === 0) missing.push(`Step ${s.stepName}: its application has no deployment.`);
    else if (!d?.deploymentId) missing.push(`Step ${s.stepName}: choose a deployment.`);
    else if (!d.configId) missing.push(`Step ${s.stepName}: choose a cluster config.`);
    else if (!d.jobConfig.allocation.trim() || !d.jobConfig.wallTimeMinutes)
      missing.push(`Step ${s.stepName}: give an allocation and a wall time.`);
    for (const out of downstream.get(s.id!) ?? [])
      if (d && !d.outputs[out]) missing.push(`Step ${s.stepName}: output ${out} is read by a later step and must be tracked.`);
    const sourced = new Set<string>([
      ...s.upstreamStepInputMappings.map((m) => m.stepInputName),
      ...s.workflowInputMappings.map((m) => m.stepInputName),
      ...s.constantInputMappings.map((m) => m.stepInputName),
    ]);
    if (d)
      for (const inp of app(s.applicationTemplateId)?.inputs ?? []) {
        if (inp.inputType !== "INTEGER" || sourced.has(inp.inputName)) continue;
        const given = d.inputs[inp.inputName];
        if (badInteger(inp.inputType, given))
          missing.push(`Step ${s.stepName}: ${inp.displayName || inp.inputName} must be a whole number.`);
      }
    for (const c of s.constantInputMappings) {
      const inp = app(s.applicationTemplateId)?.inputs.find((x) => x.inputName === c.stepInputName);
      if (badInteger(inp?.inputType ?? null, decodeValue(c.constantValue)))
        missing.push(`Step ${s.stepName}: constant for ${c.stepInputName} must be a whole number.`);
    }
  }

  // processBody builds the process that carries out step s.
  const processBody = (s: WorkflowStep, d: StepDraft) => {
    const application = app(s.applicationTemplateId)!;
    const upstream = new Set(s.upstreamStepInputMappings.map((m) => m.stepInputName));
    const fromWorkflow = new Map(s.workflowInputMappings.map((m) => [m.stepInputName, m.workflowInputId!]));
    const constants = new Map(s.constantInputMappings.map((m) => [m.stepInputName, m.constantValue]));
    return {
      processType: "BATCH_JOB",
      batchProcess: {
        deploymentId: d.deploymentId,
        slurmClusterConfigId: d.configId,
        baseWorkDir: strOrNull(d.baseWorkDir),
        batchJobConfig: toBatchJobConfig(d.jobConfig),
        inputMappings: application.inputs.map((i) => {
          let value: string | null = null;
          // Left empty: the engine fills it with the upstream step's product before launch.
          if (upstream.has(i.inputName)) value = null;
          else if (fromWorkflow.has(i.inputName)) {
            const doc = workflowValue(fromWorkflow.get(i.inputName)!);
            value = doc ? processValue(i.inputType, doc) : null;
          } else if (constants.has(i.inputName)) value = processValue(i.inputType, constants.get(i.inputName)!);
          else {
            const given = d.inputs[i.inputName];
            value = given && isSet(given) ? processValue(i.inputType, encodeValue(i.inputType, given)) : null;
          }
          return { templateInputId: i.inputId, value };
        }),
        outputMappings: application.outputs
          .filter((o) => d.outputs[o.outputName])
          .map((o) => ({ templateOutputId: o.outputId, value: d.outputs[o.outputName] })),
      },
    };
  };

  const start = async () => {
    setBusy(true);
    setError(null);
    const made = { ...created };
    try {
      for (const s of steps) {
        if (made[s.id!]) continue;
        const proc = await api.post<Process>("/api/v1/processes", processBody(s, drafts[s.id!]));
        made[s.id!] = proc.processId;
        setCreated({ ...made });
      }
      const run = await api.post<WorkflowRun>("/api/v1/workflow-runs", {
        workflowTemplateId: t.id,
        inputs: t.workflowInputs.flatMap((i) => {
          const given = runInputs[i.id!];
          return given && isSet(given) ? [{ workflowInputId: i.id!, value: encodeValue(i.inputType, given) }] : [];
        }),
        stepRuns: steps.map((s) => ({ workflowStepId: s.id!, processId: made[s.id!] })),
      });
      // The run is recorded either way; a failed launch can be retried from the run view.
      await api.post(`/api/v1/workflow-runs/${run.id}/launch`, {}).catch(() => undefined);
      router.push(`/workflows/runs/?id=${run.id}`);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  };

  const describeSource = (s: WorkflowStep, inputName: string): string | null => {
    const up = s.upstreamStepInputMappings.find((m) => m.stepInputName === inputName);
    if (up) return `from step ${up.upstreamStepName} → ${up.upstreamOutputName}`;
    const wf = s.workflowInputMappings.find((m) => m.stepInputName === inputName);
    if (wf) return `workflow input ${wf.workflowInputName}`;
    const c = s.constantInputMappings.find((m) => m.stepInputName === inputName);
    if (c) return `constant ${decodeValue(c.constantValue).join(", ")}`;
    return null;
  };

  const createdCount = Object.keys(created).length;

  return (
    <div className="stack">
      <PageHead title={`Run ${t.name} v${t.version}`} sub={t.description || "Give the workflow its inputs and choose where each step runs."}>
        <Link href="/workflows/" className="btn">
          Back to workflows
        </Link>
      </PageHead>
      <Alert>{template.error || apps.error || deployments.error || configs.error || products.error}</Alert>

      <Card title="Steps">
        <WorkflowGraph
          nodes={steps.map((s) => ({
            key: s.id!,
            name: s.stepName,
            sub: app(s.applicationTemplateId)?.templateName ?? null,
            upstream: s.upstreamStepInputMappings.map((m) => m.upstreamStepId ?? ""),
          }))}
          onSelect={(key) => document.getElementById(`step-${key}`)?.scrollIntoView({ behavior: "smooth", block: "start" })}
        />
      </Card>

      <Card title="1. Workflow inputs">
        {t.workflowInputs.length === 0 ? (
          <span className="muted">This workflow takes no inputs.</span>
        ) : (
          <div className="form-grid">
            {t.workflowInputs.map((i) => (
              <Field
                key={i.id}
                label={`${i.displayName || i.inputName}${i.isRequired && !i.defaultValue ? " *" : ""}`}
                hint={[i.inputType, i.inputDescription].filter(Boolean).join(" · ")}
              >
                <ValueField
                  type={i.inputType}
                  values={runInputs[i.id!] ?? []}
                  onChange={(v) => setRunInputs((x) => ({ ...x, [i.id!]: v }))}
                  products={products.data ?? []}
                  onUploaded={products.reload}
                  disabled={createdCount > 0}
                  placeholder={i.defaultValue ? `Default: ${decodeValue(i.defaultValue).join(", ")}` : undefined}
                />
              </Field>
            ))}
          </div>
        )}
      </Card>

      {steps.map((s, n) => {
        const application = app(s.applicationTemplateId);
        const d = drafts[s.id!];
        const processId = created[s.id!];
        const locked = !!processId;
        const deployment = deployments.data?.find((x) => x.deploymentId === d?.deploymentId);
        const eligible = configsFor(deployment);
        const config = configs.data?.find((c) => c.slurmClusterConfigId === d?.configId);
        const read = downstream.get(s.id!) ?? new Set<string>();
        return (
          <Card key={s.id} title={`${n + 2}. Step ${s.stepName}${application ? ` — ${application.templateName}` : ""}`}>
            <div id={`step-${s.id}`} className="stack">
              {locked && (
                <Alert kind="info">
                  Process <Link href={`/processes/view/?id=${processId}`}>{processId.slice(0, 8)}</Link> was created for this
                  step and will be used.
                </Alert>
              )}
              {!application ? (
                <Alert>This step&apos;s application template no longer exists.</Alert>
              ) : !d ? (
                <div className="muted">Loading…</div>
              ) : (
                <>
                  <div className="form-grid">
                    <Field
                      label="Deployment"
                      hint={deploymentsOf(s).length === 0 ? "this application has no deployment yet" : undefined}
                    >
                      <select
                        value={d.deploymentId}
                        disabled={locked}
                        onChange={(e) => {
                          const dep = deployments.data?.find((x) => x.deploymentId === e.target.value);
                          const cs = configsFor(dep);
                          setStep(s.id!, {
                            deploymentId: e.target.value,
                            configId: dep && cs.length === 1 ? cs[0].slurmClusterConfigId : "",
                            jobConfig: draftFrom(dep?.defaultBatchJobConfig),
                          });
                        }}
                      >
                        <option value="">Select…</option>
                        {deploymentsOf(s).map((dep) => (
                          <option key={dep.deploymentId} value={dep.deploymentId}>
                            {clusterOf(dep)?.clusterName ?? dep.deploymentId}
                          </option>
                        ))}
                      </select>
                    </Field>
                    <Field
                      label="Cluster config"
                      hint={deployment && eligible.length === 0 ? "you have no login on this cluster" : "the login this step submits as"}
                    >
                      <select
                        value={d.configId}
                        disabled={locked || !deployment}
                        onChange={(e) => setStep(s.id!, { configId: e.target.value })}
                      >
                        <option value="">Select…</option>
                        {eligible.map((c) => (
                          <option key={c.slurmClusterConfigId} value={c.slurmClusterConfigId}>
                            {c.name || c.slurmCluster?.clusterName} — {c.loginUser}
                          </option>
                        ))}
                      </select>
                    </Field>
                    <Field label="Base work directory" hint={config ? `defaults to ${config.workRoot}` : "optional"}>
                      <input
                        value={d.baseWorkDir}
                        disabled={locked}
                        placeholder={config?.workRoot}
                        onChange={(e) => setStep(s.id!, { baseWorkDir: e.target.value })}
                      />
                    </Field>
                  </div>

                  {application.inputs.length > 0 && (
                    <div className="form-grid">
                      {application.inputs.map((i) => {
                        const source = describeSource(s, i.inputName);
                        const label = `${i.displayName || i.inputName}${i.required && !source && !i.defaultValue ? " *" : ""}`;
                        return (
                          <Field key={i.inputName} label={label} hint={i.inputType}>
                            {source ? (
                              <input value={source} disabled readOnly />
                            ) : (
                              <ValueField
                                type={i.inputType}
                                values={d.inputs[i.inputName] ?? []}
                                onChange={(v) => setStep(s.id!, { inputs: { ...d.inputs, [i.inputName]: v } })}
                                products={products.data ?? []}
                                onUploaded={products.reload}
                                disabled={locked}
                                placeholder={i.defaultValue ? `Default: ${i.defaultValue}` : undefined}
                              />
                            )}
                          </Field>
                        );
                      })}
                    </div>
                  )}

                  {application.outputs.length > 0 && (
                    <div className="form-grid">
                      {application.outputs.map((o) => {
                        const mustTrack = read.has(o.outputName);
                        return (
                          <Field
                            key={o.outputName}
                            label={o.displayName || o.outputName}
                            hint={[o.outputType, mustTrack ? "read by a later step" : null].filter(Boolean).join(" · ")}
                          >
                            <select
                              value={d.outputs[o.outputName] ?? ""}
                              disabled={locked}
                              onChange={(e) => setStep(s.id!, { outputs: { ...d.outputs, [o.outputName]: e.target.value } })}
                            >
                              <option value="" disabled={mustTrack}>
                                Not collected
                              </option>
                              {(o.outputType === "FILE" || o.outputType === "DIRECTORY" || mustTrack) && <option value={TRACK}>Track in place (no copy)</option>}
                              {/* Launch copies a file output to a file product and a directory output into a directory product. */}
                              {(products.data ?? [])
                                .filter((p) => (o.outputType === "FILE" && p.isFile) || (o.outputType === "DIRECTORY" && !p.isFile))
                                .map((p) => (
                                  <option key={p.dataId} value={p.dataId}>
                                    Copy to {p.dataName ?? p.dataId}
                                  </option>
                                ))}
                            </select>
                          </Field>
                        );
                      })}
                    </div>
                  )}

                  {!locked && (
                    <details open={!d.jobConfig.allocation.trim() || !d.jobConfig.wallTimeMinutes || undefined}>
                      <summary className="small">Resources</summary>
                      <div style={{ marginTop: 8 }}>
                        <BatchJobConfigFields
                          value={d.jobConfig}
                          onChange={(jobConfig) => setStep(s.id!, { jobConfig })}
                          partitions={clusterOf(deployment)?.partitions.map((p) => p.name)}
                          discover={{
                            configId: d.configId || null,
                            hint: "Choose a cluster config above to discover the allocations it may charge.",
                          }}
                        />
                      </div>
                    </details>
                  )}
                </>
              )}
            </div>
          </Card>
        );
      })}

      {missing.length > 0 && (
        <Alert kind="warn">
          <strong>Before starting:</strong>
          <ul style={{ margin: "4px 0 0", paddingLeft: 18 }}>
            {missing.map((m) => (
              <li key={m}>{m}</li>
            ))}
          </ul>
        </Alert>
      )}
      {createdCount > 0 && error && (
        <Alert kind="warn">
          {createdCount} of {steps.length} step processes were created before the error. Starting again reuses them.
        </Alert>
      )}
      <Alert>{error}</Alert>
      <div className="row">
        <button className="primary" disabled={busy || missing.length > 0} onClick={() => void start()}>
          {busy ? "Starting…" : "Start run"}
        </button>
        <span className="small muted">Creates one process per step, then records the run.</span>
      </div>
    </div>
  );
}
