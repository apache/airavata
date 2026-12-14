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

-- Move the partition from the deployment into the job config, so a run can choose it.

ALTER TABLE "batch_job_configs" ADD COLUMN "partition" varchar(255);

UPDATE "batch_job_configs" c SET "partition" = d."default_partition"
FROM "batch_application_deployments" d LEFT JOIN "batch_processes" p ON p."deployment_id" = d."deployment_id"
WHERE c."batch_job_config_id" IN (d."default_batch_job_config_id", p."batch_job_config_id");

ALTER TABLE "batch_application_deployments" DROP COLUMN "default_partition";
