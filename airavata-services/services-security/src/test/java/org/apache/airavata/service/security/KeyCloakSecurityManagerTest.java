/*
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
 *
 */

package org.apache.airavata.service.security;

import mockit.Expectations;
import mockit.Mocked;
import org.apache.airavata.common.exception.ApplicationSettingsException;
import org.apache.airavata.common.utils.Constants;
import org.apache.airavata.common.utils.ServerSettings;
import org.apache.airavata.model.appcatalog.gatewaygroups.GatewayGroups;
import org.apache.airavata.model.appcatalog.gatewayprofile.GatewayResourceProfile;
import org.apache.airavata.model.security.AuthzToken;
import org.apache.airavata.model.workspace.Gateway;
import org.apache.airavata.registry.api.RegistryService;
import org.apache.airavata.registry.api.client.RegistryServiceClientFactory;
import org.apache.airavata.security.AiravataSecurityException;
import org.apache.airavata.security.util.TrustStoreManager;
import org.apache.airavata.service.security.authzcache.AuthzCacheEntry;
import org.apache.airavata.service.security.authzcache.AuthzCacheIndex;
import org.apache.airavata.service.security.authzcache.AuthzCacheManager;
import org.apache.airavata.service.security.authzcache.AuthzCacheManagerFactory;
import org.apache.airavata.sharing.registry.client.SharingRegistryServiceClientFactory;
import org.apache.airavata.sharing.registry.models.UserGroup;
import org.apache.airavata.sharing.registry.service.cpi.SharingRegistryService;
import org.apache.thrift.TException;
import org.junit.Assert;
import org.junit.Before;
import org.junit.Test;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Base64;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

public class KeyCloakSecurityManagerTest {
    public static final String TEST_USERNAME = "test-user";
    public static final String TEST_GATEWAY = "test-gateway";
    public static final String TEST_ACCESS_TOKEN = "abc123";
    @Mocked
    private TrustStoreManager mockTrustStoreManager;
    @Mocked
    private ServerSettings mockServerSettings;
    @Mocked
    private RegistryServiceClientFactory mockRegistryServiceClientFactory;
    @Mocked
    private RegistryService.Client mockRegistryServiceClient;
    @Mocked
    private SharingRegistryServiceClientFactory mockSharingRegistryServiceClientFactory;
    @Mocked
    private SharingRegistryService.Client mockSharingRegistryServiceClient;
    @Mocked
    private AuthzCacheManagerFactory mockAuthzCacheManagerFactory;
    @Mocked
    private AuthzCacheManager mockAuthzCacheManager;

    @Before
    public void setUp() throws AiravataSecurityException, ApplicationSettingsException {
        new Expectations() {{
            mockServerSettings.isTrustStorePathDefined(); result = true; minTimes = 0;
            mockTrustStoreManager.initializeTrustStoreManager(anyString, anyString); minTimes = 0;
            mockServerSettings.getRegistryServerHost(); result = "localhost"; minTimes = 0;
            mockServerSettings.getRegistryServerPort(); result = "8970"; minTimes = 0;
            mockServerSettings.getSharingRegistryHost(); result = "localhost"; minTimes = 0;
            mockServerSettings.getSharingRegistryPort(); result = "7878"; minTimes = 0;
            mockServerSettings.getRemoteIDPServiceUrl(); result = "https://iam.server/auth"; minTimes = 0;
        }};
    }

    @Test
    public void testDisallowedGatewayUserMethod(@Mocked URL anyURL, @Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection) throws AiravataSecurityException, ApplicationSettingsException, IOException, TException {

        runGatewayUserMethodTest(openidConfigHttpURLConnection, userinfoHttpURLConnection, "getAllGatewaySSHPubKeys", false);
    }

    @Test
    public void testAllowedGatewayUserMethod(@Mocked URL anyURL, @Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection) throws AiravataSecurityException, ApplicationSettingsException, IOException, TException {

        runGatewayUserMethodTest(openidConfigHttpURLConnection, userinfoHttpURLConnection, "createProject", true);
    }

    @Test
    public void testAllowedGatewayUserMethod2(@Mocked URL anyURL, @Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection) throws AiravataSecurityException, ApplicationSettingsException, IOException, TException {

        runGatewayUserMethodTest(openidConfigHttpURLConnection, userinfoHttpURLConnection, "userHasAccess", true);
    }

    @Test
    public void testAllowedGatewayUserMethod3(@Mocked URL anyURL, @Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection) throws AiravataSecurityException, ApplicationSettingsException, IOException, TException {

        runGatewayUserMethodTest(openidConfigHttpURLConnection, userinfoHttpURLConnection, "getGroupResourceList", true);
    }

    @Test
    public void testAllowedGatewayUserMethod4(@Mocked URL anyURL, @Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection) throws AiravataSecurityException, ApplicationSettingsException, IOException, TException {

        runGatewayUserMethodTest(openidConfigHttpURLConnection, userinfoHttpURLConnection, "revokeSharingOfResourceFromGroups", true);
    }

    @Test
    public void testAllowedGatewayUserMethod5(@Mocked URL anyURL, @Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection) throws AiravataSecurityException, ApplicationSettingsException, IOException, TException {

        runGatewayUserMethodTest(openidConfigHttpURLConnection, userinfoHttpURLConnection, "getApplicationDeployment", true);
    }

    private void runGatewayUserMethodTest(@Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection, String methodName, boolean expectedAuthorization) throws IOException, ApplicationSettingsException, AiravataSecurityException, TException {
        createExpectationsForTokenVerification(openidConfigHttpURLConnection, userinfoHttpURLConnection);
        createExpectationsForAuthzCacheDisabled();
        createExpectationsForGatewayGroupsMembership(false, false);

        runIsUserAuthorizedTest(methodName, expectedAuthorization);
    }

    @Test
    public void testAllowedAdminUserMethod(@Mocked URL anyURL, @Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection) throws AiravataSecurityException, ApplicationSettingsException, IOException, TException {

        createExpectationsForTokenVerification(openidConfigHttpURLConnection, userinfoHttpURLConnection);
        createExpectationsForAuthzCacheDisabled();
        createExpectationsForGatewayGroupsMembership(true, false);

        runIsUserAuthorizedTest("deleteGateway", true);
    }
    
    @Test
    public void testAllowedReadOnlyAdminUserMethod(@Mocked URL anyURL, @Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection) throws AiravataSecurityException, ApplicationSettingsException, IOException, TException {

        createExpectationsForTokenVerification(openidConfigHttpURLConnection, userinfoHttpURLConnection);
        createExpectationsForAuthzCacheDisabled();
        createExpectationsForGatewayGroupsMembership(false, true);

        runIsUserAuthorizedTest("getAllGatewaySSHPubKeys", true);
    }

    @Test
    public void testDisallowedReadOnlyAdminUserMethod(@Mocked URL anyURL, @Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection) throws AiravataSecurityException, ApplicationSettingsException, IOException, TException {

        createExpectationsForTokenVerification(openidConfigHttpURLConnection, userinfoHttpURLConnection);
        createExpectationsForAuthzCacheDisabled();
        createExpectationsForGatewayGroupsMembership(false, true);

        runIsUserAuthorizedTest("deleteGateway", false);
    }

    @Test
    public void testCallerFromCache() throws AiravataSecurityException, ApplicationSettingsException {

        VerifiedCaller cachedCaller = VerifiedCaller.person(TEST_USERNAME, TEST_GATEWAY, false, true);
        createExpectationsForAuthzCache(true, new AuthzCacheEntry(cachedCaller, Long.MAX_VALUE));

        Assert.assertSame(cachedCaller, verifyCaller(TEST_USERNAME));
        assertRefused("does not match", authzToken("someone-else", TEST_GATEWAY));
    }

    @Test
    public void testCallerNotInCache(@Mocked URL anyURL, @Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection) throws AiravataSecurityException, ApplicationSettingsException, IOException, TException {

        createExpectationsForTokenVerification(openidConfigHttpURLConnection, userinfoHttpURLConnection);
        createExpectationsForGatewayGroupsMembership(false, true);
        createExpectationsForAuthzCache(true, null);

        Assert.assertTrue(verifyCaller(TEST_USERNAME).isReadOnlyGatewayAdmin());
    }

    @Test
    public void testClaimedUserDiffersFromToken(@Mocked URL anyURL, @Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection) throws AiravataSecurityException, ApplicationSettingsException, IOException, TException {

        createExpectationsForTokenVerification(openidConfigHttpURLConnection, userinfoHttpURLConnection);
        createExpectationsForAuthzCacheDisabled();
        createExpectationsForGatewayGroupsMembership(false, false);

        assertRefused("does not match", authzToken("someone-else", TEST_GATEWAY));
    }

    @Test
    public void testServiceAccountOfTheGateway(@Mocked URL anyURL, @Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection) throws AiravataSecurityException, ApplicationSettingsException, IOException, TException {

        createExpectationsForTokenVerification(openidConfigHttpURLConnection, userinfoHttpURLConnection, "{\"preferred_username\": \"service-account-portal\"}");
        createExpectationsForAuthzCacheDisabled();
        createExpectationsForOauthClient("Portal");

        VerifiedCaller caller = verifyCaller(null);

        Assert.assertTrue(caller.isServiceAccount());
        Assert.assertFalse(caller.isGatewayAdmin());
        Assert.assertFalse("The Airavata API is for persons", new KeyCloakSecurityManager().isUserAuthorized(caller, "createProject"));
    }

    @Test
    public void testServiceAccountOfAnotherClientIsAnOrdinaryUser(@Mocked URL anyURL, @Mocked HttpURLConnection openidConfigHttpURLConnection, @Mocked HttpURLConnection userinfoHttpURLConnection) throws AiravataSecurityException, ApplicationSettingsException, IOException, TException {

        createExpectationsForTokenVerification(openidConfigHttpURLConnection, userinfoHttpURLConnection, "{\"preferred_username\": \"service-account-other\"}");
        createExpectationsForAuthzCacheDisabled();
        createExpectationsForOauthClient("portal");

        createExpectationsForGatewayGroupsMembership("service-account-other", true, false);

        VerifiedCaller caller = verifyCaller("service-account-other");
        Assert.assertFalse(caller.isServiceAccount());
        Assert.assertTrue(caller.isGatewayAdmin());
    }

    @Test
    public void testIncompleteRequestsAreRefused() throws AiravataSecurityException {

        assertRefused("access token is missing", null);
        assertRefused("access token is missing", new AuthzToken());
        assertRefused("gatewayID is missing", new AuthzToken(TEST_ACCESS_TOKEN));
        assertRefused("gatewayID is missing", authzToken(TEST_USERNAME, null));
    }

    @Test
    public void testGatewayWithoutIdentityServer() throws AiravataSecurityException, ApplicationSettingsException, TException {

        createExpectationsForAuthzCacheDisabled();
        new Expectations() {{
            mockRegistryServiceClient.getGatewayResourceProfile(TEST_GATEWAY); result = new GatewayResourceProfile(TEST_GATEWAY);
        }};

        assertRefused("no identity server", authzToken(TEST_USERNAME, TEST_GATEWAY));
    }

    @Test
    public void testCacheExpiry() {

        long now = System.currentTimeMillis();
        long limit = now + 5 * 60 * 1000;

        long tokenExpiresFirst = (now / 1000 + 60) * 1000;
        Assert.assertEquals(tokenExpiresFirst, KeyCloakSecurityManager.getCacheExpiryMillis(jwtExpiringAt(tokenExpiresFirst)));
        assertCloseTo(limit, KeyCloakSecurityManager.getCacheExpiryMillis(jwtExpiringAt(now + 60 * 60 * 1000)));
        assertCloseTo(limit, KeyCloakSecurityManager.getCacheExpiryMillis(TEST_ACCESS_TOKEN));
    }

    private static void assertCloseTo(long expected, long actual) {
        Assert.assertTrue(actual >= expected && actual < expected + 10_000);
    }

    private static String jwtExpiringAt(long millis) {
        String payload = "{\"exp\": " + millis / 1000 + "}";
        return "header." + Base64.getUrlEncoder().withoutPadding().encodeToString(payload.getBytes(StandardCharsets.UTF_8)) + ".signature";
    }

    private void runIsUserAuthorizedTest(String apiMethod, boolean expectedAuthorization) throws AiravataSecurityException {

        VerifiedCaller caller = verifyCaller(TEST_USERNAME);
        Assert.assertEquals(TEST_USERNAME, caller.getUsername());
        Assert.assertEquals("Authorization for method " + apiMethod, expectedAuthorization,
                new KeyCloakSecurityManager().isUserAuthorized(caller, apiMethod));
    }

    private static VerifiedCaller verifyCaller(String claimedUsername) throws AiravataSecurityException {
        return new KeyCloakSecurityManager().verifyCaller(authzToken(claimedUsername, TEST_GATEWAY));
    }

    private static void assertRefused(String reason, AuthzToken authzToken) throws AiravataSecurityException {
        KeyCloakSecurityManager keyCloakSecurityManager = new KeyCloakSecurityManager();
        try {
            keyCloakSecurityManager.verifyCaller(authzToken);
        } catch (AiravataSecurityException e) {
            Assert.assertTrue(e.getMessage(), e.getMessage().contains(reason));
            return;
        }
        Assert.fail("The caller should be refused");
    }

    private static AuthzToken authzToken(String username, String gatewayId) {
        AuthzToken authzToken = new AuthzToken(TEST_ACCESS_TOKEN);
        Map<String, String> claimsMap = new HashMap<>();
        claimsMap.put(Constants.USER_NAME, username);
        claimsMap.put(Constants.GATEWAY_ID, gatewayId);
        authzToken.setClaimsMap(claimsMap);
        return authzToken;
    }

    private void createExpectationsForOauthClient(String oauthClientId) throws TException {
        Gateway gateway = new Gateway();
        gateway.setOauthClientId(oauthClientId);
        new Expectations() {{
            mockRegistryServiceClient.getGateway(TEST_GATEWAY); result = gateway;
        }};
    }

    private void createExpectationsForTokenVerification(HttpURLConnection openidConfigHttpURLConnection, HttpURLConnection userinfoHttpURLConnection) throws IOException, TException {

        createExpectationsForTokenVerification(openidConfigHttpURLConnection, userinfoHttpURLConnection, "{\"preferred_username\": \"test-user\"}");
    }

    private void createExpectationsForTokenVerification(HttpURLConnection openidConfigHttpURLConnection, HttpURLConnection userinfoHttpURLConnection, String userinfo) throws IOException, TException {

        GatewayResourceProfile gatewayResourceProfile = new GatewayResourceProfile(TEST_GATEWAY);
        gatewayResourceProfile.setIdentityServerTenant(TEST_GATEWAY);
        new Expectations() {{

            mockRegistryServiceClient.getGatewayResourceProfile(TEST_GATEWAY); result = gatewayResourceProfile;

            // Load openid configuration
            URL openidConfigUrl = new URL(withSuffix(".well-known/openid-configuration"));
            openidConfigUrl.openConnection();
            result = openidConfigHttpURLConnection;
            String userinfoUrlString = "https://iam.server/auth/realms/test-gateway/protocol/openid-connect/userinfo";
            openidConfigHttpURLConnection.getInputStream();
            result = new ByteArrayInputStream(("{\"userinfo_endpoint\": \"" + userinfoUrlString + "\"}").getBytes(StandardCharsets.UTF_8));

            // Load userinfo using token
            URL userinfoUrl = new URL(userinfoUrlString);
            userinfoUrl.openConnection();
            result = userinfoHttpURLConnection;
            userinfoHttpURLConnection.getInputStream();
            result = new ByteArrayInputStream(userinfo.getBytes(StandardCharsets.UTF_8));
        }};
    }
    
    private void createExpectationsForGatewayGroupsMembership(boolean isInAdminsGroup, boolean isInReadOnlyAdminsGroup) throws TException {

        createExpectationsForGatewayGroupsMembership(TEST_USERNAME, isInAdminsGroup, isInReadOnlyAdminsGroup);
    }

    private void createExpectationsForGatewayGroupsMembership(String username, boolean isInAdminsGroup, boolean isInReadOnlyAdminsGroup) throws TException {

        new Expectations() {{

            mockRegistryServiceClient.isGatewayGroupsExists(TEST_GATEWAY); result = true;
            mockRegistryServiceClient.getGatewayGroups(TEST_GATEWAY); result = new GatewayGroups(TEST_GATEWAY, "admins-group-id", "read-only-admins-group-id", "default-gateway-users-group-id");
            List<UserGroup> userGroups = new ArrayList<>();
            UserGroup dummyGroup1 = new UserGroup();
            dummyGroup1.setGroupId("dummy1-group-id");
            userGroups.add(dummyGroup1);
            UserGroup dummyGroup2 = new UserGroup();
            dummyGroup2.setGroupId("dummy2-group-id");
            userGroups.add(dummyGroup2);
            if (isInAdminsGroup) {
                UserGroup adminsGroup = new UserGroup();
                adminsGroup.setGroupId("admins-group-id");
                userGroups.add(adminsGroup);
            }
            if (isInReadOnlyAdminsGroup) {
                UserGroup readOnlyAdminsGroup = new UserGroup();
                readOnlyAdminsGroup.setGroupId("read-only-admins-group-id");
                userGroups.add(readOnlyAdminsGroup);
            }
            mockSharingRegistryServiceClient.getAllMemberGroupsForUser(TEST_GATEWAY, username + "@" + TEST_GATEWAY); result = userGroups;
        }};
    }

    private void createExpectationsForAuthzCacheDisabled() throws ApplicationSettingsException, AiravataSecurityException {

        createExpectationsForAuthzCache(false, null);
    }

    private void createExpectationsForAuthzCache(boolean cacheEnabled, AuthzCacheEntry cacheEntry) throws ApplicationSettingsException, AiravataSecurityException {

        new Expectations() {{

            mockServerSettings.isAuthzCacheEnabled(); result = cacheEnabled;

            if (cacheEnabled) {

                mockAuthzCacheManager.getAuthzCacheEntry(new AuthzCacheIndex(TEST_GATEWAY, TEST_ACCESS_TOKEN));
                result = cacheEntry;
            }
        }};

    }
}
