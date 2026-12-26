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

"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { Alert } from "@/components/ui";
import { errorText } from "@/lib/api";
import { finishCILogon } from "@/lib/cilogon";
import { notebookPath } from "@/lib/notebook";
import { useSession } from "@/lib/session";

// CILogon returns here with ?code=…&state=… (or ?error=…). The code is redeemed once,
// then the user goes to the dashboard.
export default function CILogonCallbackPage() {
  const { signInWithCILogon } = useSession();
  const router = useRouter();
  const [error, setError] = useState<string | null>(null);
  // A code can be redeemed only once; development mode runs effects twice.
  const started = useRef(false);

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    const params = new URLSearchParams(window.location.search);
    // Keep the code out of history and of anything that reads the address bar.
    window.history.replaceState(null, "", window.location.pathname);
    (async () => {
      const { tokens, processId } = await finishCILogon(params);
      await signInWithCILogon(tokens);
      router.replace(processId ? notebookPath(processId) : "/");
    })().catch((e) => setError(errorText(e)));
  }, [signInWithCILogon, router]);

  return (
    <div className="center">
      <div className="card" style={{ width: "min(460px, 100%)" }}>
        <div className="card-head">
          <h2>Signing in with CILogon</h2>
        </div>
        <div className="card-body form">
          {error ? (
            <>
              <Alert>{error}</Alert>
              <Link className="btn primary" href="/login/">
                Back to sign in
              </Link>
            </>
          ) : (
            <p className="muted">Finishing sign-in…</p>
          )}
        </div>
      </div>
    </div>
  );
}
