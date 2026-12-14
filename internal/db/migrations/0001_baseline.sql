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

-- Baseline schema for PostgreSQL, recorded from a real run of AutoMigrate against a
-- PostgreSQL 17 server (see Entities() in internal/db/migrate.go). It is the schema
-- every fresh production database should start from before any versioned migration
-- runs, and it is byte-for-byte what the entity model produces rather than a
-- translation of anything.
--
-- Migration history restarts here. The previous files (0001-0007) were MariaDB DDL —
-- backquoted identifiers, inline INDEX clauses, MODIFY COLUMN, DROP FOREIGN KEY — none
-- of which PostgreSQL will parse, and their intermediate states (a text is_file, a
-- cluster_credentials table) never existed in a PostgreSQL database. A MariaDB
-- deployment carrying data cannot replay anything to get here; it needs a data
-- migration, which no DDL file can stand in for.
--
-- Re-recorded when the process vertical was reorganised around a single Process entity:
-- batch_job_processes and batch_job_process_statuses became processes, batch_processes
-- and process_statuses, the tasks traded their process_type discriminator for a real
-- foreign key, and the template input and output mappings arrived. None of those tables
-- had run outside development, so the baseline was re-recorded rather than migrated
-- forward from a shape no deployment held.
--
-- Re-recorded again, for the same reason, when the template mappings moved from the
-- process to its batch section: process_template_input_mappings.process_id and its
-- output counterpart became batch_process_id, pointing at batch_processes rather than
-- processes. That reached development as a 0002 migration first and was folded back in
-- here — still development-only, so there was nothing for a second file to migrate.
-- batch_processes.submission_credential_id, the binding a run submits under, was folded
-- in the same way.
--
-- Re-recorded a third time when the compute vertical split a cluster in two. The
-- clusters table described a machine and an identity at once — it carried an
-- ssh_endpoint_id, an scp_data_storage_id and a slurm_home — so registering one meant
-- putting somebody's access into an admin-owned catalogue, and a second person on the
-- same machine needed a second cluster. It is now slurm_clusters, describing the
-- machine alone: the head node jobs are submitted through and an optional data host
-- beside it. How a particular person logs in — the account, the key, the work root —
-- is slurm_cluster_configs, owned by whoever registered it and reached by everyone else
-- through slurm_cluster_config_user_sharings and slurm_cluster_config_group_sharings.
--
-- The three files that had accumulated on top of the previous baseline (0002, 0003,
-- 0004) are folded in here and deleted rather than kept alongside it. That is the same
-- judgement as the two re-recordings above and rests on the same fact: nothing in this
-- schema has run outside development. A database that did apply 0001-0004 cannot be
-- brought forward by this file — its schema_migrations already records version 1, so
-- the runner would skip it and the database would never gain the split. Such a database
-- has to be recreated, which is exactly why this is only done while the schema is
-- development-only.
--
-- Re-recorded a fourth time when scp_data_storages stopped pointing at the credential
-- catalogue. It carried an ssh_endpoint_id and an ssh_user_credential_id, both of which
-- only an admin can create, so registering a self-service storage needed an admin to
-- enter its host first. The table now spells out host_name, port and login_user itself
-- and keeps a single reference, ssh_key_id, because the private key has to live
-- somewhere it is never read back. Development-only again, so this is a re-recording
-- rather than a migration.
--
-- Re-recorded a fifth time when SSHEndpoint left the API. The endpoint catalogue and
-- the ssh_endpoint_credentials bindings held against it are gone, together with their
-- two sharing tables: nothing named an endpoint any more except a binding, and the
-- binding's only remaining consumer was batch_processes.submission_credential_id. A run
-- now submits under a slurm_cluster_config, which already carries the account, the key
-- and the work root, so that column is slurm_cluster_config_id. data_staging_tasks lost
-- source_credential_id and destination_credential_id for the same reason: each end is a
-- data storage, and a storage carries the host, the login user and the key it is
-- reached under. Development-only again, so this is a re-recording rather than a
-- migration.
--
-- Re-recorded a sixth time when ssh_user_credentials went with it. Pairing a username
-- with a key had no consumer left once the bindings were gone: a slurm_cluster_config
-- and an scp_data_storage each name their login user beside the key they present, so
-- the credential row was a catalogue of accounts nothing pointed at. ssh_keys is what
-- remains of the credential vertical, and the two tables above are the only things that
-- reference it. Development-only again, so this is a re-recording rather than a
-- migration.
--
-- Re-recorded a seventh time when ssh_keys gained an owner. A key used to be an
-- admin-managed catalogue row any caller could point at; it now carries owner_id and is
-- private to whoever registered it, which is what lets registering one be self-service
-- without also letting anyone present somebody else's key material. Development-only
-- again, so this is a re-recording rather than a migration.
--
-- Do not hand-edit this file once it has run anywhere outside development: a change to
-- a table's shape belongs in a new migration (0002_..., 0003_..., ...), the same way
-- ddl-auto never narrows a column and this framework never rewrites history.
--
-- Note the generated identifiers capped at 63 characters, PostgreSQL's limit. That cap
-- is set explicitly on the naming strategy in internal/db/open.go, so what GORM
-- generates and what the server stores stay identical rather than being silently
-- truncated on arrival.

CREATE TABLE "users" ("user_id" varchar(255),"auth_method" varchar(32),"email" varchar(255),"first_name" varchar(255),"last_name" varchar(255),"status" varchar(32),"created_at" bigint NOT NULL,PRIMARY KEY ("user_id"));

CREATE TABLE "ssh_keys" ("ssh_key_id" varchar(36),"ssh_key_name" varchar(255) NOT NULL,"public_key" text NOT NULL,"private_key" text NOT NULL,"passphrase" varchar(255),"owner_id" varchar(255) NOT NULL,PRIMARY KEY ("ssh_key_id"),CONSTRAINT "fk_ssh_keys_owner" FOREIGN KEY ("owner_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_ssh_keys_owner_id" ON "ssh_keys" ("owner_id");

CREATE TABLE "application_templates" ("template_id" varchar(36),"template_name" varchar(255),"template_description" varchar(2048),PRIMARY KEY ("template_id"));

CREATE TABLE "batch_job_configs" ("batch_job_config_id" varchar(36),"cpus" integer,"mem" varchar(64),"mem_per_cpu" varchar(64),"ntasks_per_node" integer,"cpus_per_task" integer,"nodes" integer,"ntasks" integer,"gres" varchar(255),"gpus" integer,"mem_per_gpu" varchar(64),"cpus_per_gpu" varchar(64),"gpus_per_node" integer,"wall_time_minutes" bigint NOT NULL,"constraints" varchar(255),"allocation" varchar(255) NOT NULL,PRIMARY KEY ("batch_job_config_id"));

CREATE TABLE "user_roles" ("user_id" varchar(255),"role" varchar(32),PRIMARY KEY ("user_id","role"),CONSTRAINT "fk_users_roles" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE TABLE "groups" ("group_id" varchar(36),"group_name" varchar(255),"user_id" varchar(255),"created_at" bigint NOT NULL,PRIMARY KEY ("group_id"),CONSTRAINT "fk_groups_owner" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_groups_owner_id" ON "groups" ("user_id");

CREATE TABLE "slurm_clusters" ("slurm_cluster_id" varchar(36),"cluster_name" varchar(255) NOT NULL,"cluster_description" varchar(1024),"headnode_host" varchar(255) NOT NULL,"headnode_port" bigint NOT NULL,"slurm_home" varchar(1024),"data_host" varchar(255),"data_port" bigint,PRIMARY KEY ("slurm_cluster_id"));

CREATE TABLE "scp_data_storages" ("data_id" varchar(36),"data_name" varchar(255),"host_name" varchar(255),"port" bigint,"login_user" varchar(255),"ssh_key_id" varchar(36),"user_id" varchar(255),PRIMARY KEY ("data_id"),CONSTRAINT "fk_scp_data_storages_ssh_key" FOREIGN KEY ("ssh_key_id") REFERENCES "ssh_keys"("ssh_key_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_scp_data_storages_owner" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_scp_data_storages_owner_id" ON "scp_data_storages" ("user_id");

CREATE INDEX IF NOT EXISTS "idx_scp_data_storages_ssh_key_id" ON "scp_data_storages" ("ssh_key_id");

CREATE TABLE "data_products" ("data_id" varchar(36),"data_name" varchar(255),"data_description" varchar(2048),"is_file" boolean NOT NULL,"path" varchar(2048),"provision_status" varchar(32),"user_id" varchar(255),"data_storage_id" varchar(36),"data_storage_type" varchar(32),"created_at" bigint NOT NULL,PRIMARY KEY ("data_id"),CONSTRAINT "fk_data_products_owner" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_data_products_data_storage_id" ON "data_products" ("data_storage_id");

CREATE INDEX IF NOT EXISTS "idx_data_products_owner_id" ON "data_products" ("user_id");

CREATE TABLE "application_template_inputs" ("input_id" varchar(36),"template_id" varchar(36),"input_name" varchar(255),"display_name" varchar(255),"input_description" varchar(2048),"input_type" varchar(32),"is_required" boolean NOT NULL,"default_value" text,PRIMARY KEY ("input_id"),CONSTRAINT "fk_application_templates_inputs" FOREIGN KEY ("template_id") REFERENCES "application_templates"("template_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE UNIQUE INDEX IF NOT EXISTS "uk_template_input_name" ON "application_template_inputs" ("template_id","input_name");

CREATE TABLE "application_template_outputs" ("output_id" varchar(36),"template_id" varchar(36),"output_type" varchar(32),"output_name" varchar(255),"display_name" varchar(255),"output_description" varchar(2048),PRIMARY KEY ("output_id"),CONSTRAINT "fk_application_templates_outputs" FOREIGN KEY ("template_id") REFERENCES "application_templates"("template_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_application_template_outputs_template_id" ON "application_template_outputs" ("template_id");

CREATE TABLE "group_members" ("group_id" varchar(36),"user_id" varchar(255),"group_role" varchar(32),"group_member_status" varchar(32),PRIMARY KEY ("group_id","user_id"),CONSTRAINT "fk_users_memberships" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE CASCADE ON UPDATE CASCADE,CONSTRAINT "fk_groups_members" FOREIGN KEY ("group_id") REFERENCES "groups"("group_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE TABLE "cluster_partitions" ("partition_id" varchar(36),"cluster_id" varchar(36),"name" varchar(255) NOT NULL,"description" varchar(1024),"max_run_time" integer,"max_nodes" integer,"max_processors" integer,"max_jobs_in_queue" integer,"max_memory" bigint,"cpu_per_node" integer,"default_node_count" integer,"default_cpu_count" integer,"default_walltime" bigint,"gres" varchar(1024),"nodes" varchar(4096),"is_default_queue" boolean,"is_checkpointable" boolean,PRIMARY KEY ("partition_id"),CONSTRAINT "fk_slurm_clusters_partitions" FOREIGN KEY ("cluster_id") REFERENCES "slurm_clusters"("slurm_cluster_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_cluster_partitions_cluster_id" ON "cluster_partitions" ("cluster_id");

CREATE TABLE "slurm_cluster_configs" ("slurm_cluster_config_id" varchar(36),"name" varchar(255),"description" varchar(1024),"slurm_cluster_id" varchar(36),"login_user" varchar(255) NOT NULL,"work_root" varchar(1024) NOT NULL,"ssh_key_id" varchar(36),"user_id" varchar(255),PRIMARY KEY ("slurm_cluster_config_id"),CONSTRAINT "fk_slurm_cluster_configs_ssh_key" FOREIGN KEY ("ssh_key_id") REFERENCES "ssh_keys"("ssh_key_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_slurm_cluster_configs_owner" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_slurm_cluster_configs_slurm_cluster" FOREIGN KEY ("slurm_cluster_id") REFERENCES "slurm_clusters"("slurm_cluster_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_slurm_cluster_configs_owner_id" ON "slurm_cluster_configs" ("user_id");

CREATE INDEX IF NOT EXISTS "idx_slurm_cluster_configs_ssh_key_id" ON "slurm_cluster_configs" ("ssh_key_id");

CREATE INDEX IF NOT EXISTS "idx_slurm_cluster_configs_slurm_cluster_id" ON "slurm_cluster_configs" ("slurm_cluster_id");

CREATE TABLE "batch_application_deployments" ("deployment_id" varchar(36),"cluster_id" varchar(36),"template_id" varchar(36),"slurm_run_section" text NOT NULL,"default_batch_job_config_id" varchar(36) NOT NULL,"default_partition" varchar(255),PRIMARY KEY ("deployment_id"),CONSTRAINT "fk_batch_application_deployments_cluster" FOREIGN KEY ("cluster_id") REFERENCES "slurm_clusters"("slurm_cluster_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_batch_application_deployments_template" FOREIGN KEY ("template_id") REFERENCES "application_templates"("template_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_batch_application_deployments_default_batch_job_config" FOREIGN KEY ("default_batch_job_config_id") REFERENCES "batch_job_configs"("batch_job_config_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE UNIQUE INDEX IF NOT EXISTS "idx_batch_application_deployments_default_batch_job_config_id" ON "batch_application_deployments" ("default_batch_job_config_id");

CREATE INDEX IF NOT EXISTS "idx_batch_application_deployments_template_id" ON "batch_application_deployments" ("template_id");

CREATE INDEX IF NOT EXISTS "idx_batch_application_deployments_cluster_id" ON "batch_application_deployments" ("cluster_id");

CREATE TABLE "processes" ("process_id" varchar(36),"user_id" varchar(255),"process_type" varchar(32),"last_status_id" varchar(36),PRIMARY KEY ("process_id"),CONSTRAINT "fk_processes_owner" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_processes_last_status_id" ON "processes" ("last_status_id");

CREATE INDEX IF NOT EXISTS "idx_processes_owner_id" ON "processes" ("user_id");

CREATE TABLE "scp_data_storage_group_sharings" ("data_storage_group_sharing_id" varchar(36),"data_storage_id" varchar(36),"group_id" varchar(36),"permission" varchar(32),PRIMARY KEY ("data_storage_group_sharing_id"),CONSTRAINT "fk_scp_data_storage_group_sharings_data_storage" FOREIGN KEY ("data_storage_id") REFERENCES "scp_data_storages"("data_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_scp_data_storage_group_sharings_group" FOREIGN KEY ("group_id") REFERENCES "groups"("group_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_scp_data_storage_group_sharings_group_id" ON "scp_data_storage_group_sharings" ("group_id");

CREATE INDEX IF NOT EXISTS "idx_scp_data_storage_group_sharings_data_storage_id" ON "scp_data_storage_group_sharings" ("data_storage_id");

CREATE TABLE "scp_data_storage_user_sharings" ("data_storage_user_sharing_id" varchar(36),"data_storage_id" varchar(36),"user_id" varchar(255),"permission" varchar(32),PRIMARY KEY ("data_storage_user_sharing_id"),CONSTRAINT "fk_scp_data_storage_user_sharings_data_storage" FOREIGN KEY ("data_storage_id") REFERENCES "scp_data_storages"("data_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_scp_data_storage_user_sharings_user" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_scp_data_storage_user_sharings_user_id" ON "scp_data_storage_user_sharings" ("user_id");

CREATE INDEX IF NOT EXISTS "idx_scp_data_storage_user_sharings_data_storage_id" ON "scp_data_storage_user_sharings" ("data_storage_id");

CREATE TABLE "slurm_cluster_config_group_sharings" ("slurm_cluster_config_group_sharing_id" varchar(36),"slurm_cluster_config_id" varchar(36),"group_id" varchar(36) NOT NULL,"permission" varchar(10) NOT NULL,PRIMARY KEY ("slurm_cluster_config_group_sharing_id"),CONSTRAINT "fk_slurm_cluster_config_group_sharings_group" FOREIGN KEY ("group_id") REFERENCES "groups"("group_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_slurm_cluster_config_group_sharings_slurm_cluster_config" FOREIGN KEY ("slurm_cluster_config_id") REFERENCES "slurm_cluster_configs"("slurm_cluster_config_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_slurm_cluster_config_group_sharings_group_id" ON "slurm_cluster_config_group_sharings" ("group_id");

CREATE INDEX IF NOT EXISTS "idx_slurm_cluster_config_group_sharings_slurm_cluster_config_id" ON "slurm_cluster_config_group_sharings" ("slurm_cluster_config_id");

CREATE TABLE "slurm_cluster_config_user_sharings" ("slurm_cluster_config_user_sharing_id" varchar(36),"slurm_cluster_config_id" varchar(36),"user_id" varchar(255) NOT NULL,"permission" varchar(10) NOT NULL,PRIMARY KEY ("slurm_cluster_config_user_sharing_id"),CONSTRAINT "fk_slurm_cluster_config_user_sharings_slurm_cluster_config" FOREIGN KEY ("slurm_cluster_config_id") REFERENCES "slurm_cluster_configs"("slurm_cluster_config_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_slurm_cluster_config_user_sharings_user" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_slurm_cluster_config_user_sharings_user_id" ON "slurm_cluster_config_user_sharings" ("user_id");

CREATE INDEX IF NOT EXISTS "idx_slurm_cluster_config_user_sharings_slurm_cluster_config_id" ON "slurm_cluster_config_user_sharings" ("slurm_cluster_config_id");

CREATE TABLE "data_product_group_sharings" ("data_product_group_sharing_id" varchar(36),"data_product_id" varchar(36),"group_id" varchar(36),"permission" varchar(32),PRIMARY KEY ("data_product_group_sharing_id"),CONSTRAINT "fk_data_product_group_sharings_data_product" FOREIGN KEY ("data_product_id") REFERENCES "data_products"("data_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_data_product_group_sharings_group" FOREIGN KEY ("group_id") REFERENCES "groups"("group_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_data_product_group_sharings_group_id" ON "data_product_group_sharings" ("group_id");

CREATE INDEX IF NOT EXISTS "idx_data_product_group_sharings_data_product_id" ON "data_product_group_sharings" ("data_product_id");

CREATE TABLE "data_product_user_sharings" ("data_product_user_sharing_id" varchar(36),"data_product_id" varchar(36),"user_id" varchar(255),"permission" varchar(32),PRIMARY KEY ("data_product_user_sharing_id"),CONSTRAINT "fk_data_product_user_sharings_user" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_data_product_user_sharings_data_product" FOREIGN KEY ("data_product_id") REFERENCES "data_products"("data_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_data_product_user_sharings_user_id" ON "data_product_user_sharings" ("user_id");

CREATE INDEX IF NOT EXISTS "idx_data_product_user_sharings_data_product_id" ON "data_product_user_sharings" ("data_product_id");

-- The nodes of a virtual dataset: a tree of references to registered products.
-- The directory table references itself, so it precedes the files and the sharing
-- rows that hang off it.
CREATE TABLE "virtual_data_directories" ("virtual_data_directory_id" varchar(36),"directory_name" varchar(255),"parent_directory_id" varchar(36),"data_product_id" varchar(36),"user_id" varchar(255),"created_at" bigint NOT NULL,PRIMARY KEY ("virtual_data_directory_id"),CONSTRAINT "fk_virtual_data_directories_directories" FOREIGN KEY ("parent_directory_id") REFERENCES "virtual_data_directories"("virtual_data_directory_id") ON DELETE CASCADE ON UPDATE CASCADE,CONSTRAINT "fk_virtual_data_directories_data_product" FOREIGN KEY ("data_product_id") REFERENCES "data_products"("data_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_virtual_data_directories_owner" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_virtual_data_directories_owner_id" ON "virtual_data_directories" ("user_id");

CREATE INDEX IF NOT EXISTS "idx_virtual_data_directories_data_product_id" ON "virtual_data_directories" ("data_product_id");

CREATE INDEX IF NOT EXISTS "idx_virtual_data_directories_parent_directory_id" ON "virtual_data_directories" ("parent_directory_id");

CREATE UNIQUE INDEX IF NOT EXISTS "uk_virtual_data_directory_name" ON "virtual_data_directories" ("directory_name","parent_directory_id");

CREATE TABLE "virtual_data_files" ("virtual_data_file_id" varchar(36),"file_name" varchar(255),"parent_directory_id" varchar(36),"data_product_id" varchar(36),"created_at" bigint NOT NULL,PRIMARY KEY ("virtual_data_file_id"),CONSTRAINT "fk_virtual_data_files_data_product" FOREIGN KEY ("data_product_id") REFERENCES "data_products"("data_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_virtual_data_directories_files" FOREIGN KEY ("parent_directory_id") REFERENCES "virtual_data_directories"("virtual_data_directory_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_virtual_data_files_data_product_id" ON "virtual_data_files" ("data_product_id");

CREATE INDEX IF NOT EXISTS "idx_virtual_data_files_parent_directory_id" ON "virtual_data_files" ("parent_directory_id");

CREATE UNIQUE INDEX IF NOT EXISTS "uk_virtual_data_file_name" ON "virtual_data_files" ("file_name","parent_directory_id");

CREATE TABLE "virtual_data_directory_group_sharings" ("virtual_data_directory_group_sharing_id" varchar(36),"virtual_data_directory_id" varchar(36),"group_id" varchar(36),"permission" varchar(32),PRIMARY KEY ("virtual_data_directory_group_sharing_id"),CONSTRAINT "fk_virtual_data_directory_group_sharings_virtual_data_directory" FOREIGN KEY ("virtual_data_directory_id") REFERENCES "virtual_data_directories"("virtual_data_directory_id") ON DELETE CASCADE ON UPDATE CASCADE,CONSTRAINT "fk_virtual_data_directory_group_sharings_group" FOREIGN KEY ("group_id") REFERENCES "groups"("group_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_virtual_data_directory_group_sharings_group_id" ON "virtual_data_directory_group_sharings" ("group_id");

CREATE UNIQUE INDEX IF NOT EXISTS "uk_virtual_data_directory_group_sharing" ON "virtual_data_directory_group_sharings" ("virtual_data_directory_id","group_id");

CREATE INDEX IF NOT EXISTS "idx_virtual_data_directory_group_sharings_virtual_data_d210b918" ON "virtual_data_directory_group_sharings" ("virtual_data_directory_id");

CREATE TABLE "virtual_data_directory_user_sharings" ("virtual_data_directory_user_sharing_id" varchar(36),"virtual_data_directory_id" varchar(36),"user_id" varchar(255),"permission" varchar(32),PRIMARY KEY ("virtual_data_directory_user_sharing_id"),CONSTRAINT "fk_virtual_data_directory_user_sharings_virtual_data_directory" FOREIGN KEY ("virtual_data_directory_id") REFERENCES "virtual_data_directories"("virtual_data_directory_id") ON DELETE CASCADE ON UPDATE CASCADE,CONSTRAINT "fk_virtual_data_directory_user_sharings_user" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_virtual_data_directory_user_sharings_user_id" ON "virtual_data_directory_user_sharings" ("user_id");

CREATE UNIQUE INDEX IF NOT EXISTS "uk_virtual_data_directory_user_sharing" ON "virtual_data_directory_user_sharings" ("virtual_data_directory_id","user_id");

CREATE INDEX IF NOT EXISTS "idx_virtual_data_directory_user_sharings_virtual_data_d663afca0" ON "virtual_data_directory_user_sharings" ("virtual_data_directory_id");

CREATE TABLE "batch_processes" ("batch_process_id" varchar(36),"parent_process_id" varchar(36),"deployment_id" varchar(36),"slurm_cluster_config_id" varchar(36) NOT NULL,"batch_job_config_id" varchar(36) NOT NULL,"job_id" varchar(255),"base_work_dir" varchar(1024),PRIMARY KEY ("batch_process_id"),CONSTRAINT "fk_batch_processes_deployment" FOREIGN KEY ("deployment_id") REFERENCES "batch_application_deployments"("deployment_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_batch_processes_slurm_cluster_config" FOREIGN KEY ("slurm_cluster_config_id") REFERENCES "slurm_cluster_configs"("slurm_cluster_config_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_batch_processes_batch_job_config" FOREIGN KEY ("batch_job_config_id") REFERENCES "batch_job_configs"("batch_job_config_id") ON DELETE RESTRICT ON UPDATE CASCADE,CONSTRAINT "fk_processes_batch_process" FOREIGN KEY ("parent_process_id") REFERENCES "processes"("process_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE UNIQUE INDEX IF NOT EXISTS "idx_batch_processes_batch_job_config_id" ON "batch_processes" ("batch_job_config_id");

CREATE INDEX IF NOT EXISTS "idx_batch_processes_slurm_cluster_config_id" ON "batch_processes" ("slurm_cluster_config_id");

CREATE INDEX IF NOT EXISTS "idx_batch_processes_deployment_id" ON "batch_processes" ("deployment_id");

CREATE UNIQUE INDEX IF NOT EXISTS "idx_batch_processes_process_id" ON "batch_processes" ("parent_process_id");

CREATE TABLE "batch_process_statuses" ("batch_process_status_id" varchar(36),"batch_process_id" varchar(36) NOT NULL,"status" varchar(255) NOT NULL,"updated_at" timestamp NOT NULL,PRIMARY KEY ("batch_process_status_id"),CONSTRAINT "fk_batch_processes_batch_job_statuses" FOREIGN KEY ("batch_process_id") REFERENCES "batch_processes"("batch_process_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_batch_process_statuses_batch_process_id" ON "batch_process_statuses" ("batch_process_id");

CREATE TABLE "process_statuses" ("process_status_id" varchar(36),"process_id" varchar(36),"status" varchar(255),"log" text,"timestamp" bigint,PRIMARY KEY ("process_status_id"),CONSTRAINT "fk_process_statuses_process" FOREIGN KEY ("process_id") REFERENCES "processes"("process_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_process_statuses_process_id" ON "process_statuses" ("process_id");

CREATE TABLE "process_template_input_mappings" ("template_input_mapping_id" varchar(36),"template_input_id" varchar(36),"batch_process_id" varchar(36),"value" text,PRIMARY KEY ("template_input_mapping_id"),CONSTRAINT "fk_process_template_input_mappings_template_input" FOREIGN KEY ("template_input_id") REFERENCES "application_template_inputs"("input_id") ON DELETE CASCADE ON UPDATE CASCADE,CONSTRAINT "fk_batch_processes_input_mappings" FOREIGN KEY ("batch_process_id") REFERENCES "batch_processes"("batch_process_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_process_template_input_mappings_batch_process_id" ON "process_template_input_mappings" ("batch_process_id");

CREATE INDEX IF NOT EXISTS "idx_process_template_input_mappings_template_input_id" ON "process_template_input_mappings" ("template_input_id");

CREATE TABLE "process_template_output_mappings" ("template_output_mapping_id" varchar(36),"template_output_id" varchar(36),"batch_process_id" varchar(36),"value" text,PRIMARY KEY ("template_output_mapping_id"),CONSTRAINT "fk_process_template_output_mappings_template_output" FOREIGN KEY ("template_output_id") REFERENCES "application_template_outputs"("output_id") ON DELETE CASCADE ON UPDATE CASCADE,CONSTRAINT "fk_batch_processes_output_mappings" FOREIGN KEY ("batch_process_id") REFERENCES "batch_processes"("batch_process_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_process_template_output_mappings_batch_process_id" ON "process_template_output_mappings" ("batch_process_id");

CREATE INDEX IF NOT EXISTS "idx_process_template_output_mappings_template_output_id" ON "process_template_output_mappings" ("template_output_id");

CREATE TABLE "data_staging_tasks" ("task_id" varchar(36),"process_id" varchar(36),"source_data_storage_id" varchar(36),"source_data_storage_type" varchar(32),"destination_data_storage_id" varchar(36),"destination_data_storage_type" varchar(32),"source_path" text,"destination_path" text,"on_failure" varchar(32),"retry_count" bigint,"task_order" bigint,PRIMARY KEY ("task_id"),CONSTRAINT "fk_data_staging_tasks_process" FOREIGN KEY ("process_id") REFERENCES "processes"("process_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_data_staging_tasks_destination_data_storage_id" ON "data_staging_tasks" ("destination_data_storage_id");

CREATE INDEX IF NOT EXISTS "idx_data_staging_tasks_source_data_storage_id" ON "data_staging_tasks" ("source_data_storage_id");

CREATE INDEX IF NOT EXISTS "idx_data_staging_tasks_process_id" ON "data_staging_tasks" ("process_id");

CREATE TABLE "job_submission_tasks" ("task_id" varchar(36),"process_id" varchar(36),"job_id" varchar(255),"working_dir" varchar(1024),"on_failure" varchar(32),"retry_count" bigint,"task_order" bigint,PRIMARY KEY ("task_id"),CONSTRAINT "fk_job_submission_tasks_process" FOREIGN KEY ("process_id") REFERENCES "processes"("process_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_job_submission_tasks_process_id" ON "job_submission_tasks" ("process_id");

CREATE TABLE "job_monitoring_tasks" ("task_id" varchar(36),"process_id" varchar(36),"job_id" varchar(255),"on_failure" varchar(32),"retry_count" bigint,"task_order" bigint,PRIMARY KEY ("task_id"),CONSTRAINT "fk_job_monitoring_tasks_process" FOREIGN KEY ("process_id") REFERENCES "processes"("process_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_job_monitoring_tasks_process_id" ON "job_monitoring_tasks" ("process_id");

CREATE TABLE "interactive_command_tasks" ("task_id" varchar(36),"process_id" varchar(36),"command" text,"output" text,"on_failure" varchar(32),"retry_count" bigint,"task_order" bigint,PRIMARY KEY ("task_id"),CONSTRAINT "fk_interactive_command_tasks_process" FOREIGN KEY ("process_id") REFERENCES "processes"("process_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_interactive_command_tasks_process_id" ON "interactive_command_tasks" ("process_id");
