/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { ModelProbe, ProbeRun, ProbeRunStatus } from '../types'

// Preview data until the model probe API exists. The two gpt-6.3-astra runs
// are real results from channels 533 and 568 (2026-12-13); the rest and every
// hourly strip are examples.

const PELICAN_PROMPT =
  'Create an HTML file containing a 2D animation of a pelican riding a bicycle, rendered using SVG. Requirements: the wheels must rotate, the pedals and legs must move in coordination, and the background should be animated/moving. Please provide the output as a single HTML file.'

const strip = (pattern: string): ProbeRunStatus[] =>
  [...pattern].map((c) => {
    if (c === 'r') return 'retried_success'
    if (c === 'f') return 'failed'
    if (c === '-') return 'idle'
    return 'success'
  })

export const SAMPLE_PROBES: ModelProbe[] = [
  {
    id: 1,
    name: 'Pelican on a bicycle',
    prompt: PELICAN_PROMPT,
    targets: [
      { model: 'gpt-6.3-astra', channelId: 533 },
      { model: 'gpt-6.3-astra', channelId: 568 },
      { model: 'gpt-6.1-sol', channelId: 533 },
      { model: 'gpt-6.2-sol', channelId: null },
    ],
    schedule: { intervalMinutes: 60, windowStart: '08:00', windowEnd: '00:00' },
    concurrency: 4,
    timeoutSeconds: 600,
    maxRetries: 1,
    retentionDays: 7,
  },
]

export const SAMPLE_RUNS: ProbeRun[] = [
  {
    id: 'run-533',
    target: { model: 'gpt-6.3-astra', channelId: 533 },
    channelName: 'flownode gptpro',
    status: 'retried_success',
    latencySeconds: 345,
    promptTokens: 3538,
    completionTokens: 13791,
    costCny: 0.34,
    attempts: 4,
    htmlUrl: '/model-probe-samples/533-gpt-6.3-astra.html',
    hourly: strip('--------sssrsfssrsssfssr'),
  },
  {
    id: 'run-568',
    target: { model: 'gpt-6.3-astra', channelId: 568 },
    channelName: 'gptpro 自营',
    status: 'success',
    latencySeconds: 214,
    promptTokens: 3538,
    completionTokens: 10614,
    costCny: 0.23,
    attempts: 1,
    htmlUrl: '/model-probe-samples/568-gpt-6.3-astra.html',
    hourly: strip('--------ssssssssssssssss'),
  },
  {
    id: 'run-533-sol',
    target: { model: 'gpt-6.1-sol', channelId: 533 },
    channelName: 'flownode gptpro',
    status: 'running',
    elapsedSeconds: 96,
    hourly: strip('--------ssssssssrsssssss'),
  },
  {
    id: 'run-auto',
    target: { model: 'gpt-6.2-sol', channelId: null },
    channelName: '',
    status: 'failed',
    latencySeconds: 125,
    promptTokens: 3538,
    completionTokens: 0,
    costCny: 0,
    attempts: 2,
    error: '上游返回 524（Cloudflare 超时），重试 1 次后仍失败',
    hourly: strip('--------sssfssssffssssff'),
  },
]

export const SAMPLE_MODELS = [
  'gpt-6.3-astra',
  'gpt-6.2-astra',
  'gpt-6-astra',
  'gpt-6.2-sol',
  'gpt-6.1-sol',
  'gpt-6-sol',
  'gpt-5.6-sol',
]
