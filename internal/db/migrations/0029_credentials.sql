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

-- Generic credentials for secrets that are not SSH keys, such as cloud access keys.
-- Owner-only and never shared, like ssh_credentials; the secret is stored as SSH secrets are today.

CREATE TABLE "credentials" ("credential_id" varchar(36),"credential_name" varchar(255) NOT NULL,"kind" varchar(48) NOT NULL,"secret" text NOT NULL,"public_attrs" text,"expires_at" bigint,"owner_id" varchar(255) NOT NULL,"created_at" bigint NOT NULL,"updated_at" bigint NOT NULL,PRIMARY KEY ("credential_id"),CONSTRAINT "fk_credentials_owner" FOREIGN KEY ("owner_id") REFERENCES "users"("user_id") ON DELETE RESTRICT ON UPDATE CASCADE);

CREATE INDEX IF NOT EXISTS "idx_credentials_owner_id" ON "credentials" ("owner_id");
