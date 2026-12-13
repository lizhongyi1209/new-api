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
import type { ApiFormat, ReasoningEffort } from '../types'

/** Label keys for each reasoning effort; empty leaves the model default. */
export const REASONING_EFFORT_OPTIONS: {
  value: ReasoningEffort | ''
  label: string
}[] = [
  { value: '', label: 'Model default' },
  { value: 'none', label: 'None' },
  { value: 'minimal', label: 'Minimal' },
  { value: 'low', label: 'Low' },
  { value: 'medium', label: 'Medium' },
  { value: 'high', label: 'High' },
  { value: 'xhigh', label: 'Extra high' },
]

/** Label keys for each request format; empty picks by model name. */
export const API_FORMAT_OPTIONS: { value: ApiFormat | ''; label: string }[] = [
  { value: '', label: 'Auto' },
  { value: 'responses', label: 'Responses' },
  { value: 'gemini', label: 'Gemini native' },
]
