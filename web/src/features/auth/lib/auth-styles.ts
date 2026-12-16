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
// Shared styles of the sign-in and sign-up forms (O1KEY auth design).

export const authLabelClass =
  'text-[13px] font-medium text-[#334155] data-[error=true]:text-[#334155]'

export const authInputClass =
  'h-[42px] rounded-[10px] border-[#e2e8f0] bg-white px-3.5 text-sm text-[#0f172a] shadow-none placeholder:text-[#94a3b8] focus-visible:border-[#2563eb] focus-visible:ring-[3px] focus-visible:ring-[rgba(37,99,235,.15)] aria-invalid:border-[#dc2626] aria-invalid:ring-[3px] aria-invalid:ring-[rgba(220,38,38,.12)] max-[899px]:h-11 max-[899px]:text-[15px]'

/** authInputClass for PasswordInput, whose className styles its wrapper. */
export const authPasswordClass =
  '[&_input]:h-[42px] [&_input]:rounded-[10px] [&_input]:border-[#e2e8f0] [&_input]:bg-white [&_input]:px-3.5 [&_input]:pe-9 [&_input]:text-sm [&_input]:text-[#0f172a] [&_input]:shadow-none [&_input]:placeholder:text-[#94a3b8] [&_input]:focus-visible:border-[#2563eb] [&_input]:focus-visible:ring-[3px] [&_input]:focus-visible:ring-[rgba(37,99,235,.15)] [&_input]:aria-invalid:border-[#dc2626] [&_input]:aria-invalid:ring-[3px] [&_input]:aria-invalid:ring-[rgba(220,38,38,.12)] max-[899px]:[&_input]:h-11 max-[899px]:[&_input]:text-[15px]'

export const authPrimaryButtonClass =
  'h-[46px] w-full cursor-pointer rounded-[10px] border-0 bg-[#2563eb] text-[15px] font-semibold text-white hover:bg-[#1d4ed8] disabled:cursor-not-allowed disabled:bg-[#cbd5e1] disabled:text-[#f8fafc] disabled:opacity-100 max-[899px]:h-12 max-[899px]:rounded-[12px]'

export const authSecondaryButtonClass =
  'h-[42px] shrink-0 cursor-pointer rounded-[10px] border border-[#e2e8f0] bg-white px-3.5 text-[13px] font-normal text-[#2563eb] shadow-none hover:bg-[#f8fafc] hover:text-[#1d4ed8] disabled:text-[#94a3b8] max-[899px]:h-11 max-[899px]:px-3'

export const authLinkClass =
  'cursor-pointer border-0 bg-transparent p-0 text-[#2563eb] no-underline hover:text-[#1d4ed8] hover:underline'

/** A notice above the form: `danger` for a blocked sign-in, `info` for a hint. */
export const authNoticeClass = {
  danger:
    'flex gap-2.5 rounded-[10px] border border-[#fecaca] bg-[#fef2f2] px-3.5 py-3 text-[13px] leading-[1.6] text-[#991b1b]',
  info: 'flex gap-2.5 rounded-[10px] border border-[#bfdbfe] bg-[#eff6ff] px-3.5 py-3 text-[13px] leading-[1.6] text-[#1e3a8a]',
} as const
