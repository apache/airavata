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

import type { BatchJobConfig, ProcessStatusType } from "./types";

// The wire types of the model training extension (extensions/training).

export interface TrainingAttempt {
  attempt: number;
  processId: string;
  createdAt: number;
  status: ProcessStatusType | null;
  statusLog: string | null;
  statusTimestamp: number | null;
  startedAt: number | null;
  jobId: string | null;
  schedulerStatus: string | null;
  // The command this attempt was submitted with; the run's may have been edited since.
  runCommand: string | null;
}

// What a run does when an attempt's job reaches its wall time: NONE leaves it to the
// owner, RESUBMIT submits the next attempt, cloned from the timed-out one.
export type TimeLimitAction = "NONE" | "RESUBMIT";

export const TIME_LIMIT_ACTIONS: { value: TimeLimitAction; label: string }[] = [
  { value: "NONE", label: "Do nothing" },
  { value: "RESUBMIT", label: "Resubmit as the next attempt" },
];

export interface TrainingRun {
  trainingRunId: string;
  name: string;
  userId: string;
  // What the next retry or continue submits. The owner may edit it.
  runCommand: string;
  onTimeLimit: TimeLimitAction;
  createdAt: number;
  status: ProcessStatusType | null;
  // The latest attempt failed or was cancelled, so it can be retried.
  retryable: boolean;
  // The latest attempt completed, so another may be submitted under the same run.
  continuable: boolean;
  // The latest attempt has neither completed nor been cancelled, so it can be cancelled.
  cancellable: boolean;
  deploymentId: string | null;
  slurmClusterConfigId: string | null;
  baseWorkDir: string | null;
  batchJobConfig: BatchJobConfig | null;
  nodes: number;
  gpusPerNode: number;
  attempts: TrainingAttempt[];
}

// What a retry or continue changes from the attempt it clones; an absent or null field
// keeps the previous attempt's value. A blank baseWorkDir falls back to the cluster
// config's work root.
export interface TrainingResubmit {
  slurmClusterConfigId?: string | null;
  baseWorkDir?: string | null;
  batchJobConfig?: BatchJobConfig | null;
  runCommand?: string | null;
}

export interface TrainingRunCreate {
  name: string;
  runCommand: string;
  deploymentId: string;
  slurmClusterConfigId: string;
  baseWorkDir: string | null;
  batchJobConfig: BatchJobConfig;
  onTimeLimit?: TimeLimitAction;
}

// One GPU's readings, each named for the DCGM field it carries.
export interface GpuSample {
  timestamp: number;
  gpuUtil: number; // DCGM_FI_DEV_GPU_UTIL, %
  memCopyUtil: number; // DCGM_FI_DEV_MEM_COPY_UTIL, %
  fbUsedMiB: number; // DCGM_FI_DEV_FB_USED
  tempC: number; // DCGM_FI_DEV_GPU_TEMP
  powerW: number; // DCGM_FI_DEV_POWER_USAGE
  smClockMHz: number; // DCGM_FI_DEV_SM_CLOCK
  tensorActive: number; // DCGM_FI_PROF_PIPE_TENSOR_ACTIVE, as %
}

export interface GpuMetrics {
  index: number;
  rank: number;
  uuid: string;
  name: string;
  taskState: string;
  fbTotalMiB: number;
  powerLimitW: number;
  xidErrors: number;
  latest: GpuSample;
  history: GpuSample[];
}

export interface NodeMetrics {
  hostname: string;
  gpus: GpuMetrics[];
}

export interface GpuMetricsResponse {
  trainingRunId: string;
  processId: string;
  attempt: number;
  source: string;
  intervalSeconds: number;
  live: boolean;
  sampledAt: number;
  nodes: NodeMetrics[];
}

export type LogStream = "stdout" | "stderr";

// One read of an attempt's stdout or stderr on its cluster. Offsets are in bytes;
// reading from nextOffset picks up where this read stopped.
export interface LogChunk {
  trainingRunId: string;
  attempt: number;
  processId: string;
  stream: LogStream;
  path: string;
  // False until the job starts and Slurm creates the file.
  exists: boolean;
  size: number;
  offset: number;
  nextOffset: number;
  data: string;
  // The attempt has not finished, so the log may still grow.
  live: boolean;
}

// The template a deployment must be of to run training.
export interface TrainingTemplate {
  templateId: string;
}

export const RUN_COMMAND_EXAMPLE = `module load cuda/12.4
source ~/venvs/train/bin/activate

srun torchrun \\
  --nnodes=$SLURM_JOB_NUM_NODES \\
  --nproc_per_node=4 \\
  --rdzv_backend=c10d \\
  --rdzv_endpoint=$(hostname):29500 \\
  train.py --config configs/finetune.yaml`;
