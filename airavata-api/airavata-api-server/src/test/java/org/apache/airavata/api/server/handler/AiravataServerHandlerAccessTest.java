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
package org.apache.airavata.api.server.handler;

import com.google.inject.Guice;
import mockit.Mock;
import mockit.MockUp;
import org.apache.airavata.common.utils.Constants;
import org.apache.airavata.messaging.core.MessagingFactory;
import org.apache.airavata.messaging.core.Publisher;
import org.apache.airavata.messaging.core.Type;
import org.apache.airavata.model.appcatalog.appdeployment.ApplicationDeploymentDescription;
import org.apache.airavata.model.appcatalog.appdeployment.ApplicationModule;
import org.apache.airavata.model.parallelism.ApplicationParallelismType;
import org.apache.airavata.model.appcatalog.appinterface.ApplicationInterfaceDescription;
import org.apache.airavata.model.appcatalog.gatewaygroups.GatewayGroups;
import org.apache.airavata.model.appcatalog.groupresourceprofile.BatchQueueResourcePolicy;
import org.apache.airavata.model.appcatalog.groupresourceprofile.ComputeResourcePolicy;
import org.apache.airavata.model.appcatalog.groupresourceprofile.ComputeResourceReservation;
import org.apache.airavata.model.appcatalog.groupresourceprofile.GroupComputeResourcePreference;
import org.apache.airavata.model.appcatalog.groupresourceprofile.GroupResourceProfile;
import org.apache.airavata.model.appcatalog.parser.Parser;
import org.apache.airavata.model.commons.airavata_commonsConstants;
import org.apache.airavata.model.data.replica.DataProductModel;
import org.apache.airavata.model.error.AiravataSystemException;
import org.apache.airavata.model.error.AuthorizationException;
import org.apache.airavata.model.experiment.ExperimentModel;
import org.apache.airavata.model.experiment.ExperimentType;
import org.apache.airavata.model.experiment.UserConfigurationDataModel;
import org.apache.airavata.model.process.ProcessModel;
import org.apache.airavata.model.security.AuthzToken;
import org.apache.airavata.model.status.ExperimentState;
import org.apache.airavata.model.status.ExperimentStatus;
import org.apache.airavata.model.workspace.Gateway;
import org.apache.airavata.model.workspace.GatewayApprovalStatus;
import org.apache.airavata.model.workspace.Project;
import org.apache.airavata.registry.api.RegistryService;
import org.apache.airavata.registry.api.exception.RegistryServiceException;
import org.apache.airavata.service.security.AiravataSecurityManager;
import org.apache.airavata.service.security.UserInfo;
import org.apache.airavata.service.security.VerifiedCaller;
import org.apache.airavata.service.security.interceptor.SecurityModule;
import org.apache.airavata.sharing.registry.models.Entity;
import org.apache.airavata.sharing.registry.service.cpi.SharingRegistryService;
import org.apache.thrift.TException;
import org.apache.thrift.TProcessor;
import org.apache.thrift.server.TServer;
import org.apache.thrift.server.TThreadPoolServer;
import org.apache.thrift.transport.TServerSocket;
import org.junit.AfterClass;
import org.junit.Assert;
import org.junit.Before;
import org.junit.BeforeClass;
import org.junit.Test;

import java.lang.reflect.InvocationHandler;
import java.lang.reflect.Proxy;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;

/**
 * Runs the API handler against stub registry and sharing servers, to check who may touch which object.
 * The experiment, its project and the data product belong to alice of gateway-a.
 */
public class AiravataServerHandlerAccessTest {

    private static final List<TServer> servers = new ArrayList<>();
    /** Entries "user@gateway PERMISSION", granted on every entity, or "user@gateway PERMISSION entity". */
    private static final Set<String> grants = ConcurrentHashMap.newKeySet();
    /** The last arguments each registry method was called with. */
    private static final Map<String, Object[]> registryCalls = new ConcurrentHashMap<>();
    private static VerifiedCaller caller;
    private static AiravataServerHandler handler;
    private static volatile String storedDataDir;

    public static class TestSecurityManager implements AiravataSecurityManager {
        @Override
        public void initializeSecurityInfra() {
        }

        @Override
        public VerifiedCaller verifyCaller(AuthzToken authzToken) {
            return caller;
        }

        @Override
        public boolean isUserAuthorized(VerifiedCaller caller, String apiMethodName) {
            return true;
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

    @BeforeClass
    public static void startServers() throws Exception {
        new MockUp<MessagingFactory>() {
            @Mock
            Publisher getPublisher(Type type) {
                return null;
            }
        };
        System.setProperty("api.secured", "true");
        System.setProperty("security.manager.class", TestSecurityManager.class.getName());
        System.setProperty("super.tenant.gatewayId", "super-gateway");
        serve(new RegistryService.Processor<>(stub(RegistryService.Iface.class, (proxy, method, args) -> {
            registryCalls.put(method.getName(), args == null ? new Object[0] : args);
            switch (method.getName()) {
                case "getExperiment":
                    ExperimentModel experiment = experiment("alice");
                    experiment.setUserConfigurationData(configuration(storedDataDir));
                    experiment.addToProcesses(new ProcessModel("stored-process", "experiment"));
                    return experiment;
                case "getApplicationDeployments":
                    return Arrays.asList(new ApplicationDeploymentDescription("alices", "module", "taken-host", "/alice/run", ApplicationParallelismType.SERIAL));
                case "updateApplicationDeployment":
                    return true;
                case "getGroupResourceProfile":
                    return groupResourceProfile("stored");
                case "isGatewayGroupsExists":
                    return true;
                case "getGatewayGroups":
                    return new GatewayGroups("gateway-a", "admins", "read-only-admins", "users");
                case "getParser":
                    return parserOrFailure((String) args[0]);
                case "getExperimentStatus":
                    return new ExperimentStatus(ExperimentState.CREATED);
                case "getProject":
                    return new Project("project", "alice", "gateway-a", "name");
                case "getDataProduct":
                    return dataProduct("alice");
                case "getAllAppModules":
                    return args[0].equals("gateway-a")
                            ? Collections.singletonList(new ApplicationModule("module", "name")) : Collections.emptyList();
                case "getApplicationModule":
                    return new ApplicationModule("module", "name");
                case "getAllApplicationInterfaceNames":
                    return args[0].equals("gateway-a") ? Collections.singletonMap("interface", "name") : Collections.emptyMap();
                case "getApplicationInterface":
                    return new ApplicationInterfaceDescription("interface", "name");
                case "getApplicationInputs":
                case "getApplicationOutputs":
                case "getAppModuleDeployedResources":
                    return Collections.emptyList();
                case "getAvailableAppInterfaceComputeResources":
                    return Collections.emptyMap();
                case "getGateway":
                    Gateway gateway = new Gateway((String) args[0], GatewayApprovalStatus.APPROVED);
                    gateway.setOauthClientSecret("client-secret");
                    gateway.setIdentityServerPasswordToken("password-token");
                    return gateway;
                default:
                    return defaultValue(method.getReturnType());
            }
        })), "regserver.server");
        serve(new SharingRegistryService.Processor<>(stub(SharingRegistryService.Iface.class, (proxy, method, args) -> {
            switch (method.getName()) {
                case "userHasAccess":
                    String permission = ((String) args[3]).split(":")[1];
                    return grants.contains(args[1] + " " + permission) || grants.contains(args[1] + " " + permission + " " + args[2]);
                case "getEntity":
                    return new Entity();
                default:
                    return defaultValue(method.getReturnType());
            }
        })), "sharing.registry.server");
        handler = Guice.createInjector(new SecurityModule()).getInstance(AiravataServerHandler.class);
    }

    @AfterClass
    public static void stopServers() {
        servers.forEach(TServer::stop);
    }

    @Before
    public void setUp() {
        grants.clear();
        registryCalls.clear();
        storedDataDir = "/alice/stored";
    }

    @Test
    public void ownerMayReadAndTerminateExperiment() throws Exception {
        caller = VerifiedCaller.person("alice", "gateway-a", false, false);
        handler.getExperimentStatus(token(), "experiment");
        handler.terminateExperiment(token(), "experiment", "gateway-a");
    }

    @Test
    public void strangerIsRefused() {
        caller = VerifiedCaller.person("bob", "gateway-a", false, false);
        assertRefused(() -> handler.getExperimentStatus(token(), "experiment"));
        assertRefused(() -> handler.getExperimentOutputs(token(), "experiment"));
        assertRefused(() -> handler.getJobStatuses(token(), "experiment"));
        assertRefused(() -> handler.getJobDetails(token(), "experiment"));
        assertRefused(() -> handler.getDetailedExperimentTree(token(), "experiment"));
        assertRefused(() -> handler.launchExperiment(token(), "experiment", "gateway-a"));
        assertRefused(() -> handler.terminateExperiment(token(), "experiment", "gateway-a"));
        assertRefused(() -> handler.createExperiment(token(), "gateway-a", experiment("bob")));
    }

    @Test
    public void sharedReaderMayOnlyRead() throws Exception {
        caller = VerifiedCaller.person("bob", "gateway-a", false, false);
        grants.add("bob@gateway-a READ");
        handler.getExperimentStatus(token(), "experiment");
        assertRefused(() -> handler.terminateExperiment(token(), "experiment", "gateway-a"));
    }

    @Test
    public void readOnlyAdminMayOnlyRead() throws Exception {
        caller = VerifiedCaller.person("viewer", "gateway-a", false, true);
        handler.getExperimentStatus(token(), "experiment");
        assertRefused(() -> handler.terminateExperiment(token(), "experiment", "gateway-a"));
    }

    @Test
    public void namesakeAndAdminOfAnotherGatewayIsRefused() {
        caller = VerifiedCaller.person("alice", "gateway-b", true, false);
        assertRefused(() -> handler.getExperimentStatus(token(), "experiment"));
        assertRefused(() -> handler.getDataProduct(token(), "uri"));
    }

    @Test
    public void onlyTheOwnerMayOverwriteDataProduct() {
        caller = VerifiedCaller.person("bob", "gateway-a", false, false);
        DataProductModel dataProduct = dataProduct("bob");
        dataProduct.setProductUri("uri");
        assertRefused(() -> handler.registerDataProduct(token(), dataProduct));
    }

    @Test
    public void usersRegisterOnlyTheirOwnDataProducts() throws Exception {
        caller = VerifiedCaller.person("alice", "gateway-a", false, false);
        handler.registerDataProduct(token(), dataProduct("alice"));

        for (VerifiedCaller other : new VerifiedCaller[] {
                VerifiedCaller.person("bob", "gateway-a", false, false),
                VerifiedCaller.person("viewer", "gateway-a", false, true),
                VerifiedCaller.person("admin", "gateway-a", true, false)}) {
            caller = other;
            assertRefused(() -> handler.registerDataProduct(token(), dataProduct("alice")));
        }
    }

    @Test
    public void serviceAccountRegistersDataProductsOfAnyOwnerInItsGateway() throws Exception {
        caller = VerifiedCaller.gatewayServiceAccount("service-account-portal", "gateway-a");
        handler.registerDataProduct(token(), dataProduct("alice"));

        caller = VerifiedCaller.gatewayServiceAccount("service-account-portal", "gateway-b");
        assertRefused(() -> handler.registerDataProduct(token(), dataProduct("alice")));
    }

    @Test
    public void applicationsAreReadWithinTheirGateway() throws Exception {
        caller = VerifiedCaller.person("bob", "gateway-a", false, false);
        for (Call read : applicationReads()) {
            read.run();
        }
        caller = VerifiedCaller.person("admin", "gateway-b", true, false);
        for (Call read : applicationReads()) {
            assertRefused(read);
        }
        caller = VerifiedCaller.person("root", "super-gateway", true, false);
        for (Call read : applicationReads()) {
            read.run();
        }
    }

    private static List<Call> applicationReads() {
        return Arrays.asList(
                () -> handler.getApplicationModule(token(), "module"),
                () -> handler.getAppModuleDeployedResources(token(), "module"),
                () -> handler.getApplicationInterface(token(), "interface"),
                () -> handler.getApplicationInputs(token(), "interface"),
                () -> handler.getApplicationOutputs(token(), "interface"),
                () -> handler.getAvailableAppInterfaceComputeResources(token(), "interface"));
    }

    @Test
    public void onlySuperGatewayAdminsChangeComputeResources() throws Exception {
        caller = VerifiedCaller.person("admin", "gateway-a", true, false);
        assertRefused(() -> handler.deleteComputeResource(token(), "cluster"));

        caller = VerifiedCaller.person("root", "super-gateway", true, false);
        Assert.assertTrue(handler.deleteComputeResource(token(), "cluster"));
    }

    @Test
    public void onlySuperGatewayAdminsSeeGatewaySecrets() throws Exception {
        caller = VerifiedCaller.person("admin", "gateway-a", true, false);
        Gateway gateway = handler.getGateway(token(), "gateway-a");
        Assert.assertNull(gateway.getOauthClientSecret());
        Assert.assertNull(gateway.getIdentityServerPasswordToken());

        caller = VerifiedCaller.person("root", "super-gateway", true, false);
        Assert.assertEquals("client-secret", handler.getGateway(token(), "gateway-a").getOauthClientSecret());
    }

    @Test
    public void deploymentsDoNotTakeThePlaceOfAnotherUsersDeployment() throws Exception {
        caller = VerifiedCaller.person("bob", "gateway-a", false, false);
        grants.add("bob@gateway-a WRITE bobs");
        Assert.assertTrue(handler.updateApplicationDeployment(token(), "bobs", deployment("free-host")));
        assertRefused(() -> handler.updateApplicationDeployment(token(), "bobs", deployment("taken-host")));
        assertRefused(() -> handler.registerApplicationDeployment(token(), "gateway-a", deployment("taken-host")));
    }

    private static ApplicationDeploymentDescription deployment(String host) {
        return new ApplicationDeploymentDescription("bobs", "module", host, "/bob/run", ApplicationParallelismType.SERIAL);
    }

    @Test
    public void onlyTheOwnerLaunchesAnExperimentForTheFirstTime() throws Exception {
        storedDataDir = null;
        caller = VerifiedCaller.person("bob", "gateway-a", false, false);
        grants.add("bob@gateway-a WRITE");
        try {
            dataDirAfterUpdateExperimentConfiguration();
            Assert.fail("The change should be refused");
        } catch (AiravataSystemException e) {
            Assert.assertTrue(e.getMessage(), e.getMessage().contains("Only the owner"));
        }
        assertRefused(() -> handler.launchExperiment(token(), "experiment", "gateway-a"));
        caller = VerifiedCaller.person("alice", "gateway-a", false, false);
        Assert.assertEquals("/alice/chosen", dataDirAfterUpdateExperiment());
    }

    @Test
    public void onlyTheOwnerChoosesTheExperimentDataDir() throws Exception {
        for (VerifiedCaller other : new VerifiedCaller[] {
                VerifiedCaller.person("bob", "gateway-a", false, false),
                VerifiedCaller.person("admin", "gateway-a", true, false)}) {
            caller = other;
            grants.add(other.getUsername() + "@gateway-a WRITE");
            Assert.assertEquals("/alice/stored", dataDirAfterUpdateExperiment());
            Assert.assertEquals("/alice/stored", dataDirAfterUpdateExperimentConfiguration());
        }
        caller = VerifiedCaller.person("alice", "gateway-a", false, false);
        grants.add("alice@gateway-a WRITE");
        Assert.assertEquals("/alice/chosen", dataDirAfterUpdateExperiment());
        Assert.assertEquals("/alice/chosen", dataDirAfterUpdateExperimentConfiguration());
    }

    private static String dataDirAfterUpdateExperiment() throws TException {
        ExperimentModel experiment = experiment("alice");
        experiment.setUserConfigurationData(configuration("/alice/chosen"));
        handler.updateExperiment(token(), "experiment", experiment);
        return ((ExperimentModel) registryCalls.get("updateExperiment")[1]).getUserConfigurationData().getExperimentDataDir();
    }

    private static String dataDirAfterUpdateExperimentConfiguration() throws TException {
        handler.updateExperimentConfiguration(token(), "experiment", configuration("/alice/chosen"));
        return ((UserConfigurationDataModel) registryCalls.get("updateExperimentConfiguration")[1]).getExperimentDataDir();
    }

    @Test
    public void clientsDoNotChooseTheProcessesOfAnExperiment() throws Exception {
        caller = VerifiedCaller.person("alice", "gateway-a", false, false);
        ExperimentModel experiment = experiment("alice");
        experiment.addToProcesses(new ProcessModel("client-process", "experiment"));

        handler.createExperiment(token(), "gateway-a", experiment.deepCopy());
        Assert.assertFalse(((ExperimentModel) registryCalls.get("createExperiment")[1]).isSetProcesses());

        handler.updateExperiment(token(), "experiment", experiment.deepCopy());
        List<ProcessModel> processes = ((ExperimentModel) registryCalls.get("updateExperiment")[1]).getProcesses();
        Assert.assertEquals(1, processes.size());
        Assert.assertEquals("stored-process", processes.get(0).getProcessId());
    }

    @Test
    public void groupResourceProfilesKeepOnlyTheirOwnNestedIds() throws Exception {
        caller = VerifiedCaller.person("alice", "gateway-a", false, false);
        grants.add("alice@gateway-a READ");
        grants.add("alice@gateway-a WRITE");
        String newId = airavata_commonsConstants.DEFAULT_ID;

        handler.createGroupResourceProfile(token(), groupResourceProfile("stored"));
        Assert.assertEquals(Arrays.asList(newId, newId, newId), nestedIds("createGroupResourceProfile"));

        handler.updateGroupResourceProfile(token(), groupResourceProfile("stored"));
        Assert.assertEquals(Arrays.asList("stored-policy", "stored-queue-policy", "stored-reservation"),
                nestedIds("updateGroupResourceProfile"));

        handler.updateGroupResourceProfile(token(), groupResourceProfile("foreign"));
        Assert.assertEquals(Arrays.asList(newId, newId, newId), nestedIds("updateGroupResourceProfile"));
    }

    private static List<String> nestedIds(String registryMethod) {
        GroupResourceProfile profile = (GroupResourceProfile) registryCalls.get(registryMethod)[0];
        return Arrays.asList(
                profile.getComputeResourcePolicies().get(0).getResourcePolicyId(),
                profile.getBatchQueueResourcePolicies().get(0).getResourcePolicyId(),
                profile.getComputePreferences().get(0).getReservations().get(0).getReservationId());
    }

    @Test
    public void parserIsSavedOnlyIfItsIdIsFreeOrOfTheSameGateway() throws Exception {
        caller = VerifiedCaller.person("admin", "gateway-a", true, false);
        handler.saveParser(token(), parser("own", "gateway-a"));
        handler.saveParser(token(), parser("unknown", "gateway-a"));

        for (String parserId : new String[] {"foreign", "registry-failure"}) {
            registryCalls.clear();
            try {
                handler.saveParser(token(), parser(parserId, "gateway-a"));
                Assert.fail(parserId + " should be refused");
            } catch (AiravataSystemException e) {
                Assert.assertFalse(registryCalls.containsKey("saveParser"));
            }
        }
    }

    private static Parser parserOrFailure(String parserId) throws RegistryServiceException {
        switch (parserId) {
            case "own":
                return parser(parserId, "gateway-a");
            case "foreign":
                return parser(parserId, "gateway-b");
            case "unknown":
                throw new RegistryServiceException("No Parser Info entry exists for " + parserId);
            default:
                throw new RegistryServiceException("Error while retrieving parser with id " + parserId + ".");
        }
    }

    private interface Call {
        void run() throws TException;
    }

    private static void assertRefused(Call call) {
        try {
            call.run();
        } catch (AuthorizationException e) {
            return;
        } catch (TException e) {
            throw new AssertionError("The call failed for another reason", e);
        }
        Assert.fail("The call should be refused");
    }

    private static AuthzToken token() {
        AuthzToken authzToken = new AuthzToken("token");
        authzToken.putToClaimsMap(Constants.GATEWAY_ID, caller.getGatewayId());
        return authzToken;
    }

    private static ExperimentModel experiment(String owner) {
        return new ExperimentModel("experiment", "project", "gateway-a", ExperimentType.SINGLE_APPLICATION, owner, "name");
    }

    private static UserConfigurationDataModel configuration(String experimentDataDir) {
        UserConfigurationDataModel configuration = new UserConfigurationDataModel(false, false);
        configuration.setExperimentDataDir(experimentDataDir);
        return configuration;
    }

    private static Parser parser(String id, String gatewayId) {
        return new Parser(id, "image", "/out", "/in", "command", new ArrayList<>(), new ArrayList<>(), gatewayId);
    }

    private static GroupResourceProfile groupResourceProfile(String nestedIdPrefix) {
        ComputeResourcePolicy policy = new ComputeResourcePolicy();
        policy.setResourcePolicyId(nestedIdPrefix + "-policy");
        policy.setComputeResourceId("cluster");
        policy.setGroupResourceProfileId("profile");
        policy.setAllowedBatchQueues(new ArrayList<>());
        BatchQueueResourcePolicy queuePolicy = new BatchQueueResourcePolicy();
        queuePolicy.setResourcePolicyId(nestedIdPrefix + "-queue-policy");
        queuePolicy.setComputeResourceId("cluster");
        queuePolicy.setGroupResourceProfileId("profile");
        ComputeResourceReservation reservation = new ComputeResourceReservation();
        reservation.setReservationId(nestedIdPrefix + "-reservation");
        reservation.setReservationName("reservation");
        reservation.setQueueNames(new ArrayList<>());
        reservation.setStartTime(1);
        reservation.setEndTime(2);
        GroupComputeResourcePreference preference = new GroupComputeResourcePreference();
        preference.setComputeResourceId("cluster");
        preference.setGroupResourceProfileId("profile");
        preference.setOverridebyAiravata(true);
        preference.addToReservations(reservation);
        GroupResourceProfile profile = new GroupResourceProfile("gateway-a", "profile");
        profile.addToComputePreferences(preference);
        profile.addToComputeResourcePolicies(policy);
        profile.addToBatchQueueResourcePolicies(queuePolicy);
        return profile;
    }

    private static DataProductModel dataProduct(String owner) {
        DataProductModel dataProduct = new DataProductModel();
        dataProduct.setGatewayId("gateway-a");
        dataProduct.setOwnerName(owner);
        dataProduct.setProductName("file");
        return dataProduct;
    }

    private static <T> T stub(Class<T> service, InvocationHandler invocationHandler) {
        return service.cast(Proxy.newProxyInstance(service.getClassLoader(), new Class<?>[] {service}, invocationHandler));
    }

    private static Object defaultValue(Class<?> type) {
        if (type == boolean.class) {
            return true;
        }
        return type == String.class ? "stub" : null;
    }

    private static void serve(TProcessor processor, String settingPrefix) throws Exception {
        TServerSocket socket = new TServerSocket(0);
        System.setProperty(settingPrefix + ".host", "localhost");
        System.setProperty(settingPrefix + ".port", String.valueOf(socket.getServerSocket().getLocalPort()));
        TThreadPoolServer.Args args = new TThreadPoolServer.Args(socket).processor(processor);
        args.stopTimeoutVal = 1;
        TServer server = new TThreadPoolServer(args);
        servers.add(server);
        Thread thread = new Thread(server::serve);
        thread.setDaemon(true);
        thread.start();
    }
}
