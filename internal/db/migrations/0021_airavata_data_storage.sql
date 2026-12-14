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

-- The storage each user is given on the host Airavata runs on: a directory under
-- AIRAVATA_DATA_STORAGE_PATH where data waits before a job is submitted, for users who
-- do not want to register a permanent storage. A user has at most one, which the
-- unique index on user_id enforces. The owner reference is RESTRICT, like
-- scp_data_storages: a user who still has a storage cannot be deleted out from under it.
-- The DDL is what AutoMigrate emits — see TestBaselineMigrationMatchesAutoMigrate.

CREATE TABLE "airavata_data_storage" ("data_id" varchar(36),"data_name" varchar(255),"data_expiry_timeout" bigint,"user_id" varchar(255),"root_directory" varchar(255),PRIMARY KEY ("data_id"),CONSTRAINT "fk_airavata_data_storage_owner" FOREIGN KEY ("user_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE UNIQUE INDEX IF NOT EXISTS "idx_airavata_data_storage_owner_id" ON "airavata_data_storage" ("user_id");
