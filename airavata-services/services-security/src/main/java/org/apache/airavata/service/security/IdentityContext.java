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
package org.apache.airavata.service.security;

/**
 * The verified caller of the API method running on the current thread; null when the API is not secured.
 */
public class IdentityContext {
    private static final ThreadLocal<VerifiedCaller> currentCaller = new ThreadLocal<>();

    public static void set(VerifiedCaller caller) {
        currentCaller.set(caller);
    }

    public static void unset() {
        currentCaller.remove();
    }

    public static VerifiedCaller get() {
        return currentCaller.get();
    }

    public static boolean mayManageAllGateways() {
        VerifiedCaller caller = get();
        return caller == null || caller.isSuperGatewayAdmin();
    }
}
