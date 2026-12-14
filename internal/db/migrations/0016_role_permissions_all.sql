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

-- Permission checks for the remaining administrative actions.
--
-- 0015 introduced role_permissions with audit:read. This grants ADMIN the permissions
-- that replace the rest of the ADMIN/SUPER_ADMIN role checks, so behaviour is unchanged:
-- ADMIN keeps everything it could do, and the three actions reserved to SUPER_ADMIN
-- (user:create, user:update_any, admin:manage) are granted to no role, since SUPER_ADMIN
-- holds every permission without a row.
--
-- The rows are the defaults in internal/permission.Defaults; TestDefaultsMatchMigrations
-- keeps the two in step.

INSERT INTO "role_permissions" ("role","permission") VALUES
  ('ADMIN','cluster:discover'),
  ('ADMIN','cluster:manage'),
  ('ADMIN','clusterconfig:list'),
  ('ADMIN','dataproduct:list'),
  ('ADMIN','deployment:manage'),
  ('ADMIN','group:list'),
  ('ADMIN','group:manage_any'),
  ('ADMIN','group:read_any'),
  ('ADMIN','process:delete'),
  ('ADMIN','process:list'),
  ('ADMIN','process:manage_any'),
  ('ADMIN','process:update'),
  ('ADMIN','resource:manage_any'),
  ('ADMIN','serviceaccount:manage'),
  ('ADMIN','serviceaccount:read'),
  ('ADMIN','storage:list'),
  ('ADMIN','template:manage'),
  ('ADMIN','user:list'),
  ('ADMIN','user:read_any'),
  ('ADMIN','user:set_status'),
  ('ADMIN','virtualdirectory:list');
