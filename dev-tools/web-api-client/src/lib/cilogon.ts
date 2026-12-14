/*
 * Licensed to the Apache Software Foundation (ASF) under one
 * or more contributor license agreements. See the NOTICE file
 * distributed with this work for additional information
 * regarding copyright ownership. The ASF licenses this file
 * to you under the Apache License, Version 2.0 (the
 * "License"); you may not use this file except in compliance
 * with the License. You may obtain a copy of the License at
 *
 * http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied. See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

export const CILOGON_AUTHORIZATION_ENDPOINT = "https://cilogon.org/authorize";
export const CILOGON_TOKEN_ENDPOINT = "https://cilogon.org/oauth2/token";
export const CILOGON_USERINFO_ENDPOINT = "https://cilogon.org/oauth2/userinfo";
export const CILOGON_SCOPE = "openid profile email org.cilogon.userinfo";

export const OAUTH_STATE_COOKIE = "cilogon_state";
export const OAUTH_VERIFIER_COOKIE = "cilogon_verifier";

export function redirectUriFor(origin: string) {
  return `${origin}/callback`;
}
