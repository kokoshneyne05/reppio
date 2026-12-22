import { test } from 'node:test'
import assert from 'node:assert/strict'
import { countrySelectOptions } from '../src/i18n/countries.ts'

test('countrySelectOptions sorts by usage count descending then alphabetically', () => {
  const counts = new Map<string, number>([
    ['de', 5],
    ['ru', 12],
    ['us', 5],
  ])
  const withUnspecified = countrySelectOptions('en', 'Not specified', '', counts, true)
  assert.equal(withUnspecified[0]?.value, '')
  assert.equal(withUnspecified[1]?.value, 'ru')
  // 'de' (Germany) and 'us' (United States) tie on count=5 -> Germany before United States alphabetically in EN.
  assert.equal(withUnspecified[2]?.value, 'de')
  assert.equal(withUnspecified[3]?.value, 'us')

  const withoutUnspecified = countrySelectOptions('ru', 'Не указана', 'de', counts, false)
  assert.equal(withoutUnspecified[0]?.value, 'ru')
  // In RU: 'Германия' (de) before 'США' (us).
  assert.equal(withoutUnspecified[1]?.value, 'de')
  assert.equal(withoutUnspecified[2]?.value, 'us')
  assert.ok(!withoutUnspecified.some((o) => o.value === ''))
})
