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

-- Grants ADMIN workflow:manage_any, the override that lets a caller read, edit and
-- delete workflow templates and runs they do not own, as process:manage_any does for
-- processes. Without it a template or run is visible to its owner alone.

INSERT INTO "role_permissions" ("role","permission") VALUES
  ('ADMIN','workflow:manage_any');
