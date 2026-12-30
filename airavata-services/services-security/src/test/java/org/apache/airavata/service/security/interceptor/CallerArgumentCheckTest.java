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

import org.apache.airavata.model.error.AuthorizationException;
import org.apache.airavata.model.workspace.Project;
import org.apache.airavata.registry.api.RegistryService;
import org.apache.airavata.service.security.VerifiedCaller;
import org.junit.Assert;
import org.junit.Before;
import org.junit.Test;

import java.lang.reflect.Method;
import java.util.Arrays;
import java.util.List;

/**
 * An API call may only name the caller's own gateway and user, unless the caller's role allows more.
 */
public class CallerArgumentCheckTest {

    private static final VerifiedCaller USER = VerifiedCaller.person("alice", "gateway-a", false, false);
    private static final VerifiedCaller ADMIN = VerifiedCaller.person("admin", "gateway-a", true, false);
    private static final VerifiedCaller READ_ONLY_ADMIN = VerifiedCaller.person("viewer", "gateway-a", false, true);
    private static final VerifiedCaller SUPER_ADMIN = VerifiedCaller.person("root", "super-gateway", true, false);
    private static final VerifiedCaller SUPER_GATEWAY_USER = VerifiedCaller.person("carol", "super-gateway", false, false);

    abstract static class Handler implements RegistryService.Iface {
        @SecurityCheck
        public abstract List<Project> getUserProjects(String gatewayId, String userName, int limit, int offset);

        @SecurityCheck
        public abstract String createProject(String gatewayId, Project project);

        @SecurityCheck(userArguments = UserArguments.OWN_INTERNAL_USER_ID)
        public abstract boolean isUserExists(String gatewayId, String userName);

        @SecurityCheck
        public abstract void notInTheService(String gatewayId);
    }

    @Before
    public void setUp() {
        System.setProperty("super.tenant.gatewayId", "super-gateway");
    }

    @Test
    public void callerMayNameOwnGatewayAndUser() {
        assertAllowed(USER, "getUserProjects", "gateway-a", "alice", 10, 0);
        assertAllowed(USER, "createProject", "gateway-a", project("gateway-a", "alice"));
    }

    @Test
    public void otherGatewayIsRefused() {
        assertRefused(USER, "getUserProjects", "gateway-b", "alice", 10, 0);
        assertRefused(ADMIN, "getUserProjects", "gateway-b", "alice", 10, 0);
        assertRefused(SUPER_GATEWAY_USER, "getUserProjects", "gateway-b", "carol", 10, 0);
        assertRefused(ADMIN, "createProject", "gateway-a", project("gateway-b", "admin"));
    }

    @Test
    public void superGatewayAdminMayNameAnyGateway() {
        assertAllowed(SUPER_ADMIN, "getUserProjects", "gateway-b", "alice", 10, 0);
        assertAllowed(SUPER_ADMIN, "createProject", "gateway-b", project("gateway-b", "alice"));
    }

    @Test
    public void otherUserIsRefused() {
        assertRefused(USER, "getUserProjects", "gateway-a", "bob", 10, 0);
        assertRefused(USER, "createProject", "gateway-a", project("gateway-a", "bob"));
    }

    @Test
    public void gatewayAdminMayNameOtherUsers() {
        assertAllowed(ADMIN, "getUserProjects", "gateway-a", "bob", 10, 0);
        assertAllowed(ADMIN, "createProject", "gateway-a", project("gateway-a", "bob"));
    }

    @Test
    public void readOnlyAdminMayNameOtherUsersOnlyToRead() {
        assertAllowed(READ_ONLY_ADMIN, "getUserProjects", "gateway-a", "bob", 10, 0);
        assertRefused(READ_ONLY_ADMIN, "createProject", "gateway-a", project("gateway-a", "bob"));
    }

    @Test
    public void internalUserIdIsNotMistakenForUsername() {
        assertAllowed(USER, "isUserExists", "gateway-a", "alice@gateway-a");
        assertRefused(USER, "isUserExists", "gateway-a", "alice");
        assertRefused(USER, "getUserProjects", "gateway-a", "alice@gateway-a", 10, 0);
    }

    @Test
    public void methodWithUnknownArgumentNamesIsRefused() {
        assertRefused(ADMIN, "notInTheService", "gateway-a");
    }

    private static Project project(String gatewayId, String owner) {
        Project project = new Project();
        project.setGatewayId(gatewayId);
        project.setOwner(owner);
        return project;
    }

    private static void assertAllowed(VerifiedCaller caller, String method, Object... arguments) {
        try {
            check(caller, method, arguments);
        } catch (AuthorizationException e) {
            throw new AssertionError(method + " should be allowed", e);
        }
    }

    private static void assertRefused(VerifiedCaller caller, String method, Object... arguments) {
        try {
            check(caller, method, arguments);
        } catch (AuthorizationException e) {
            return;
        }
        Assert.fail(method + " should be refused");
    }

    private static void check(VerifiedCaller caller, String name, Object... arguments) throws AuthorizationException {
        Method method = Arrays.stream(Handler.class.getDeclaredMethods())
                .filter(m -> m.getName().equals(name)).findFirst().get();
        new CallerArgumentCheck(caller, method, method.getAnnotation(SecurityCheck.class)).check(arguments);
    }
}
