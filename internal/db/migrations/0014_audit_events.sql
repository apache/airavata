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

-- The audit log: one row per change to a record, recording who made it, what was done
-- and to which record. Written by the audit plugin (internal/audit) in the same
-- transaction as the change. Append-only, and deliberately free of foreign keys so the
-- trail outlives the users and records it describes. The DDL is what AutoMigrate emits
-- for audit/model.Event — see TestBaselineMigrationMatchesAutoMigrate.

CREATE TABLE "audit_events" ("id" bigserial,"occurred_at" bigint NOT NULL,"actor" varchar(255) NOT NULL,"action" varchar(10) NOT NULL,"entity_type" varchar(64) NOT NULL,"entity_id" varchar(255) NOT NULL DEFAULT '',"changed_fields" varchar(1024) NOT NULL DEFAULT '',PRIMARY KEY ("id"));

CREATE INDEX IF NOT EXISTS "idx_audit_events_entity" ON "audit_events" ("entity_type","entity_id","occurred_at");

CREATE INDEX IF NOT EXISTS "idx_audit_events_actor" ON "audit_events" ("actor","occurred_at");

CREATE INDEX IF NOT EXISTS "idx_audit_events_occurred_at" ON "audit_events" ("occurred_at");
