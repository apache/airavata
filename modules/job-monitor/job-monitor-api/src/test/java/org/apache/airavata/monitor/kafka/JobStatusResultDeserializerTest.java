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

import org.apache.airavata.model.status.JobState;
import org.apache.airavata.monitor.JobStatusResult;
import org.junit.Test;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertNull;

public class JobStatusResultDeserializerTest {

    private static JobStatusResult read(String message) {
        return new JobStatusResultDeserializer().deserialize("parsed-data", message.getBytes());
    }

    @Test
    public void readsJobStatus() {
        JobStatusResult result = read("1234,A5678,COMPLETE,RealtimeProducer");
        assertEquals("1234", result.getJobId());
        assertEquals("A5678", result.getJobName());
        assertEquals(JobState.COMPLETE, result.getState());
        assertEquals("RealtimeProducer", result.getPublisherName());
    }

    @Test
    public void ignoresUnreadableMessages() {
        assertNull(read("extra,1234,A5678,ACTIVE,RealtimeProducer"));
        assertNull(read("{\"jobId\":12345,\"status\":[\"ACTIVE\"]}"));
        assertNull(read("no_commas_here"));
        assertNull(read(""));
        assertNull(read(","));
    }
}
