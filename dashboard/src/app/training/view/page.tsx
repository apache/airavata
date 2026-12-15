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
import { useSearchParams } from "next/navigation";
import { Suspense, useState } from "react";
import { GpuTelemetry } from "@/components/GpuTelemetry";
import { JobLogs } from "@/components/JobLogs";
import { type ResubmitAction, TrainingResubmitDialog } from "@/components/TrainingResubmit";
import { Alert, Card, ConfirmButton, formatTime, Id, PageHead, StatusBadge, Table } from "@/components/ui";
import { api, errorText } from "@/lib/api";
import { useResource } from "@/lib/hooks";
import { useSession } from "@/lib/session";
import { TIME_LIMIT_ACTIONS, type TimeLimitAction, type TrainingAttempt, type TrainingRun } from "@/lib/training";

const TERMINAL = new Set(["COMPLETED", "FAILED", "CANCELLED"]);
const POLL_MS = 5000;
// GPU telemetry is held back until jobs export real DCGM readings; until then the card
// says it is coming. Set to true to show the (simulated) charts again.
const GPU_TELEMETRY_ENABLED = false;

function duration(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${s % 60}s`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h}h ${m % 60}m`;
  return `${Math.floor(h / 24)}d ${h % 24}h`;
}

// The run's command, which its owner can edit. An edit applies from the next retry or
// continue: each attempt keeps the command it was submitted with, and when the attempt
// shown ran a different one, that is shown beside it.
function RunCommand({
  run,
  shown,
  editable,
  onSaved,
}: {
  run: TrainingRun;
  shown: TrainingAttempt;
  editable: boolean;
  onSaved: () => Promise<void>;
}) {
  const [draft, setDraft] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const save = async () => {
    if (draft === null) return;
    setSaving(true);
    setError(null);
    try {
      await api.patch(`/api/v1/training-runs/${run.trainingRunId}`, { runCommand: draft });
      await onSaved();
      setDraft(null);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setSaving(false);
    }
  };

  const ranOther = shown.runCommand != null && shown.runCommand !== run.runCommand;
  const editing = draft !== null;

  return (
    <Card
      title="Run command"
      actions={
        editable && !editing ? (
          <button className="small" onClick={() => setDraft(run.runCommand)} title="Change what the next attempt runs">
            Edit
          </button>
        ) : (
          <span className="small muted">used by the next retry or continue</span>
        )
      }
    >
      <div className="stack">
        {editing ? (
          <>
            <textarea
              className="run-command"
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              rows={12}
              spellCheck={false}
              autoCapitalize="off"
              autoCorrect="off"
              autoFocus
            />
            <p className="small muted">
              Attempts already submitted keep the command they ran. The next retry or continue submits this one.
            </p>
            <Alert>{error}</Alert>
            <div className="row">
              <button
                className="primary"
                disabled={saving || !draft.trim() || draft === run.runCommand}
                onClick={() => void save()}
              >
                {saving ? "Saving…" : "Save command"}
              </button>
              <button
                disabled={saving}
                onClick={() => {
                  setDraft(null);
                  setError(null);
                }}
              >
                Cancel
              </button>
            </div>
          </>
        ) : (
          <pre className="block run-command-view">{run.runCommand}</pre>
        )}
        {ranOther && (
          <div className="stack">
            <span className="small muted">Attempt {shown.attempt} ran:</span>
            <pre className="block run-command-view">{shown.runCommand}</pre>
          </div>
        )}
      </div>
    </Card>
  );
}

// The run's time limit preset. Its owner changes it in place; it applies to the next
// attempt whose job reaches its time limit, including the one running now.
function OnTimeLimit({ run, editable, onSaved }: { run: TrainingRun; editable: boolean; onSaved: () => Promise<void> }) {
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const label = TIME_LIMIT_ACTIONS.find((o) => o.value === run.onTimeLimit)?.label ?? run.onTimeLimit;
  if (!editable) return <>{label}</>;

  const save = async (onTimeLimit: TimeLimitAction) => {
    setSaving(true);
    setError(null);
    try {
      await api.patch(`/api/v1/training-runs/${run.trainingRunId}`, { onTimeLimit });
      await onSaved();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <select
        value={run.onTimeLimit}
        disabled={saving}
        onChange={(e) => void save(e.target.value as TimeLimitAction)}
        aria-label="When the job reaches its time limit"
      >
        {TIME_LIMIT_ACTIONS.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
      {error && (
        <div className="small" style={{ color: "var(--danger)" }}>
          {error}
        </div>
      )}
    </>
  );
}

export default function TrainingRunViewPage() {
  return (
    <Suspense fallback={<div className="muted">Loading…</div>}>
      <TrainingRunView />
    </Suspense>
  );
}

function TrainingRunView() {
  const id = useSearchParams().get("id") ?? "";
  const { me } = useSession();
  const [live, setLive] = useState(true);
  const run = useResource(
    async () => {
      const r = await api.get<TrainingRun>(`/api/v1/training-runs/${id}`);
      // An attempt stopped at its time limit under RESUBMIT is followed by the next one
      // the server submits, so keep polling to pick it up.
      const last = r.attempts[r.attempts.length - 1];
      const resubmitting = r.onTimeLimit === "RESUBMIT" && last?.schedulerStatus === "TIME_LIMIT" && r.status !== "CANCELLED";
      if (TERMINAL.has(r.status ?? "") && !resubmitting) setLive(false);
      return r;
    },
    [id],
    live ? POLL_MS : undefined,
  );
  // The attempt whose job is shown; the latest unless one was picked.
  const [picked, setPicked] = useState<number | null>(null);
  // The retry or continue being asked about: the dialog offers the previous attempt's
  // configuration or a changed one.
  const [resubmitting, setResubmitting] = useState<ResubmitAction | null>(null);
  const [error, setError] = useState<string | null>(null);

  if (!id) return <Alert>No training run id given.</Alert>;
  const r = run.data;
  const latest = r?.attempts[r.attempts.length - 1];
  const shown: TrainingAttempt | undefined = r?.attempts.find((a) => a.attempt === picked) ?? latest;
  const shownLatest = shown?.attempt === latest?.attempt;

  // Both submit the next attempt as a new process cloned from the latest, changed or not:
  // retry after a failure, continue after a completion. Once the dialog has submitted it,
  // show the new attempt.
  const resubmitted = async () => {
    setPicked(null);
    setLive(true);
    await run.reload();
  };
  const next = (latest?.attempt ?? 0) + 1;

  // Cancels the latest attempt's process: its workflows stop, its job is cancelled on
  // the cluster, and nothing new starts for it.
  const cancel = async () => {
    setError(null);
    try {
      await api.post(`/api/v1/training-runs/${id}/cancel`);
      setPicked(null);
      setLive(true);
      await run.reload();
    } catch (e) {
      setError(errorText(e));
    }
  };

  const started = shown?.startedAt;
  const ended = shown && TERMINAL.has(shown.status ?? "") ? shown.statusTimestamp : null;

  return (
    <div className="stack">
      <div>
        <Link href="/training/" className="small muted">
          ← All training runs
        </Link>
      </div>
      <PageHead
        title={r?.name ?? "Training run"}
        sub={
          <span className="row">
            <StatusBadge status={r?.status} />
            {r && (
              <span className="small muted">
                attempt {latest?.attempt ?? 0} · {r.nodes} node{r.nodes === 1 ? "" : "s"} × {r.gpusPerNode} GPU
                {r.gpusPerNode === 1 ? "" : "s"}
              </span>
            )}
            {live ? (
              <span className="small muted row live">
                <span className="dot ok pulse" /> Live
              </span>
            ) : (
              <button className="link small" onClick={() => setLive(true)} title="Poll for changes again">
                Resume live updates
              </button>
            )}
          </span>
        }
      >
        <button onClick={() => void run.reload()} disabled={run.loading} title="Refresh now">
          ↻ Refresh
        </button>
        {r?.retryable && (
          <button
            className="primary"
            title="Submit a new process, with the same configuration or a changed one"
            onClick={() => setResubmitting("retry")}
          >
            {`Retry as attempt ${next}…`}
          </button>
        )}
        {r?.continuable && (
          <button
            className="primary"
            title="Submit another process under this run, with the same configuration or a changed one"
            onClick={() => setResubmitting("continue")}
          >
            {`Continue as attempt ${next}…`}
          </button>
        )}
        {r?.cancellable && latest && (
          // While CANCELLING this asks again, which reruns a cancellation that failed.
          <ConfirmButton
            confirmText={r.status === "CANCELLING" ? "Retry cancel?" : `Cancel attempt ${latest.attempt}?`}
            onConfirm={cancel}
          >
            {r.status === "CANCELLING" ? "Cancel again" : "Cancel"}
          </ConfirmButton>
        )}
      </PageHead>
      <Alert>{run.error || error}</Alert>
      {r && resubmitting && (
        <TrainingResubmitDialog
          run={r}
          action={resubmitting}
          onClose={() => setResubmitting(null)}
          onDone={resubmitted}
        />
      )}

      {r?.retryable && latest?.status === "FAILED" && (
        <Alert>
          <strong>Attempt {latest.attempt} failed.</strong>{" "}
          {latest.statusLog ? <span className="mono">{latest.statusLog}</span> : "The job ended without a recorded reason."}{" "}
          Retrying submits a new process; this attempt&apos;s job, logs and work directory are kept.
        </Alert>
      )}

      {latest && (r?.status === "CANCELLING" || r?.status === "CANCELLED") && (
        <Alert kind="warn">
          {r.status === "CANCELLING" ? (
            <>
              <strong>Attempt {latest.attempt} is being cancelled.</strong> No new work will start for it; its job, if it
              reached the scheduler, is being cancelled there.
            </>
          ) : (
            <>
              <strong>Attempt {latest.attempt} was cancelled.</strong> Retrying submits a new process; this
              attempt&apos;s job, logs and work directory are kept.
            </>
          )}
        </Alert>
      )}

      {r?.continuable && latest && (
        <Alert kind="info">
          <strong>Attempt {latest.attempt} completed.</strong> Continue to submit attempt {next} under this run, with the
          same command, cluster and resources or changed ones. For example, a script that resumes from its latest checkpoint picks up where
          this attempt stopped. Each attempt runs in its own work directory, so point the command at a checkpoint
          path outside it.
        </Alert>
      )}

      {r && shown && (
        <>
          <section className="card summary">
            <dl className="facts">
              <div>
                <dt>Attempt</dt>
                <dd>
                  {r.attempts.length > 1 ? (
                    <select
                      value={shown.attempt}
                      onChange={(e) => setPicked(Number(e.target.value))}
                      aria-label="Attempt shown"
                    >
                      {r.attempts.map((a) => (
                        <option key={a.attempt} value={a.attempt}>
                          #{a.attempt} — {a.status ?? "?"}
                        </option>
                      ))}
                    </select>
                  ) : (
                    `#${shown.attempt}`
                  )}
                </dd>
              </div>
              <div>
                <dt>Process</dt>
                <dd>
                  <StatusBadge status={shown.status} />
                </dd>
              </div>
              <div>
                <dt>Scheduler</dt>
                <dd>
                  <StatusBadge status={shown.schedulerStatus} />
                </dd>
              </div>
              <div>
                <dt>Job ID</dt>
                <dd className="mono">{shown.jobId ?? <span className="muted">—</span>}</dd>
              </div>
              <div>
                <dt>{ended ? "Ran for" : "Running for"}</dt>
                <dd>{started ? duration((ended ?? Date.now()) - started) : <span className="muted">—</span>}</dd>
              </div>
              <div>
                <dt>On time limit</dt>
                <dd>
                  <OnTimeLimit
                    run={r}
                    editable={r.userId === me?.userId}
                    onSaved={async () => {
                      await run.reload();
                    }}
                  />
                </dd>
              </div>
              <div>
                <dt>Details</dt>
                <dd>
                  <Link href={`/processes/view/?id=${shown.processId}`}>Process tasks →</Link>
                </dd>
              </div>
            </dl>
          </section>

          {GPU_TELEMETRY_ENABLED ? (
            <Card
              title={shownLatest ? "GPU telemetry" : `GPU telemetry — attempt ${shown.attempt}`}
              actions={<span className="small muted">DCGM per GPU</span>}
            >
              <GpuTelemetry runId={id} attempt={shown.attempt} status={shown.status} />
            </Card>
          ) : (
            <Card title="GPU telemetry">
              <p className="muted">Coming soon in the next release.</p>
            </Card>
          )}

          <Card title={shownLatest ? "Job output" : `Job output — attempt ${shown.attempt}`}>
            <JobLogs key={shown.attempt} runId={id} attempt={shown.attempt} hasJob={!!shown.jobId} />
          </Card>

          <RunCommand
            run={r}
            shown={shown}
            editable={r.userId === me?.userId}
            onSaved={async () => {
              await run.reload();
            }}
          />

          <Card title="Attempts" flush>
            <Table
              rows={[...r.attempts].reverse()}
              rowKey={(a) => a.processId}
              empty="No attempts."
              columns={[
                { header: "#", cell: (a) => <span className="mono">{a.attempt}</span> },
                {
                  header: "Process",
                  cell: (a) => (
                    <Link href={`/processes/view/?id=${a.processId}`}>
                      <Id value={a.processId} />
                    </Link>
                  ),
                },
                { header: "Status", cell: (a) => <StatusBadge status={a.status} /> },
                { header: "Scheduler", cell: (a) => <StatusBadge status={a.schedulerStatus} /> },
                { header: "Job ID", cell: (a) => a.jobId ?? <span className="muted">—</span> },
                { header: "Submitted", cell: (a) => <span className="small">{formatTime(a.createdAt)}</span> },
                {
                  header: "Last log",
                  cell: (a) =>
                    a.statusLog ? (
                      <span className="small muted log-line" title={a.statusLog}>
                        {a.statusLog.length > 80 ? `${a.statusLog.slice(0, 80)}…` : a.statusLog}
                      </span>
                    ) : (
                      <span className="muted">—</span>
                    ),
                },
                {
                  header: "",
                  className: "actions",
                  cell: (a) =>
                    a.attempt !== shown.attempt && (
                      <button className="small" onClick={() => setPicked(a.attempt)}>
                        Show
                      </button>
                    ),
                },
              ]}
            />
          </Card>
        </>
      )}
    </div>
  );
}
