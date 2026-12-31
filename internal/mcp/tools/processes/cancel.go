/**
*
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

package processes

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/apache/airavata/internal/mcp/client"
	"github.com/apache/airavata/internal/mcp/confirm"
	tk "github.com/apache/airavata/internal/mcp/tools/toolkit"
)

func registerCancel(s *mcp.Server, d *tk.Deps) {
	tk.Write(s, d, tk.Def{Name: "cancel_process", Title: "Cancel a run or notebook session", Destructive: true, Idempotent: true,
		Description: "Cancel a run or stop a notebook session: its Slurm job is cancelled if it is queued or running, and nothing more starts for it. Cannot be undone, and unsaved work in a notebook is lost. Only the owner can cancel. The user confirms. Returns while the cancellation is still under way; follow it with get_process_status."},
		func(ctx context.Context, _ string, in cancelIn) (*tk.Proposal[cancelOut], error) {
			st, err := status(ctx, d, in.ProcessID)
			if err != nil {
				return nil, err
			}
			if st.Status == string(client.ProcessStatusTypeCOMPLETED) || st.Status == string(client.ProcessStatusTypeCANCELLED) {
				return nil, fmt.Errorf("process %s is already %s, so there is nothing to cancel", st.ProcessID, st.Status)
			}
			return &tk.Proposal[cancelOut]{
				Message: describeCancel(ctx, d, st),
				Run: func(ctx context.Context, _ confirm.Values) (cancelOut, []string, error) {
					ids := []string{st.ProcessID}
					if err := client.NoContent(d.API.CancelProcessWithResponse(ctx, st.process.ProcessId)); err != nil {
						return cancelOut{}, ids, err
					}
					return cancelOut{ProcessID: st.ProcessID,
						Message: "Cancellation requested. Follow it with get_process_status until the status is CANCELLED."}, ids, nil
				},
			}, nil
		})
}

type cancelIn struct {
	ProcessID string `json:"process_id" jsonschema:"process id of the run or notebook session, from launch_process or launch_notebook"`
}

type cancelOut struct {
	ProcessID string `json:"process_id"`
	Message   string `json:"message"`
}

// describeCancel is the confirmation text: enough for the user to recognise the run. The
// names are a help only, so a failed lookup leaves them out.
func describeCancel(ctx context.Context, d *tk.Deps, st statusOut) string {
	name, where, notebook := "", "", false
	if st.DeploymentID != "" {
		if dep, err := d.Deployment(ctx, st.DeploymentID); err == nil {
			if dep.TemplateId != nil {
				if tmpl, err := d.Template(ctx, dep.TemplateId.String()); err == nil {
					name, notebook = tk.Str(tmpl.TemplateName), isNotebook(tmpl)
				}
			}
			if dep.SlurmClusterId != nil {
				if cluster, err := d.Cluster(ctx, dep.SlurmClusterId.String()); err == nil {
					where = " on " + cluster.ClusterName
				}
			}
		}
	}
	var b strings.Builder
	if notebook {
		fmt.Fprintf(&b, "Stop notebook session %s%s.\n", st.ProcessID, where)
	} else {
		fmt.Fprintf(&b, "Cancel run %s", st.ProcessID)
		if name != "" {
			fmt.Fprintf(&b, " of %s", name)
		}
		fmt.Fprintf(&b, "%s.\n", where)
	}
	fmt.Fprintf(&b, "Status: %s", st.Status)
	if st.SlurmJobID != "" {
		fmt.Fprintf(&b, ", Slurm job %s", st.SlurmJobID)
	}
	b.WriteString(".\nIts job is cancelled if it is queued or running. This cannot be undone.")
	if notebook {
		b.WriteString(" The kernels stop, and unsaved work is lost.")
	}
	return b.String()
}
