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

import type { BatchJobConfig, ProcessStatusType } from "./types";

// The wire types of notebook sessions (extensions/linkspan/notebook).

// The template a deployment must be of to run a notebook session.
export interface NotebookTemplate {
  templateId: string;
}

export interface NotebookLaunch {
  deploymentId: string;
  slurmClusterConfigId: string;
  baseWorkDir: string | null;
  batchJobConfig: BatchJobConfig;
}

// The process a notebook session runs as. A launch refused after the process was
// created comes back FAILED, with the reason as statusLog.
export interface NotebookSession {
  processId: string;
  status: ProcessStatusType | null;
  statusLog: string | null;
}

// The localStorage key and query parameter that name the process the Notebooks page
// opens. The launch page sets both before it navigates there.
export const NOTEBOOK_SOURCE_KEY = "airavata.notebook.source";
export const NOTEBOOK_PROCESS_PARAM = "process";

// Only carry a process ID through login, never an arbitrary return URL.
export function notebookProcessId(): string | null {
  const id = new URLSearchParams(window.location.search).get(NOTEBOOK_PROCESS_PARAM);
  return id && /^[a-zA-Z0-9_-]+$/.test(id) ? id : null;
}

export function notebookPath(id: string): string {
  return `/notebooks/?${NOTEBOOK_PROCESS_PARAM}=${encodeURIComponent(id)}`;
}

// A run section an administrator can deploy the notebook template with. It sources the
// staged link config, installs Linkspan if need be, and starts Jupyter in the work
// directory on the port Airavata proxies to.
export const NOTEBOOK_RUN_SECTION = `# The link secrets Airavata issued for this submission, staged as the link_config input.
. ./link_config || exit 1

# Install Linkspan into ~/.cybershuttle/bin unless a version with the link transport (0.22.0+) is there.
LINKSPAN="$HOME/.cybershuttle/bin/linkspan"
case "$(uname -m)" in
  x86_64)        LINKSPAN_ARCH=x86_64 ;;
  aarch64|arm64) LINKSPAN_ARCH=arm64 ;;
  *) echo "Unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac
installed="$("$LINKSPAN" --version 2>/dev/null | head -n1)"
if [ -z "$installed" ] || [ "$(printf '%s\\n%s\\n' 0.22.0 "$installed" | sort -V | head -n1)" != 0.22.0 ]; then
  echo "Installing Linkspan (found: \${installed:-none})"
  mkdir -p "$HOME/.cybershuttle/bin"
  tmp="$(mktemp -d)" || exit 1
  curl -fsSL "https://github.com/cyber-shuttle/linkspan/releases/latest/download/linkspan_Linux_\${LINKSPAN_ARCH}.tar.gz" \\
    | tar -xz -C "$tmp" linkspan || { echo "Linkspan download failed" >&2; exit 1; }
  chmod 755 "$tmp/linkspan" && mv -f "$tmp/linkspan" "$LINKSPAN"
  rm -rf "$tmp"
fi
"$LINKSPAN" --version

# Start Jupyter Server in the work directory, on the port Airavata will proxy to.
cat > workflow.yaml <<EOF
tasks:
  - on: start
    steps:
      - name: Jupyter
        action: jupyter.sessions.start
        params:
          root_dir: {{ work_dir }}
          addr: 127.0.0.1:\${CS_JUPYTER_PORT}
EOF

# Link back to Airavata.
"$LINKSPAN" --port "$CS_CONTROL_PORT" --workflow workflow.yaml \\
  --tunnel-enable --tunnel-mode=link --tunnel-link-args="--url $CS_LINK_URL"`;
