export interface SearchQuery {
  norm: string
  compact: string
  words: string[]
  translit: string
  translitCompact: string
  translitWords: string[]
  hasInput: boolean
}

export interface SearchDoc {
  norm: string
  compactFields: string[]
  translitAll: string
  translitCompactFields: string[]
}

const latinHomoglyphs: Record<string, string> = {
  a: 'а',
  b: 'в',
  c: 'с',
  e: 'е',
  h: 'н',
  k: 'к',
  m: 'м',
  o: 'о',
  p: 'р',
  t: 'т',
  x: 'х',
  y: 'у',
}

const cyrillicTranslit: Record<string, string> = {
  а: 'a',
  б: 'b',
  в: 'v',
  г: 'g',
  д: 'd',
  е: 'e',
  ж: 'zh',
  з: 'z',
  и: 'i',
  к: 'k',
  л: 'l',
  м: 'm',
  н: 'n',
  о: 'o',
  п: 'p',
  р: 'r',
  с: 's',
  т: 't',
  у: 'u',
  ф: 'f',
  х: 'h',
  ц: 'ts',
  ч: 'ch',
  ш: 'sh',
  щ: 'sh',
  ъ: '',
  ы: 'i',
  ь: '',
  э: 'e',
  ю: 'iu',
  я: 'ia',
}

const latinPrefixRules: readonly [string, string][] = [
  ['shch', 'sh'],
  ['sch', 'sh'],
  ['ph', 'f'],
  ['kh', 'h'],
  ['ck', 'k'],
  ['ch', 'ch'],
]

const cyrillicRe = /\p{Script=Cyrillic}/u
const alphaNumRe = /[\p{L}\p{Nd}]/u
const latinLetterRe = /[a-z]/
const digitRe = /\p{Nd}/u
const combiningMarkRe = /\p{Mn}/gu

function foldWordHomoglyphs(word: string): string {
  let hasCyrillic = false
  let hasLatin = false
  let allConvertible = true
  let runeCount = 0
  for (const ch of word) {
    runeCount++
    if (cyrillicRe.test(ch)) {
      hasCyrillic = true
    } else if (latinLetterRe.test(ch)) {
      hasLatin = true
      if (!latinHomoglyphs[ch]) allConvertible = false
    } else if (!digitRe.test(ch)) {
      allConvertible = false
    }
  }
  if (!hasLatin) return word
  if (!allConvertible || (!hasCyrillic && runeCount > 2)) return word
  let out = ''
  for (const ch of word) {
    out += latinHomoglyphs[ch] ?? ch
  }
  return out
}

export function normalizeSearch(value: string): string {
  if (!value) return ''
  const decomposed = value.toLowerCase().normalize('NFKD').replace(combiningMarkRe, '')
  const words: string[] = []
  let cur = ''
  let hasCyrillic = false

  for (const ch of decomposed) {
    if (alphaNumRe.test(ch)) {
      if (cyrillicRe.test(ch)) hasCyrillic = true
      cur += ch
    } else if (cur) {
      words.push(cur)
      cur = ''
    }
  }
  if (cur) words.push(cur)
  if (!words.length) return ''

  if (hasCyrillic) {
    for (let i = 0; i < words.length; i++) {
      words[i] = foldWordHomoglyphs(words[i]!)
    }
  }
  return words.join(' ')
}

export function compactSearch(normalized: string): string {
  return normalized.replaceAll(' ', '')
}

function matchesRunesAt(runes: string[], pos: number, prefix: string): boolean {
  for (let j = 0; j < prefix.length; j++) {
    if (pos + j >= runes.length || runes[pos + j] !== prefix[j]) return false
  }
  return true
}

export function transliterateSearch(normalized: string): string {
  if (!normalized) return ''
  const runes = Array.from(normalized)
  let out = ''
  for (let i = 0; i < runes.length;) {
    let matchedPrefix = false
    for (const [prefix, replacement] of latinPrefixRules) {
      if (matchesRunesAt(runes, i, prefix)) {
        out += replacement
        i += prefix.length
        matchedPrefix = true
        break
      }
    }
    if (matchedPrefix) continue

    const ch = runes[i]!
    const cyr = cyrillicTranslit[ch]
    if (cyr !== undefined) {
      out += cyr
    } else if (ch === 'w') {
      out += 'v'
    } else if (ch === 'y') {
      out += 'i'
    } else if (ch === 'x') {
      out += 'ks'
    } else if (ch === 'q') {
      out += 'k'
    } else if (ch === 'c') {
      const next = runes[i + 1]
      out += next === 'e' || next === 'i' || next === 'y' ? 's' : 'k'
    } else {
      out += ch
    }
    i++
  }
  return out.trim().split(/\s+/).filter(Boolean).join(' ')
}

export function prepareSearchQuery(raw: string): SearchQuery {
  const norm = normalizeSearch(raw)
  if (!norm) {
    return {
      norm: '',
      compact: '',
      words: [],
      translit: '',
      translitCompact: '',
      translitWords: [],
      hasInput: raw.trim().length > 0,
    }
  }
  const translit = transliterateSearch(norm)
  return {
    norm,
    compact: compactSearch(norm),
    words: norm.split(' '),
    translit,
    translitCompact: translit ? compactSearch(translit) : '',
    translitWords: translit ? translit.split(' ') : [],
    hasInput: true,
  }
}

export function prepareSearchDoc(
  fields: readonly (string | number | null | undefined)[],
): SearchDoc {
  const normFields: string[] = []
  const compactFields: string[] = []
  const translitFields: string[] = []
  const translitCompactFields: string[] = []
  for (const rawField of fields) {
    if (rawField == null) continue
    const field = typeof rawField === 'number' ? String(rawField) : rawField
    if (!field) continue
    const n = normalizeSearch(field)
    if (!n) continue
    normFields.push(n)
    compactFields.push(compactSearch(n))
    const tr = transliterateSearch(n)
    if (tr) {
      translitFields.push(tr)
      translitCompactFields.push(compactSearch(tr))
    }
  }
  return {
    norm: normFields.join(' '),
    compactFields,
    translitAll: translitFields.join(' '),
    translitCompactFields,
  }
}

function matchesForm(
  compactFields: string[],
  allNorm: string,
  qCompact: string,
  qWords: string[],
): boolean {
  if (qCompact && compactFields.some((cf) => cf.includes(qCompact))) {
    return true
  }
  if (!allNorm || !qWords.length) return false
  return qWords.every((w) => allNorm.includes(w))
}

export function matchesSearchDoc(doc: SearchDoc, query: SearchQuery | string): boolean {
  const q = typeof query === 'string' ? prepareSearchQuery(query) : query
  if (!q.norm) return !q.hasInput
  if (matchesForm(doc.compactFields, doc.norm, q.compact, q.words)) {
    return true
  }
  if (!q.translit) return false
  return matchesForm(doc.translitCompactFields, doc.translitAll, q.translitCompact, q.translitWords)
}

export function matchesSearch(
  fields: readonly (string | number | null | undefined)[],
  query: SearchQuery | string,
): boolean {
  const q = typeof query === 'string' ? prepareSearchQuery(query) : query
  if (!q.norm) return !q.hasInput
  return matchesSearchDoc(prepareSearchDoc(fields), q)
}

function matchFormTier(
  fieldNorm: string,
  fieldCompact: string,
  qNorm: string,
  qCompact: string,
  qWords: string[],
): number {
  if (!qNorm || !fieldNorm) return -1
  if (fieldNorm === qNorm || (qCompact && fieldCompact === qCompact)) return 0
  if (fieldNorm.startsWith(qNorm) || (qCompact && fieldCompact.startsWith(qCompact))) return 1
  if (qWords.length) {
    const fieldWords = fieldNorm.split(' ')
    if (qWords.every((qw) => fieldWords.some((fw) => fw.startsWith(qw)))) return 2
  }
  if (qCompact && fieldCompact.includes(qCompact)) return 3
  if (qWords.length && qWords.every((qw) => fieldNorm.includes(qw))) return 3
  return -1
}

function rankField(raw: string, q: SearchQuery): number {
  const n = normalizeSearch(raw)
  if (!n) return -1
  const compact = compactSearch(n)
  let best = -1
  const direct = matchFormTier(n, compact, q.norm, q.compact, q.words)
  if (direct >= 0) best = direct * 2
  if (q.translit) {
    const tr = transliterateSearch(n)
    if (tr) {
      const translit = matchFormTier(
        tr,
        compactSearch(tr),
        q.translit,
        q.translitCompact,
        q.translitWords,
      )
      if (translit >= 0) {
        const candidate = translit * 2 + 1
        if (best < 0 || candidate < best) best = candidate
      }
    }
  }
  return best
}

export function searchRelevanceRank(
  name: string,
  aliases: readonly string[],
  extraFields: readonly (string | number | null | undefined)[],
  query: SearchQuery | string,
): number {
  const q = typeof query === 'string' ? prepareSearchQuery(query) : query
  if (!q.norm) return 0
  const nameRank = rankField(name, q)
  if (nameRank >= 0) return nameRank
  let bestAlias = -1
  for (const alias of aliases) {
    const r = rankField(alias, q)
    if (r >= 0 && (bestAlias < 0 || r < bestAlias)) bestAlias = r
  }
  if (bestAlias >= 0) return 8 + bestAlias
  const doc = prepareSearchDoc([name, ...aliases, ...extraFields])
  return matchesForm(doc.compactFields, doc.norm, q.compact, q.words) ? 16 : 17
}
