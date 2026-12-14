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

-- The secrets a process's job is handed so its Linkspan can link back to Airavata:
-- the digest of the link token, the Jupyter token the owner opens the job's Jupyter
-- Server with, and the loopback ports its servers listen on. One row per process,
-- replaced on each submission. The DDL is what AutoMigrate emits for ProcessLink —
-- see TestBaselineMigrationMatchesAutoMigrate.

CREATE TABLE "process_links" ("process_id" varchar(36),"link_token_hash" varchar(64) NOT NULL,"jupyter_token" varchar(64) NOT NULL,"control_port" integer NOT NULL,"jupyter_port" integer NOT NULL,"issued_at" bigint NOT NULL,PRIMARY KEY ("process_id"),CONSTRAINT "fk_process_links_process" FOREIGN KEY ("process_id") REFERENCES "processes"("process_id") ON DELETE CASCADE ON UPDATE CASCADE);
