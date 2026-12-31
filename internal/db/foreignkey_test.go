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

package db_test

import (
	"fmt"
	"testing"
)

// TestForeignKeyDirections pins down which table owns each foreign key.
//
// This is not a formality. GORM decides between "belongs to" and "has one" by
// guessing from field names, and when the guess goes the wrong way it silently emits
// the constraint on the *parent* table pointing at the child — a schema that migrates
// cleanly and then rejects every insert into the parent. Naming a foreign key field
// by GORM's own convention (Cluster + ID) while also spelling out `foreignKey:` in
// the tag is enough to trigger it. These assertions catch that inversion the moment
// a tag changes.
func TestForeignKeyDirections(t *testing.T) {
	gdb := newTestDB(t)

	type fk struct {
		table, column, refTable, refColumn string
	}
	want := []fk{
		{"user_roles", "user_id", "users", "user_id"},
		{"ssh_credentials", "owner_id", "users", "user_id"},
		{"groups", "user_id", "users", "user_id"},
		{"group_members", "group_id", "groups", "group_id"},
		{"group_members", "user_id", "users", "user_id"},
		{"cluster_partitions", "cluster_id", "slurm_clusters", "slurm_cluster_id"},
		// Nothing names an SSH endpoint any more — the entity is gone. A cluster
		// carries its own headnode and data host, a storage its own host, and the
		// account reaching either belongs to a cluster config or the storage itself.
		{"slurm_cluster_configs", "slurm_cluster_id", "slurm_clusters", "slurm_cluster_id"},
		{"slurm_cluster_configs", "ssh_credential_id", "ssh_credentials", "ssh_credential_id"},
		{"slurm_cluster_configs", "user_id", "users", "user_id"},
		{"scp_data_storages", "ssh_credential_id", "ssh_credentials", "ssh_credential_id"},
		{"scp_data_storages", "user_id", "users", "user_id"},
		{"airavata_data_storage", "user_id", "users", "user_id"},
		{"data_products", "user_id", "users", "user_id"},
		// resource_sharings names its resource and its principal by (type, id) and so
		// carries no foreign key at all: a column cannot reference four resource
		// tables, nor users and groups at once. The services delete a record's shares
		// with the record, and a group's shares with the group.
		{"application_templates", "user_id", "users", "user_id"},
		{"application_template_inputs", "template_id", "application_templates", "template_id"},
		{"application_template_outputs", "template_id", "application_templates", "template_id"},
		{"batch_application_deployments", "user_id", "users", "user_id"},
		{"batch_application_deployments", "cluster_id", "slurm_clusters", "slurm_cluster_id"},
		{"batch_application_deployments", "template_id", "application_templates", "template_id"},
		{"batch_application_deployments", "default_batch_job_config_id", "batch_job_configs", "batch_job_config_id"},
		{"processes", "user_id", "users", "user_id"},
		{"batch_processes", "parent_process_id", "processes", "process_id"},
		{"batch_processes", "deployment_id", "batch_application_deployments", "deployment_id"},
		{"batch_processes", "slurm_cluster_config_id", "slurm_cluster_configs", "slurm_cluster_config_id"},
		{"batch_processes", "batch_job_config_id", "batch_job_configs", "batch_job_config_id"},
		{"process_statuses", "process_id", "processes", "process_id"},
		{"process_workflows", "process_id", "processes", "process_id"},
		{"process_template_input_mappings", "batch_process_id", "batch_processes", "batch_process_id"},
		{"process_template_input_mappings", "template_input_id", "application_template_inputs", "input_id"},
		{"process_template_output_mappings", "batch_process_id", "batch_processes", "batch_process_id"},
		{"process_template_output_mappings", "template_output_id", "application_template_outputs", "output_id"},
		// The tasks name their process through a real foreign key, so a task cannot
		// outlive the run it belongs to.
		{"data_staging_tasks", "process_id", "processes", "process_id"},
		{"job_submission_tasks", "process_id", "processes", "process_id"},
		{"job_monitoring_tasks", "process_id", "processes", "process_id"},
		{"interactive_command_tasks", "process_id", "processes", "process_id"},
		// Workflow mappings name the inputs and outputs of an application template by
		// name, not by key, since the application repository replaces those rows on
		// every edit; everything inside a workflow is keyed.
		{"workflow_templates", "user_id", "users", "user_id"},
		{"workflow_template_inputs", "workflow_template_id", "workflow_templates", "workflow_template_id"},
		{"workflow_template_outputs", "workflow_template_id", "workflow_templates", "workflow_template_id"},
		{"workflow_template_steps", "workflow_template_id", "workflow_templates", "workflow_template_id"},
		{"workflow_template_steps", "application_template_id", "application_templates", "template_id"},
		{"workflow_upstream_input_mappings", "workflow_step_id", "workflow_template_steps", "workflow_step_id"},
		{"workflow_upstream_input_mappings", "upstream_step_id", "workflow_template_steps", "workflow_step_id"},
		{"workflow_constant_input_mappings", "workflow_step_id", "workflow_template_steps", "workflow_step_id"},
		{"workflow_input_mappings", "workflow_step_id", "workflow_template_steps", "workflow_step_id"},
		{"workflow_input_mappings", "workflow_input_id", "workflow_template_inputs", "workflow_input_id"},
		{"workflow_output_mappings", "workflow_step_id", "workflow_template_steps", "workflow_step_id"},
		{"workflow_output_mappings", "workflow_output_id", "workflow_template_outputs", "workflow_output_id"},
		{"workflow_runs", "workflow_template_id", "workflow_templates", "workflow_template_id"},
		{"workflow_runs", "user_id", "users", "user_id"},
		{"workflow_run_inputs", "workflow_run_id", "workflow_runs", "workflow_run_id"},
		{"workflow_run_inputs", "workflow_input_id", "workflow_template_inputs", "workflow_input_id"},
		{"workflow_step_runs", "workflow_run_id", "workflow_runs", "workflow_run_id"},
		{"workflow_step_runs", "workflow_step_id", "workflow_template_steps", "workflow_step_id"},
		{"workflow_step_runs", "process_id", "processes", "process_id"},
		{"workflow_run_audits", "workflow_run_id", "workflow_runs", "workflow_run_id"},
		{"workflow_run_audits", "workflow_step_run_id", "workflow_step_runs", "workflow_step_run_id"},
		// processes.last_status_id and last_workflow_id deliberately have none: a
		// constraint in that direction would make the two tables mutually dependent,
		// which PostgreSQL cannot create. See Process.LastStatusID.
	}

	// Collect what the schema actually declares.
	got := map[fk]bool{}
	tables := map[string]bool{}
	for _, w := range want {
		tables[w.table] = true
		tables[w.refTable] = true
	}
	for table := range tables {
		rows, err := gdb.Raw(fmt.Sprintf("PRAGMA foreign_key_list(%q)", table)).Rows()
		if err != nil {
			t.Fatalf("read foreign keys of %s: %v", table, err)
		}
		for rows.Next() {
			var (
				id, seq                   int
				refTable, from, to        string
				onUpdate, onDelete, match string
			)
			if err := rows.Scan(&id, &seq, &refTable, &from, &to, &onUpdate, &onDelete, &match); err != nil {
				rows.Close()
				t.Fatalf("scan foreign key of %s: %v", table, err)
			}
			got[fk{table, from, refTable, to}] = true
		}
		rows.Close()
	}

	for _, w := range want {
		if !got[w] {
			t.Errorf("missing foreign key %s.%s -> %s.%s", w.table, w.column, w.refTable, w.refColumn)
		}
		delete(got, w)
	}
	for extra := range got {
		t.Errorf("unexpected foreign key %s.%s -> %s.%s (likely an inverted belongs-to)",
			extra.table, extra.column, extra.refTable, extra.refColumn)
	}
}
