# Workflows

Workflows chain application templates so that one step's output becomes a later step's
input. A **workflow template** describes the graph: which application each step runs,
and where each step input gets its value. A **workflow run** carries out a template.
Each step is a process the user created beforehand, and the run launches each one when
the steps it reads from have completed.

Status: the data model, migration, repositories, services and API exist
([model/](model/), [repository/](repository/), [service/](service/),
[controller/](controller/), `internal/db/migrations/0026_workflows.sql`). The engine does
not yet, so a run is recorded with every step `PENDING` and nothing launches it.

## API

| Route | Does |
|---|---|
| `GET /api/v1/workflow-templates` | The caller's templates, every version |
| `POST /api/v1/workflow-templates` | Create a template (or a new version: same name, new `version`) |
| `GET /api/v1/workflow-templates/{id}` | One template with its graph |
| `PUT /api/v1/workflow-templates/{id}` | Replace a template's fields and graph. `409` once it has runs |
| `DELETE /api/v1/workflow-templates/{id}` | Delete a template. `409` while it has runs |
| `GET /api/v1/workflow-runs[?workflowTemplateId=]` | The caller's runs, newest first |
| `POST /api/v1/workflow-runs` | Record a run: input values and one process per step |
| `GET /api/v1/workflow-runs/{id}` | One run with its inputs and step runs |
| `DELETE /api/v1/workflow-runs/{id}` | Delete a run, keeping its processes. `409` while `RUNNING` |
| `GET /api/v1/workflow-runs/{id}/audits` | A run's change history |

A template request names its steps, workflow inputs and workflow outputs, and its
mappings refer to them by name (`upstreamStepName`, `workflowInputName`,
`workflowOutputName`), since none has an id until the template is saved. Responses carry
both the id and the name, so a template that was read can be sent back unchanged as an
update. A run request refers to everything by id.

Templates and runs are private to their owner. `workflow:manage_any` (granted to ADMIN)
lets the holder read, edit and delete anyone's.

## Architecture

```
                          ┌─────────────────────────────────────────────┐
                          │                 users                       │
                          └───────▲─────────────────────────▲───────────┘
                                  │ RESTRICT                │ RESTRICT
┌─────────────────────────────────┴───────────┐   ┌─────────┴───────────────────────────────┐
│ TEMPLATE                                    │   │ RUN                                     │
│                                             │   │                                         │
│  workflow_templates                         │◄──┼── workflow_runs                         │
│  (owner, name, version) unique              │ R │   status, created_at                    │
│     │ CASCADE                               │   │     │ CASCADE                           │
│     ├──► workflow_template_inputs ◄─────────┼───┼─────┼──► workflow_run_inputs            │
│     │      input_name unique per template   │ R │     │      (run, input) key, value      │
│     │          ▲ CASCADE                    │   │     │                                   │
│     ├──► workflow_template_outputs          │   │     └──► workflow_step_runs ────────────┼──► processes
│     │      output_name unique per template  │   │            (run, step) unique         R │    (created by user,
│     │          ▲ CASCADE                    │   │            process_id unique            │     already configured)
│     └──► workflow_template_steps ◄──────────┼───┼────────────  status, reason,          R │
│            step_name unique per template    │ R │              launched_at, ended_at      │
│            application_template_id ─────────┼─┐ │                 ▲ CASCADE               │
│              │ CASCADE                      │ │ │  workflow_run_audits ───────────────────┤
│              ├──► workflow_upstream_input_  │ │ │    run_status | step_run_status,       │
│              │      mappings                │ │ │    reason, timestamp                    │
│              │      upstream_step_id ──► steps│ │                                         │
│              ├──► workflow_constant_input_  │ │ └─────────────────────────────────────────┘
│              │      mappings                │ │
│              ├──► workflow_input_mappings   │ │
│              │      workflow_input_id ──► inputs
│              └──► workflow_output_mappings  │ │
│                     workflow_output_id ──► outputs (unique)
└─────────────────────────────────────────────┘ │
                                                │ RESTRICT
                                                ▼
                                  application_templates
                                  inputs / outputs referenced BY NAME
                                  (step_input_name, upstream_output_name,
                                   step_output_name)

  ──►  foreign key (CASCADE unless marked R = RESTRICT)
```

### How data flows through a run

```
   WorkflowRunInput                ConstantInputMapping
   sequence = dp-001               num_models = {"value":"5"}
        │                                   │
        │ WorkflowInputMapping              │
        ├──────────────────┐                │
        ▼                  ▼                ▼
 ┌─────────────┐    ┌────────────────────────────┐    ┌──────────────┐
 │ step search │    │ step fold                  │    │ step relax   │
 │ process P1  │───►│ process P2                 │───►│ process P3   │──► WorkflowOutput
 │ out alignment    │ in alignments ← search     │    │ in structure │    "structure"
 └─────────────┘ │  │ out model                  │ │  └──────────────┘
                 │  └────────────────────────────┘ │
     UpstreamStepInputMapping          UpstreamStepInputMapping
     alignment → alignments            model → structure

 P1 completes ─► its alignment output mapping holds data product dp-123
             ─► P2's "alignments" input mapping set to {"value":"dp-123"}
             ─► P2 launched ─► … ─► P3 launched
```

### Step lifecycle

```
                 upstream all COMPLETED
   PENDING ──────────────────────────────► LAUNCHING ──► LAUNCHED ──► COMPLETED
      │          (conditional update)          │             │
      │                                        │ launch      │ ProcessFailed
      │ upstream FAILED / SKIPPED              │ error       ▼
      ▼                                        └────────► FAILED ──(process retried)──► COMPLETED
   SKIPPED

   any non-terminal state ──(run cancelled)──► CANCELLED
```

## Entities

| Entity | Table | Purpose |
|---|---|---|
| `WorkflowTemplate` | `workflow_templates` | The graph. Unique per (owner, name, version). Owns its inputs, outputs and steps |
| `WorkflowInput` | `workflow_template_inputs` | A value the user supplies when starting a run |
| `WorkflowOutput` | `workflow_template_outputs` | A result of the whole workflow |
| `WorkflowStep` | `workflow_template_steps` | One application template to run |
| `UpstreamStepInputMapping` | `workflow_upstream_input_mappings` | Feeds a step input from an earlier step's output. This is also what orders the steps |
| `ConstantInputMapping` | `workflow_constant_input_mappings` | Fixes a step input to a value written in the template |
| `WorkflowInputMapping` | `workflow_input_mappings` | Feeds a step input from a workflow input |
| `WorkflowOutputMapping` | `workflow_output_mappings` | Publishes a step output as a workflow output |
| `WorkflowRun` | `workflow_runs` | One execution of a template version |
| `WorkflowRunInput` | `workflow_run_inputs` | The value a run was given for one workflow input |
| `WorkflowStepRun` | `workflow_step_runs` | Links one step of a run to its process |
| `WorkflowRunAudit` | `workflow_run_audits` | Change history for a run and its steps |

## Key decisions

**1. Each step's process is created by the user before the run. The workflow only
launches it.** Deployment, cluster config, resources and work directory are chosen when
the process is created, as for any process. The workflow adds ordering and data passing
on top. This reuses the existing create-then-launch split, retry (which reuses the same
process), cancellation and monitoring unchanged. A step run maps one-to-one to its
process (`process_id` is unique).

**2. Application inputs and outputs are referenced by name. Everything inside a
workflow is referenced by id.** The application repository deletes and recreates a
template's inputs and outputs on every edit, so their ids change while their names stay
the same. A foreign key to them would either block every edit of an application used in
a workflow (`RESTRICT`), or silently delete the workflow's mappings (`CASCADE`). Steps,
workflow inputs and workflow outputs are owned by the workflow template and keyed with
foreign keys, so the database checks those links.

**3. Versions are separate rows.** A new version of a template is a new
`workflow_templates` row with the same owner and name and a different `version`. A run
points at one version, and a version with runs can't be deleted (`RESTRICT`). Runs
therefore keep pointing at exactly what they ran.

**4. Step-to-step data passes through data products.** An output another step reads is
registered as a data product. Its process output mapping is created as `TRACK_IN_PLACE`,
or with a destination product. When that step completes, the product id becomes the
value of the downstream step's input mapping, in the same `{"value": ...}` format every
process input mapping uses.

**5. Three input-mapping tables, one per source.** Upstream-output, constant and
workflow-input mappings each have their own table, keyed uniquely by (step, input
name). Each table can then require its own columns (`NOT NULL`) and foreign keys.

**6. One source per workflow output.** `workflow_output_mappings.workflow_output_id` is
unique, so a workflow output can't be fed by two steps.

**7. The engine reacts to process events.** It subscribes to `ProcessCompleted` and
`ProcessFailed` on the orchestration event bus. Those events carry only a process id, so
`workflow_step_runs.process_id` is indexed for the lookup.

**8. A step is claimed before it is launched.** A step moves `PENDING → LAUNCHING` with
a conditional update (`… WHERE status = 'PENDING'`) before `LaunchProcess` is called.
When two upstream steps complete at the same moment, only the handler that wins the
update launches the downstream step.

**9. Run and step statuses are stored, not computed.** The event bus is in memory and
best-effort: events can be lost on restart or delivered twice. Stored statuses let a
periodic re-check find unfinished runs and compare them with their processes.

**10. Deletion keeps history intact.**

| Deleting | Effect |
|---|---|
| Workflow template | Deletes its inputs, outputs, steps and mappings. Refused while it has runs |
| Application template | Refused while a workflow step uses it |
| Workflow run | Deletes its run inputs, step runs and audit rows. The processes are kept |
| Process | Refused while a step run names it |
| User | Refused while they own workflow templates or runs |

**11. The JSON carries ids, not nested objects.** Every association field (`Owner`,
`UpstreamStep`, `WorkflowTemplate`, `Process` and so on) is `json:"-"`. This keeps
upstream steps from being serialised again inside every mapping that names them, and
keeps user records out of responses.

## Assumptions

- **Steps are batch jobs.** Each step's process is a `BATCH_JOB`, the process type that
  has input and output mappings.
- **The process matches its step.** The process's deployment is of the step's
  application template, it is owned by the run's owner, and it has not been launched or
  cancelled.
- **Mapped inputs stay empty on the process.** Inputs fed by an upstream step are left
  unset when the process is created; the engine fills them before launch.
- **Downstream outputs are tracked.** Outputs read by a downstream step are created as
  `TRACK_IN_PLACE`, or with a destination product.
- **The engine launches as the owner.** It launches with the run owner as the principal,
  as the training extension does for time-limit resubmission.
- **Only the run launches its processes.** A process in an unfinished run is launched by
  the workflow engine, not directly through `POST /processes/{id}/launch`.
- **A failure stops dependent steps only.** A failed step skips every step that depends
  on it, directly or further down. Steps on other branches carry on.
- **Templates are private to their owner.** Sharing can be added later through the
  existing sharing system (a `ResourceTypeWorkflowTemplate`) without a schema change.

## Checks the service layer must make

The database cannot enforce these:

- Every `step_input_name`, `upstream_output_name` and `step_output_name` exists in the
  relevant application template.
- An upstream step, workflow input or workflow output belongs to the same template as
  the mapping.
- A step input is mapped in at most one of the three input-mapping tables.
- Types are compatible:
  - a workflow input has the same type as the step input it feeds;
  - an upstream output can feed the input. `FILE` feeds `FILE` or `FILE_LIST`,
    `FILE_LIST` feeds `FILE_LIST`, and `DIRECTORY` feeds `DIRECTORY`.
- Every required application input without a default is mapped.
- Upstream mappings form no cycle.
- When a run is created:
  - every step has exactly one step run;
  - each process meets the assumptions above;
  - every required workflow input has a value or a default.

## Open decisions

- **Process or template: which sets constant and workflow-input values?** Either run
  creation writes them into the process input mappings, overwriting what the process
  had, or the user sets them on each process and the template mappings only describe
  them. Writing them at run creation means a shared input is entered once.
- **Retrying a failed step.** When a failed step's process is retried and completes, do
  its skipped downstream steps return to `PENDING`?
- **Cancellation fields.** `WorkflowRunStatus` has no `CANCELLING`/`CANCELLED` yet, and
  runs have no `cancel_requested_at`.
