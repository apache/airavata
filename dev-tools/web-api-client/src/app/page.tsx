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

import { getSession } from "@/lib/session";
import ApiConsole from "@/components/ApiConsole";

export default async function Home({
  searchParams,
}: {
  searchParams: { error?: string };
}) {
  const session = await getSession();

  if (!session) {
    return (
      <div className="page">
        <div className="centered">
          <h1>Airavata API Console</h1>
          <p>Sign in with CILogon to authenticate and start invoking Airavata REST APIs.</p>
          {searchParams.error && (
            <p className="error-text">Sign-in failed: {searchParams.error}</p>
          )}
          <a className="btn btn-primary" href="/login">
            Sign in with CILogon
          </a>
        </div>
      </div>
    );
  }

  return (
    <div className="page">
      <div className="header">
        <h1>Airavata API Console</h1>
        <div className="user-box">
          <span>{session.email ?? session.name ?? "Signed in"}</span>
          <form action="/logout" method="POST">
            <button className="btn" type="submit">
              Sign out
            </button>
          </form>
        </div>
      </div>
      <ApiConsole accessTokenExpires={session.accessTokenExpires} />
    </div>
  );
}
