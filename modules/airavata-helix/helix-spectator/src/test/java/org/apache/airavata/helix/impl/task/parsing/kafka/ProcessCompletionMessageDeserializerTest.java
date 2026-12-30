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
package org.apache.airavata.helix.impl.task.parsing.kafka;

import org.apache.airavata.helix.impl.task.parsing.ProcessCompletionMessage;
import org.junit.Test;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertNull;

public class ProcessCompletionMessageDeserializerTest {

    private static ProcessCompletionMessage read(String message) {
        return new ProcessCompletionMessageDeserializer().deserialize("completed-messages", message.getBytes());
    }

    @Test
    public void readsCompletionMessage() {
        ProcessCompletionMessage message = read("PROCESS_1;experiment_1;seagrid");
        assertEquals("PROCESS_1", message.getProcessId());
        assertEquals("experiment_1", message.getExperimentId());
        assertEquals("seagrid", message.getGatewayId());
    }

    @Test
    public void ignoresUnreadableMessages() {
        assertNull(read("PROCESS_1"));
        assertNull(read("PROCESS_1;experiment_1;extra;seagrid"));
        assertNull(read("{\"processId\":123,\"expName\":[\"a\"],\"userName\":null}"));
        assertNull(read(";;"));
    }
}
