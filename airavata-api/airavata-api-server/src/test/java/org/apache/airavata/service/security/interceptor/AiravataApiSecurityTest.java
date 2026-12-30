/**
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
package org.apache.airavata.service.security.interceptor;

import org.apache.airavata.api.Airavata;
import org.apache.airavata.api.server.handler.AiravataServerHandler;
import org.junit.Assert;
import org.junit.Test;

import java.lang.reflect.Method;

/**
 * Every method of the Airavata API passes the security interceptor, which knows the names of its arguments.
 */
public class AiravataApiSecurityTest {

    @Test
    public void everyMethodIsCheckedByTheInterceptor() throws Exception {
        for (Method method : Airavata.Iface.class.getMethods()) {
            if (method.getName().equals("getAPIVersion")) {
                continue;
            }
            Method implementation = AiravataServerHandler.class.getMethod(method.getName(), method.getParameterTypes());
            Assert.assertNotNull(method.toString(), implementation.getAnnotation(SecurityCheck.class));
            Assert.assertEquals(method.getParameterCount(), CallerArgumentCheck.argumentNames(implementation).size());
        }
    }

    /** All gateways share these records. */
    @Test
    public void onlySuperGatewayAdminsChangeComputeAndStorageResources() {
        int changingMethods = 0;
        for (Method method : AiravataServerHandler.class.getMethods()) {
            if (method.getName().matches("(register|update|delete|add|change).*(ComputeResource|StorageResource|SubmissionDetails"
                    + "|DataMovementDetails|SubmissionInterface|DataMovementInterface|Priority|Priorities|ResourceJobManager|BatchQueue)")) {
                Assert.assertArrayEquals(method.toString(), new AllowedCaller[] {AllowedCaller.SUPER_GATEWAY_ADMIN},
                        method.getAnnotation(SecurityCheck.class).allow());
                changingMethods++;
            }
        }
        Assert.assertEquals(33, changingMethods);
    }
}
