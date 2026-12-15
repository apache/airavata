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

-- Let a process be cancelled. cancel_requested_at is the flag every step of a run
-- checks before doing more work; execution_id is what the workflow engine needs,
-- alongside the instance id, to cancel a running workflow.

ALTER TABLE "processes" ADD COLUMN "cancel_requested_at" bigint;
ALTER TABLE "process_workflows" ADD COLUMN "execution_id" varchar(36);
