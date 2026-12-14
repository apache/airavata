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

-- Permission-based authorization: which permissions each role grants.
--
-- Handlers check a permission such as "audit:read"; this table says which roles hold it,
-- so changing who may do something is a data change. The first statement is what GORM
-- emits for iam/model.RolePermission, which keeps this file and AutoMigrate in
-- agreement — see TestBaselineMigrationMatchesAutoMigrate.
--
-- The rows are the defaults in internal/permission.Defaults, which reproduce what the
-- ADMIN/SUPER_ADMIN checks allowed before permissions existed. SUPER_ADMIN has no rows:
-- it holds every permission by definition and is never read from this table.

CREATE TABLE "role_permissions" ("role" varchar(32),"permission" varchar(64),PRIMARY KEY ("role","permission"));

INSERT INTO "role_permissions" ("role","permission") VALUES ('ADMIN','audit:read');
