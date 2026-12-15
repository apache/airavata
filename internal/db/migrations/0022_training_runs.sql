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

-- Model training (extensions/training). A training run is a user's run command and the
-- processes submitted to carry it out, one per attempt: the first with the run, and one
-- more for each retry of a failed attempt. An attempt goes with its process (CASCADE);
-- a run's owner cannot be deleted out from under it (RESTRICT). The DDL is what
-- AutoMigrate emits for TrainingRun and TrainingRunAttempt — see
-- TestBaselineMigrationMatchesAutoMigrate.

CREATE TABLE "training_runs" ("training_run_id" varchar(36),"user_id" varchar(255) NOT NULL,"name" varchar(255) NOT NULL,"run_command" text NOT NULL,"created_at" bigint NOT NULL,PRIMARY KEY ("training_run_id"),CONSTRAINT "fk_training_runs_owner" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_training_runs_owner_id" ON "training_runs" ("user_id");

CREATE TABLE "training_run_attempts" ("process_id" varchar(36),"training_run_id" varchar(36) NOT NULL,"attempt" integer NOT NULL,"created_at" bigint NOT NULL,PRIMARY KEY ("process_id"),CONSTRAINT "fk_training_run_attempts_process" FOREIGN KEY ("process_id") REFERENCES "processes"("process_id") ON DELETE CASCADE ON UPDATE CASCADE,CONSTRAINT "fk_training_runs_attempts" FOREIGN KEY ("training_run_id") REFERENCES "training_runs"("training_run_id") ON DELETE CASCADE ON UPDATE CASCADE);

CREATE UNIQUE INDEX IF NOT EXISTS "uk_training_run_attempt" ON "training_run_attempts" ("training_run_id","attempt");

-- The bash runner template training runs are deployments of: one required STRING input,
-- run_command, which a deployment runs with {{ inputs.run_command[0] }}. Its ids are
-- fixed so AIRAVATA_TRAINING_TEMPLATE_ID defaults to it. AutoMigrate seeds the same rows
-- through training.SeedTemplate; ON CONFLICT lets either path run after the other.

INSERT INTO "application_templates" ("template_id","template_name","template_description") VALUES ('8f0c6a8e-6b0e-4c55-9a43-7e2d1c0b7a11','Bash Runner','Runs a bash command as a batch job. Model training submits its run command through it; a deployment runs it with {{ inputs.run_command[0] }}.') ON CONFLICT DO NOTHING;

INSERT INTO "application_template_inputs" ("input_id","template_id","input_name","display_name","input_description","input_type","is_required","default_value") VALUES ('8f0c6a8e-6b0e-4c55-9a43-7e2d1c0b7a12','8f0c6a8e-6b0e-4c55-9a43-7e2d1c0b7a11','run_command','Run command','The bash the job runs, e.g. a torchrun or srun launch of the training script.','STRING',true,NULL) ON CONFLICT DO NOTHING;
