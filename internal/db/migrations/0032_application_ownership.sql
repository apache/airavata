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

-- Any user can register application templates and deployments, which are theirs and
-- private until an administrator makes them public. What already exists was registered by
-- administrators for everyone, so it becomes public. It has no recorded owner, and only
-- administrators manage it.

ALTER TABLE "application_templates" ADD COLUMN "user_id" varchar(255);

ALTER TABLE "application_templates" ADD COLUMN "is_public" boolean NOT NULL DEFAULT false;

ALTER TABLE "application_templates" ADD CONSTRAINT "fk_application_templates_owner" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE;

CREATE INDEX IF NOT EXISTS "idx_application_templates_owner_id" ON "application_templates" ("user_id");

UPDATE "application_templates" SET "is_public" = true;

ALTER TABLE "batch_application_deployments" ADD COLUMN "user_id" varchar(255);

ALTER TABLE "batch_application_deployments" ADD COLUMN "is_public" boolean NOT NULL DEFAULT false;

ALTER TABLE "batch_application_deployments" ADD CONSTRAINT "fk_batch_application_deployments_owner" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE;

CREATE INDEX IF NOT EXISTS "idx_batch_application_deployments_owner_id" ON "batch_application_deployments" ("user_id");

UPDATE "batch_application_deployments" SET "is_public" = true;
