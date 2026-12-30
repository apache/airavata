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

import org.apache.airavata.model.security.AuthzToken;
import org.apache.airavata.security.AiravataSecurityException;

public interface AiravataSecurityManager {
    /**
     * Implement this method in your SecurityManager to perform necessary initializations at the server startup.
     * @throws AiravataSecurityException
     */
    public void initializeSecurityInfra() throws AiravataSecurityException;

    /**
     * Establish who is calling from the access token alone, and refuse claims that contradict it.
     * @param authzToken the access token, with the claim gatewayID naming the gateway it was issued for
     * @throws AiravataSecurityException with a message fit for the client, if the caller cannot be verified
     */
    public VerifiedCaller verifyCaller(AuthzToken authzToken) throws AiravataSecurityException;

    /**
     * Whether the role of the caller permits the Airavata API method.
     */
    public boolean isUserAuthorized(VerifiedCaller caller, String apiMethodName);

    /**
     * Return an AuthzToken that has the appropriate access to manage user's in the IAM service.
     * @param gatewayId
     * @return
     * @throws AiravataSecurityException
     */
    public AuthzToken getUserManagementServiceAccountAuthzToken(String gatewayId) throws AiravataSecurityException;

    /**
     * Get OpenID Connect user profile information from the given AuthzToken.
     * @param authzToken
     * @return
     * @throws AiravataSecurityException
     */
    public UserInfo getUserInfoFromAuthzToken(AuthzToken authzToken) throws AiravataSecurityException;
}
