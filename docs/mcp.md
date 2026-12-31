# airavata-mcp

`airavata-mcp` is a [Model Context Protocol](https://modelcontextprotocol.io) server that lets an AI assistant
(Claude, VS Code Copilot, Cursor, ...) use Airavata on your behalf: find clusters and applications, turn an
sbatch script into an Airavata application, plan and launch runs, and explain failures. It is a thin client of
the REST API in [api.md](api.md): it never touches the database, and it can do only what your own account can.

It speaks MCP 2026-07-28 and stays compatible with 2025-11-25 clients. This is Part A of
`airavata-mcp-server-plan.md`: everything here works against today's `airavata-server`.

## Install and sign in

```bash
go build -o bin/airavata-mcp ./cmd/airavata-mcp
export AIRAVATA_MCP_API_URL=https://airavata.example.edu
claude mcp remove airavata -s local
claude mcp add airavata -e AIRAVATA_MCP_API_URL=http://localhost:9095 \
  -- /Users/dwannipu/code/airavata/bin/airavata-mcp --allow-write

bin/airavata-mcp login --device   # prints a link and a code to approve in any browser
```

Sign-in goes through `airavata-server`, which holds the CILogon client secret, so you need only the server's URL.
The server must have `CILOGON_CLIENT_ID` and `CILOGON_CLIENT_SECRET` set, and its CILogon client must be allowed to
use the device flow. The URL must be `https` unless the server is on your own machine.

To sign in with CILogon directly instead, set `AIRAVATA_MCP_OAUTH_CLIENT_ID` to a **public** client registered for
`airavata-mcp`. `login` then opens a browser (PKCE and a loopback redirect), and `login --device` uses the device
flow. Do not set it to the server's own client id: that client needs a secret, and CILogon answers
`unauthorized_client`. Set the same value when you sign in and when you run the server.

The access and refresh tokens are stored in the OS keychain and refreshed automatically. `airavata-mcp logout`
removes them. For CI, automated runs, or background agents you can set `AIRAVATA_MCP_TOKEN` instead (supporting both
personal CILogon tokens and Airavata service account tokens prefixed with `airavata_sa_`); it is never a flag, so
it never shows up in a process listing, and it cannot be refreshed. Service account tokens are validated directly
against `airavata-server` and run with `USER` authority. Airavata's bootstrap root token is refused.

## Connect a client

Claude Code:

```bash
claude mcp add airavata -e AIRAVATA_MCP_API_URL=https://airavata.example.edu -- /path/to/airavata-mcp --allow-write
```

Any client that launches stdio servers takes the same command and environment variables.

## Configuration

Every flag has an environment variable; a flag wins over its variable.

| Flag | Environment variable | Default | |
|---|---|---|---|
| `--api-url` | `AIRAVATA_MCP_API_URL` | `http://localhost:9095` | `airavata-server` base URL |
| (none) | `AIRAVATA_MCP_TOKEN` | | Overrides the keychain token (supports CILogon and service account tokens) |
| `--oauth-issuer` | `AIRAVATA_MCP_OAUTH_ISSUER` | `https://cilogon.org` | OpenID Connect issuer used by `login` |
| `--oauth-client-id` | `AIRAVATA_MCP_OAUTH_CLIENT_ID` | | Public client id for signing in with CILogon directly. Empty signs in through `airavata-server` |
| `--allow-write` / `--read-only` | `AIRAVATA_MCP_ALLOW_WRITE` | read-only | Write tools are not even listed without it |
| `--toolsets` | `AIRAVATA_MCP_TOOLSETS` | `compute,applications,data,processes` | `sharing` is opt-in |
| `--lockdown` | `AIRAVATA_MCP_LOCKDOWN` | off | Hide descriptions written by anyone outside you and your groups |
| `--admin` | `AIRAVATA_MCP_ADMIN` | off | stdio only; adds the `admin` toolset. airavata-server still requires an ADMIN account |
| `--policy` | `AIRAVATA_MCP_POLICY` | `<user config dir>/airavata-mcp/policy.yaml` | See below |
| `--transport` | `AIRAVATA_MCP_TRANSPORT` | `stdio` | `http` serves stateless Streamable HTTP on a loopback address, for testing |
| `--http-addr` | `AIRAVATA_MCP_HTTP_ADDR` | `127.0.0.1:8095` | Must be a loopback address |
| `--unsafe-skip-confirmation` | `AIRAVATA_MCP_UNSAFE_SKIP_CONFIRMATION` | off | Runs writes without the confirmation form; see [Clients that cannot show confirmations](#clients-that-cannot-show-confirmations) |

### Policy file

The policy file can only add restrictions. Entries are exact tool names. Unknown keys are rejected.

```yaml
deny:            # never listed, even with --allow-write
  - share_resource
confirm:         # also confirm these read-only tools
  - list_data_products
limits:          # checked before a launch confirmation is shown
  max_walltime_minutes: 2880
  max_core_hours_per_launch: 5000
  max_gpu_hours_per_launch: 64
```

Core-hours and GPU-hours are what a run requests (walltime × cores or GPUs), not what an allocation is charged.

## Confirmations

Every tool that changes anything asks you to confirm in your client before it runs, through MCP elicitation.
The form says exactly what will happen; for a launch you can lower or raise the walltime there, and the new
value is checked again. If your client does not support elicitation, write tools refuse rather than run
unconfirmed. Plans (`plan_run`, `draft_application`, `convert_sbatch_script`) return single-use handles that
expire after 24 hours and are bound to your account, so a confirmed launch can never run twice.

Declining a form and dismissing it are reported differently, as the MCP spec distinguishes them. A decline
tells the assistant not to work around your decision. A dismissal (`cancel`) does nothing and leaves the handle
usable, so you can be asked again.

### Clients that cannot show confirmations

Some clients declare elicitation support but answer every form with `decline` without showing it. As of
Claude Code 2.1.309 this includes the Code tab of the Claude desktop app and the VS Code extension
([anthropics/claude-code#98256](https://github.com/anthropics/claude-code/issues/98256),
[#105334](https://github.com/anthropics/claude-code/issues/105334)); Claude Code in a terminal shows the form.
The server cannot tell such an answer from your own decline, so every write fails as "declined".

Use a client that shows the form. If you cannot, and accept the risk, start the server with
`--unsafe-skip-confirmation`. Writes then run without the form, and the only check left is the client's own prompt
to allow each tool call. The deny list, local caps, single-use handles and audit log still apply, and the audit
line records `"confirmation":"skipped"`. What you lose:

- The client's prompt shows the tool name and arguments, not the form's description; for `launch_process` that
  is only a handle, so read the plan the assistant shows you before allowing it.
- You cannot edit the walltime at launch; plan again with different resources instead.
- A tool you set to "always allow", or any tool in a mode that skips prompts, runs with no confirmation at all.

`--unsafe-skip-confirmation` cannot be combined with a policy file `confirm` list, which needs elicitation.

Every write is logged to stderr as one JSON line (principal, tool, a hash of the arguments, the confirmation
result and the ids created). Arguments themselves are never logged.

## Tools

| Toolset | Tools |
|---|---|
| compute | `list_clusters`, `get_cluster`, `list_cluster_configs`, `list_ssh_credentials`, `list_ssh_auth_prompts`, `recommend_partition`, `register_cluster_config` (write) |
| applications | `list_applications`, `get_application`, `convert_sbatch_script`, `draft_application`, `register_application` (write), `update_deployment` (write) |
| data | `list_data_storages`, `list_data_products`, `read_data_product`, `register_dataset` (write), `download_data_product` (write) |
| processes | `plan_run`, `launch_process` (write), `get_process_status`, `diagnose_process`, `cancel_process` (write), `plan_notebook`, `launch_notebook` (write), `get_notebook_session` |
| sharing | `list_shares`, `share_resource` (write), `revoke_share` (write) |
| admin | `register_cluster`, `update_partition`, `set_application_visibility` (all writes) |

Resources: `airavata://clusters/{clusterId}`, `airavata://applications/{templateId}`,
`airavata://processes/{processId}` (subscribe for updates), `airavata://data-products/{dataProductId}`,
`airavata://docs/api`, `airavata://docs/sharing`. Prompts: `onboard`, `bring_my_slurm_script`,
`run_experiment`, `why_did_my_job_fail`.

## Registering your own applications

Give the assistant an sbatch script, or describe a program, and it drafts an application with `convert_sbatch_script`
or `draft_application`. `register_application` then creates it once you confirm. You do not need an administrator:
the application is yours, and [private](api.md#who-can-see-and-change-an-application) until an administrator makes it
public with `set_application_visibility`. Change its run section or default resources later with `update_deployment`.

## Notebook sessions

Ask for a Jupyter notebook on a cluster and the assistant plans it with `plan_notebook`, launches it with
`launch_notebook` once you confirm, and checks it with `get_notebook_session`. You then open it in the dashboard at the
address it gives you. The walltime is how long the session stays open; to stop it early, ask the assistant
(`cancel_process`) or use the dashboard's Notebooks page. Save your work first.

An administrator must have [deployed the notebook template](notebooks.md#deploying-the-template) on the cluster.
`airavata-server` issues the session's link secrets, and the Jupyter token is never shown to the assistant. `plan_run`
refuses the notebook application, because an ordinary run has no link secrets.

## Run outputs

`plan_run` tracks an application's `FILE` and `DIRECTORY` outputs in place unless you name a data product for them:
launching registers each one as a data product where the job writes it, and nothing is copied. If the job does not
write an output, its data product is removed. Declare `stdout.txt` and `stderr.txt` as `FILE` outputs to have a run's
logs registered this way.

## Reading and downloading data

`read_data_product` shows the assistant a text file, such as a run's `stdout.txt`: up to 32 KiB from its start or its
end. With `--lockdown` it refuses files owned by anyone outside you and your groups.

`download_data_product` saves a data product on the computer `airavata-mcp` runs on, once you confirm the path. A
directory is saved as a zip archive. It never overwrites a file, and a download that fails part way is removed.

Both refuse a notebook session's `link_config`, which holds its Jupyter token.

## Interactive SSH logins

If a cluster login uses a fully interactive credential, runs wait until you answer its prompts (password, OTP,
Duo). Answer them in a terminal, never in the conversation:

```bash
airavata-mcp ssh-auth
```

It shows each pending login and reads secret answers without echo.

## Not available yet

These need changes to `airavata-server` (Part B of the plan): listing
your earlier runs, reading job logs, keeping sbatch options the
API has no field for, workflows (predefined recipes such as sweeps and chains, which job arrays and dependency
chains will map to, and Nextflow pipelines), searching data by metadata, and browsing a storage.
