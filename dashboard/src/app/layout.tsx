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

import type { Metadata } from "next";
import { Shell } from "@/components/Shell";
import { InteractiveAuthProvider } from "@/lib/interactive-auth";
import { BrandProvider } from "@/lib/branding";
import { SessionProvider } from "@/lib/session";
import "./globals.css";

export const metadata: Metadata = {
  title: `${process.env.NEXT_PUBLIC_AIRAVATA_BRAND_NAME || "Airavata"} Dashboard`,
  description: "Manage compute, storage, applications and processes on Apache Airavata",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body>
        <BrandProvider>
          <SessionProvider>
            <InteractiveAuthProvider>
              <Shell>{children}</Shell>
            </InteractiveAuthProvider>
          </SessionProvider>
        </BrandProvider>
      </body>
    </html>
  );
}
