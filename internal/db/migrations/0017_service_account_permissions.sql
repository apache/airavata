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

-- Per-account permissions for service accounts.
--
-- A service account holds no role that grants anything, so what it may do beyond acting
-- on its own records is exactly the rows here, and each account can differ from the
-- next. The rows belong to the account and are deleted with it. The permissions that
-- manage identities and privileges are refused on write by the API and ignored on read
-- by the resolver (see permission.GrantableToServiceAccount), so no row here can make a
-- service account an administrator.
--
-- The statement is what GORM emits for iam/model.ServiceAccountPermission, which keeps
-- this file and AutoMigrate in agreement — see TestBaselineMigrationMatchesAutoMigrate.

CREATE TABLE "service_account_permissions" ("user_id" varchar(255),"permission" varchar(64),PRIMARY KEY ("user_id","permission"),CONSTRAINT "fk_service_accounts_permissions" FOREIGN KEY ("user_id") REFERENCES "service_accounts"("user_id") ON DELETE CASCADE ON UPDATE CASCADE);
