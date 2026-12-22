import assert from 'node:assert/strict'
import { test } from 'node:test'
import { normalizeBasePath, readBasePath, withBase } from '../src/platform/basePath.ts'

test('normalizeBasePath normalizes empty, root, and trailing slashes', () => {
  assert.equal(normalizeBasePath(undefined), '')
  assert.equal(normalizeBasePath(null), '')
  assert.equal(normalizeBasePath(''), '')
  assert.equal(normalizeBasePath(' / '), '')
  assert.equal(normalizeBasePath('/QNCCxnoSGmzp/'), '/QNCCxnoSGmzp')
  assert.equal(normalizeBasePath('QNCCxnoSGmzp///'), '/QNCCxnoSGmzp')
  assert.equal(normalizeBasePath(' /a/b/ '), '/a/b')
})

test('readBasePath reads and normalizes meta content safely', () => {
  assert.equal(readBasePath(null), '')
  assert.equal(
    readBasePath({
      querySelector: () => null,
    }),
    '',
  )
  assert.equal(
    readBasePath({
      querySelector: (selector: string) =>
        selector === 'meta[name="appleseum-base"]'
          ? ({ getAttribute: () => '/QNCCxnoSGmzp/' } as unknown as Element)
          : null,
    }),
    '/QNCCxnoSGmzp',
  )
})

test('withBase prefixes root paths once and leaves external or empty paths untouched', () => {
  assert.equal(withBase('/api', ''), '/api')
  assert.equal(withBase('/api', '/QNCCxnoSGmzp'), '/QNCCxnoSGmzp/api')
  assert.equal(withBase('/QNCCxnoSGmzp/api', '/QNCCxnoSGmzp'), '/QNCCxnoSGmzp/api')
  assert.equal(withBase('/logo.svg', '/QNCCxnoSGmzp/'), '/QNCCxnoSGmzp/logo.svg')
  assert.equal(withBase('https://example.com/x', '/QNCCxnoSGmzp'), 'https://example.com/x')
})
