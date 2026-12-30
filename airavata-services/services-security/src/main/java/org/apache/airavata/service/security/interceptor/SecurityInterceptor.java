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

import org.aopalliance.intercept.MethodInterceptor;
import org.aopalliance.intercept.MethodInvocation;
import org.apache.airavata.common.exception.ApplicationSettingsException;
import org.apache.airavata.common.utils.Constants;
import org.apache.airavata.common.utils.ServerSettings;
import org.apache.airavata.model.error.AuthorizationException;
import org.apache.airavata.model.security.AuthzToken;
import org.apache.airavata.patform.monitoring.CountMonitor;
import org.apache.airavata.security.AiravataSecurityException;
import org.apache.airavata.service.security.AiravataSecurityManager;
import org.apache.airavata.service.security.IdentityContext;
import org.apache.airavata.service.security.SecurityManagerFactory;
import org.apache.airavata.service.security.VerifiedCaller;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.lang.reflect.Method;
import java.util.Arrays;

/**
 * Interceptor of Airavata API calls for the purpose of applying security.
 */
public class SecurityInterceptor implements MethodInterceptor {
    private final static Logger logger = LoggerFactory.getLogger(SecurityInterceptor.class);
    private final static CountMonitor apiRequestCounter = new CountMonitor("api_server_request_counter", "method");

    @Override
    public Object invoke(MethodInvocation invocation) throws Throwable {
        Method method = invocation.getMethod();
        Object[] arguments = invocation.getArguments();
        apiRequestCounter.inc(method.getName());

        // One API method may call another on the same thread
        VerifiedCaller outerCaller = IdentityContext.get();
        IdentityContext.set(authorize(method, arguments));
        try {
            return invocation.proceed();
        } finally {
            if (outerCaller == null) {
                IdentityContext.unset();
            } else {
                IdentityContext.set(outerCaller);
            }
        }
    }

    private VerifiedCaller authorize(Method method, Object[] arguments) throws AuthorizationException {
        try {
            if (!ServerSettings.isAPISecured()) {
                return null;
            }
            AuthzToken authzToken = (AuthzToken) arguments[0];
            AiravataSecurityManager securityManager = SecurityManagerFactory.getSecurityManager();
            VerifiedCaller caller = securityManager.verifyCaller(authzToken);
            SecurityCheck rule = method.getAnnotation(SecurityCheck.class);
            boolean allowed = rule.allow().length == 0
                    ? securityManager.isUserAuthorized(caller, method.getName())
                    : Arrays.stream(rule.allow()).anyMatch(allowedCaller -> allowedCaller.includes(caller));
            if (!allowed) {
                throw new AuthorizationException("User is not authorized to call " + method.getName() + ".");
            }
            new CallerArgumentCheck(caller, method, rule).check(arguments);
            // Handlers read the caller from the claims: leave only verified values there
            authzToken.putToClaimsMap(Constants.USER_NAME, caller.getUsername());
            authzToken.putToClaimsMap(Constants.GATEWAY_ID, caller.getGatewayId());
            return caller;
        } catch (AiravataSecurityException e) {
            logger.warn("Refused call to {}: {}", method.getName(), e.getMessage(), e.getCause());
            throw new AuthorizationException(e.getMessage());
        } catch (ApplicationSettingsException e) {
            logger.error(e.getMessage(), e);
            throw new AuthorizationException("Internal error in authenticating or authorizing user.");
        }
    }
}
