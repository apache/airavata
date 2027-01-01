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

import { useState } from "react";
import { pickFile, uploadToAiravataStorage } from "@/lib/airavataStorage";
import { api, errorText } from "@/lib/api";
import { useResource } from "@/lib/hooks";
import type { DataProduct, InputType } from "@/lib/types";
import { depths } from "@/lib/workflows";
import { statusTone } from "./ui";

// useProducts loads the data products the caller can use as file values: their own and
// those shared with them.
export function useProducts() {
  return useResource(async () => {
    const [mine, shared] = await Promise.all([
      api.get<DataProduct[]>("/api/v1/data-products/me"),
      api.get<DataProduct[]>("/api/v1/data-products/shared-with-me"),
    ]);
    return [...mine, ...shared];
  });
}

const productLabel = (p: DataProduct) => `${p.dataName ?? p.dataId} — ${p.dataStorageType === "AIRAVATA" ? "uploaded" : p.path}`;

// ValueField edits one value of a declared type: a data product for file types (several
// for FILE_LIST), true/false for BOOLEAN, and text otherwise. values holds the strings
// of the value; an empty list means unset.
export function ValueField({
  type,
  values,
  onChange,
  products,
  onUploaded,
  placeholder,
  disabled,
}: {
  type: InputType | null;
  values: string[];
  onChange: (values: string[]) => void;
  products: DataProduct[];
  onUploaded?: () => Promise<void> | void;
  placeholder?: string;
  disabled?: boolean;
}) {
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const value = values[0] ?? "";

  if (type === "FILE" || type === "DIRECTORY") {
    const options = products.filter((p) => (type === "FILE" ? p.isFile : !p.isFile));
    return (
      <div className="stack" style={{ gap: 4 }}>
        <div className="row" style={{ flexWrap: "nowrap" }}>
          <select value={value} disabled={disabled} onChange={(e) => onChange(e.target.value ? [e.target.value] : [])}>
            <option value="">{placeholder ?? "Select a data product…"}</option>
            {options.map((p) => (
              <option key={p.dataId} value={p.dataId}>
                {productLabel(p)}
              </option>
            ))}
          </select>
          {type === "FILE" && (
            <button
              type="button"
              className="small"
              disabled={disabled || uploading}
              title="Upload a file from this computer to your Airavata storage"
              onClick={() =>
                pickFile(async (file) => {
                  setUploading(true);
                  setError(null);
                  try {
                    const product = await uploadToAiravataStorage(file);
                    await onUploaded?.();
                    onChange([product.dataId]);
                  } catch (e) {
                    setError(`Uploading ${file.name} failed: ${errorText(e)}`);
                  } finally {
                    setUploading(false);
                  }
                })
              }
            >
              {uploading ? "Uploading…" : "Upload…"}
            </button>
          )}
        </div>
        {error && <span className="small" style={{ color: "var(--danger)" }}>{error}</span>}
      </div>
    );
  }
  if (type === "FILE_LIST")
    return (
      <select
        multiple
        disabled={disabled}
        value={values}
        size={Math.min(6, Math.max(3, products.length))}
        onChange={(e) => onChange(Array.from(e.target.selectedOptions, (o) => o.value))}
      >
        {products
          .filter((p) => p.isFile)
          .map((p) => (
            <option key={p.dataId} value={p.dataId}>
              {productLabel(p)}
            </option>
          ))}
      </select>
    );
  if (type === "BOOLEAN")
    return (
      <select value={value} disabled={disabled} onChange={(e) => onChange(e.target.value ? [e.target.value] : [])}>
        <option value="">{placeholder ?? "Unset"}</option>
        <option value="true">true</option>
        <option value="false">false</option>
      </select>
    );
  return (
    <input
      type={type === "INTEGER" || type === "FLOAT" ? "number" : "text"}
      step={type === "INTEGER" ? "1" : type === "FLOAT" ? "any" : undefined}
      value={value}
      disabled={disabled}
      placeholder={placeholder}
      onChange={(e) => onChange(e.target.value === "" ? [] : [e.target.value])}
    />
  );
}

export interface GraphNode {
  key: string;
  name: string;
  // A second line, such as the application the step runs.
  sub?: string | null;
  // Keys of the steps this one reads from.
  upstream: string[];
  status?: string | null;
}

const NODE_W = 168;
const NODE_H = 52;
const GAP_X = 56;
const GAP_Y = 18;

// WorkflowGraph draws the steps left to right, each column one step further from the
// steps that read from nothing, with an edge from every step to each step reading it.
export function WorkflowGraph({ nodes, onSelect }: { nodes: GraphNode[]; onSelect?: (key: string) => void }) {
  if (nodes.length === 0) return <div className="empty">No steps yet.</div>;
  const depth = depths(nodes.map((n) => ({ name: n.key, upstream: n.upstream })));
  const columns: GraphNode[][] = [];
  for (const n of nodes) (columns[depth.get(n.key) ?? 0] ??= []).push(n);
  const pos = new Map<string, { x: number; y: number }>();
  const tallest = Math.max(...columns.map((c) => c?.length ?? 0));
  const height = tallest * NODE_H + (tallest - 1) * GAP_Y;
  columns.forEach((col, ci) => {
    const colHeight = col.length * NODE_H + (col.length - 1) * GAP_Y;
    col.forEach((n, ri) =>
      pos.set(n.key, { x: ci * (NODE_W + GAP_X), y: (height - colHeight) / 2 + ri * (NODE_H + GAP_Y) }),
    );
  });
  const width = columns.length * NODE_W + (columns.length - 1) * GAP_X;
  const pad = 8;
  const color = (status?: string | null) => {
    const tone = statusTone(status);
    return tone ? `var(--${tone})` : "var(--border-strong)";
  };

  return (
    <div style={{ overflowX: "auto" }}>
      <svg
        width={width + pad * 2}
        height={height + pad * 2}
        viewBox={`${-pad} ${-pad} ${width + pad * 2} ${height + pad * 2}`}
        role="img"
        aria-label="Workflow steps"
        style={{ display: "block", fontFamily: "inherit" }}
      >
        <defs>
          <marker id="wf-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto">
            <path d="M0 0L10 5L0 10z" fill="var(--muted)" />
          </marker>
        </defs>
        {nodes.flatMap((n) =>
          [...new Set(n.upstream)].map((up) => {
            const a = pos.get(up);
            const b = pos.get(n.key);
            if (!a || !b) return null;
            const x1 = a.x + NODE_W;
            const y1 = a.y + NODE_H / 2;
            const x2 = b.x - 2;
            const y2 = b.y + NODE_H / 2;
            const mid = (x1 + x2) / 2;
            return (
              <path
                key={`${up}-${n.key}`}
                d={`M${x1} ${y1}C${mid} ${y1} ${mid} ${y2} ${x2} ${y2}`}
                fill="none"
                stroke="var(--muted)"
                strokeWidth={1.4}
                markerEnd="url(#wf-arrow)"
              />
            );
          }),
        )}
        {nodes.map((n) => {
          const p = pos.get(n.key)!;
          return (
            <g
              key={n.key}
              transform={`translate(${p.x} ${p.y})`}
              style={{ cursor: onSelect ? "pointer" : undefined }}
              onClick={() => onSelect?.(n.key)}
            >
              <title>{[n.name, n.sub, n.status].filter(Boolean).join(" · ")}</title>
              <rect width={NODE_W} height={NODE_H} rx={10} fill="var(--surface-2)" stroke={color(n.status)} strokeWidth={n.status ? 2 : 1} />
              <text x={12} y={21} fontSize={13} fontWeight={600} fill="var(--text)">
                {clip(n.name, 20)}
              </text>
              <text x={12} y={39} fontSize={11.5} fill="var(--muted)">
                {clip([n.sub, n.status].filter(Boolean).join(" · "), 24)}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}

const clip = (s: string, n: number) => (s.length > n ? `${s.slice(0, n - 1)}…` : s);
