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
  NOTEBOOK_PROCESS_PARAM,
  NOTEBOOK_RUN_SECTION,
  NOTEBOOK_SOURCE_KEY,
  type NotebookLaunch,
  type NotebookSession,
  type NotebookTemplate,
} from "@/lib/notebook";
import type { BatchDeployment, SlurmCluster, SlurmClusterConfig } from "@/lib/types";

export default function LaunchNotebookPage() {
  const router = useRouter();
  const template = useResource(() => api.get<NotebookTemplate>("/api/v1/notebooks/template"));
  const deployments = useResource(() => api.get<BatchDeployment[]>("/api/v1/slurm-deployments"));
  const clusters = useResource(() => api.get<SlurmCluster[]>("/api/v1/slurm-clusters"));
  const configs = useResource(async () => {
    const [mine, shared] = await Promise.all([
      api.get<SlurmClusterConfig[]>("/api/v1/slurm-cluster-configs/me"),
      api.get<SlurmClusterConfig[]>("/api/v1/slurm-cluster-configs/shared-with-me"),
    ]);
    return [...mine, ...shared];
  });

  const [deploymentId, setDeploymentId] = useState("");
  const [configId, setConfigId] = useState("");
  const [baseWorkDir, setBaseWorkDir] = useState("");
  const [jobConfig, setJobConfig] = useState<BatchJobConfigDraft>(() => draftFrom(null));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Only deployments of the Jupyter Notebook template start a Jupyter Server.
  const notebookDeployments = useMemo(
    () => (deployments.data ?? []).filter((d) => template.data && d.templateId === template.data.templateId),
    [deployments.data, template.data],
  );
  const deployment = notebookDeployments.find((d) => d.deploymentId === deploymentId);
  const cluster = clusters.data?.find((c) => c.slurmClusterId === deployment?.slurmClusterId);
  const config = configs.data?.find((c) => c.slurmClusterConfigId === configId);
  const eligibleConfigs = (configs.data ?? []).filter(
    (c) => !c.disabled && (!deployment?.slurmClusterId || c.slurmClusterId === deployment.slurmClusterId),
  );

  const chooseDeployment = (id: string) => {
    setDeploymentId(id);
    setJobConfig(draftFrom(notebookDeployments.find((d) => d.deploymentId === id)?.defaultBatchJobConfig));
    setConfigId("");
  };

  const ready = deployment && configId && jobConfig.allocation.trim() && jobConfig.wallTimeMinutes;

  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      const body: NotebookLaunch = {
        deploymentId,
        slurmClusterConfigId: configId,
        baseWorkDir: strOrNull(baseWorkDir),
        batchJobConfig: toBatchJobConfig(jobConfig),
      };
      const session = await api.post<NotebookSession>("/api/v1/notebooks", body);
      // A launch refused once the process existed is recorded on it; the Notebooks page
      // shows why. Either way, open the session there.
      try {
        window.localStorage.setItem(NOTEBOOK_SOURCE_KEY, session.processId);
      } catch {}
      router.push(`/notebooks/?${NOTEBOOK_PROCESS_PARAM}=${encodeURIComponent(session.processId)}`);
    } catch (e) {
      setError(e instanceof ApiError ? e.describe() : errorText(e));
      setBusy(false);
    }
  };

  return (
    <div className="stack">
      <div>
        <Link href="/notebooks/" className="small muted">
          ← Notebooks
        </Link>
      </div>
      <PageHead
        title="Launch a notebook session"
        sub="Start a Jupyter Server as a batch job on a cluster. Once the job runs, it links back to Airavata and its notebooks open on the Notebooks page."
      />
      <Alert>{template.error || deployments.error || configs.error}</Alert>
      {template.data && deployments.data && notebookDeployments.length === 0 && (
        <Alert kind="warn">
          <p>
            No cluster has a deployment of the Jupyter Notebook template yet. An administrator adds one under
            Applications. Airavata stages each session&apos;s link secrets into the job&apos;s work directory as{" "}
            <code>link_config</code>, so the run section sources it and runs Linkspan, for example:
          </p>
          <pre className="run-command">{NOTEBOOK_RUN_SECTION}</pre>
        </Alert>
      )}

      <Card title="1. Where it runs">
        <div className="form-grid">
          <Field label="Cluster">
            <select value={deploymentId} onChange={(e) => chooseDeployment(e.target.value)}>
              <option value="">Select a cluster…</option>
              {notebookDeployments.map((d) => (
                <option key={d.deploymentId} value={d.deploymentId}>
                  {clusters.data?.find((c) => c.slurmClusterId === d.slurmClusterId)?.clusterName ?? d.deploymentId}
                </option>
              ))}
            </select>
          </Field>
          <Field
            label="Cluster config"
            hint={deployment && eligibleConfigs.length === 0 ? "you have no login on this cluster" : "the login the job runs as"}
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
          <Field
            label="Base work directory"
            hint={config ? `defaults to ${config.workRoot}; Jupyter opens in a directory for this session under it` : "optional"}
          >
            <input value={baseWorkDir} onChange={(e) => setBaseWorkDir(e.target.value)} placeholder={config?.workRoot} />
          </Field>
        </div>
      </Card>

      {deployment && (
        <Card title="2. Resources" actions={<span className="small muted">the session ends when its wall time runs out</span>}>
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
          {busy ? "Launching…" : "Launch notebook"}
        </button>
      </div>
    </div>
  );
}
