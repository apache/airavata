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

import { useState } from "react";
import { BatchJobConfigDraft, BatchJobConfigFields, draftFrom, toBatchJobConfig } from "./BatchJobConfigFields";
import { Alert, Field, Modal } from "./ui";
import { api, ApiError, errorText } from "@/lib/api";
import { useResource } from "@/lib/hooks";
import type { TrainingResubmit, TrainingRun } from "@/lib/training";
import type { BatchDeployment, SlurmCluster, SlurmClusterConfig } from "@/lib/types";

export type ResubmitAction = "retry" | "continue";

// TrainingResubmitDialog asks how a run's next attempt should run: as the previous one
// did, or with a changed cluster config, work root, resources or command. Either way it
// submits the attempt and calls onDone.
export function TrainingResubmitDialog({
  run,
  action,
  onClose,
  onDone,
}: {
  run: TrainingRun;
  action: ResubmitAction;
  onClose: () => void;
  onDone: () => Promise<void>;
}) {
  const next = (run.attempts[run.attempts.length - 1]?.attempt ?? 0) + 1;
  const verb = action === "retry" ? "Retry" : "Continue";

  const deployments = useResource(() => api.get<BatchDeployment[]>("/api/v1/slurm-deployments"));
  const clusters = useResource(() => api.get<SlurmCluster[]>("/api/v1/slurm-clusters"));
  const configs = useResource(async () => {
    const [mine, shared] = await Promise.all([
      api.get<SlurmClusterConfig[]>("/api/v1/slurm-cluster-configs/me"),
      api.get<SlurmClusterConfig[]>("/api/v1/slurm-cluster-configs/shared-with-me"),
    ]);
    return [...mine, ...shared];
  });

  const [changing, setChanging] = useState(false);
  const [configId, setConfigId] = useState(run.slurmClusterConfigId ?? "");
  const [baseWorkDir, setBaseWorkDir] = useState(run.baseWorkDir ?? "");
  const [jobConfig, setJobConfig] = useState<BatchJobConfigDraft>(() => draftFrom(run.batchJobConfig));
  const [runCommand, setRunCommand] = useState(run.runCommand);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const deployment = deployments.data?.find((d) => d.deploymentId === run.deploymentId);
  const cluster = clusters.data?.find((c) => c.slurmClusterId === deployment?.slurmClusterId);
  const previousConfig = configs.data?.find((c) => c.slurmClusterConfigId === run.slurmClusterConfigId);
  const config = configs.data?.find((c) => c.slurmClusterConfigId === configId);
  // The logins the attempt may run as: those on the deployment's cluster, and the one the
  // previous attempt ran as, even if it has since been disabled, so the choice shows it.
  const eligibleConfigs = (configs.data ?? []).filter(
    (c) =>
      c.slurmClusterConfigId === run.slurmClusterConfigId ||
      (!c.disabled && (!deployment?.slurmClusterId || c.slurmClusterId === deployment.slurmClusterId)),
  );

  const submit = async (changes: TrainingResubmit | null) => {
    setBusy(true);
    setError(null);
    try {
      await api.post(`/api/v1/training-runs/${run.trainingRunId}/${action}`, changes ?? undefined);
      await onDone();
      onClose();
    } catch (e) {
      setError(e instanceof ApiError ? e.describe() : errorText(e));
      setBusy(false);
    }
  };

  const changes = (): TrainingResubmit => ({
    slurmClusterConfigId: configId,
    baseWorkDir,
    batchJobConfig: toBatchJobConfig(jobConfig),
    runCommand: runCommand === run.runCommand ? null : runCommand,
  });
  const ready = configId && jobConfig.allocation.trim() && jobConfig.wallTimeMinutes && runCommand.trim();

  const c = run.batchJobConfig;
  const gpus = run.gpusPerNode ? `${run.nodes} node${run.nodes === 1 ? "" : "s"} × ${run.gpusPerNode} GPU${run.gpusPerNode === 1 ? "" : "s"}` : null;

  return (
    <Modal
      title={changing ? `${verb} as attempt ${next} with changes` : `${verb} as attempt ${next}`}
      onClose={onClose}
      wide={changing}
      footer={
        changing ? (
          <>
            <button disabled={busy} onClick={() => setChanging(false)}>
              Back
            </button>
            <button className="primary" disabled={!ready || busy} onClick={() => void submit(changes())}>
              {busy ? "Submitting…" : `${verb} as attempt ${next}`}
            </button>
          </>
        ) : (
          <>
            <button disabled={busy} onClick={onClose}>
              Cancel
            </button>
            <button disabled={busy} onClick={() => setChanging(true)}>
              Change configuration…
            </button>
            <button className="primary" disabled={busy} onClick={() => void submit(null)}>
              {busy ? "Submitting…" : "Run with same configuration"}
            </button>
          </>
        )
      }
    >
      <div className="stack">
        {!changing ? (
          <>
            <p>
              Attempt {next} is a new process. Run it with the configuration attempt {next - 1} used, or change it first.
            </p>
            <dl className="facts">
              <div>
                <dt>Cluster config</dt>
                <dd>
                  {previousConfig ? (
                    `${previousConfig.name || previousConfig.slurmCluster?.clusterName || ""} — ${previousConfig.loginUser}`
                  ) : (
                    <span className="mono">{run.slurmClusterConfigId ?? "—"}</span>
                  )}
                </dd>
              </div>
              <div>
                <dt>Work root</dt>
                <dd className="mono">{run.baseWorkDir ?? previousConfig?.workRoot ?? "default"}</dd>
              </div>
              <div>
                <dt>Allocation</dt>
                <dd className="mono">{c?.allocation ?? "—"}</dd>
              </div>
              <div>
                <dt>Wall time</dt>
                <dd>{c?.wallTimeMinutes != null ? `${c.wallTimeMinutes} min` : "—"}</dd>
              </div>
              {c?.partition && (
                <div>
                  <dt>Partition</dt>
                  <dd className="mono">{c.partition}</dd>
                </div>
              )}
              {gpus && (
                <div>
                  <dt>GPUs</dt>
                  <dd>{gpus}</dd>
                </div>
              )}
            </dl>
          </>
        ) : (
          <>
            <Alert>{deployments.error || configs.error}</Alert>
            <div className="form-grid">
              <Field label="Cluster config" hint="the login the job runs as">
                <select value={configId} onChange={(e) => setConfigId(e.target.value)}>
                  <option value="">Select…</option>
                  {eligibleConfigs.map((cfg) => (
                    <option key={cfg.slurmClusterConfigId} value={cfg.slurmClusterConfigId}>
                      {cfg.name || cfg.slurmCluster?.clusterName} — {cfg.loginUser}
                      {cfg.disabled ? " (disabled)" : ""}
                    </option>
                  ))}
                </select>
              </Field>
              <Field
                label="Base work directory"
                hint={config ? `blank for ${config.workRoot}; the attempt gets its own directory under it` : "optional"}
              >
                <input value={baseWorkDir} onChange={(e) => setBaseWorkDir(e.target.value)} placeholder={config?.workRoot} />
              </Field>
            </div>
            <h3>Resources</h3>
            <BatchJobConfigFields
              value={jobConfig}
              onChange={setJobConfig}
              partitions={cluster?.partitions.map((p) => p.name)}
              discover={{
                configId: configId || null,
                hint: "Choose a cluster config above to discover the allocations it may charge.",
              }}
            />
            <Field label="Run command" hint="a change also becomes the run's command for later attempts">
              <textarea
                className="run-command"
                value={runCommand}
                onChange={(e) => setRunCommand(e.target.value)}
                rows={10}
                spellCheck={false}
                autoCapitalize="off"
                autoCorrect="off"
              />
            </Field>
          </>
        )}
        <Alert>{error}</Alert>
      </div>
    </Modal>
  );
}
