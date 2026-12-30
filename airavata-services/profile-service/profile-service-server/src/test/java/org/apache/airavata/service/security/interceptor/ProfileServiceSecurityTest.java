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

import com.google.inject.Guice;
import com.google.inject.Injector;
import org.apache.airavata.common.utils.Constants;
import org.apache.airavata.model.error.AuthorizationException;
import org.apache.airavata.model.security.AuthzToken;
import org.apache.airavata.model.user.UserProfile;
import org.apache.airavata.model.workspace.Gateway;
import org.apache.airavata.model.workspace.GatewayApprovalStatus;
import org.apache.airavata.security.AiravataSecurityException;
import org.apache.airavata.service.profile.groupmanager.cpi.GroupManagerService;
import org.apache.airavata.service.profile.handlers.GroupManagerServiceHandler;
import org.apache.airavata.service.profile.handlers.IamAdminServicesHandler;
import org.apache.airavata.service.profile.handlers.TenantProfileServiceHandler;
import org.apache.airavata.service.profile.handlers.UserProfileServiceHandler;
import org.apache.airavata.service.profile.iam.admin.services.cpi.IamAdminServices;
import org.apache.airavata.service.profile.iam.admin.services.cpi.exception.IamAdminServicesException;
import org.apache.airavata.service.profile.tenant.cpi.TenantProfileService;
import org.apache.airavata.service.profile.user.cpi.UserProfileService;
import org.apache.airavata.service.security.AiravataSecurityManager;
import org.apache.airavata.service.security.IdentityContext;
import org.apache.airavata.service.security.UserInfo;
import org.apache.airavata.service.security.VerifiedCaller;
import org.junit.Assert;
import org.junit.Before;
import org.junit.Test;

import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.util.LinkedHashMap;
import java.util.Map;

/**
 * Every method of the profile services passes the security interceptor and states who may call it.
 */
public class ProfileServiceSecurityTest {

    private static final Map<Class<?>, Class<?>> HANDLERS = new LinkedHashMap<>();
    static {
        HANDLERS.put(UserProfileService.Iface.class, UserProfileServiceHandler.class);
        HANDLERS.put(TenantProfileService.Iface.class, TenantProfileServiceHandler.class);
        HANDLERS.put(IamAdminServices.Iface.class, IamAdminServicesHandler.class);
        HANDLERS.put(GroupManagerService.Iface.class, GroupManagerServiceHandler.class);
    }

    private static VerifiedCaller caller;

    /** Knows the caller the test sets, and refuses everybody else. */
    public static class TestSecurityManager implements AiravataSecurityManager {
        @Override
        public void initializeSecurityInfra() {
        }

        @Override
        public VerifiedCaller verifyCaller(AuthzToken authzToken) throws AiravataSecurityException {
            if (caller == null) {
                throw new AiravataSecurityException("not verified");
            }
            return caller;
        }

        @Override
        public boolean isUserAuthorized(VerifiedCaller caller, String apiMethodName) {
            return false;
        }

        @Override
        public AuthzToken getUserManagementServiceAccountAuthzToken(String gatewayId) {
            return null;
        }

        @Override
        public UserInfo getUserInfoFromAuthzToken(AuthzToken authzToken) {
            return null;
        }
    }

    private final Injector injector = Guice.createInjector(new SecurityModule());

    @Before
    public void setUp() {
        System.setProperty("api.secured", "true");
        System.setProperty("security.manager.class", TestSecurityManager.class.getName());
        System.setProperty("super.tenant.gatewayId", "super-gateway");
        caller = null;
    }

    @Test
    public void everyMethodRefusesUnverifiedCallers() throws Exception {
        for (Map.Entry<Class<?>, Class<?>> service : HANDLERS.entrySet()) {
            Object handler = injector.getInstance(service.getValue());
            for (Method method : service.getKey().getMethods()) {
                if (method.getName().equals("getAPIVersion")) {
                    continue;
                }
                assertRefusal("not verified", () -> method.invoke(handler, noArguments(method)));
                Assert.assertNull(IdentityContext.get());
            }
        }
    }

    @Test
    public void everyMethodStatesWhoMayCallIt() throws Exception {
        for (Map.Entry<Class<?>, Class<?>> service : HANDLERS.entrySet()) {
            for (Method method : service.getKey().getMethods()) {
                if (method.getName().equals("getAPIVersion")) {
                    continue;
                }
                Method implementation = service.getValue().getMethod(method.getName(), method.getParameterTypes());
                Assert.assertTrue(method.toString(), implementation.getAnnotation(SecurityCheck.class).allow().length > 0);
                Assert.assertEquals(method.getParameterCount(), CallerArgumentCheck.argumentNames(implementation).size());
            }
        }
    }

    @Test
    public void onlySuperGatewayAdminsManageGateways() throws Exception {
        VerifiedCaller superAdmin = VerifiedCaller.person("root", "super-gateway", true, false);
        VerifiedCaller gatewayAdmin = VerifiedCaller.person("admin", "gateway-a", true, false);
        VerifiedCaller serviceAccount = VerifiedCaller.gatewayServiceAccount("service-account-portal", "super-gateway");
        for (String method : new String[] {"getAllGateways", "deleteGateway", "isGatewayExist"}) {
            Assert.assertTrue(method, isAllowed(TenantProfileServiceHandler.class, method, superAdmin));
            Assert.assertFalse(method, isAllowed(TenantProfileServiceHandler.class, method, gatewayAdmin));
            Assert.assertFalse(method, isAllowed(TenantProfileServiceHandler.class, method, serviceAccount));
        }
    }

    @Test
    public void accountManagementIsForTheGatewaysOwnServiceAccount() throws Exception {
        VerifiedCaller serviceAccount = VerifiedCaller.gatewayServiceAccount("service-account-portal", "gateway-a");
        VerifiedCaller user = VerifiedCaller.person("alice", "gateway-a", false, false);
        for (String method : new String[] {"registerUser", "enableUser", "resetUserPassword", "getUsers", "deleteUser"}) {
            Assert.assertTrue(method, isAllowed(IamAdminServicesHandler.class, method, serviceAccount));
            Assert.assertFalse(method, isAllowed(IamAdminServicesHandler.class, method, user));
        }
        Assert.assertFalse(isAllowed(IamAdminServicesHandler.class, "setUpGateway", serviceAccount));
        Assert.assertFalse(isAllowed(GroupManagerServiceHandler.class, "createGroup", serviceAccount));
    }

    @Test
    public void usersCannotHaveServiceAccountNames() throws Exception {
        caller = VerifiedCaller.gatewayServiceAccount("service-account-portal", "gateway-a");
        IamAdminServicesHandler handler = injector.getInstance(IamAdminServicesHandler.class);
        for (String username : new String[] {"service-account-portal", "Service-Account-other", " SERVICE-ACCOUNT-x"}) {
            try {
                handler.registerUser(token(), username, "a@example.com", "First", "Last", "unused");
                Assert.fail(username + " should be refused");
            } catch (IamAdminServicesException e) {
                Assert.assertTrue(e.getMessage(), e.getMessage().contains("not available"));
            }
        }
        Assert.assertFalse(VerifiedCaller.isServiceAccountName("service-manager"));
    }

    @Test
    public void userCannotNameAnotherUserOrGateway() throws Exception {
        caller = VerifiedCaller.person("alice", "gateway-a", false, false);
        UserProfileServiceHandler handler = injector.getInstance(UserProfileServiceHandler.class);

        UserProfile profileOfBob = new UserProfile();
        profileOfBob.setUserId("bob");
        assertRefusal("named user", () -> handler.updateUserProfile(token(), profileOfBob));
        assertRefusal("named gateway", () -> handler.getAllUserProfilesInGateway(token(), "gateway-b", 0, 10));
    }

    /** Portals leave users without a profile out of the lists of whom something is shared with. */
    @Test
    public void userMayAskWhetherAnotherUserExists() throws Exception {
        VerifiedCaller alice = VerifiedCaller.person("alice", "gateway-a", false, false);
        Method doesUserExist = UserProfileServiceHandler.class.getMethod("doesUserExist", AuthzToken.class, String.class, String.class);
        CallerArgumentCheck check = new CallerArgumentCheck(alice, doesUserExist, doesUserExist.getAnnotation(SecurityCheck.class));

        check.check(new Object[] {token(), "bob", "gateway-a"});
        assertRefusal("named gateway", () -> {
            check.check(new Object[] {token(), "bob", "gateway-b"});
            return null;
        });
    }

    @Test
    public void requesterCannotApproveOwnGateway() throws Exception {
        caller = VerifiedCaller.person("carol", "super-gateway", false, false);
        TenantProfileServiceHandler handler = injector.getInstance(TenantProfileServiceHandler.class);
        Gateway gateway = new Gateway("gateway-new", GatewayApprovalStatus.APPROVED);
        gateway.setRequesterUsername("carol");

        assertRefusal("Only administrators", () -> handler.addGateway(token(), gateway));
        Assert.assertNull("The caller must not outlive a failed call", IdentityContext.get());
    }

    private interface Call {
        Object run() throws Exception;
    }

    private static void assertRefusal(String reason, Call call) throws Exception {
        try {
            call.run();
        } catch (InvocationTargetException e) {
            assertRefusal(reason, () -> {
                throw (Exception) e.getCause();
            });
            return;
        } catch (AuthorizationException e) {
            Assert.assertTrue(e.getMessage(), e.getMessage().contains(reason));
            return;
        }
        Assert.fail("The call should be refused");
    }

    private static boolean isAllowed(Class<?> handler, String name, VerifiedCaller caller) {
        for (Method method : handler.getMethods()) {
            if (method.getName().equals(name)) {
                for (AllowedCaller allowed : method.getAnnotation(SecurityCheck.class).allow()) {
                    if (allowed.includes(caller)) {
                        return true;
                    }
                }
                return false;
            }
        }
        throw new IllegalArgumentException(name);
    }

    private static AuthzToken token() {
        AuthzToken authzToken = new AuthzToken("token");
        authzToken.putToClaimsMap(Constants.GATEWAY_ID, "claimed-gateway");
        return authzToken;
    }

    private static Object[] noArguments(Method method) {
        Object[] arguments = new Object[method.getParameterCount()];
        for (int i = 0; i < arguments.length; i++) {
            arguments[i] = method.getParameterTypes()[i] == int.class ? 0 : null;
        }
        return arguments;
    }
}
