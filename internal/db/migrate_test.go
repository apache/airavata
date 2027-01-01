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
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/apache/airavata/internal/db"
	"github.com/apache/airavata/internal/ptr"

	applicationmodel "github.com/apache/airavata/api/application/model"
	computemodel "github.com/apache/airavata/api/compute/model"
	iammodel "github.com/apache/airavata/api/iam/model"
	processmodel "github.com/apache/airavata/api/process/model"
)

// newTestDB brings up an in-memory SQLite database with the full schema.
//
// Production runs on PostgreSQL, so this does not verify the exact DDL that dialect
// emits — internal/db/postgres_test.go does that against a real server. What it does verify is everything above the dialect: that the struct tags
// parse, that every association resolves to a real column, that the hooks fire, and
// that the ownership cascades behave as the JPA model did.
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	gdb, err := gorm.Open(sqlite.Open("file::memory:?_pragma=foreign_keys(1)"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(gdb); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return gdb
}

func TestAutoMigrateCreatesEveryTable(t *testing.T) {
	gdb := newTestDB(t)

	want := []string{
		"users", "user_roles", "service_accounts", "groups", "group_members",
		"ssh_credentials", "credentials",
		"slurm_clusters", "cluster_partitions",
		"slurm_cluster_configs",
		"scp_data_storages", "airavata_data_storage",
		"data_products", "resource_sharings",
		"virtual_data_directories", "virtual_data_files",
		"application_templates", "application_template_inputs", "application_template_outputs",
		"batch_application_deployments", "batch_job_configs",
		"processes", "batch_processes", "batch_process_statuses", "process_statuses",
		"process_template_input_mappings", "process_template_output_mappings",
		"data_staging_tasks", "job_submission_tasks", "job_monitoring_tasks",
		"interactive_command_tasks", "task_statuses", "process_workflows",
		"workflow_templates", "workflow_template_inputs", "workflow_template_outputs",
		"workflow_template_steps", "workflow_upstream_input_mappings",
		"workflow_constant_input_mappings", "workflow_input_mappings", "workflow_output_mappings",
		"workflow_runs", "workflow_run_inputs", "workflow_step_runs", "workflow_run_audits",
	}
	for _, table := range want {
		if !gdb.Migrator().HasTable(table) {
			t.Errorf("table %q was not created", table)
		}
	}
}

func TestBeforeCreateGeneratesUUID(t *testing.T) {
	gdb := newTestDB(t)

	cluster := &computemodel.SlurmCluster{ClusterName: "expanse", HeadnodeHost: "login.expanse.edu", HeadnodePort: 22}
	if err := gdb.Create(cluster).Error; err != nil {
		t.Fatalf("create cluster: %v", err)
	}
	if len(cluster.ID) != 36 {
		t.Errorf("ClusterID = %q, want a generated UUID", cluster.ID)
	}
}

// A user's id is supplied by the caller — CILogon subjects and system UUIDs both
// arrive from outside — so it must survive unchanged rather than being regenerated.
func TestUserIDIsNotGenerated(t *testing.T) {
	gdb := newTestDB(t)

	user := &iammodel.User{ID: "cilogon:12345", CreatedAt: 1_700_000_000_000}
	if err := gdb.Create(user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}

	var got iammodel.User
	if err := gdb.First(&got, "user_id = ?", "cilogon:12345").Error; err != nil {
		t.Fatalf("reload user: %v", err)
	}
	if got.ID != "cilogon:12345" {
		t.Errorf("UserID = %q, want it preserved verbatim", got.ID)
	}
}

// Roles are owned by the user: deleting the user must take its role rows with it.
func TestDeletingUserCascadesToRoles(t *testing.T) {
	gdb := newTestDB(t)

	user := &iammodel.User{
		ID:        "cilogon:99",
		CreatedAt: 1,
		Roles: []iammodel.UserRole{
			{UserID: "cilogon:99", Role: iammodel.RoleAdmin},
			{UserID: "cilogon:99", Role: iammodel.RoleUser},
		},
	}
	if err := gdb.Create(user).Error; err != nil {
		t.Fatalf("create user with roles: %v", err)
	}

	if err := gdb.Delete(&iammodel.User{}, "user_id = ?", "cilogon:99").Error; err != nil {
		t.Fatalf("delete user: %v", err)
	}

	var remaining int64
	gdb.Model(&iammodel.UserRole{}).Where("user_id = ?", "cilogon:99").Count(&remaining)
	if remaining != 0 {
		t.Errorf("%d role rows survived the user delete, want 0", remaining)
	}
}

// Memberships are owned by their group: deleting a group must take them with it,
// rather than leaving rows that grant access through a group that no longer exists.
func TestDeletingGroupCascadesToMembers(t *testing.T) {
	gdb := newTestDB(t)

	owner := &iammodel.User{ID: "cilogon:7", CreatedAt: 1}
	if err := gdb.Create(owner).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	group := &iammodel.Group{Name: ptr.To("collab"), OwnerID: &owner.ID, CreatedAt: 1}
	if err := gdb.Create(group).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}
	member := &iammodel.GroupMember{
		GroupID:           group.ID,
		UserID:            owner.ID,
		GroupRole:         iammodel.GroupRoleAdmin,
		GroupMemberStatus: iammodel.GroupMemberStatusActive,
	}
	if err := gdb.Create(member).Error; err != nil {
		t.Fatalf("create membership: %v", err)
	}

	if err := gdb.Delete(&iammodel.Group{}, "group_id = ?", group.ID).Error; err != nil {
		t.Fatalf("delete group: %v", err)
	}

	var remaining int64
	gdb.Model(&iammodel.GroupMember{}).Where("group_id = ?", group.ID).Count(&remaining)
	if remaining != 0 {
		t.Errorf("%d membership rows survived the group delete, want 0", remaining)
	}
}

// The role and status columns are plain varchars, so BeforeSave is the only thing
// keeping an unrecognised constant out of the table.
func TestGroupMemberRejectsUnknownRoleAndStatus(t *testing.T) {
	gdb := newTestDB(t)

	owner := &iammodel.User{ID: "cilogon:8", CreatedAt: 1}
	if err := gdb.Create(owner).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	group := &iammodel.Group{OwnerID: &owner.ID, CreatedAt: 1}
	if err := gdb.Create(group).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}

	bad := &iammodel.GroupMember{
		GroupID:           group.ID,
		UserID:            owner.ID,
		GroupRole:         iammodel.GroupRole("OVERLORD"),
		GroupMemberStatus: iammodel.GroupMemberStatusActive,
	}
	if err := gdb.Create(bad).Error; err == nil {
		t.Error("an unrecognised group role was accepted")
	}

	bad.GroupRole = iammodel.GroupRoleMember
	bad.GroupMemberStatus = iammodel.GroupMemberStatus("LURKING")
	if err := gdb.Create(bad).Error; err == nil {
		t.Error("an unrecognised membership status was accepted")
	}
}

// Partitions are owned by their cluster and have no meaning without it.
func TestDeletingClusterCascadesToPartitions(t *testing.T) {
	gdb := newTestDB(t)

	cluster := &computemodel.SlurmCluster{ClusterName: "anvil", HeadnodeHost: "login.anvil.edu", HeadnodePort: 22}
	if err := gdb.Create(cluster).Error; err != nil {
		t.Fatalf("create cluster: %v", err)
	}
	part := &computemodel.ClusterPartition{
		ClusterID: &cluster.ID,
		Name:      "wholenode",
		MaxNodes:  ptr.To(int32(16)),
	}
	if err := gdb.Create(part).Error; err != nil {
		t.Fatalf("create partition: %v", err)
	}

	if err := gdb.Delete(&computemodel.SlurmCluster{}, "slurm_cluster_id = ?", cluster.ID).Error; err != nil {
		t.Fatalf("delete cluster: %v", err)
	}

	var remaining int64
	gdb.Model(&computemodel.ClusterPartition{}).Where("cluster_id = ?", cluster.ID).Count(&remaining)
	if remaining != 0 {
		t.Errorf("%d partitions survived the cluster delete, want 0", remaining)
	}
}

// The foreign key points from the deployment to its config, so the database cannot
// cascade in that direction; AfterDelete has to clean up the orphan.
func TestDeletingDeploymentRemovesOwnedBatchJobConfig(t *testing.T) {
	gdb := newTestDB(t)

	tmpl := &applicationmodel.Template{TemplateName: ptr.To("gromacs")}
	if err := gdb.Create(tmpl).Error; err != nil {
		t.Fatalf("create template: %v", err)
	}
	cfg := &applicationmodel.BatchJobConfig{WallTimeMinutes: 60, Allocation: "TG-ABC123"}
	if err := gdb.Create(cfg).Error; err != nil {
		t.Fatalf("create batch job config: %v", err)
	}

	dep := &applicationmodel.BatchDeployment{
		TemplateID:              &tmpl.ID,
		SlurmRunSection:         "module load gromacs\ngmx mdrun",
		DefaultBatchJobConfigID: cfg.ID,
	}
	if err := gdb.Create(dep).Error; err != nil {
		t.Fatalf("create deployment: %v", err)
	}

	if err := gdb.Delete(dep).Error; err != nil {
		t.Fatalf("delete deployment: %v", err)
	}

	var remaining int64
	gdb.Model(&applicationmodel.BatchJobConfig{}).Where("batch_job_config_id = ?", cfg.ID).Count(&remaining)
	if remaining != 0 {
		t.Errorf("owned batch job config survived the deployment delete")
	}
}

// The Java @UniqueConstraint named a column that the naming strategy never produced,
// so duplicate input names were silently accepted. Under the normalised schema the
// constraint is live.
func TestTemplateInputNameIsUniquePerTemplate(t *testing.T) {
	gdb := newTestDB(t)

	tmpl := &applicationmodel.Template{TemplateName: ptr.To("namd")}
	if err := gdb.Create(tmpl).Error; err != nil {
		t.Fatalf("create template: %v", err)
	}

	first := &applicationmodel.TemplateInput{
		TemplateID: &tmpl.ID,
		InputName:  ptr.To("config"),
		InputType:  ptr.To(applicationmodel.TemplateInputTypeFile),
		IsRequired: true,
	}
	if err := gdb.Create(first).Error; err != nil {
		t.Fatalf("create first input: %v", err)
	}

	dup := &applicationmodel.TemplateInput{
		TemplateID: &tmpl.ID,
		InputName:  ptr.To("config"),
		InputType:  ptr.To(applicationmodel.TemplateInputTypeFile),
	}
	if err := gdb.Create(dup).Error; err == nil {
		t.Error("duplicate input name within a template was accepted, want a uniqueness error")
	}
}

// Nullable columns are pointers so that "unset" stays distinct from the zero value —
// an unset MaxNodes is not a limit of zero.
func TestNullableColumnsRoundTripAsNil(t *testing.T) {
	gdb := newTestDB(t)

	cluster := &computemodel.SlurmCluster{ClusterName: "delta", HeadnodeHost: "login.delta.edu", HeadnodePort: 22}
	if err := gdb.Create(cluster).Error; err != nil {
		t.Fatalf("create cluster: %v", err)
	}
	part := &computemodel.ClusterPartition{ClusterID: &cluster.ID, Name: "cpu"}
	if err := gdb.Create(part).Error; err != nil {
		t.Fatalf("create partition: %v", err)
	}

	var got computemodel.ClusterPartition
	if err := gdb.First(&got, "partition_id = ?", part.ID).Error; err != nil {
		t.Fatalf("reload partition: %v", err)
	}
	if got.MaxNodes != nil {
		t.Errorf("MaxNodes = %v, want nil for an undeclared limit", *got.MaxNodes)
	}
	if got.Description != nil {
		t.Errorf("Description = %q, want nil rather than an empty string", *got.Description)
	}
}

// Ownership drives authorisation on cluster configs, datasets and processes, so the
// helpers must not treat a missing owner as a match for the empty principal.
func TestOwnedByRejectsUnownedRows(t *testing.T) {
	config := &computemodel.SlurmClusterConfig{}
	if config.OwnedBy("") {
		t.Error("a cluster config with no owner reported ownership by the empty user id")
	}
	config.OwnerID = ptr.To("cilogon:1")
	if !config.OwnedBy("cilogon:1") {
		t.Error("owner was not recognised")
	}
	if config.OwnedBy("cilogon:2") {
		t.Error("a different user was reported as the owner")
	}

	proc := &processmodel.Process{}
	if proc.OwnedBy("") {
		t.Error("a process with no user reported ownership by the empty user id")
	}
}
