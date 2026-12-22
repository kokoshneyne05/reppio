import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import {
  compactSearch,
  matchesSearch,
  matchesSearchDoc,
  normalizeSearch,
  prepareSearchDoc,
  prepareSearchQuery,
  transliterateSearch,
} from '../src/api/searchNorm.ts'

interface GoldenCases {
  normalize: { input: string; norm: string; compact: string }[]
  translit: { input: string; translit: string }[]
  matches: { fields: string[]; query: string; want: boolean }[]
}

const here = dirname(fileURLToPath(import.meta.url))
const cases = JSON.parse(
  readFileSync(resolve(here, '../../backend/internal/searchnorm/testdata/cases.json'), 'utf8'),
) as GoldenCases

test('searchNorm matches Go golden cases', () => {
  for (const tc of cases.normalize) {
    const gotNorm = normalizeSearch(tc.input)
    const gotCompact = compactSearch(gotNorm)
    assert.equal(gotNorm, tc.norm, `normalize(${JSON.stringify(tc.input)})`)
    assert.equal(gotCompact, tc.compact, `compact(${JSON.stringify(tc.input)})`)
  }
  for (const tc of cases.translit) {
    const gotTranslit = transliterateSearch(normalizeSearch(tc.input))
    assert.equal(gotTranslit, tc.translit, `translit(${JSON.stringify(tc.input)})`)
  }
  for (const tc of cases.matches) {
    const q = prepareSearchQuery(tc.query)
    assert.equal(
      matchesSearch(tc.fields, q),
      tc.want,
      `matches(${JSON.stringify(tc.fields)}, ${JSON.stringify(tc.query)})`,
    )
    assert.equal(
      matchesSearchDoc(prepareSearchDoc(tc.fields), q),
      tc.want,
      `matchesDoc(${JSON.stringify(tc.fields)}, ${JSON.stringify(tc.query)})`,
    )
  }
  assert.equal(matchesSearch(['Alpha'], '   '), true)
  assert.equal(matchesSearch(['Alpha'], '---'), false)
  assert.equal(matchesSearchDoc(prepareSearchDoc(['Alpha']), '---'), false)
})
