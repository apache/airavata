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

// Previews of the input sequences and views of predicted structures for the structure
// prediction pages. Everything is drawn with SVG or a 2D canvas, so the dashboard takes
// no molecular-graphics dependency for the mock.

import { useEffect, useMemo, useRef, useState } from "react";
import {
  chainLetter,
  composition,
  hydropathy,
  plddtBand,
  PLDDT_BANDS,
  type Prediction,
  residueClass,
  type ResidueClass,
  RESIDUE_CLASS_LABEL,
} from "@/lib/folding";

export const RESIDUE_COLOR: Record<ResidueClass, string> = {
  hydrophobic: "#d97706",
  aromatic: "#9333ea",
  polar: "#059669",
  positive: "#2563eb",
  negative: "#dc2626",
  special: "#64748b",
  unknown: "#9ca3af",
};

const CHAIN_COLOR = ["#3b82f6", "#f97316", "#10b981", "#a855f7", "#ef4444", "#eab308"];

// ---------------------------------------------------------------------------------
// Pre-submission previews

// SequenceStrip draws one bar per residue, coloured by its chemistry: a fingerprint of
// a sequence that fits in a table cell. Chain breaks show as gaps.
export function SequenceStrip({ chains, height = 10 }: { chains: string[]; height?: number }) {
  const total = chains.reduce((n, c) => n + c.length, 0) + (chains.length - 1) * 2;
  let x = 0;
  return (
    <svg
      className="seq-strip"
      viewBox={`0 0 ${Math.max(1, total)} 1`}
      preserveAspectRatio="none"
      height={height}
      role="img"
      aria-label={`${chains.length} chain${chains.length === 1 ? "" : "s"}, ${total} residues`}
    >
      {chains.map((c, ci) => {
        const start = x;
        x += c.length + 2;
        return (
          <g key={ci}>
            {[...c].map((r, i) => (
              <rect key={i} x={start + i} y={0} width={1.02} height={1} fill={RESIDUE_COLOR[residueClass(r)]} />
            ))}
          </g>
        );
      })}
    </svg>
  );
}

export function ResidueLegend() {
  return (
    <div className="legend">
      {(Object.keys(RESIDUE_COLOR) as ResidueClass[])
        .filter((k) => k !== "unknown")
        .map((k) => (
          <span key={k}>
            <i style={{ background: RESIDUE_COLOR[k] }} />
            {RESIDUE_CLASS_LABEL[k]}
          </span>
        ))}
    </div>
  );
}

// SequenceLetters lays a sequence out ten residues to a group, numbered, each letter
// tinted by its chemistry.
export function SequenceLetters({ chains }: { chains: string[] }) {
  return (
    <div className="seq-letters">
      {chains.map((c, ci) => (
        <div key={ci}>
          {chains.length > 1 && <div className="small muted">Chain {chainLetter(ci)} · {c.length} residues</div>}
          <div className="seq-groups">
            {Array.from({ length: Math.ceil(c.length / 10) }, (_, g) => (
              <span key={g} className="seq-group">
                <span className="seq-num">{g * 10 + 1}</span>
                {[...c.slice(g * 10, g * 10 + 10)].map((r, i) => (
                  <span key={i} style={{ color: RESIDUE_COLOR[residueClass(r)] }}>
                    {r}
                  </span>
                ))}
              </span>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}

// LengthHistogram bins the batch by length, with the selected GPU's limit marked: what
// lies right of the line will not fit.
export function LengthHistogram({ lengths, limit }: { lengths: number[]; limit: number }) {
  const W = 1000;
  const H = 140;
  const pad = { l: 34, r: 10, t: 14, b: 22 };
  const longest = Math.max(50, ...lengths);
  // Scale to the data; the GPU limit is drawn only when some input comes near it.
  const showLimit = limit > 0 && limit < longest * 1.5;
  const max = showLimit ? Math.max(longest, limit) * 1.08 : longest * 1.08;
  const bins = 24;
  const width = Math.ceil(max / bins / 10) * 10;
  const counts = new Array(bins).fill(0);
  lengths.forEach((l) => counts[Math.min(bins - 1, Math.floor(l / width))]++);
  const top = Math.max(1, ...counts);
  const x = (v: number) => pad.l + (v / (width * bins)) * (W - pad.l - pad.r);
  const y = (c: number) => H - pad.b - (c / top) * (H - pad.t - pad.b);
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((f) => Math.round((f * width * bins) / 10) * 10);

  return (
    <svg className="chart" viewBox={`0 0 ${W} ${H}`} role="img" aria-label="Sequence length distribution">
      <line x1={pad.l} x2={W - pad.r} y1={H - pad.b} y2={H - pad.b} className="axis" />
      {counts.map((c, i) =>
        c ? (
          <rect
            key={i}
            x={x(i * width) + 1}
            y={y(c)}
            width={Math.max(1, x(width) - x(0) - 2)}
            height={H - pad.b - y(c)}
            rx={2}
            className={limit && (i + 1) * width > limit ? "bar over" : "bar"}
          >
            <title>
              {`${i * width}–${(i + 1) * width} residues: ${c}`}
            </title>
          </rect>
        ) : null,
      )}
      {showLimit && (
        <g>
          <line x1={x(limit)} x2={x(limit)} y1={pad.t} y2={H - pad.b} className="limit" />
          <text x={x(limit) - 4} y={pad.t + 10} textAnchor="end" className="tick">
            GPU limit {limit}
          </text>
        </g>
      )}
      {ticks.map((t) => (
        <text key={t} x={x(t)} y={H - 8} textAnchor="middle" className="tick">
          {t}
        </text>
      ))}
      {limit > 0 && !showLimit && (
        <text x={W - pad.r} y={pad.t} textAnchor="end" className="tick">
          {`All inputs well under the GPU limit (${limit})`}
        </text>
      )}
      <text x={pad.l - 6} y={y(top) + 4} textAnchor="end" className="tick">
        {top}
      </text>
      <text x={pad.l - 6} y={H - pad.b} textAnchor="end" className="tick">
        0
      </text>
    </svg>
  );
}

// HydropathyPlot is the Kyte–Doolittle profile; long stretches above 1.6 suggest
// transmembrane helices, which predict with lower confidence outside a membrane.
export function HydropathyPlot({ seq }: { seq: string }) {
  const values = useMemo(() => hydropathy(seq, 9), [seq]);
  const W = 800;
  const H = 120;
  const pad = { l: 28, r: 6, t: 8, b: 18 };
  const x = (i: number) => pad.l + (i / Math.max(1, values.length - 1)) * (W - pad.l - pad.r);
  const y = (v: number) => pad.t + ((4.5 - v) / 9) * (H - pad.t - pad.b);
  const path = values.map((v, i) => `${i ? "L" : "M"}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join("");
  return (
    <svg className="chart" viewBox={`0 0 ${W} ${H}`} role="img" aria-label="Hydropathy profile">
      <rect x={pad.l} y={y(4.5)} width={W - pad.l - pad.r} height={y(1.6) - y(4.5)} className="band-warn" />
      <line x1={pad.l} x2={W - pad.r} y1={y(0)} y2={y(0)} className="axis" />
      <path d={path} className="line" />
      <text x={pad.l - 4} y={y(4.5) + 8} textAnchor="end" className="tick">
        4.5
      </text>
      <text x={pad.l - 4} y={y(0) + 3} textAnchor="end" className="tick">
        0
      </text>
      <text x={pad.l - 4} y={y(-4.5)} textAnchor="end" className="tick">
        −4.5
      </text>
      <text x={pad.l} y={H - 4} className="tick">
        1
      </text>
      <text x={W - pad.r} y={H - 4} textAnchor="end" className="tick">
        {seq.length}
      </text>
    </svg>
  );
}

export function CompositionBars({ seq }: { seq: string }) {
  const comp = composition(seq);
  const top = Math.max(1, ...comp.map((c) => c.count));
  return (
    <div className="comp-bars">
      {comp.map((c) => (
        <div key={c.residue} className="comp-row" title={`${c.residue}: ${c.count} (${((c.count / seq.length) * 100).toFixed(1)}%)`}>
          <span className="mono">{c.residue}</span>
          <span className="comp-track">
            <span style={{ width: `${(c.count / top) * 100}%`, background: RESIDUE_COLOR[residueClass(c.residue)] }} />
          </span>
          <span className="small muted">{((c.count / seq.length) * 100).toFixed(1)}%</span>
        </div>
      ))}
    </div>
  );
}

// ---------------------------------------------------------------------------------
// Predicted structure views

export type ColorMode = "plddt" | "chain" | "rainbow";

function residueColor(p: Prediction, i: number, mode: ColorMode): string {
  if (mode === "plddt") return plddtBand(p.plddt[i]).color;
  if (mode === "chain") return CHAIN_COLOR[p.chainOf[i] % CHAIN_COLOR.length];
  const t = i / Math.max(1, p.coords.length - 1);
  return `hsl(${Math.round(240 - 240 * t)} 75% 52%)`;
}

type M3 = number[];
const mul = (a: M3, b: M3): M3 => {
  const r = new Array(9).fill(0);
  for (let i = 0; i < 3; i++) for (let j = 0; j < 3; j++) for (let k = 0; k < 3; k++) r[i * 3 + j] += a[i * 3 + k] * b[k * 3 + j];
  return r;
};
const rotY = (t: number): M3 => [Math.cos(t), 0, Math.sin(t), 0, 1, 0, -Math.sin(t), 0, Math.cos(t)];
const rotX = (t: number): M3 => [1, 0, 0, 0, Math.cos(t), -Math.sin(t), 0, Math.sin(t), Math.cos(t)];

// StructureViewer draws the Cα trace as a depth-sorted tube: drag to rotate, scroll to
// zoom, hover for a residue. `highlight` marks a residue picked elsewhere, such as on
// the pLDDT plot.
export function StructureViewer({
  prediction,
  mode,
  highlight,
  onHover,
}: {
  prediction: Prediction;
  mode: ColorMode;
  highlight: number | null;
  onHover: (i: number | null) => void;
}) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const rot = useRef<M3>(mul(rotX(-0.35), rotY(0.6)));
  const zoom = useRef(1);
  const dirty = useRef(true);
  const projected = useRef<{ x: number; y: number; i: number }[]>([]);
  const [spin, setSpin] = useState(false);
  const [tip, setTip] = useState<{ x: number; y: number; i: number } | null>(null);
  const hoverRef = useRef(onHover);
  hoverRef.current = onHover;

  // Spin by default unless the viewer prefers reduced motion.
  useEffect(() => {
    setSpin(!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches);
  }, []);

  const centred = useMemo(() => {
    const c = prediction.coords;
    const m = c.reduce((s, p) => [s[0] + p[0], s[1] + p[1], s[2] + p[2]], [0, 0, 0]).map((v) => v / c.length);
    const pts = c.map((p) => [p[0] - m[0], p[1] - m[1], p[2] - m[2]]);
    // Frame the bulk of the fold rather than the farthest loose terminus.
    const dists = pts.map((p) => Math.hypot(p[0], p[1], p[2])).sort((a, b) => a - b);
    const radius = Math.max(8, dists[Math.floor(dists.length * 0.95)] ?? 8);
    // A Catmull-Rom spline through the Cα atoms, SUB points per residue step, so the
    // trace reads as a smooth backbone. owner is the residue each piece belongs to.
    const SUB = 4;
    const smooth: number[][] = [];
    const owner: number[] = [];
    const joins: boolean[] = [];
    const chain = prediction.chainOf;
    for (let i = 0; i < pts.length - 1; i++) {
      if (chain[i] !== chain[i + 1]) continue;
      const p0 = pts[i > 0 && chain[i - 1] === chain[i] ? i - 1 : i];
      const p1 = pts[i];
      const p2 = pts[i + 1];
      const p3 = pts[i + 2 < pts.length && chain[i + 2] === chain[i] ? i + 2 : i + 1];
      for (let k = 0; k < SUB; k++) {
        const t = k / SUB;
        const t2 = t * t;
        const t3 = t2 * t;
        smooth.push(
          [0, 1, 2].map(
            (d) =>
              0.5 *
              (2 * p1[d] + (-p0[d] + p2[d]) * t + (2 * p0[d] - 5 * p1[d] + 4 * p2[d] - p3[d]) * t2 + (-p0[d] + 3 * p1[d] - 3 * p2[d] + p3[d]) * t3),
          ),
        );
        owner.push(t < 0.5 ? i : i + 1);
        joins.push(k > 0 || (i > 0 && chain[i - 1] === chain[i]));
      }
      if (i + 2 >= pts.length || chain[i + 2] !== chain[i]) {
        smooth.push(p2);
        owner.push(i + 1);
        joins.push(true);
      }
    }
    return { pts, radius, smooth, owner, joins };
  }, [prediction]);

  useEffect(() => {
    dirty.current = true;
  }, [mode, highlight, centred]);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    let frame = 0;
    let last = performance.now();
    const draw = (now: number) => {
      frame = requestAnimationFrame(draw);
      const dt = Math.min(64, now - last);
      last = now;
      if (spin) {
        rot.current = mul(rotY(dt * 0.0004), rot.current);
        dirty.current = true;
      }
      if (!dirty.current) return;
      dirty.current = false;

      const dpr = window.devicePixelRatio || 1;
      const w = canvas.clientWidth;
      const h = canvas.clientHeight;
      if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
        canvas.width = Math.round(w * dpr);
        canvas.height = Math.round(h * dpr);
      }
      const ctx = canvas.getContext("2d");
      if (!ctx) return;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, w, h);

      const R = rot.current;
      const s = ((Math.min(w, h) / 2) * 0.88 * zoom.current) / centred.radius;
      const pts = centred.pts.map(([x, y, z]) => [
        R[0] * x + R[1] * y + R[2] * z,
        R[3] * x + R[4] * y + R[5] * z,
        R[6] * x + R[7] * y + R[8] * z,
      ]);
      const sx = (p: number[]) => w / 2 + p[0] * s;
      const sy = (p: number[]) => h / 2 - p[1] * s;
      projected.current = pts.map((p, i) => ({ x: sx(p), y: sy(p), i }));

      const rotate = ([x, y, z]: number[]) => [
        R[0] * x + R[1] * y + R[2] * z,
        R[3] * x + R[4] * y + R[5] * z,
        R[6] * x + R[7] * y + R[8] * z,
      ];
      const sm = centred.smooth.map(rotate);
      const segs: { k: number; z: number }[] = [];
      for (let k = 1; k < sm.length; k++) if (centred.joins[k]) segs.push({ k, z: (sm[k - 1][2] + sm[k][2]) / 2 });
      segs.sort((a, b) => a.z - b.z);
      ctx.lineCap = "round";
      for (const { k, z } of segs) {
        const i = centred.owner[k];
        const depth = Math.min(1, Math.max(0, (z / centred.radius + 1) / 2)); // 0 far .. 1 near
        const ss = prediction.secondary[i];
        ctx.globalAlpha = 0.3 + 0.7 * depth;
        ctx.strokeStyle = residueColor(prediction, i, mode);
        ctx.lineWidth = (ss === "H" ? 5.5 : ss === "E" ? 5 : 2.8) * (0.7 + 0.5 * depth) * Math.sqrt(zoom.current);
        ctx.beginPath();
        ctx.moveTo(sx(sm[k - 1]), sy(sm[k - 1]));
        ctx.lineTo(sx(sm[k]), sy(sm[k]));
        ctx.stroke();
      }
      ctx.globalAlpha = 1;
      if (highlight != null && pts[highlight]) {
        const p = pts[highlight];
        ctx.beginPath();
        ctx.arc(sx(p), sy(p), 7, 0, Math.PI * 2);
        ctx.lineWidth = 2.5;
        ctx.strokeStyle = getComputedStyle(canvas).color;
        ctx.stroke();
      }
    };
    frame = requestAnimationFrame(draw);
    const ro = new ResizeObserver(() => (dirty.current = true));
    ro.observe(canvas);
    return () => {
      cancelAnimationFrame(frame);
      ro.disconnect();
    };
  }, [centred, prediction, mode, highlight, spin]);

  // Pointer drag rotates; the wheel zooms.
  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    let drag: { x: number; y: number } | null = null;
    const down = (e: PointerEvent) => {
      drag = { x: e.clientX, y: e.clientY };
      canvas.setPointerCapture(e.pointerId);
    };
    const move = (e: PointerEvent) => {
      const rect = canvas.getBoundingClientRect();
      if (drag) {
        const dx = e.clientX - drag.x;
        const dy = e.clientY - drag.y;
        drag = { x: e.clientX, y: e.clientY };
        rot.current = mul(mul(rotY(dx * 0.01), rotX(dy * 0.01)), rot.current);
        dirty.current = true;
        setTip(null);
        return;
      }
      const mx = e.clientX - rect.left;
      const my = e.clientY - rect.top;
      let best: { x: number; y: number; i: number } | null = null;
      let bestD = 10;
      for (const p of projected.current) {
        const d = Math.hypot(p.x - mx, p.y - my);
        if (d < bestD) {
          bestD = d;
          best = p;
        }
      }
      setTip(best);
      hoverRef.current(best ? best.i : null);
    };
    const up = () => (drag = null);
    const leave = () => {
      setTip(null);
      hoverRef.current(null);
    };
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      zoom.current = Math.min(4, Math.max(0.4, zoom.current * Math.exp(-e.deltaY * 0.0015)));
      dirty.current = true;
    };
    canvas.addEventListener("pointerdown", down);
    canvas.addEventListener("pointermove", move);
    canvas.addEventListener("pointerup", up);
    canvas.addEventListener("pointerleave", leave);
    canvas.addEventListener("wheel", wheel, { passive: false });
    return () => {
      canvas.removeEventListener("pointerdown", down);
      canvas.removeEventListener("pointermove", move);
      canvas.removeEventListener("pointerup", up);
      canvas.removeEventListener("pointerleave", leave);
      canvas.removeEventListener("wheel", wheel);
    };
  }, []);

  const tipResidue = tip ? prediction.residues[tip.i] : null;
  let tipNumber = 0;
  if (tip) for (let k = tip.i; k >= 0 && prediction.chainOf[k] === prediction.chainOf[tip.i]; k--) tipNumber++;

  return (
    <div className="mol-viewer">
      <canvas ref={canvasRef} aria-label="Predicted structure, drag to rotate" />
      {tip && tipResidue && (
        <div className="mol-tip" style={{ left: tip.x + 12, top: tip.y + 12 }}>
          <strong>
            {tipResidue}
            {tipNumber}
          </strong>
          {new Set(prediction.chainOf).size > 1 && <> · chain {chainLetter(prediction.chainOf[tip.i])}</>}
          <br />
          pLDDT {prediction.plddt[tip.i].toFixed(1)} · {prediction.secondary[tip.i] === "H" ? "helix" : prediction.secondary[tip.i] === "E" ? "strand" : "loop"}
        </div>
      )}
      <div className="mol-controls">
        <button className="small" onClick={() => setSpin((s) => !s)} aria-pressed={spin}>
          {spin ? "Pause" : "Spin"}
        </button>
        <button
          className="small"
          onClick={() => {
            rot.current = mul(rotX(-0.35), rotY(0.6));
            zoom.current = 1;
            dirty.current = true;
          }}
        >
          Reset view
        </button>
      </div>
    </div>
  );
}

export function PlddtLegend() {
  return (
    <div className="legend">
      {PLDDT_BANDS.map((b) => (
        <span key={b.label}>
          <i style={{ background: b.color }} />
          {b.label}
        </span>
      ))}
    </div>
  );
}

// PlddtPlot is per-residue confidence along the sequence, over the four confidence
// bands. Hovering it marks the residue in the structure.
export function PlddtPlot({
  prediction,
  highlight,
  onHover,
}: {
  prediction: Prediction;
  highlight: number | null;
  onHover: (i: number | null) => void;
}) {
  const W = 600;
  const H = 150;
  const pad = { l: 30, r: 8, t: 8, b: 20 };
  const n = prediction.plddt.length;
  const x = (i: number) => pad.l + (i / Math.max(1, n - 1)) * (W - pad.l - pad.r);
  const y = (v: number) => pad.t + ((100 - v) / 100) * (H - pad.t - pad.b);
  const path = prediction.plddt.map((v, i) => `${i ? "L" : "M"}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join("");
  const breaks = prediction.chainOf.flatMap((c, i) => (i > 0 && c !== prediction.chainOf[i - 1] ? [i] : []));
  const svgRef = useRef<SVGSVGElement>(null);

  return (
    <svg
      ref={svgRef}
      className="chart"
      viewBox={`0 0 ${W} ${H}`}
      role="img"
      aria-label="Predicted LDDT per residue"
      onMouseMove={(e) => {
        const r = svgRef.current?.getBoundingClientRect();
        if (!r) return;
        const vx = ((e.clientX - r.left) / r.width) * W;
        const i = Math.round(((vx - pad.l) / (W - pad.l - pad.r)) * (n - 1));
        onHover(i >= 0 && i < n ? i : null);
      }}
      onMouseLeave={() => onHover(null)}
    >
      {[
        [100, 90],
        [90, 70],
        [70, 50],
        [50, 0],
      ].map(([a, b]) => (
        <rect key={a} x={pad.l} y={y(a)} width={W - pad.l - pad.r} height={y(b) - y(a)} fill={plddtBand(b).color} opacity={0.14} />
      ))}
      {breaks.map((b) => (
        <line key={b} x1={x(b)} x2={x(b)} y1={pad.t} y2={H - pad.b} className="limit" />
      ))}
      <path d={path} className="line" />
      {highlight != null && highlight < n && (
        <g>
          <line x1={x(highlight)} x2={x(highlight)} y1={pad.t} y2={H - pad.b} className="cursor" />
          <circle cx={x(highlight)} cy={y(prediction.plddt[highlight])} r={3.5} fill={plddtBand(prediction.plddt[highlight]).color} className="dot-ring" />
        </g>
      )}
      {[100, 70, 50, 0].map((v) => (
        <text key={v} x={pad.l - 5} y={y(v) + 3} textAnchor="end" className="tick">
          {v}
        </text>
      ))}
      <text x={pad.l} y={H - 5} className="tick">
        1
      </text>
      <text x={W - pad.r} y={H - 5} textAnchor="end" className="tick">
        {n}
      </text>
    </svg>
  );
}

// PaeHeatmap is the predicted aligned error between every pair of residues: dark green
// is confident relative placement, white is not. Off-diagonal blocks show whether
// domains or chains are placed confidently against each other.
export function PaeHeatmap({ prediction }: { prediction: Prediction }) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const n = prediction.plddt.length;
  const [hover, setHover] = useState<{ a: number; b: number } | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    canvas.width = n;
    canvas.height = n;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    const img = ctx.createImageData(n, n);
    for (let k = 0; k < n * n; k++) {
      const t = Math.min(1, prediction.pae[k] / 30);
      img.data[k * 4] = 15 + t * 230;
      img.data[k * 4 + 1] = 90 + t * 160;
      img.data[k * 4 + 2] = 40 + t * 205;
      img.data[k * 4 + 3] = 255;
    }
    ctx.putImageData(img, 0, 0);
  }, [prediction, n]);

  const breaks = prediction.chainOf.flatMap((c, i) => (i > 0 && c !== prediction.chainOf[i - 1] ? [i] : []));

  return (
    <div className="pae">
      <div className="pae-map">
        <canvas
          ref={canvasRef}
          onMouseMove={(e) => {
            const r = e.currentTarget.getBoundingClientRect();
            const b = Math.floor(((e.clientX - r.left) / r.width) * n);
            const a = Math.floor(((e.clientY - r.top) / r.height) * n);
            setHover(a >= 0 && b >= 0 && a < n && b < n ? { a, b } : null);
          }}
          onMouseLeave={() => setHover(null)}
          aria-label="Predicted aligned error"
        />
        {breaks.map((b) => (
          <span key={b} className="pae-break" style={{ left: `${(b / n) * 100}%`, top: `${(b / n) * 100}%` }} />
        ))}
      </div>
      <div className="pae-side">
        <div className="pae-scale">
          <span className="pae-gradient" />
          <span className="small muted">0 Å</span>
          <span className="small muted" style={{ marginLeft: "auto" }}>
            30 Å
          </span>
        </div>
        <p className="small muted" style={{ margin: 0 }}>
          {hover ? (
            <>
              Aligned on residue <strong>{hover.a + 1}</strong>, residue <strong>{hover.b + 1}</strong> is placed within{" "}
              <strong>{prediction.pae[hover.a * n + hover.b].toFixed(1)} Å</strong>.
            </>
          ) : (
            "Rows: aligned residue. Columns: scored residue. Hover to read the expected position error."
          )}
        </p>
      </div>
    </div>
  );
}
