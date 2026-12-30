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

import org.apache.airavata.service.security.VerifiedCaller;
import org.junit.Assert;
import org.junit.Before;
import org.junit.Test;

public class DefaultAuthzCacheManagerTest {

    private static final VerifiedCaller CALLER = VerifiedCaller.person("alice", "gateway-a", false, false);
    private static final AuthzCacheIndex INDEX = new AuthzCacheIndex("gateway-a", "token");

    private final AuthzCacheManager cacheManager = new DefaultAuthzCacheManager();

    @Before
    public void setUp() throws Exception {
        System.setProperty("in.memory.cache.size", "10");
        cacheManager.clearCache();
    }

    @Test
    public void entryIsServedUntilItExpires() throws Exception {
        cacheManager.addToAuthzCache(INDEX, new AuthzCacheEntry(CALLER, System.currentTimeMillis() + 60_000));

        Assert.assertSame(CALLER, cacheManager.getAuthzCacheEntry(new AuthzCacheIndex("gateway-a", "token")).getCaller());
        Assert.assertNull(cacheManager.getAuthzCacheEntry(new AuthzCacheIndex("gateway-b", "token")));
    }

    @Test
    public void expiredEntryIsNotServed() throws Exception {
        cacheManager.addToAuthzCache(INDEX, new AuthzCacheEntry(CALLER, System.currentTimeMillis() - 1));

        Assert.assertNull(cacheManager.getAuthzCacheEntry(INDEX));
    }
}
