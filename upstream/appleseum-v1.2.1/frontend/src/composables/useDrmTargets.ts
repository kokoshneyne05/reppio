import type { Account, DrmKeySummary, SharePreflight } from '../api/types.ts'
import { t } from '../i18n/index.ts'

export const otherAccountOption = '__other__'

export interface ShareTargetCandidate {
  value: string
  label: string
  detail?: string
  userHex: string
  dsid: string
  hint: string
}

export function defaultTargetDsid(keys: readonly DrmKeySummary[]): string {
  return keys.find((k) => k.current)?.dsid ?? keys[0]?.dsid ?? ''
}

export function drmTargetOptions(
  keys: readonly DrmKeySummary[],
  serviceMode?: boolean,
): Array<{ value: string; label: string; detail?: string }> {
  const options: Array<{ value: string; label: string; detail?: string }> = keys.map((k) => ({
    value: k.dsid,
    label: `${k.label || k.dsid} (0x${k.userHex})`,
    detail: k.current ? t.value.drmKeyringCurrentAccount : undefined,
  }))
  if (!serviceMode) {
    options.push({ value: otherAccountOption, label: t.value.shareTargetOtherAccount })
  }
  return options
}

export function formatSinfTargetLabel(accountHint: string, userHex: string): string {
  const hex = userHex.toLowerCase()
  const hexTag = `0x${hex}`
  const segments = accountHint
    .split(';')
    .map((part) => part.trim())
    .filter((part) => part !== '' && part.toLowerCase() !== hexTag)
  if (segments.length > 0) {
    return `${segments[0]} (${hexTag})`
  }
  return hexTag
}

export function buildShareTargets(
  preflight: SharePreflight,
  currentAccount?: Account | null,
): ShareTargetCandidate[] {
  const candidates: ShareTargetCandidate[] = []
  const seenHex = new Set<string>()

  for (const k of preflight.keys) {
    const hex = k.userHex.toLowerCase()
    seenHex.add(hex)
    candidates.push({
      value: `key:${k.dsid}`,
      label: `${k.label || k.dsid} (0x${hex})`,
      detail: k.current ? t.value.drmKeyringCurrentAccount : undefined,
      userHex: hex,
      dsid: k.dsid,
      hint: k.label || k.dsid,
    })
  }

  const currentHex = preflight.currentAccountUserHex.toLowerCase()
  if (currentHex !== '' && !seenHex.has(currentHex)) {
    seenHex.add(currentHex)
    const name = currentAccount?.email || currentAccount?.name || currentAccount?.id || ''
    candidates.push({
      value: `current:${currentHex}`,
      label: name ? `${name} (0x${currentHex})` : `0x${currentHex}`,
      detail: t.value.shareTargetCurrentNoKey,
      userHex: currentHex,
      dsid: '',
      hint: name ? `${name}; 0x${currentHex}` : `0x${currentHex}`,
    })
  }

  for (const item of preflight.items) {
    if (item.fairPlay !== 'bound' || !item.sinfUserHex) continue
    const hex = item.sinfUserHex.toLowerCase()
    if (seenHex.has(hex)) continue
    seenHex.add(hex)
    candidates.push({
      value: `sinf:${hex}`,
      label: formatSinfTargetLabel(item.accountHint, hex),
      detail: t.value.shareTargetFromFileNoKey,
      userHex: hex,
      dsid: '',
      hint: item.accountHint || `0x${hex}`,
    })
  }

  return candidates
}

export function shareTargetSelectOptions(
  candidates: readonly ShareTargetCandidate[],
): Array<{ value: string; label: string; detail?: string }> {
  const options: Array<{ value: string; label: string; detail?: string }> = candidates.map((c) => ({
    value: c.value,
    label: c.label,
    detail: c.detail,
  }))
  options.push({ value: otherAccountOption, label: t.value.shareTargetOtherAccount })
  return options
}

export function defaultShareTargetValue(
  candidates: readonly ShareTargetCandidate[],
  keys: readonly DrmKeySummary[],
): string {
  const currentKey = keys.find((k) => k.current)
  if (currentKey) {
    const keyValue = `key:${currentKey.dsid}`
    if (candidates.some((c) => c.value === keyValue)) return keyValue
  }
  return candidates[0]?.value ?? ''
}
