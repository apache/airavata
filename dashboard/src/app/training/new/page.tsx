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
import { useMemo, useState } from "react";
import {
  BatchJobConfigDraft,
  BatchJobConfigFields,
  draftFrom,
  toBatchJobConfig,
} from "@/components/BatchJobConfigFields";
import { Alert, Card, Field, PageHead, strOrNull } from "@/components/ui";
import { api, ApiError, errorText } from "@/lib/api";
import { useResource } from "@/lib/hooks";
import {
  RUN_COMMAND_EXAMPLE,
  TIME_LIMIT_ACTIONS,
  type TimeLimitAction,
  type TrainingRun,
  type TrainingTemplate,
} from "@/lib/training";
import type { BatchDeployment, SlurmCluster, SlurmClusterConfig } from "@/lib/types";

export default function NewTrainingRunPage() {
  const router = useRouter();
  const template = useResource(() => api.get<TrainingTemplate>("/api/v1/training-runs/template"));
  const deployments = useResource(() => api.get<BatchDeployment[]>("/api/v1/slurm-deployments"));
  const clusters = useResource(() => api.get<SlurmCluster[]>("/api/v1/slurm-clusters"));
  const configs = useResource(async () => {
    const [mine, shared] = await Promise.all([
      api.get<SlurmClusterConfig[]>("/api/v1/slurm-cluster-configs/me"),
      api.get<SlurmClusterConfig[]>("/api/v1/slurm-cluster-configs/shared-with-me"),
    ]);
    return [...mine, ...shared];
  });

  const [name, setName] = useState("");
  const [runCommand, setRunCommand] = useState("");
  const [deploymentId, setDeploymentId] = useState("");
  const [configId, setConfigId] = useState("");
  const [baseWorkDir, setBaseWorkDir] = useState("");
  const [onTimeLimit, setOnTimeLimit] = useState<TimeLimitAction>("NONE");
  const [jobConfig, setJobConfig] = useState<BatchJobConfigDraft>(() => draftFrom(null));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Only deployments of the bash runner template can run training.
  const trainingDeployments = useMemo(
    () => (deployments.data ?? []).filter((d) => template.data && d.templateId === template.data.templateId),
    [deployments.data, template.data],
  );
  const deployment = trainingDeployments.find((d) => d.deploymentId === deploymentId);
  const cluster = clusters.data?.find((c) => c.slurmClusterId === deployment?.slurmClusterId);
  const config = configs.data?.find((c) => c.slurmClusterConfigId === configId);
  const eligibleConfigs = (configs.data ?? []).filter(
    (c) => !c.disabled && (!deployment?.slurmClusterId || c.slurmClusterId === deployment.slurmClusterId),
  );

  const chooseDeployment = (id: string) => {
    setDeploymentId(id);
    setJobConfig(draftFrom(trainingDeployments.find((d) => d.deploymentId === id)?.defaultBatchJobConfig));
    setConfigId("");
  };

  const gpuCount = (() => {
    const nodes = Number(jobConfig.nodes) || 1;
    const perNode = Number(jobConfig.gpusPerNode) || (Number(jobConfig.gpus) ? Math.max(1, Math.floor(Number(jobConfig.gpus) / nodes)) : 0);
    return perNode ? `${nodes} node${nodes === 1 ? "" : "s"} × ${perNode} GPU${perNode === 1 ? "" : "s"} = ${nodes * perNode} ranks` : null;
  })();

  const ready =
    name.trim() && runCommand.trim() && deployment && configId && jobConfig.allocation.trim() && jobConfig.wallTimeMinutes;

  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      const run = await api.post<TrainingRun>("/api/v1/training-runs", {
        name: name.trim(),
        runCommand,
        deploymentId,
        slurmClusterConfigId: configId,
        baseWorkDir: strOrNull(baseWorkDir),
        batchJobConfig: toBatchJobConfig(jobConfig),
        onTimeLimit,
      });
      router.push(`/training/view/?id=${run.trainingRunId}`);
    } catch (e) {
      setError(e instanceof ApiError ? e.describe() : errorText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="stack">
      <div>
        <Link href="/training/" className="small muted">
          ← All training runs
        </Link>
      </div>
      <PageHead
        title="New training run"
        sub="Write the command that launches your training, choose where it runs and how many GPUs it gets, and submit it."
      />
      <Alert>{template.error || deployments.error || configs.error}</Alert>
      {template.data && deployments.data && trainingDeployments.length === 0 && (
        <Alert kind="warn">
          No cluster has a deployment of the Bash Runner template yet. An administrator adds one under Applications,
          with the run section <code>{"{{ inputs.run_command[0] }}"}</code>.
        </Alert>
      )}

      <Card title="1. Run">
        <div className="stack">
          <Field label="Name" hint="how you will recognise this run">
            <input value={name} onChange={(e) => setName(e.target.value)} placeholder="llama-8b-finetune" />
          </Field>
          <Field label="Run command" hint="the bash the job runs, from its work directory">
            <textarea
              className="run-command"
              value={runCommand}
              onChange={(e) => setRunCommand(e.target.value)}
              placeholder={RUN_COMMAND_EXAMPLE}
              rows={12}
              spellCheck={false}
              autoCapitalize="off"
              autoCorrect="off"
            />
          </Field>
          {!runCommand && (
            <div>
              <button type="button" className="small" onClick={() => setRunCommand(RUN_COMMAND_EXAMPLE)}>
                Start from the torchrun example
              </button>
            </div>
          )}
          <Field
            label="When the job reaches its time limit"
            hint="resubmitting suits a script that resumes from its latest checkpoint"
          >
            <select value={onTimeLimit} onChange={(e) => setOnTimeLimit(e.target.value as TimeLimitAction)}>
              {TIME_LIMIT_ACTIONS.map((o) => (
                <option key={o.value} value={o.value}>
                  {o.label}
                </option>
              ))}
            </select>
          </Field>
        </div>
      </Card>

      <Card title="2. Where it runs">
        <div className="form-grid">
          <Field label="Cluster">
            <select value={deploymentId} onChange={(e) => chooseDeployment(e.target.value)}>
              <option value="">Select a cluster…</option>
              {trainingDeployments.map((d) => (
                <option key={d.deploymentId} value={d.deploymentId}>
                  {clusters.data?.find((c) => c.slurmClusterId === d.slurmClusterId)?.clusterName ?? d.deploymentId}
                </option>
              ))}
            </select>
          </Field>
          <Field
            label="Cluster config"
            hint={deployment && eligibleConfigs.length === 0 ? "you have no login on this cluster" : "the login this run submits as"}
          >
            <select value={configId} onChange={(e) => setConfigId(e.target.value)} disabled={!deployment}>
              <option value="">Select…</option>
              {eligibleConfigs.map((c) => (
                <option key={c.slurmClusterConfigId} value={c.slurmClusterConfigId}>
                  {c.name || c.slurmCluster?.clusterName} — {c.loginUser}
                </option>
              ))}
            </select>
          </Field>
          <Field label="Base work directory" hint={config ? `defaults to ${config.workRoot}` : "optional"}>
            <input value={baseWorkDir} onChange={(e) => setBaseWorkDir(e.target.value)} placeholder={config?.workRoot} />
          </Field>
        </div>
      </Card>

      {deployment && (
        <Card title="3. Resources" actions={gpuCount && <span className="small muted">{gpuCount}</span>}>
          <BatchJobConfigFields
            value={jobConfig}
            onChange={setJobConfig}
            partitions={cluster?.partitions.map((p) => p.name)}
            discover={{
              configId: configId || null,
              hint: "Choose a cluster config above to discover the allocations it may charge.",
            }}
          />
        </Card>
      )}

      <Alert>{error}</Alert>
      <div className="row">
        <button className="primary" disabled={!ready || busy} onClick={() => void submit()}>
          {busy ? "Submitting…" : "Submit training"}
        </button>
      </div>
    </div>
  );
}
