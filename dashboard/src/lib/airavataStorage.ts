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

import { api, ApiError } from "./api";
import type { AiravataDataStorage, DataProduct } from "./types";

const STORAGE_PATH = "/api/v1/airavata-data-storage/me";

// ensureAiravataStorage returns the caller's storage on the Airavata host, creating it
// on first use. A 409 means another tab created it in the meantime, so it is read back.
export async function ensureAiravataStorage(): Promise<AiravataDataStorage> {
  try {
    return await api.get<AiravataDataStorage>(STORAGE_PATH);
  } catch (e) {
    if (!(e instanceof ApiError && e.status === 404)) throw e;
  }
  try {
    return await api.post<AiravataDataStorage>(STORAGE_PATH);
  } catch (e) {
    if (e instanceof ApiError && e.status === 409) return api.get<AiravataDataStorage>(STORAGE_PATH);
    throw e;
  }
}

// A per-upload directory, so two files with the same name never overwrite each other.
// crypto.randomUUID needs a secure context, which a dashboard served over plain http
// on another host does not have.
function uploadDir(): string {
  const id =
    typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
      ? crypto.randomUUID()
      : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
  return `uploads/${id}`;
}

// uploadToAiravataStorage registers a file data product on the caller's Airavata
// storage and uploads the file's content into it. If the upload fails the product is
// removed again, so a failed attempt does not leave an empty product behind.
export async function uploadToAiravataStorage(file: File): Promise<DataProduct> {
  const storage = await ensureAiravataStorage();
  const product = await api.post<DataProduct>("/api/v1/data-products", {
    dataName: file.name,
    dataDescription: null,
    isFile: true,
    path: `${uploadDir()}/${file.name}`,
    dataStorageId: storage.dataId,
    dataStorageType: "AIRAVATA",
  });
  try {
    return await api.upload<DataProduct>(`/api/v1/data-products/${product.dataId}/content`, file);
  } catch (e) {
    await api.del(`/api/v1/data-products/${product.dataId}`).catch(() => undefined);
    throw e;
  }
}

// pickFile opens the browser's file chooser and hands over the chosen file.
export function pickFile(onPick: (file: File) => void) {
  const el = document.createElement("input");
  el.type = "file";
  el.onchange = () => {
    const file = el.files?.[0];
    if (file) onPick(file);
  };
  el.click();
}
