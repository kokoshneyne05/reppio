import { test } from 'node:test'
import assert from 'node:assert/strict'
import { isSafeLinkUrl, parseDescriptionLinks } from '../src/api/descriptionLinks.ts'

test('parseDescriptionLinks parses markdown and bare URLs including custom deep links', () => {
  const input =
    'Нужна активация: [Активировать](logistin://common-host/facadeHost?qr=ABC%3D%3D).\nИли откройте https://online.novkom.ru/app?a=(1) и повторите.'
  assert.deepEqual(parseDescriptionLinks(input), [
    { kind: 'text', text: 'Нужна активация: ' },
    {
      kind: 'link',
      label: 'Активировать',
      url: 'logistin://common-host/facadeHost?qr=ABC%3D%3D',
    },
    { kind: 'text', text: '.\nИли откройте ' },
    {
      kind: 'link',
      label: 'https://online.novkom.ru/app?a=(1)',
      url: 'https://online.novkom.ru/app?a=(1)',
    },
    { kind: 'text', text: ' и повторите.' },
  ])
})

test('parseDescriptionLinks strips unbalanced trailing parens and punctuation from bare URLs', () => {
  assert.deepEqual(parseDescriptionLinks('См. (https://example.com/a(b)), готово!'), [
    { kind: 'text', text: 'См. (' },
    { kind: 'link', label: 'https://example.com/a(b)', url: 'https://example.com/a(b)' },
    { kind: 'text', text: '), готово!' },
  ])
})

test('isSafeLinkUrl and parseDescriptionLinks reject dangerous schemes', () => {
  for (const bad of [
    'javascript://alert(1)',
    'vbscript://msgbox(1)',
    'data://text/html,hi',
    'file:///etc/passwd',
    'blob://localhost/x',
    'about://blank',
  ]) {
    assert.equal(isSafeLinkUrl(bad), false)
  }
  const input = 'Test [bad](javascript://alert(1)) and data://text/plain,abc'
  assert.deepEqual(parseDescriptionLinks(input), [{ kind: 'text', text: input }])
})
