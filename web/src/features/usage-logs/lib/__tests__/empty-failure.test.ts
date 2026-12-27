/*
Copyright (C) 2023-2026 c1cadaBob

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

For commercial licensing, please contact support@c1cadabob.dev
*/
import { expect, test } from 'vitest'

import { getLogTypeConfig } from '../utils'

test('已结算的无输出失败保留消费类型并区分免扣费', () => {
  expect(getLogTypeConfig(2, { empty_failure: true })).toMatchObject({
    value: 2,
    label: 'Failed without output',
  })
  expect(
    getLogTypeConfig(2, { empty_failure: true, empty_failure_waived: true })
  ).toMatchObject({
    value: 2,
    label: 'No output · Waived',
  })
  expect(getLogTypeConfig(5, { empty_failure: true })).toMatchObject({
    value: 5,
    label: 'Failed without output',
  })
  expect(getLogTypeConfig(2, null).label).toBe('Consume')
  expect(getLogTypeConfig(5, {}).label).toBe('Error')
})
