import { test } from 'node:test'
import assert from 'node:assert/strict'
import { renderQrSvgDataUrl } from '../src/platform/qr.ts'

test('renderQrSvgDataUrl returns an encoded SVG data URL', () => {
  const result = renderQrSvgDataUrl(
    'itms-services://?action=download-manifest&url=https://a.test/m',
  )
  assert.ok(result.startsWith('data:image/svg+xml;charset=utf-8,'))
  const svg = decodeURIComponent(result.slice('data:image/svg+xml;charset=utf-8,'.length))
  assert.ok(svg.startsWith('<svg'))
  assert.ok(svg.includes('</svg>'))
})

test('renderQrSvgDataUrl returns empty string for empty input', () => {
  assert.equal(renderQrSvgDataUrl(''), '')
})
