# Notebooks on a cluster

The dashboard's **Notebooks** page runs Python in the browser on Pyodide by default. It can also run notebooks on a cluster: on the Jupyter Server that a running process's job starts, with the job's files in the file browser and its kernels running on the compute node.

The job reaches Airavata the way a [CyberShuttle](https://github.com/cyber-shuttle/cs-plane) session reaches cs-plane. The job runs [Linkspan](https://github.com/cyber-shuttle/linkspan), which dials **out** to Airavata over one WebSocket, the *link*, and Airavata reaches the job's Jupyter Server through it. The compute node opens no inbound port, and nothing runs on the login node besides the usual `sbatch`.

```
browser ──HTTPS──▶ Airavata ──link (WebSocket, yamux)──▶ Linkspan ──loopback──▶ Jupyter Server
                   /api/v1/processes/{id}/jupyter/      dialled from the job        on the compute node
```

## Launching a session

On the Notebooks page, **Launch on a cluster** starts a *notebook session*: a `BATCH_JOB` process of a deployment of the **Jupyter Notebook** template. Choose the cluster, the cluster config the job runs as, an optional base work directory, and the resources. The job lasts as long as its Jupyter Server, or until its walltime, so the walltime is how long the session can stay open.

The template has one required `FILE` input, `link_config`. You don't fill it in; Airavata does, at launch:

1. It registers a data product on your Airavata storage, creating the storage if you don't have one yet.
2. It creates the process, with `link_config` pointing at that data product.
3. It issues the process a fresh link token and Jupyter token, and picks two loopback ports from the process id.
4. It writes them into the data product as shell exports, readable only by the server's account.
5. It launches the process. Input staging copies the file into the job's work directory as `link_config`, mode `0600`, so only the cluster account can read it.

The tokens never appear in the job script, which Airavata logs and stores on the job submission task.

| Variable in `link_config` | Contents |
|---|---|
| `CS_LINK_URL` | The link URL, `wss://<public URL>/api/v1/processes/<process id>/link`, built by Airavata for this process |
| `LINKSPAN_LINK_TOKEN` | The link token, which Linkspan reads from the environment |
| `CS_CONTROL_PORT` | The loopback port for Linkspan's own API |
| `CS_JUPYTER_PORT` | The loopback port for the Jupyter Server |
| `JUPYTER_TOKEN` | The Jupyter token, which Linkspan passes to the Jupyter Server it starts |

Each launch is a new process with new tokens and its own work directory.

Compute nodes must be able to reach Airavata at `AIRAVATA_PUBLIC_URL` (see [INSTALL.md](https://github.com/apache/airavata/blob/master/INSTALL.md#server)). Use `https://` in production, so the link is `wss://`.

An AI assistant can launch a session too, through [airavata-mcp](mcp.md#notebook-sessions). You still open it in the dashboard.

## Deploying the template

Migration `0024_notebook_template.sql` (or AutoMigrate) seeds the Jupyter Notebook template, `3c1f7e52-9a4d-4f0b-8e2a-6d5b1c9f0a21`. To use a different template, set `AIRAVATA_NOTEBOOK_TEMPLATE_ID`; it must declare a `FILE` input named `link_config`.

The template also declares `FILE` outputs `stdout.txt` and `stderr.txt`, which migration `0031_notebook_std_streams.sql` adds. The job writes its stdout and stderr to these files in its work directory. Each session tracks both in place, so its process lists them as data products. When a session's Jupyter Server fails to start, open `stderr.txt` to see why. A replacement template that declares outputs with the same names gets them too.

Deploy the template on each cluster (Applications → Deployments). An administrator makes the deployment public so that everyone can use it; a deployment you create yourself is private to you. The run section sources `./link_config`, makes sure Linkspan is installed, writes a Linkspan workflow that starts a Jupyter Server on `CS_JUPYTER_PORT`, and runs Linkspan with the link transport:

```jinja
. ./link_config || exit 1

# Install Linkspan into ~/.cybershuttle/bin unless a version with the link transport (0.22.0+) is there.
LINKSPAN="$HOME/.cybershuttle/bin/linkspan"
case "$(uname -m)" in
  x86_64)        LINKSPAN_ARCH=x86_64 ;;
  aarch64|arm64) LINKSPAN_ARCH=arm64 ;;
  *) echo "Unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac
installed="$("$LINKSPAN" --version 2>/dev/null | head -n1)"
if [ -z "$installed" ] || [ "$(printf '%s\n%s\n' 0.22.0 "$installed" | sort -V | head -n1)" != 0.22.0 ]; then
  echo "Installing Linkspan (found: ${installed:-none})"
  mkdir -p "$HOME/.cybershuttle/bin"
  tmp="$(mktemp -d)" || exit 1
  curl -fsSL "https://github.com/cyber-shuttle/linkspan/releases/latest/download/linkspan_Linux_${LINKSPAN_ARCH}.tar.gz" \
    | tar -xz -C "$tmp" linkspan || { echo "Linkspan download failed" >&2; exit 1; }
  chmod 755 "$tmp/linkspan" && mv -f "$tmp/linkspan" "$LINKSPAN"
  rm -rf "$tmp"
fi
"$LINKSPAN" --version

cat > workflow.yaml <<EOF
tasks:
  - on: start
    steps:
      - name: Jupyter
        action: jupyter.sessions.start
        params:
          root_dir: {{ work_dir }}
          addr: 127.0.0.1:${CS_JUPYTER_PORT}
EOF

"$LINKSPAN" --port "$CS_CONTROL_PORT" --workflow workflow.yaml \
  --tunnel-enable --tunnel-mode=link --tunnel-link-args="--url $CS_LINK_URL"
```

The link transport needs Linkspan 0.22.0 or newer (see [Linkspan's README](https://github.com/cyber-shuttle/linkspan#installation)). The first Jupyter Server on an account builds a Python environment under `~/.cybershuttle`. That takes a few minutes and needs outbound access to `astral.sh`, `github.com` and `pypi.org`.

`root_dir` decides which folder the file browser opens. `{{ work_dir }}` is the session's work directory; any absolute path the account can read also works.

## Opening it

After a launch, the Notebooks page opens the new session. It shows the process's status and a **Stop session** button, which cancels the process and its job. It waits for the job's Linkspan to link, then opens the job's Jupyter Server. The file browser shows the job's files, and notebooks run on a `python3` kernel on the compute node. If the job fails or ends, the page says why instead of waiting.

**Run notebooks** also lists your processes that are submitted or running, so you can switch back to a session later. The kernel is shut down when you leave the page or choose another source. Choosing **In this browser** goes back to Pyodide and the notebooks kept in the browser.

If Airavata restarts, or the link drops, Linkspan redials on its own and the page picks the server up again.

## API

| Route | Authentication | Purpose |
|---|---|---|
| `GET /api/v1/notebooks/template` | Bearer token | `{templateId}`: the template notebook deployments must be of |
| `POST /api/v1/notebooks` | Bearer token | Launch a session: `{deploymentId, slurmClusterConfigId, baseWorkDir, batchJobConfig}`. Answers `202` with `{processId, status, statusLog}`. A launch refused after the process was created still answers `202`, with the process `FAILED` and the reason in `statusLog`. |
| `GET /api/v1/processes/{processId}/link` | The link token, as the WebSocket subprotocol `link.<token>` | Linkspan's link. Airavata selects the subprotocol `cybershuttle.v1`. |
| `GET /api/v1/processes/{processId}/jupyter-server` | Bearer token of the process owner | `{processId, linked, baseUrl, token}`: where to reach the Jupyter Server and its token |
| `/api/v1/processes/{processId}/jupyter/…` | The Jupyter token, as `Authorization: token <token>` or `?token=` | Proxy to the job's Jupyter Server, including kernel WebSockets. `502` while the job is not linked. |

Only the owner of a process can read its Jupyter token, because the token runs code as the owner's cluster account. The proxy compares the token before forwarding, and the Jupyter Server checks it again. Airavata's bearer tokens are never sent to the job. Other users on a shared node can reach the job's loopback ports, but they still need the Jupyter token to use the server ([Linkspan's security model](https://github.com/cyber-shuttle/linkspan/blob/main/SECURITY.md#security-model)).

The link protocol is Linkspan's, as frozen in its [compatibility document](https://github.com/cyber-shuttle/linkspan/blob/main/docs/COMPATIBILITY.md): yamux runs over binary WebSocket frames, with Airavata as the yamux client. For each stream Airavata writes the target port as two big-endian bytes, and Linkspan answers `1` and carries the stream if one of its own servers listens there, or answers `0`.

