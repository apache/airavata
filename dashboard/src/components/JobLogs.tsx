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

import { useCallback, useEffect, useRef, useState } from "react";
import { api, errorText } from "@/lib/api";
import type { LogChunk, LogStream } from "@/lib/training";
import { Alert, Tabs } from "./ui";

const POLL_MS = 3000;
// What is read when a log is opened, and each time earlier output is asked for.
const PAGE_BYTES = 64 * 1024;
// How much one follow read may bring in; a job writing faster catches up over reads.
const FOLLOW_BYTES = 256 * 1024;
// How much of a log is kept on the page. Older output is dropped from the top as new
// output arrives, and can be loaded again.
const KEEP_CHARS = 2_000_000;

const encoder = new TextEncoder();

interface View {
  text: string;
  // The byte offsets of the first byte shown and of the next byte to read.
  start: number;
  next: number;
  exists: boolean;
  size: number;
  path: string;
  live: boolean;
}

// JobLogs shows an attempt's stdout or stderr as written on its cluster: the tail when
// opened, then, while the attempt runs, whatever the job writes next.
export function JobLogs({ runId, attempt, hasJob }: { runId: string; attempt: number; hasJob: boolean }) {
  const [stream, setStream] = useState<LogStream>("stdout");
  const [view, setView] = useState<View | null>(null);
  const [follow, setFollow] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const preRef = useRef<HTMLPreElement>(null);
  // Whether the reader is at the bottom, so new output keeps them there; scrolling up
  // to read stops that until they come back down.
  const pinned = useRef(true);
  // Reads in flight belong to one log; a response for another is dropped.
  const generation = useRef(0);
  const viewRef = useRef<View | null>(null);
  viewRef.current = view;

  const base = `/api/v1/training-runs/${runId}/logs/${stream}`;
  const read = useCallback(
    (params: Record<string, number>) =>
      api.get<LogChunk>(`${base}?${new URLSearchParams({ attempt: String(attempt), ...stringify(params) })}`),
    [base, attempt],
  );

  // Open the tail whenever the log shown changes.
  useEffect(() => {
    const gen = ++generation.current;
    setView(null);
    setError(null);
    pinned.current = true;
    if (!hasJob) return;
    read({ limit: PAGE_BYTES })
      .then((c) => {
        if (gen === generation.current) setView(fromChunk(c));
      })
      .catch((e) => gen === generation.current && setError(errorText(e)));
  }, [read, hasJob]);

  // Follow: read on from the last byte while the attempt may still write.
  const following = follow && !!view && (view.live || view.next < view.size);
  useEffect(() => {
    if (!following) return;
    const gen = generation.current;
    let inFlight = false;
    const tick = async () => {
      const v = viewRef.current;
      if (!v || inFlight) return;
      inFlight = true;
      try {
        const c = await read({ offset: v.next, limit: FOLLOW_BYTES });
        if (gen !== generation.current) return;
        setError(null);
        // A file smaller than what was read already was truncated or rewritten: start
        // again from its tail rather than show a mix of both.
        if (c.size < v.next) {
          setView(fromChunk(await read({ limit: PAGE_BYTES })));
          return;
        }
        setView((cur) => (cur ? append(cur, c) : fromChunk(c)));
      } catch (e) {
        if (gen === generation.current) setError(errorText(e));
      } finally {
        inFlight = false;
      }
    };
    const id = setInterval(() => void tick(), POLL_MS);
    return () => clearInterval(id);
  }, [following, read]);

  // Keep the newest output in sight while the reader is at the bottom.
  useEffect(() => {
    const pre = preRef.current;
    if (pre && pinned.current) pre.scrollTop = pre.scrollHeight;
  }, [view?.text]);

  const loadEarlier = async () => {
    const v = viewRef.current;
    if (!v || v.start === 0) return;
    const gen = generation.current;
    const from = Math.max(0, v.start - PAGE_BYTES);
    setBusy(true);
    try {
      const c = await read({ offset: from, limit: v.start - from });
      if (gen !== generation.current) return;
      const pre = preRef.current;
      const before = pre?.scrollHeight ?? 0;
      setView((cur) => (cur ? { ...cur, text: c.data + cur.text, start: c.offset } : cur));
      // Hold the reader's place as the earlier text pushes it down.
      requestAnimationFrame(() => {
        if (pre) pre.scrollTop += pre.scrollHeight - before;
      });
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  };

  const fileName = `attempt-${attempt}-${stream}.txt`;
  const download = async () => {
    setError(null);
    try {
      await api.download(`${base}/download?attempt=${attempt}`, fileName);
    } catch (e) {
      setError(errorText(e));
    }
  };
  const open = async () => {
    setError(null);
    try {
      await api.openInTab(`${base}/download?attempt=${attempt}`);
    } catch (e) {
      setError(errorText(e));
    }
  };

  return (
    <div className="stack job-logs">
      <div className="row job-logs-bar">
        <Tabs
          value={stream}
          onChange={setStream}
          tabs={[
            { key: "stdout", label: "stdout" },
            { key: "stderr", label: "stderr" },
          ]}
        />
        <span className="row" style={{ marginLeft: "auto" }}>
          {view?.live && (
            <label className="row small">
              <input type="checkbox" checked={follow} onChange={(e) => setFollow(e.target.checked)} />
              Follow
              {following && <span className="dot ok pulse" />}
            </label>
          )}
          {view && view.start > 0 && (
            <button className="small" disabled={busy} onClick={() => void loadEarlier()}>
              {busy ? "Loading…" : "Load earlier"}
            </button>
          )}
          <button className="small" disabled={!view?.exists} onClick={() => void open()} title="Open the whole file">
            Open
          </button>
          <button className="small" disabled={!view?.exists} onClick={() => void download()}>
            Download
          </button>
        </span>
      </div>
      <Alert>{error}</Alert>
      {!hasJob ? (
        <div className="muted small">This attempt has no job yet, so it has no logs.</div>
      ) : !view ? (
        !error && <div className="muted small">Loading…</div>
      ) : !view.exists ? (
        <div className="muted small">
          No {stream}.txt yet. Slurm creates it when the job starts{view.live ? "; this updates when it does." : "."}
        </div>
      ) : (
        <>
          <pre
            ref={preRef}
            className="block job-log"
            onScroll={(e) => {
              const el = e.currentTarget;
              pinned.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
            }}
          >
            {view.start > 0 && <span className="muted">… {formatBytes(view.start)} earlier not shown{"\n"}</span>}
            {view.text || <span className="muted">(empty)</span>}
          </pre>
          <div className="small muted mono" title={view.path}>
            {view.path} · {formatBytes(view.size)}
          </div>
        </>
      )}
    </div>
  );
}

function stringify(params: Record<string, number>): Record<string, string> {
  return Object.fromEntries(Object.entries(params).map(([k, v]) => [k, String(v)]));
}

function fromChunk(c: LogChunk): View {
  return {
    text: c.data,
    start: c.offset,
    next: c.nextOffset,
    exists: c.exists,
    size: c.size,
    path: c.path,
    live: c.live,
  };
}

// append adds a follow read to what is shown, dropping the oldest output once there is
// more than the page keeps.
function append(v: View, c: LogChunk): View {
  let text = v.text + c.data;
  let start = v.start;
  if (text.length > KEEP_CHARS) {
    const cut = text.indexOf("\n", text.length - KEEP_CHARS) + 1 || text.length - KEEP_CHARS;
    start += encoder.encode(text.slice(0, cut)).length;
    text = text.slice(cut);
  }
  return { ...v, text, start, next: c.nextOffset, exists: c.exists, size: c.size, path: c.path, live: c.live };
}

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MiB`;
}
