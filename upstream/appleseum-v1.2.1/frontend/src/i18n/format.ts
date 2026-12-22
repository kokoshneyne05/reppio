import { computed } from 'vue'
import { countryName } from './countries.ts'
import { language, languages, t } from './index.ts'

const formats = computed(() => {
  const locale = languages[language.value].locale

  const unit = (name: string) =>
    new Intl.NumberFormat(locale, { style: 'unit', unit: name, maximumFractionDigits: 1 })

  return {
    megabits: unit('megabit'),
    megabytes: unit('megabyte'),
    gigabytes: unit('gigabyte'),
    decimal: new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }),
    percent: new Intl.NumberFormat(locale, {
      style: 'percent',
      minimumFractionDigits: 1,
      maximumFractionDigits: 1,
    }),
    date: new Intl.DateTimeFormat(locale, {
      dateStyle: 'short',
      timeStyle: 'short',
      hourCycle: 'h23',
    }),
    day: new Intl.DateTimeFormat(locale, { dateStyle: 'short' }),
    regions: new Intl.DisplayNames([language.value], { type: 'region' }),
  }
})

export function bytes(value: number) {
  return value >= 1e9
    ? formats.value.gigabytes.format(value / 1e9)
    : formats.value.megabytes.format(value / 1e6)
}

export function bitrate(bytesPerSecond: number) {
  return formats.value.megabits.format((bytesPerSecond * 8) / 1e6) + t.value.perSecond
}

export function decimal(value: number) {
  return formats.value.decimal.format(value)
}

export function percent(value: number) {
  return formats.value.percent.format(value / 100).replace(/\s/gu, '')
}

function pad2(value: number) {
  return String(value).padStart(2, '0')
}

function isoDay(value: Date) {
  return `${value.getFullYear()}-${pad2(value.getMonth() + 1)}-${pad2(value.getDate())}`
}

function clock24(value: Date, seconds = false) {
  const base = `${pad2(value.getHours())}:${pad2(value.getMinutes())}`
  return seconds ? `${base}:${pad2(value.getSeconds())}` : base
}

export function date(value: string) {
  const parsed = new Date(value)
  if (!Number.isFinite(parsed.getTime())) return t.value.noValue
  return language.value === 'en'
    ? `${isoDay(parsed)} ${clock24(parsed)}`
    : formats.value.date.format(parsed)
}

export function clock(value: string) {
  const parsed = new Date(value)
  return Number.isFinite(parsed.getTime()) ? clock24(parsed, true) : t.value.noValue
}

export function purchaseDate(value: string) {
  if (!value) return t.value.noValue
  const parsed = new Date(/^\d{4}-\d{2}-\d{2}$/.test(value) ? value + 'T00:00:00' : value)
  if (!Number.isFinite(parsed.getTime())) return value
  return language.value === 'en' ? isoDay(parsed) : formats.value.day.format(parsed)
}

export function region(code: string) {
  const localized = countryName(code, language.value)
  if (localized) return localized
  try {
    return formats.value.regions.of(code.toUpperCase()) ?? code
  } catch {
    return code
  }
}

export function formatCountry(code: string) {
  const clean = code.trim().toLowerCase()
  if (!clean || clean === 'none') return t.value.storeCountryUnspecified
  return region(clean)
}

export function formatVersionBuild(version: string, build?: string): string {
  return build && build !== version ? `${version} (${build})` : version
}

export function formatVersion(version: string, minimumOs: string, fallback = t.value.noValue) {
  return version && minimumOs ? `${version} (${minimumOs}+)` : version || fallback
}
