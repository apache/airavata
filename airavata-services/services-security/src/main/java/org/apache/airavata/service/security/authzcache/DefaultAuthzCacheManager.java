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
package org.apache.airavata.service.security.authzcache;

import org.apache.airavata.common.exception.ApplicationSettingsException;
import org.apache.airavata.security.AiravataSecurityException;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.util.Map;

public class DefaultAuthzCacheManager implements AuthzCacheManager {

    private final static Logger logger = LoggerFactory.getLogger(DefaultAuthzCacheManager.class);

    @Override
    public void addToAuthzCache(AuthzCacheIndex authzCacheIndex, AuthzCacheEntry authzCacheEntry) throws AiravataSecurityException {
        getCache().put(authzCacheIndex, authzCacheEntry);
    }

    @Override
    public AuthzCacheEntry getAuthzCacheEntry(AuthzCacheIndex authzCacheIndex) throws AiravataSecurityException {
        AuthzCacheEntry cacheEntry = getCache().get(authzCacheIndex);
        if (cacheEntry != null && cacheEntry.isExpired()) {
            removeAuthzCacheEntry(authzCacheIndex);
            return null;
        }
        return cacheEntry;
    }

    @Override
    public void removeAuthzCacheEntry(AuthzCacheIndex authzCacheIndex) throws AiravataSecurityException {
        getCache().remove(authzCacheIndex);
    }

    @Override
    public void clearCache() throws AiravataSecurityException {
        getCache().clear();
    }

    private Map<AuthzCacheIndex, AuthzCacheEntry> getCache() throws AiravataSecurityException {
        try {
            return AuthzCache.getInstance();
        } catch (ApplicationSettingsException e) {
            logger.error(e.getMessage(), e);
            throw new AiravataSecurityException("Error in obtaining the authorization cache instance.");
        }
    }
}
