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
import { describe, expect, test } from 'vitest'

import {
  baseGroupRatio,
  changedUsers,
  draftRules,
  effectiveUserRatio,
  ruleKey,
  toDraft,
  type GroupRatioConfig,
} from '../user-group-ratio'

const config: GroupRatioConfig = {
  groupRatio: { default: 1, 'deepseek-hs': 0.8 },
  special: {
    'vip-qyjc-self': { 'deepseek-hs': 0.4 },
    'vip-cai': { 'deepseek-hs': 0.7 },
  },
  groupModel: { 'deepseek-hs': { 'deepseek-v4.1-flash-1214': 0.9 } },
}

describe('user group ratios', () => {
  test('without user rules the client matches the server group rules', () => {
    expect(
      baseGroupRatio(
        config,
        'default',
        'deepseek-hs',
        'DeepSeek-V4.1-Flash-1017'
      )
    ).toBe(0.8)
    expect(
      baseGroupRatio(
        config,
        'vip-qyjc-self',
        'deepseek-hs',
        'DeepSeek-V4.1-Flash-1017'
      )
    ).toBe(0.4)
    expect(
      baseGroupRatio(
        config,
        'default',
        'deepseek-hs',
        'deepseek-v4.1-flash-1214'
      )
    ).toBe(0.9)
    expect(
      baseGroupRatio(
        config,
        'vip-cai',
        'deepseek-hs',
        'deepseek-v4.1-flash-1214'
      )
    ).toBe(0.7875)
  })

  test('user + group + model wins, then user + group, and the ratio is final', () => {
    const draft = toDraft({
      user_id: 229,
      username: 'qinxiaofeng',
      user_group: 'vip-qyjc-self',
      rules: [
        { group: 'deepseek-hs', model: '', ratio: 0.4 },
        { group: 'deepseek-hs', model: 'deepseek-v4.1-flash-1214', ratio: 0.5 },
      ],
    })
    expect(
      effectiveUserRatio(
        config,
        draft,
        'deepseek-hs',
        'deepseek-v4.1-flash-1214'
      )
    ).toBe(0.5)
    expect(
      effectiveUserRatio(
        config,
        draft,
        'deepseek-hs',
        'DeepSeek-V4.1-Flash-1017'
      )
    ).toBe(0.4)
    const blankGroup = {
      ...draft,
      ratios: { ...draft.ratios, [ruleKey('deepseek-hs', '')]: '' },
    }
    expect(
      effectiveUserRatio(
        config,
        blankGroup,
        'deepseek-hs',
        'DeepSeek-V4.1-Flash-1017'
      )
    ).toBe(0.4)
    expect(draftRules(blankGroup)).toEqual([
      { group: 'deepseek-hs', model: 'deepseek-v4.1-flash-1214', ratio: 0.5 },
    ])
  })

  test('only users whose rules changed are sent, removed users with an empty list', () => {
    const saved = [
      toDraft({
        user_id: 229,
        username: 'a',
        user_group: 'vip-qyjc-self',
        rules: [{ group: 'deepseek-hs', model: '', ratio: 0.4 }],
      }),
      toDraft({
        user_id: 640,
        username: 'b',
        user_group: 'vip-cai',
        rules: [{ group: 'deepseek-hs', model: 'x', ratio: 0.75 }],
      }),
    ]
    expect(changedUsers(saved, saved)).toEqual([])
    const edited = [
      { ...saved[0], ratios: { [ruleKey('deepseek-hs', '')]: '0.45' } },
      {
        user_id: 7,
        username: 'new',
        user_group: 'default',
        groups: [],
        ratios: {},
      },
    ]
    expect(changedUsers(saved, edited)).toEqual([
      {
        user_id: 229,
        rules: [{ group: 'deepseek-hs', model: '', ratio: 0.45 }],
      },
      { user_id: 640, rules: [] },
    ])
  })
})
