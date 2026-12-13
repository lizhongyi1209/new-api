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
// are real results from channels 533 and 568 (2026-12-13), sent with the
// model's default reasoning effort; the hourly strips are examples.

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
      {
        id: 't-533',
        model: 'gpt-6.3-astra',
        channelId: 533,
        reasoningEffort: null,
      },
      {
        id: 't-568',
        model: 'gpt-6.3-astra',
        channelId: 568,
        reasoningEffort: null,
      },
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
    target: {
      id: 't-533',
      model: 'gpt-6.3-astra',
      channelId: 533,
      reasoningEffort: null,
    },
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
    target: {
      id: 't-568',
      model: 'gpt-6.3-astra',
      channelId: 568,
      reasoningEffort: null,
    },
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
]
