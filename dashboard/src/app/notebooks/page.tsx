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

import dynamic from "next/dynamic";
import Link from "next/link";
import { PageHead } from "@/components/ui";

// JupyterLab touches window and document as soon as it is imported, so the notebook is
// only ever loaded in the browser. It also keeps the large JupyterLab bundle off every
// other page.
const NotebookView = dynamic(() => import("@/components/NotebookView"), {
  ssr: false,
  loading: () => <p className="muted">Loading notebook…</p>,
});

export default function NotebooksPage() {
  return (
    <div className="stack">
      <PageHead
        title="Notebooks"
        sub="Python notebooks that run in your browser on Pyodide, or on a cluster in the Jupyter Server of a running process whose job runs Linkspan."
      >
        <Link href="/notebooks/new/" className="btn primary">
          Launch on a cluster
        </Link>
      </PageHead>
      <NotebookView />
    </div>
  );
}
