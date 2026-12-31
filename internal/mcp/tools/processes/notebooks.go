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
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/apache/airavata/internal/mcp/client"
	"github.com/apache/airavata/internal/mcp/confirm"
	"github.com/apache/airavata/internal/mcp/estimate"
	tk "github.com/apache/airavata/internal/mcp/tools/toolkit"
)

// NotebookKind is the proposal-handle kind for notebook sessions. It is not RunKind:
// a session launched as an ordinary run would have no link secrets.
const NotebookKind = "notebook"

// linkConfigInput is the input airavata-server fills with a session's link secrets. A
// template that declares it as a FILE can only be launched as a notebook session.
const linkConfigInput = "link_config"

func isNotebook(tmpl *client.TemplateResponse) bool {
	for _, in := range tmpl.Inputs {
		if in.InputName == linkConfigInput && in.InputType == client.TemplateInputTypeFILE {
			return true
		}
	}
	return false
}

func registerNotebooks(s *mcp.Server, d *tk.Deps) {
	tk.Read(s, d, tk.Def{Name: "plan_notebook", Title: "Plan a notebook session",
		Description: "Plan a Jupyter notebook session on a cluster: finds the notebook deployment and a cluster login config, and checks partition limits and local caps. Creates nothing. The session ends when its walltime runs out, so choose the walltime as how long the user wants it open. Returns a single-use proposal_handle for launch_notebook that expires after 24 hours. Asks the user to choose when several clusters or login configs fit."},
		func(ctx context.Context, req *mcp.CallToolRequest, in planNotebookIn) (*mcp.CallToolResult, planOut, error) {
			return planNotebook(ctx, d, req, in)
		})
	tk.Write(s, d, tk.Def{Name: "launch_notebook", Title: "Launch a notebook session",
		Description: "Launch a notebook session from a plan_notebook proposal_handle. airavata-server issues the session's link secrets itself. The user confirms cluster, partition, resources and walltime. Returns the process id and the dashboard address where the user opens the notebook; follow it with get_notebook_session. Each handle launches at most once."},
		prepareNotebook(d))
	tk.Read(s, d, tk.Def{Name: "get_notebook_session", Title: "Get notebook session status",
		Description: "Whether a notebook session is ready: its run status, whether its job has linked back to Airavata, and the dashboard address to open it. Never returns the Jupyter token. The first session on an account can take several minutes to link."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in processIn) (*mcp.CallToolResult, notebookStatusOut, error) {
			out, err := notebookStatus(ctx, d, in.ProcessID)
			if err != nil {
				return nil, notebookStatusOut{}, err
			}
			res, err := tk.Links(out, tk.Link(tk.ProcessURI(out.ProcessID), "process "+out.ProcessID))
			return res, out, err
		})
}

type planNotebookIn struct {
	DeploymentID    string           `json:"deployment_id,omitempty" jsonschema:"a specific deployment of the notebook application"`
	ClusterID       string           `json:"cluster_id,omitempty" jsonschema:"run the session on this cluster, from list_clusters"`
	ClusterConfigID string           `json:"cluster_config_id,omitempty" jsonschema:"login config from list_cluster_configs; inferred when only one fits"`
	Resources       estimate.Request `json:"resources,omitempty" jsonschema:"overrides of the deployment's default job config (walltime, nodes, cpus, memory, GPUs, allocation, partition)"`
	BaseWorkDir     string           `json:"base_work_dir,omitempty" jsonschema:"parent directory on the cluster; defaults to the config's work root"`
}

func planNotebook(ctx context.Context, d *tk.Deps, req *mcp.CallToolRequest, in planNotebookIn) (*mcp.CallToolResult, planOut, error) {
	principal, err := d.Principal(ctx)
	if err != nil {
		return nil, planOut{}, err
	}
	template, err := client.JSON[client.NotebookTemplateResponse](d.API.GetNotebookTemplateWithResponse(ctx))
	if client.IsStatus(err, 404) {
		return nil, planOut{}, errors.New("this airavata-server does not support notebook sessions; it may be an older version")
	}
	if err != nil {
		return nil, planOut{}, err
	}
	run := planRunIn{TemplateID: template.TemplateId.String(), DeploymentID: in.DeploymentID, ClusterID: in.ClusterID,
		ClusterConfigID: in.ClusterConfigID, Resources: in.Resources, BaseWorkDir: in.BaseWorkDir, notebook: true}
	dep, cfg, pending, err := resolveTargets(ctx, d, req, principal, run)
	if err != nil || pending != nil {
		return pending, planOut{}, err
	}
	if dep.TemplateId == nil || *dep.TemplateId != template.TemplateId {
		return nil, planOut{}, fmt.Errorf("deployment %s is not a notebook deployment; leave deployment_id out to find one, or use plan_run", dep.DeploymentId)
	}
	plan, err := buildPlan(ctx, d, dep, cfg, run)
	if err != nil {
		return nil, planOut{}, err
	}
	return storePlan(d, principal, NotebookKind, "launch_notebook", plan)
}

type notebookOut struct {
	ProcessID string `json:"process_id"`
	Status    string `json:"status,omitempty"`
	OpenURL   string `json:"open_url"`
	Message   string `json:"message"`
}

func prepareNotebook(d *tk.Deps) tk.Prepare[launchNotebookIn, notebookOut] {
	return func(_ context.Context, principal string, in launchNotebookIn) (*tk.Proposal[notebookOut], error) {
		payload, err := d.Store.Get(principal, NotebookKind, in.ProposalHandle)
		if err != nil {
			return nil, err
		}
		plan := *payload.(*RunPlan)
		return &tk.Proposal[notebookOut]{
			Message: "Start a notebook session, which runs until its walltime ends or it is stopped.\n" + plan.Describe(),
			Fields:  []confirm.Field{walltimeField(&plan)},
			Run: func(ctx context.Context, v confirm.Values) (notebookOut, []string, error) {
				return launchNotebook(ctx, d, principal, in.ProposalHandle, v)
			},
		}, nil
	}
}

type launchNotebookIn struct {
	ProposalHandle string `json:"proposal_handle" jsonschema:"handle from plan_notebook"`
}

func launchNotebook(ctx context.Context, d *tk.Deps, principal, handle string, v confirm.Values) (notebookOut, []string, error) {
	claim, err := d.Store.Claim(principal, NotebookKind, handle)
	if err != nil {
		return notebookOut{}, nil, err
	}
	plan := *claim.Payload.(*RunPlan)
	if err := applyWalltime(d.Policy, &plan, v); err != nil {
		claim.Release()
		return notebookOut{}, nil, err
	}
	run, err := plan.request()
	if err != nil {
		claim.Release()
		return notebookOut{}, nil, err
	}
	session, err := client.JSON[client.NotebookSessionResponse](d.API.LaunchNotebookWithResponse(ctx, client.LaunchNotebookRequest{
		DeploymentId: run.BatchProcess.DeploymentId, SlurmClusterConfigId: run.BatchProcess.SlurmClusterConfigId,
		BaseWorkDir: run.BatchProcess.BaseWorkDir, BatchJobConfig: run.BatchProcess.BatchJobConfig}))
	if err != nil {
		var refused *client.APIError
		if errors.As(err, &refused) && refused.Status < 500 {
			claim.Release()
			return notebookOut{}, nil, err
		}
		// One request creates and launches the session, so without a clear refusal it may
		// be running. The handle stays used: a retry could start a second one.
		claim.Finish()
		return notebookOut{}, nil, fmt.Errorf("the launch did not complete cleanly, and the session may have started anyway; ask the user to check the dashboard's Notebooks page before planning another: %w", err)
	}
	claim.Finish()
	id := session.ProcessId.String()
	out := notebookOut{ProcessID: id, OpenURL: notebookURL(d, id)}
	if session.Status != nil {
		out.Status = string(*session.Status)
	}
	if out.Status == string(client.ProcessStatusTypeFAILED) {
		reason := "no reason was recorded"
		if session.StatusLog != nil && *session.StatusLog != "" {
			reason = tk.Cap(*session.StatusLog).Text
		}
		return notebookOut{}, []string{id}, fmt.Errorf("notebook session %s was created but failed to launch: %s", id, reason)
	}
	out.Message = "Launched. Follow it with get_notebook_session, and give the user open_url to open it in the dashboard."
	if plan.Interactive {
		out.Message += " The login credential is fully interactive: tell the user to answer its prompts with `airavata-mcp ssh-auth` in a terminal."
	}
	return out, []string{id}, nil
}

// notebookURL is the dashboard page that opens a session, once the user is signed in there.
func notebookURL(d *tk.Deps, processID string) string {
	return strings.TrimRight(d.APIURL, "/") + "/dashboard/notebooks/?process=" + url.QueryEscape(processID)
}

type notebookStatusOut struct {
	ProcessID      string          `json:"process_id"`
	Status         string          `json:"status"`
	LatestJobState string          `json:"latest_job_state,omitempty"`
	Linked         bool            `json:"linked"`
	OpenURL        string          `json:"open_url,omitempty"`
	Message        string          `json:"message"`
	StatusMessages []*tk.Untrusted `json:"status_messages,omitempty"`
}

func notebookStatus(ctx context.Context, d *tk.Deps, processID string) (notebookStatusOut, error) {
	st, err := status(ctx, d, processID)
	if err != nil {
		return notebookStatusOut{}, err
	}
	// The answer also carries the Jupyter token, which runs code as the user's cluster
	// account. It must not reach the conversation.
	server, err := client.JSON[client.JupyterServerResponse](d.API.GetJupyterServerWithResponse(ctx, st.process.ProcessId))
	if client.IsStatus(err, 404) {
		return notebookStatusOut{}, fmt.Errorf("process %s is not a notebook session; use get_process_status", processID)
	}
	if err != nil {
		return notebookStatusOut{}, err
	}
	out := notebookStatusOut{ProcessID: st.ProcessID, Status: st.Status, LatestJobState: st.LatestJobState, StatusMessages: st.StatusMessages}
	switch client.ProcessStatusType(st.Status) {
	case client.ProcessStatusTypeCOMPLETED, client.ProcessStatusTypeFAILED, client.ProcessStatusTypeCANCELLED, client.ProcessStatusTypeCANCELLING:
		out.Message = "The session has ended. Start another with plan_notebook. If it failed, the user can open its stderr.txt from the dashboard's Processes page."
		return out, nil
	}
	out.Linked, out.OpenURL = server.Linked, notebookURL(d, st.ProcessID)
	switch {
	case out.Linked:
		out.Message = "The job is linked. Give the user open_url to open the notebook in the dashboard."
	case st.WaitingOnSSH:
		out.Message = st.WaitingHowTo
	default:
		out.Message = "Not ready yet: the job is queued, or its Jupyter Server is still starting. The dashboard page at open_url waits for it."
	}
	return out, nil
}
