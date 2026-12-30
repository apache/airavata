/*
 *
 * Licensed to the Apache Software Foundation (ASF) under one
 * or more contributor license agreements.  See the NOTICE file
 * distributed with this work for additional information
 * regarding copyright ownership.  The ASF licenses this file
 * to you under the Apache License, Version 2.0 (the
 * "License"); you may not use this file except in compliance
 * with the License.  You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */
package org.apache.airavata.monitor.kafka;

import org.apache.airavata.monitor.JobStatusResult;
import org.apache.airavata.model.status.JobState;
import org.apache.kafka.common.serialization.Deserializer;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.util.Map;

/** Reads "jobId,jobName,state,publisher". Returns null for anything else, as an exception would stop the consumer. */
public class JobStatusResultDeserializer implements Deserializer<JobStatusResult> {

    private static final Logger logger = LoggerFactory.getLogger(JobStatusResultDeserializer.class);

    @Override
    public void configure(Map<String, ?> map, boolean b) {

    }

    @Override
    public JobStatusResult deserialize(String s, byte[] bytes) {
        String deserializedData = new String(bytes);
        String[] parts = deserializedData.split(",");
        try {
            JobStatusResult jobStatusResult = new JobStatusResult();
            jobStatusResult.setJobId(parts[0]);
            jobStatusResult.setJobName(parts[1]);
            jobStatusResult.setState(JobState.valueOf(parts[2]));
            jobStatusResult.setPublisherName(parts[3]);
            return jobStatusResult;
        } catch (IllegalArgumentException | ArrayIndexOutOfBoundsException e) {
            logger.warn("Ignoring an unreadable job status of {} bytes in {}", bytes.length, s);
            return null;
        }
    }

    @Override
    public void close() {

    }
}
