# Model training

Runs multi-GPU model training as ordinary `BATCH_JOB` processes of a bash runner
template. A **training run** is the user's run command. Each **attempt** at it is one
process. Retrying a failed or cancelled attempt submits a *new* process cloned from it (same
deployment, cluster config, work root, resources and command), so every attempt keeps
its own job, logs and work directory. Continuing a completed attempt does the same. Use
it for the next leg of a training that checkpoints and resumes. The owner can edit the
run's command at any time, for example to fix a failed attempt's script before retrying
it. The edit applies from the next attempt on. This differs from `POST /processes/{id}/retry`,
which re-runs the failed workflow of the same process.

## Setup

Migration `0022_training_runs.sql` (or `training.SeedTemplate` under AutoMigrate) seeds
the **Bash Runner** template, `8f0c6a8e-6b0e-4c55-9a43-7e2d1c0b7a11`. It has one
required `STRING` input, `run_command`. To use a different template, set
`AIRAVATA_TRAINING_TEMPLATE_ID`. That template must declare a `run_command` input.

Deploy the template on each GPU cluster (Applications → Deployments) with this run
section. An administrator makes the deployment public so that everyone can use it; one you
create yourself is private to you:

```
{{ inputs.run_command[0] }}
```

The deployment's default resources become the starting values on the submit form.

## API

| Route | |
|---|---|
| `GET /api/v1/training-runs/template` | the template training deployments must be of |
| `GET /api/v1/training-runs/me` | the caller's runs, newest first |
| `POST /api/v1/training-runs` | create a run and submit and launch attempt 1 |
| `GET /api/v1/training-runs/{id}` | a run with its attempts (owner or `process:manage_any`); each attempt carries the `runCommand` it was submitted with |
| `PATCH /api/v1/training-runs/{id}` | `{"runCommand": "...", "onTimeLimit": "RESUBMIT"}`, either field optional; owner only. A new command applies from the next retry or continue; attempts already submitted keep theirs |
| `POST /api/v1/training-runs/{id}/retry` | submit attempt n+1; owner only, latest attempt must be `FAILED` or `CANCELLED` |
| `POST /api/v1/training-runs/{id}/continue` | submit attempt n+1; owner only, latest attempt must be `COMPLETED` |

Retry and continue clone the latest attempt. An optional body changes what is cloned.
Each field is optional, and a field that is left out or `null` keeps the previous value:

```json
{
  "slurmClusterConfigId": "...",
  "baseWorkDir": "/scratch/jdoe/runs",
  "batchJobConfig": { "wallTimeMinutes": 240, "allocation": "...", "nodes": 1, "gpusPerNode": 8 },
  "runCommand": "..."
}
```

A blank `baseWorkDir` falls back to the cluster config's work root. `batchJobConfig`
replaces all the resources. A changed `runCommand` also becomes the run's command. In the
dashboard, **Retry** and **Continue** ask whether to run with the same configuration or
open a form to change it.
| `POST /api/v1/training-runs/{id}/cancel` | cancel the latest attempt's process (stops its workflows and `scancel`s its job); owner only, refused once it is `COMPLETED` or `CANCELLED` |
| `GET /api/v1/training-runs/{id}/logs/{stdout\|stderr}` | a chunk of an attempt's `stdout.txt` / `stderr.txt`, read from its working directory over SSH; `?attempt=n` (latest by default), `?offset=` (the tail without it), `?limit=` bytes (64 KiB default, 1 MiB max). Follow a running job by reading from `nextOffset` while `live` is true. Owner or `process:manage_any`; `409` before the attempt has a job |
| `GET /api/v1/training-runs/{id}/logs/{stdout\|stderr}/download` | the whole file, streamed as a `text/plain` attachment |
| `GET /api/v1/training-runs/{id}/gpu-metrics[?attempt=n]` | DCGM readings per GPU while the job runs |

## Time limit preset

Each run has an `onTimeLimit` preset, set with `POST` (default `NONE`) or `PATCH`:

- `NONE`: an attempt whose job reaches its wall time ends there. The owner retries or
  continues it.
- `RESUBMIT`: the server submits the next attempt, cloned from the timed-out one as a
  plain retry or continue would be. Use it for a training that checkpoints and resumes.

The service subscribes to the process event bus (`ProcessCompleted` and
`ProcessFailed`). When a run's latest attempt ends, the preset is `RESUBMIT`, the process
was not cancelled, and its batch job statuses include `TIME_LIMIT`, the next attempt is
submitted as the run's owner. A repeated event finds the attempt already superseded and
does nothing. Each resubmitted attempt has the same wall time, so a run that never
finishes inside it keeps resubmitting until the owner sets the preset back to `NONE` or
cancels the latest attempt.

If an attempt fails to launch, it is recorded as `FAILED` with the error as its log, so
the run can be retried.

## GPU telemetry

`MetricsSource` supplies the per-GPU readings. Each field is named for the DCGM field it
carries (`DCGM_FI_DEV_GPU_UTIL`, `DCGM_FI_DEV_FB_USED`, `DCGM_FI_PROF_PIPE_TENSOR_ACTIVE`,
…). For now, `internal/app` wires in `MockMetrics`. It returns simulated readings that
depend only on the process, the GPU and the time, for the node × GPU topology the
attempt requested. The dashboard labels these readings "Simulated data". To use real
telemetry, replace it with a source that reads dcgm-exporter from the job's nodes. The
API and the dashboard stay the same.
