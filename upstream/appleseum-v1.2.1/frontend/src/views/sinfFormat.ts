import type {
  FairPlayVerifyStatus,
  PackageDetails,
  SinfDetails,
  SinfRightField,
} from '../api/types.ts'
import { date } from '../i18n/format.ts'
import { t } from '../i18n/index.ts'

export type Tone = 'ok' | 'warn' | 'bad' | 'muted'

export function shouldRefreshCurrentAccountKeyForUnbind(
  details: PackageDetails | null,
  signedIn: boolean,
  serviceMode: boolean,
  refreshedId: string,
): boolean {
  if (!details || !signedIn || serviceMode || refreshedId === details.id) return false
  if (
    !details.canManage ||
    !details.fairPlay.encrypted ||
    details.fairPlay.sinf === 'absent' ||
    details.fairPlay.canUnbind
  ) {
    return false
  }
  return (
    details.sinfs.length > 0 &&
    details.sinfs.every((s) => s.userCurrent) &&
    details.sinfs.some((s) => !s.keyMatched)
  )
}

export interface FormattedRighRow {
  tag: string
  primary: string
  secondary?: string
  label: string
  note: { text: string; tone: Tone } | null
}

const MAC_EPOCH_OFFSET_SECONDS = 2_082_844_800
const MIN_VALID_UNIX_SECONDS = 946_684_800
const MAX_VALID_UNIX_SECONDS = 4_102_444_800

export function isAllZeroHex(hex: string): boolean {
  return /^0+$/.test(hex.replace(/^0x/i, ''))
}

export function shortSha(hash: string): string {
  return hash.length > 16 ? hash.slice(0, 16) + '…' : hash
}

export function machoVerifyText(status: FairPlayVerifyStatus): string {
  switch (status) {
    case 'verified':
      return t.value.detailsMachoVerified
    case 'mismatch':
      return t.value.detailsMachoMismatch
    case 'unverifiable_legacy':
      return t.value.detailsMachoLegacy
    case 'unavailable':
      return t.value.detailsMachoUnavailable
    default:
      return ''
  }
}

export function machoVerifyTone(status: FairPlayVerifyStatus): Tone {
  if (status === 'verified') return 'ok'
  if (status === 'mismatch') return 'bad'
  return 'muted'
}

export function userStatus(sinf: SinfDetails): { text: string; tone: Tone } {
  if (sinf.userCurrent) {
    return { text: t.value.detailsSinfUserCurrent(sinf.userLabel), tone: 'ok' }
  }
  if (sinf.userInKeyring) {
    return { text: t.value.detailsSinfUserInKeyring(sinf.userLabel), tone: 'ok' }
  }
  if (isAllZeroHex(sinf.userHex)) {
    return { text: t.value.detailsSinfUserZero, tone: 'muted' }
  }
  return { text: t.value.detailsSinfUserOther, tone: 'warn' }
}

function decodeAscii4(val: number): string | null {
  const bytes = [(val >>> 24) & 0xff, (val >>> 16) & 0xff, (val >>> 8) & 0xff, val & 0xff]
  if (bytes.some((b) => b < 0x20 || b > 0x7e)) return null
  return String.fromCharCode(...bytes)
}

function decodeVersion4(val: number): string {
  return `${(val >>> 24) & 0xff}.${(val >>> 16) & 0xff}.${(val >>> 8) & 0xff}.${val & 0xff}`
}

function decodeMacTimestamp(val: number): string | null {
  const unixSeconds = val - MAC_EPOCH_OFFSET_SECONDS
  if (unixSeconds < MIN_VALID_UNIX_SECONDS || unixSeconds > MAX_VALID_UNIX_SECONDS) {
    return null
  }
  return date(new Date(unixSeconds * 1_000).toISOString())
}

function fullDsid(sinf: SinfDetails, hi32: number): string | null {
  if (hi32 === 0 || !/^[0-9a-f]{1,8}$/i.test(sinf.userHex) || isAllZeroHex(sinf.userHex)) {
    return null
  }
  return ((BigInt(hi32) << 32n) | BigInt('0x' + sinf.userHex)).toString(10)
}

function righFieldValue(
  sinf: SinfDetails,
  field: SinfRightField,
): { primary: string; secondary?: string } {
  switch (field.tag) {
    case 'tool': {
      const ascii = decodeAscii4(field.valueDec)
      return ascii ? { primary: ascii, secondary: field.valueHex } : { primary: field.valueHex }
    }
    case 'aver':
      return { primary: decodeVersion4(field.valueDec), secondary: field.valueHex }
    case 'tran': {
      if (field.valueDec === 0) return { primary: '0' }
      const issued = decodeMacTimestamp(field.valueDec)
      return issued
        ? { primary: issued, secondary: field.valueHex }
        : { primary: String(field.valueDec), secondary: field.valueHex }
    }
    case 'veID':
    case 'song':
      return field.valueDec === 0
        ? { primary: '0' }
        : { primary: String(field.valueDec), secondary: field.valueHex }
    case 'hi32': {
      if (field.valueDec === 0) return { primary: '0' }
      const dsid = fullDsid(sinf, field.valueDec)
      return dsid
        ? { primary: String(field.valueDec), secondary: 'DSID ' + dsid }
        : { primary: String(field.valueDec) }
    }
    case 'medi':
      return field.valueDec === 0x80
        ? { primary: t.value.detailsSinfMediIos, secondary: '0x80' }
        : { primary: '0x' + field.valueDec.toString(16) }
    case 'mode':
      if (field.valueDec === 0) {
        return { primary: t.value.detailsSinfModeStandard, secondary: '0' }
      }
      if (field.valueDec === 0x2000) {
        return { primary: t.value.detailsSinfModeNoMac, secondary: '0x2000' }
      }
      return { primary: '0x' + field.valueDec.toString(16) }
    case 'plat':
    case 'sing':
    case 'fmid':
      return { primary: String(field.valueDec) }
    default:
      if (!field.known) return { primary: field.valueHex }
      return { primary: field.valueHex, secondary: String(field.valueDec) }
  }
}

function righFieldLabel(field: SinfRightField): string {
  switch (field.tag) {
    case 'veID':
      return t.value.detailsSinfRighTagVeid
    case 'song':
      return t.value.detailsSinfRighTagSong
    case 'tran':
      return t.value.detailsSinfRighTagTran
    case 'hi32':
      return t.value.detailsSinfRighTagHi32
    case 'plat':
      return t.value.detailsSinfRighTagPlat
    case 'aver':
      return t.value.detailsSinfRighTagAver
    case 'tool':
      return t.value.detailsSinfRighTagTool
    case 'medi':
      return t.value.detailsSinfRighTagMedi
    case 'mode':
      return t.value.detailsSinfRighTagMode
    case 'fmid':
      return t.value.detailsSinfRighTagFmid
    case 'sing':
      return t.value.detailsSinfRighTagSing
    default:
      return field.known ? '' : t.value.detailsSinfRighTagUnknown
  }
}

function righFieldNote(
  sinf: SinfDetails,
  field: SinfRightField,
  label: string,
): { text: string; tone: Tone } | null {
  if (field.tag === 'song' && sinf.itemMatch !== null) {
    return {
      text: sinf.itemMatch ? t.value.detailsSinfMatchOk : t.value.detailsSinfMatchMismatch,
      tone: sinf.itemMatch ? 'ok' : 'bad',
    }
  }
  if (field.tag === 'veID' && sinf.vendorMatch !== null) {
    return {
      text: sinf.vendorMatch ? t.value.detailsSinfMatchOk : t.value.detailsSinfMatchMismatch,
      tone: sinf.vendorMatch ? 'ok' : 'bad',
    }
  }
  if ((field.tag === 'tran' || field.tag === 'hi32') && field.valueDec === 0) {
    return { text: t.value.detailsSinfRighCleaned, tone: 'ok' }
  }
  if ((field.tag === 'tran' || field.tag === 'hi32') && field.valueDec !== 0) {
    return { text: label, tone: 'warn' }
  }
  return null
}

export function formatRighField(sinf: SinfDetails, field: SinfRightField): FormattedRighRow {
  const { primary, secondary } = righFieldValue(sinf, field)
  const label = righFieldLabel(field)
  const note = righFieldNote(sinf, field, label)
  return {
    tag: field.tag,
    primary,
    secondary,
    label: label && label !== note?.text ? label : '',
    note,
  }
}
