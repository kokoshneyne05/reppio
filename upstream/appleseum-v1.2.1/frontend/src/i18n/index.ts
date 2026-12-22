import { computed, ref } from 'vue'
import type { LocalizedText } from '../api/types.ts'
import { en, ru, type Strings } from './strings.ts'

export const languages = {
  en: { strings: en, locale: 'en-US', name: 'English' },
  ru: { strings: ru, locale: 'ru-RU', name: 'Русский' },
} as const
export type Language = keyof typeof languages

const codes = Object.keys(languages) as Language[]

export const language = ref<Language>('en')
export const nextLanguage = computed(
  () => codes[(codes.indexOf(language.value) + 1) % codes.length]!,
)
export const t = computed<Strings>(() => languages[language.value].strings)

export function localizedText(
  value: LocalizedText | string | null | undefined,
  lang: string = language.value,
): string {
  if (!value) return ''
  if (typeof value === 'string') return value
  const exact = value[lang]?.trim()
  if (exact) return exact
  const enVal = value.en?.trim()
  if (enVal) return enVal
  for (const k of Object.keys(value).sort()) {
    const v = value[k]?.trim()
    if (v) return v
  }
  return ''
}

export function allLocalizedValues(value: LocalizedText | string | null | undefined): string[] {
  if (!value) return []
  if (typeof value === 'string') return value ? [value] : []
  return Object.keys(value)
    .sort()
    .map((k) => value[k]?.trim() ?? '')
    .filter(Boolean)
}

export function sameLocalizedText(
  a: LocalizedText | null | undefined,
  b: LocalizedText | null | undefined,
): boolean {
  const clean = (m: LocalizedText | null | undefined) => {
    const entries: [string, string][] = []
    if (m) {
      for (const k of Object.keys(m).sort()) {
        const v = m[k]?.trim()
        if (v) entries.push([k, v])
      }
    }
    return entries
  }
  const ea = clean(a)
  const eb = clean(b)
  if (ea.length !== eb.length) return false
  return ea.every(([k, v], i) => k === eb[i]![0] && v === eb[i]![1])
}

export function errorText(code: string) {
  return t.value.errors[code as keyof Strings['errors']] ?? t.value.error
}

export function useErrorMessage() {
  const code = ref('')
  const message = computed(() => (code.value ? errorText(code.value) : ''))
  return { code, message }
}
