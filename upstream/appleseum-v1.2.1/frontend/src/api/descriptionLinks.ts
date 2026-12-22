export type DescriptionSegment =
  { kind: 'text'; text: string } | { kind: 'link'; label: string; url: string }

const blockedSchemes = new Set(['javascript', 'vbscript', 'data', 'file', 'blob', 'about'])
const schemePrefixPattern = /^([a-z][a-z0-9+.-]*):\/\//i
const candidateStartPattern = /(\[|([a-z][a-z0-9+.-]*):\/\/)/i

export function isSafeLinkUrl(raw: string): boolean {
  const value = raw.trim()
  const match = schemePrefixPattern.exec(value)
  if (!match) return false
  const scheme = match[1]!.toLowerCase()
  if (blockedSchemes.has(scheme)) return false
  return value.length > match[0].length
}

function readBalancedParenGroup(
  input: string,
  startIndex: number,
): { value: string; end: number } | null {
  if (input[startIndex] !== '(') return null
  let depth = 0
  for (let i = startIndex; i < input.length; i++) {
    const ch = input[i]!
    if (ch === '\n' || ch === '\r' || /\s/.test(ch)) return null
    if (ch === '(') depth++
    else if (ch === ')') {
      depth--
      if (depth === 0) {
        return { value: input.slice(startIndex + 1, i), end: i + 1 }
      }
    }
  }
  return null
}

function matchMarkdownLink(
  input: string,
  startIndex: number,
): { label: string; url: string; end: number } | null {
  if (input[startIndex] !== '[') return null
  const closeBracket = input.indexOf(']', startIndex + 1)
  if (closeBracket <= startIndex + 1) return null
  const label = input.slice(startIndex + 1, closeBracket)
  if (/[\[\]\r\n]/.test(label)) return null
  if (input[closeBracket + 1] !== '(') return null
  const group = readBalancedParenGroup(input, closeBracket + 1)
  if (!group) return null
  return { label, url: group.value, end: group.end }
}

function scanBareUrl(input: string, startIndex: number): { url: string; end: number } | null {
  let end = startIndex
  while (end < input.length) {
    const ch = input[end]!
    if (/\s|[<>"']/.test(ch)) break
    end++
  }
  let url = input.slice(startIndex, end)
  while (url.length > 0) {
    const last = url[url.length - 1]!
    if ('.,;:!?'.includes(last)) {
      url = url.slice(0, -1)
      continue
    }
    if (last === ')') {
      let openCount = 0
      let closeCount = 0
      for (const ch of url) {
        if (ch === '(') openCount++
        else if (ch === ')') closeCount++
      }
      if (closeCount > openCount) {
        url = url.slice(0, -1)
        continue
      }
    }
    break
  }
  if (!isSafeLinkUrl(url)) return null
  return { url, end: startIndex + url.length }
}

export function parseDescriptionLinks(text: string): DescriptionSegment[] {
  if (!text) return []
  const segments: DescriptionSegment[] = []
  let cursor = 0

  const pushText = (chunk: string) => {
    if (!chunk) return
    const prev = segments[segments.length - 1]
    if (prev?.kind === 'text') prev.text += chunk
    else segments.push({ kind: 'text', text: chunk })
  }

  while (cursor < text.length) {
    candidateStartPattern.lastIndex = 0
    const slice = text.slice(cursor)
    const match = candidateStartPattern.exec(slice)
    if (!match) {
      pushText(slice)
      break
    }
    const idx = cursor + match.index
    if (idx > cursor) pushText(text.slice(cursor, idx))

    if (text[idx] === '[') {
      const md = matchMarkdownLink(text, idx)
      if (md) {
        if (md.label.trim() && isSafeLinkUrl(md.url)) {
          segments.push({ kind: 'link', label: md.label, url: md.url.trim() })
          cursor = md.end
          continue
        }
        pushText(text.slice(idx, md.end))
        cursor = md.end
        continue
      }
      pushText('[')
      cursor = idx + 1
      continue
    }

    const bare = scanBareUrl(text, idx)
    if (bare) {
      segments.push({ kind: 'link', label: bare.url, url: bare.url })
      cursor = bare.end
      continue
    }
    const prefixLen = match[0].length
    pushText(text.slice(idx, idx + prefixLen))
    cursor = idx + prefixLen
  }

  return segments
}
