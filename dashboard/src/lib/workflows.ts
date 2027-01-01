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

// Helpers for the Workflows pages: value documents, type compatibility, step ordering,
// and the editor's model of a workflow template.

import type {
  InputType,
  OutputType,
  Template,
  WorkflowInput,
  WorkflowOutput,
  WorkflowStep,
  WorkflowTemplate,
  WorkflowTemplateRequest,
} from "./types";

// ---- Value documents --------------------------------------------------------------
//
// Workflow input defaults, constants and run input values are JSON documents, either
// {"value": "<string>"} or {"values": ["<string>", ...]}. A file value is a data product
// id. FILE_LIST takes the list form; everything else the single form.

// isIntegerText reports whether text is a whole-number literal (optional sign, digits only).
export const isIntegerText = (v: string) => /^[+-]?\d+$/.test(v.trim());

// normalizeIntegerText gives the canonical digits for integer text: no plus sign, no leading zeroes.
export const normalizeIntegerText = (v: string) => v.trim().replace(/^\+/, "").replace(/^(-?)0+(?=\d)/, "$1").replace(/^-0$/, "0");

export function encodeValue(type: InputType | null, values: string[]): string {
  if (type === "FILE_LIST") return JSON.stringify({ values });
  const raw = values[0] ?? "";
  return JSON.stringify({ value: type === "INTEGER" && isIntegerText(raw) ? normalizeIntegerText(raw) : raw });
}

// decodeValue reads a value document back into its strings; anything it cannot read
// comes back as itself, so a hand-written value is not lost.
export function decodeValue(doc: string | null | undefined): string[] {
  if (!doc) return [];
  try {
    const parsed = JSON.parse(doc) as { value?: unknown; values?: unknown };
    if (Array.isArray(parsed.values)) return parsed.values.map(String);
    if (parsed.value !== undefined && parsed.value !== null) return [String(parsed.value)];
    if (parsed && typeof parsed === "object" && "value" in parsed) return [];
  } catch {}
  return [doc];
}

// isSet reports whether an editor value holds anything worth sending.
export const isSet = (values: string[]) => values.some((v) => v.trim() !== "");

// badInteger reports whether a set INTEGER value is not a whole number.
export const badInteger = (t: InputType | null, v?: string[]) => t === "INTEGER" && !!v && isSet(v) && !isIntegerText(v[0] ?? "");

// processValue turns a workflow value document into the value a process input mapping
// takes. Launch reads a FILE or DIRECTORY input's value as a bare data product id; a
// FILE_LIST keeps the list document; other values keep the document as it is.
export function processValue(type: InputType | null, doc: string): string {
  const values = decodeValue(doc);
  if (type === "FILE" || type === "DIRECTORY") return values[0] ?? "";
  if (type === "FILE_LIST") return JSON.stringify({ values });
  return doc;
}

// feeds mirrors the server: FILE feeds FILE or FILE_LIST, FILE_LIST feeds FILE_LIST, and
// DIRECTORY feeds DIRECTORY.
export function feeds(out: OutputType | null, input: InputType | null): boolean {
  if (out === "FILE") return input === "FILE" || input === "FILE_LIST";
  if (out === "FILE_LIST") return input === "FILE_LIST";
  if (out === "DIRECTORY") return input === "DIRECTORY";
  return false;
}

// ---- Step ordering ----------------------------------------------------------------

// depths gives each step its distance from the steps that read from nothing, by step
// name: a step sits one past the deepest step it reads from. Steps caught in a cycle
// (which the server refuses) are placed at depth 0.
export function depths(steps: { name: string; upstream: string[] }[]): Map<string, number> {
  const byName = new Map(steps.map((s) => [s.name, s]));
  const out = new Map<string, number>();
  const visiting = new Set<string>();
  const visit = (name: string): number => {
    const known = out.get(name);
    if (known !== undefined) return known;
    if (visiting.has(name)) return 0;
    visiting.add(name);
    let d = 0;
    for (const up of byName.get(name)?.upstream ?? []) if (byName.has(up)) d = Math.max(d, visit(up) + 1);
    visiting.delete(name);
    out.set(name, d);
    return d;
  };
  steps.forEach((s) => visit(s.name));
  return out;
}

// stepOrder returns a template's steps with every step after those it reads from.
export function stepOrder(template: WorkflowTemplate): WorkflowStep[] {
  const d = depths(
    template.steps.map((s) => ({ name: s.stepName, upstream: s.upstreamStepInputMappings.map((m) => m.upstreamStepName) })),
  );
  return [...template.steps].sort((a, b) => (d.get(a.stepName) ?? 0) - (d.get(b.stepName) ?? 0) || a.stepName.localeCompare(b.stepName));
}

// readDownstream returns, by step id, the names of the step's outputs a later step reads.
// Those outputs must be tracked on the step's process so the engine can pass them on.
export function readDownstream(template: WorkflowTemplate): Map<string, Set<string>> {
  const out = new Map<string, Set<string>>();
  for (const s of template.steps)
    for (const m of s.upstreamStepInputMappings) {
      const id = m.upstreamStepId ?? "";
      if (!out.has(id)) out.set(id, new Set());
      out.get(id)!.add(m.upstreamOutputName);
    }
  return out;
}

// ---- The editor's model -------------------------------------------------------------
//
// The editor gives every step, workflow input and workflow output a local key, and the
// mappings point at keys, so renaming one does not break what refers to it. Names are
// written in only when the request is built.

let seq = 0;
export const newKey = () => `k${++seq}`;

export type Source =
  | { kind: "process" }
  | { kind: "upstream"; stepKey: string; output: string }
  | { kind: "workflow"; inputKey: string }
  | { kind: "constant"; values: string[] };

export interface DraftInput extends WorkflowInput {
  key: string;
  defaultValues: string[];
}

export interface DraftOutput extends WorkflowOutput {
  key: string;
}

export interface DraftStep {
  key: string;
  stepName: string;
  stepDescription: string;
  applicationTemplateId: string;
  // By application input name. An input not listed is set on each run's process.
  sources: Record<string, Source>;
  // By application output name: the key of the workflow output it is published as.
  publishes: Record<string, string>;
}

export interface Draft {
  name: string;
  description: string;
  version: string;
  inputs: DraftInput[];
  outputs: DraftOutput[];
  steps: DraftStep[];
}

export function emptyDraft(): Draft {
  return { name: "", description: "", version: "1", inputs: [], outputs: [], steps: [] };
}

export function emptyStep(n: number): DraftStep {
  return { key: newKey(), stepName: `step${n}`, stepDescription: "", applicationTemplateId: "", sources: {}, publishes: {} };
}

// draftFrom turns a saved template into the editor's model.
export function draftFrom(t: WorkflowTemplate): Draft {
  const inputs: DraftInput[] = t.workflowInputs.map((i) => ({ ...i, key: newKey(), defaultValues: decodeValue(i.defaultValue) }));
  const outputs: DraftOutput[] = t.workflowOutputs.map((o) => ({ ...o, key: newKey() }));
  const inputKey = new Map(inputs.map((i) => [i.inputName, i.key]));
  const outputKey = new Map(outputs.map((o) => [o.outputName, o.key]));
  const stepKey = new Map(t.steps.map((s) => [s.stepName, newKey()]));

  const steps = t.steps.map((s): DraftStep => {
    const sources: Record<string, Source> = {};
    for (const m of s.upstreamStepInputMappings)
      sources[m.stepInputName] = { kind: "upstream", stepKey: stepKey.get(m.upstreamStepName) ?? "", output: m.upstreamOutputName };
    for (const m of s.workflowInputMappings)
      sources[m.stepInputName] = { kind: "workflow", inputKey: inputKey.get(m.workflowInputName) ?? "" };
    for (const m of s.constantInputMappings) sources[m.stepInputName] = { kind: "constant", values: decodeValue(m.constantValue) };
    const publishes: Record<string, string> = {};
    for (const m of s.workflowOutputMappings) publishes[m.stepOutputName] = outputKey.get(m.workflowOutputName) ?? "";
    return {
      key: stepKey.get(s.stepName)!,
      stepName: s.stepName,
      stepDescription: s.stepDescription,
      applicationTemplateId: s.applicationTemplateId,
      sources,
      publishes,
    };
  });
  return { name: t.name, description: t.description, version: t.version, inputs, outputs, steps };
}

// toRequest builds the request body from the editor's model. apps resolves an
// application template id, to type the constants of each step.
export function toRequest(d: Draft, apps: (id: string) => Template | undefined): WorkflowTemplateRequest {
  const inputName = new Map(d.inputs.map((i) => [i.key, i.inputName]));
  const outputName = new Map(d.outputs.map((o) => [o.key, o.outputName]));
  const stepName = new Map(d.steps.map((s) => [s.key, s.stepName]));
  return {
    name: d.name.trim(),
    description: d.description,
    version: d.version.trim(),
    workflowInputs: d.inputs.map(({ key: _k, defaultValues, id: _id, ...i }) => ({
      ...i,
      defaultValue: isSet(defaultValues) ? encodeValue(i.inputType, defaultValues) : null,
    })),
    workflowOutputs: d.outputs.map(({ key: _k, id: _id, ...o }) => o),
    steps: d.steps.map((s) => {
      const app = apps(s.applicationTemplateId);
      const typeOf = (name: string) => app?.inputs.find((i) => i.inputName === name)?.inputType ?? null;
      const step: WorkflowStep = {
        stepName: s.stepName.trim(),
        stepDescription: s.stepDescription,
        applicationTemplateId: s.applicationTemplateId,
        upstreamStepInputMappings: [],
        constantInputMappings: [],
        workflowInputMappings: [],
        workflowOutputMappings: [],
      };
      for (const [input, src] of Object.entries(s.sources)) {
        if (src.kind === "upstream")
          step.upstreamStepInputMappings.push({
            stepInputName: input,
            upstreamStepName: stepName.get(src.stepKey) ?? "",
            upstreamOutputName: src.output,
          });
        else if (src.kind === "workflow")
          step.workflowInputMappings.push({ stepInputName: input, workflowInputName: inputName.get(src.inputKey) ?? "" });
        else if (src.kind === "constant")
          step.constantInputMappings.push({ stepInputName: input, constantValue: encodeValue(typeOf(input), src.values) });
      }
      for (const [output, key] of Object.entries(s.publishes))
        if (key) step.workflowOutputMappings.push({ stepOutputName: output, workflowOutputName: outputName.get(key) ?? "" });
      return step;
    }),
  };
}

// problems lists what the server would refuse that the editor can see before saving, so
// the user is told while editing rather than after.
export function problems(d: Draft, apps: (id: string) => Template | undefined): string[] {
  const out: string[] = [];
  if (!d.name.trim()) out.push("The workflow needs a name.");
  if (!d.version.trim()) out.push("The workflow needs a version.");
  if (d.steps.length === 0) out.push("Add at least one step.");
  const dup = (names: string[], what: string) => {
    const seen = new Set<string>();
    for (const n of names.map((x) => x.trim())) {
      if (!n) out.push(`Every ${what} needs a name.`);
      else if (seen.has(n)) out.push(`Two ${what}s are named ${n}.`);
      seen.add(n);
    }
  };
  dup(d.steps.map((s) => s.stepName), "step");
  dup(d.inputs.map((i) => i.inputName), "workflow input");
  dup(d.outputs.map((o) => o.outputName), "workflow output");
  for (const i of d.inputs) if (!i.inputType) out.push(`Workflow input ${i.inputName || "(unnamed)"} needs a type.`);
  for (const i of d.inputs)
    if (badInteger(i.inputType, i.defaultValues))
      out.push(`Workflow input ${i.inputName || "(unnamed)"} default must be a whole number.`);
  for (const o of d.outputs) if (!o.outputType) out.push(`Workflow output ${o.outputName || "(unnamed)"} needs a type.`);

  const published = new Map<string, number>();
  for (const s of d.steps) {
    const app = apps(s.applicationTemplateId);
    if (!s.applicationTemplateId) {
      out.push(`Step ${s.stepName} needs an application.`);
      continue;
    }
    if (!app) continue;
    for (const i of app.inputs) {
      const src = s.sources[i.inputName];
      if (i.required && !i.defaultValue && (!src || src.kind === "process"))
        out.push(`Step ${s.stepName}: required input ${i.inputName} must come from an upstream step, a workflow input or a constant.`);
      if (src?.kind === "upstream" && (!src.stepKey || !src.output))
        out.push(`Step ${s.stepName}: choose the upstream step and output for ${i.inputName}.`);
      if (src?.kind === "workflow" && !src.inputKey) out.push(`Step ${s.stepName}: choose the workflow input for ${i.inputName}.`);
      if (src?.kind === "constant" && !isSet(src.values)) out.push(`Step ${s.stepName}: give a constant value for ${i.inputName}.`);
      if (src?.kind === "constant" && badInteger(i.inputType, src.values))
        out.push(`Step ${s.stepName}: constant for ${i.inputName} must be a whole number.`);
    }
    for (const key of Object.values(s.publishes)) if (key) published.set(key, (published.get(key) ?? 0) + 1);
  }
  for (const o of d.outputs) {
    const n = published.get(o.key) ?? 0;
    if (n === 0) out.push(`No step output is published as workflow output ${o.outputName || "(unnamed)"}.`);
    if (n > 1) out.push(`Workflow output ${o.outputName} is published by more than one step.`);
  }

  // A cycle: reported by name, as the server would.
  const upstream = d.steps.map((s) => ({
    name: s.key,
    upstream: Object.values(s.sources).flatMap((src) => (src.kind === "upstream" ? [src.stepKey] : [])),
  }));
  const byKey = new Map(upstream.map((u) => [u.name, u.upstream]));
  const state = new Map<string, number>();
  const cyclic = (k: string): boolean => {
    if (state.get(k) === 1) return true;
    if (state.get(k) === 2) return false;
    state.set(k, 1);
    const found = (byKey.get(k) ?? []).some(cyclic);
    state.set(k, 2);
    return found;
  };
  const inCycle = d.steps.find((s) => cyclic(s.key));
  if (inCycle) out.push(`The upstream mappings form a cycle through step ${inCycle.stepName}.`);
  return out;
}
