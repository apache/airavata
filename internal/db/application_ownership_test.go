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
	"context"
	"testing"

	"gorm.io/gorm"

	"github.com/apache/airavata/internal/db"

	applicationmodel "github.com/apache/airavata/api/application/model"
)

func publicOf(t *testing.T, gdb *gorm.DB, id string) bool {
	t.Helper()
	var tmpl applicationmodel.Template
	if err := gdb.First(&tmpl, "template_id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return tmpl.Public
}

// AutoMigrate publishes the applications an older database already has, once: a template
// registered since stays private through later starts.
func TestAutoMigratePublishesExistingApplicationsOnce(t *testing.T) {
	gdb := newTestDB(t)
	if err := gdb.Create(&applicationmodel.Template{ID: "old"}).Error; err != nil {
		t.Fatal(err)
	}
	// Back to the schema before ownership.
	for _, stmt := range []string{
		"ALTER TABLE application_templates DROP COLUMN is_public",
		"ALTER TABLE batch_application_deployments DROP COLUMN is_public",
	} {
		if err := gdb.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AutoMigrate(gdb); err != nil {
		t.Fatal(err)
	}
	if !publicOf(t, gdb, "old") {
		t.Error("an existing template became private")
	}
	if err := gdb.Create(&applicationmodel.Template{ID: "new"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(gdb); err != nil {
		t.Fatal(err)
	}
	if publicOf(t, gdb, "new") {
		t.Error("a later start published a private template")
	}
}

// Migration 0032 does the same on PostgreSQL. Skips unless AIRAVATA_TEST_POSTGRES_DSN is set.
func TestOwnershipMigrationPublishesExistingApplications(t *testing.T) {
	gdb := openPostgres(t, "airavata_appowner")
	ctx := context.Background()
	all := db.Migrations()
	at := -1
	for i, m := range all {
		if m.Version == 32 {
			at = i
		}
	}
	if at < 0 {
		t.Fatal("no migration 32")
	}
	if _, err := db.NewMigrator(gdb, all[:at]).Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO application_templates (template_id) VALUES ('old')`,
		`INSERT INTO batch_job_configs (batch_job_config_id, wall_time_minutes, allocation) VALUES ('c', 1, 'a')`,
		`INSERT INTO batch_application_deployments (deployment_id, template_id, slurm_run_section, default_batch_job_config_id) VALUES ('old', 'old', 'run', 'c')`,
	} {
		if err := gdb.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.NewMigrator(gdb, all).Up(ctx); err != nil {
		t.Fatal(err)
	}
	var dep applicationmodel.BatchDeployment
	if err := gdb.First(&dep, "deployment_id = ?", "old").Error; err != nil {
		t.Fatal(err)
	}
	if !dep.Public || !publicOf(t, gdb, "old") {
		t.Error("existing applications are not public after the migration")
	}
	if err := gdb.Exec(`INSERT INTO application_templates (template_id) VALUES ('new')`).Error; err != nil {
		t.Fatal(err)
	}
	if publicOf(t, gdb, "new") {
		t.Error("a template is public by default")
	}
}
