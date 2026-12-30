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

import org.apache.airavata.common.exception.ApplicationSettingsException;
import org.apache.airavata.common.utils.ServerSettings;

/**
 * Who is calling, as established from the access token verified by Keycloak and the gateway's own groups.
 * Nothing in here comes from what the client claims about itself.
 */
public final class VerifiedCaller {

    /** Keycloak names the user of a client's service account after the client, with this prefix. */
    static final String SERVICE_ACCOUNT_PREFIX = "service-account-";

    private final String username;
    private final String gatewayId;
    private final boolean serviceAccount;
    private final boolean gatewayAdmin;
    private final boolean readOnlyGatewayAdmin;

    private VerifiedCaller(String username, String gatewayId, boolean serviceAccount, boolean gatewayAdmin, boolean readOnlyGatewayAdmin) {
        this.username = username;
        this.gatewayId = gatewayId;
        this.serviceAccount = serviceAccount;
        this.gatewayAdmin = gatewayAdmin;
        this.readOnlyGatewayAdmin = readOnlyGatewayAdmin;
    }

    public static VerifiedCaller person(String username, String gatewayId, boolean gatewayAdmin, boolean readOnlyGatewayAdmin) {
        return new VerifiedCaller(username, gatewayId, false, gatewayAdmin, readOnlyGatewayAdmin);
    }

    public static VerifiedCaller gatewayServiceAccount(String username, String gatewayId) {
        return new VerifiedCaller(username, gatewayId, true, false, false);
    }

    public static boolean isServiceAccountName(String username) {
        return username.regionMatches(true, 0, SERVICE_ACCOUNT_PREFIX, 0, SERVICE_ACCOUNT_PREFIX.length());
    }

    public String getUsername() {
        return username;
    }

    public String getGatewayId() {
        return gatewayId;
    }

    /**
     * The id under which the sharing registry and the user profiles know this user.
     */
    public String getInternalUserId() {
        return username + "@" + gatewayId;
    }

    public boolean isServiceAccount() {
        return serviceAccount;
    }

    public boolean isGatewayAdmin() {
        return gatewayAdmin;
    }

    public boolean isReadOnlyGatewayAdmin() {
        return readOnlyGatewayAdmin;
    }

    public boolean isSuperGatewayUser() {
        if (serviceAccount) {
            return false;
        }
        try {
            return gatewayId.equals(ServerSettings.getSuperTenantGatewayId());
        } catch (ApplicationSettingsException e) {
            // Without a configured super gateway nobody belongs to it
            return false;
        }
    }

    public boolean isSuperGatewayAdmin() {
        return gatewayAdmin && isSuperGatewayUser();
    }

    public boolean mayUseGateway(String otherGatewayId) {
        return gatewayId.equals(otherGatewayId) || isSuperGatewayAdmin();
    }
}
