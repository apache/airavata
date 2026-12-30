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
package org.apache.airavata.helix.impl.task.staging;

import org.junit.Test;

import java.net.URI;
import java.net.URISyntaxException;

import static org.junit.Assert.assertEquals;

public class OutputDataStagingTaskTest {

    @Test
    public void keepsFileNamesWithSpecialCharacters() throws URISyntaxException {
        for (String name : new String[]{"result.chk", "a b.chk", "a(1)[2]&b.chk", "50%.chk", "a%20b.chk", "a#b?.chk", "a;b.chk"}) {
            URI uri = OutputDataStagingTask.toUri("/data/user@example.org/run", name);
            assertEquals("/data/user@example.org/run/" + name, uri.getPath());
            assertEquals(uri, new URI(uri.toString()));
        }
        assertEquals("/data/run/a%20b.chk", OutputDataStagingTask.toUri("/data/run/", "a b.chk").toString());
        assertEquals("/data/run/a%3Bb.chk", OutputDataStagingTask.toUri("/data/run", "a;b.chk").toString());
    }
}
