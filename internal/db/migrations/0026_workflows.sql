-- Licensed to the Apache Software Foundation (ASF) under one
-- or more contributor license agreements. See the NOTICE file
-- distributed with this work for additional information
-- regarding copyright ownership. The ASF licenses this file
-- to you under the Apache License, Version 2.0 (the
-- "License"); you may not use this file except in compliance
-- with the License. You may obtain a copy of the License at
--
-- http://www.apache.org/licenses/LICENSE-2.0
--
-- Unless required by applicable law or agreed to in writing,
-- software distributed under the License is distributed on an
-- "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
-- KIND, either express or implied. See the License for the
-- specific language governing permissions and limitations
-- under the License.

-- Workflows (api/workflow). A workflow template chains application templates into a
-- graph of steps; its mappings feed each step input from a workflow input, a constant,
-- or an upstream step's output. Application inputs and outputs are named, not keyed:
-- the application repository replaces those rows on every edit. A workflow run pairs
-- each step with a process the user created beforehand and launches it once the steps
-- it reads from complete. A template with runs, a step a run names, and a process a run
-- names cannot be deleted (RESTRICT). The DDL is what AutoMigrate emits for the
-- workflow entities — see TestBaselineMigrationMatchesAutoMigrate.

CREATE TABLE "workflow_templates" ("workflow_template_id" varchar(36),"name" varchar(255) NOT NULL,"description" varchar(2048),"version" varchar(64) NOT NULL,"user_id" varchar(255) NOT NULL,"created_at" bigint NOT NULL,PRIMARY KEY ("workflow_template_id"),CONSTRAINT "fk_workflow_templates_owner" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_workflow_templates_owner_id" ON "workflow_templates" ("user_id");

CREATE UNIQUE INDEX IF NOT EXISTS "uk_workflow_template_version" ON "workflow_templates" ("name","version","user_id");

CREATE TABLE "workflow_template_inputs" ("workflow_input_id" varchar(36),"workflow_template_id" varchar(36) NOT NULL,"input_name" varchar(255) NOT NULL,"display_name" varchar(255),"input_description" varchar(2048),"input_type" varchar(32),"is_required" boolean NOT NULL,"default_value" text,PRIMARY KEY ("workflow_input_id"),CONSTRAINT "fk_workflow_templates_workflow_inputs" FOREIGN KEY ("workflow_template_id") REFERENCES "workflow_templates"("workflow_template_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE UNIQUE INDEX IF NOT EXISTS "uk_workflow_input_name" ON "workflow_template_inputs" ("workflow_template_id","input_name");

CREATE TABLE "workflow_template_outputs" ("workflow_output_id" varchar(36),"workflow_template_id" varchar(36) NOT NULL,"output_type" varchar(32),"output_name" varchar(255) NOT NULL,"display_name" varchar(255),"output_description" varchar(2048),PRIMARY KEY ("workflow_output_id"),CONSTRAINT "fk_workflow_templates_workflow_outputs" FOREIGN KEY ("workflow_template_id") REFERENCES "workflow_templates"("workflow_template_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE UNIQUE INDEX IF NOT EXISTS "uk_workflow_output_name" ON "workflow_template_outputs" ("workflow_template_id","output_name");

CREATE TABLE "workflow_template_steps" ("workflow_step_id" varchar(36),"workflow_template_id" varchar(36) NOT NULL,"step_name" varchar(255) NOT NULL,"step_description" varchar(2048),"application_template_id" varchar(36) NOT NULL,PRIMARY KEY ("workflow_step_id"),CONSTRAINT "fk_workflow_templates_steps" FOREIGN KEY ("workflow_template_id") REFERENCES "workflow_templates"("workflow_template_id") ON DELETE CASCADE ON UPDATE CASCADE,CONSTRAINT "fk_workflow_template_steps_application_template" FOREIGN KEY ("application_template_id") REFERENCES "application_templates"("template_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_workflow_template_steps_application_template_id" ON "workflow_template_steps" ("application_template_id");

CREATE UNIQUE INDEX IF NOT EXISTS "uk_workflow_step_name" ON "workflow_template_steps" ("workflow_template_id","step_name");

CREATE TABLE "workflow_upstream_input_mappings" ("upstream_step_input_mapping_id" varchar(36),"workflow_step_id" varchar(36) NOT NULL,"step_input_name" varchar(255) NOT NULL,"upstream_step_id" varchar(36) NOT NULL,"upstream_output_name" varchar(255) NOT NULL,PRIMARY KEY ("upstream_step_input_mapping_id"),CONSTRAINT "fk_workflow_upstream_input_mappings_upstream_step" FOREIGN KEY ("upstream_step_id") REFERENCES "workflow_template_steps"("workflow_step_id") ON DELETE CASCADE ON UPDATE CASCADE,CONSTRAINT "fk_workflow_template_steps_upstream_step_input_mappings" FOREIGN KEY ("workflow_step_id") REFERENCES "workflow_template_steps"("workflow_step_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_workflow_upstream_input_mappings_upstream_step_id" ON "workflow_upstream_input_mappings" ("upstream_step_id");

CREATE UNIQUE INDEX IF NOT EXISTS "uk_upstream_step_input" ON "workflow_upstream_input_mappings" ("workflow_step_id","step_input_name");

CREATE TABLE "workflow_constant_input_mappings" ("constant_input_mapping_id" varchar(36),"workflow_step_id" varchar(36) NOT NULL,"step_input_name" varchar(255) NOT NULL,"constant_value" text NOT NULL,PRIMARY KEY ("constant_input_mapping_id"),CONSTRAINT "fk_workflow_template_steps_constant_input_mappings" FOREIGN KEY ("workflow_step_id") REFERENCES "workflow_template_steps"("workflow_step_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE UNIQUE INDEX IF NOT EXISTS "uk_constant_step_input" ON "workflow_constant_input_mappings" ("workflow_step_id","step_input_name");

CREATE TABLE "workflow_input_mappings" ("workflow_input_mapping_id" varchar(36),"workflow_step_id" varchar(36) NOT NULL,"step_input_name" varchar(255) NOT NULL,"workflow_input_id" varchar(36) NOT NULL,PRIMARY KEY ("workflow_input_mapping_id"),CONSTRAINT "fk_workflow_input_mappings_workflow_input" FOREIGN KEY ("workflow_input_id") REFERENCES "workflow_template_inputs"("workflow_input_id") ON DELETE CASCADE ON UPDATE CASCADE,CONSTRAINT "fk_workflow_template_steps_workflow_input_mappings" FOREIGN KEY ("workflow_step_id") REFERENCES "workflow_template_steps"("workflow_step_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_workflow_input_mappings_workflow_input_id" ON "workflow_input_mappings" ("workflow_input_id");

CREATE UNIQUE INDEX IF NOT EXISTS "uk_workflow_step_input" ON "workflow_input_mappings" ("workflow_step_id","step_input_name");

CREATE TABLE "workflow_output_mappings" ("workflow_output_mapping_id" varchar(36),"workflow_step_id" varchar(36) NOT NULL,"step_output_name" varchar(255) NOT NULL,"workflow_output_id" varchar(36) NOT NULL,PRIMARY KEY ("workflow_output_mapping_id"),CONSTRAINT "fk_workflow_output_mappings_workflow_output" FOREIGN KEY ("workflow_output_id") REFERENCES "workflow_template_outputs"("workflow_output_id") ON DELETE CASCADE ON UPDATE CASCADE,CONSTRAINT "fk_workflow_template_steps_workflow_output_mappings" FOREIGN KEY ("workflow_step_id") REFERENCES "workflow_template_steps"("workflow_step_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE UNIQUE INDEX IF NOT EXISTS "idx_workflow_output_mappings_workflow_output_id" ON "workflow_output_mappings" ("workflow_output_id");

CREATE INDEX IF NOT EXISTS "idx_workflow_output_mappings_workflow_step_id" ON "workflow_output_mappings" ("workflow_step_id");

CREATE TABLE "workflow_runs" ("workflow_run_id" varchar(36),"workflow_template_id" varchar(36) NOT NULL,"status" varchar(32) NOT NULL,"user_id" varchar(255) NOT NULL,"created_at" bigint NOT NULL,PRIMARY KEY ("workflow_run_id"),CONSTRAINT "fk_workflow_runs_workflow_template" FOREIGN KEY ("workflow_template_id") REFERENCES "workflow_templates"("workflow_template_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_workflow_runs_owner" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_workflow_runs_owner_id" ON "workflow_runs" ("user_id");

CREATE INDEX IF NOT EXISTS "idx_workflow_runs_workflow_template_id" ON "workflow_runs" ("workflow_template_id");

CREATE TABLE "workflow_run_inputs" ("workflow_run_id" varchar(36),"workflow_input_id" varchar(36),"value" text NOT NULL,PRIMARY KEY ("workflow_run_id","workflow_input_id"),CONSTRAINT "fk_workflow_run_inputs_workflow_input" FOREIGN KEY ("workflow_input_id") REFERENCES "workflow_template_inputs"("workflow_input_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_workflow_runs_inputs" FOREIGN KEY ("workflow_run_id") REFERENCES "workflow_runs"("workflow_run_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_workflow_run_inputs_workflow_input_id" ON "workflow_run_inputs" ("workflow_input_id");

CREATE TABLE "workflow_step_runs" ("workflow_step_run_id" varchar(36),"workflow_run_id" varchar(36) NOT NULL,"workflow_step_id" varchar(36) NOT NULL,"process_id" varchar(36) NOT NULL,"status" varchar(32) NOT NULL,"reason" text,"launched_at" bigint,"ended_at" bigint,PRIMARY KEY ("workflow_step_run_id"),CONSTRAINT "fk_workflow_step_runs_workflow_step" FOREIGN KEY ("workflow_step_id") REFERENCES "workflow_template_steps"("workflow_step_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_workflow_step_runs_process" FOREIGN KEY ("process_id") REFERENCES "processes"("process_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_workflow_runs_step_runs" FOREIGN KEY ("workflow_run_id") REFERENCES "workflow_runs"("workflow_run_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE UNIQUE INDEX IF NOT EXISTS "idx_workflow_step_runs_process_id" ON "workflow_step_runs" ("process_id");

CREATE INDEX IF NOT EXISTS "idx_workflow_step_runs_workflow_step_id" ON "workflow_step_runs" ("workflow_step_id");

CREATE UNIQUE INDEX IF NOT EXISTS "uk_workflow_step_run" ON "workflow_step_runs" ("workflow_run_id","workflow_step_id");

CREATE TABLE "workflow_run_audits" ("workflow_run_audit_id" varchar(36),"workflow_run_id" varchar(36) NOT NULL,"workflow_step_run_id" varchar(36),"run_status" varchar(32),"step_run_status" varchar(32),"reason" text,"timestamp" bigint NOT NULL,PRIMARY KEY ("workflow_run_audit_id"),CONSTRAINT "fk_workflow_run_audits_workflow_step_run" FOREIGN KEY ("workflow_step_run_id") REFERENCES "workflow_step_runs"("workflow_step_run_id") ON DELETE CASCADE ON UPDATE CASCADE,CONSTRAINT "fk_workflow_run_audits_workflow_run" FOREIGN KEY ("workflow_run_id") REFERENCES "workflow_runs"("workflow_run_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_workflow_run_audits_workflow_step_run_id" ON "workflow_run_audits" ("workflow_step_run_id");

CREATE INDEX IF NOT EXISTS "idx_workflow_run_audits_workflow_run_id" ON "workflow_run_audits" ("workflow_run_id");

