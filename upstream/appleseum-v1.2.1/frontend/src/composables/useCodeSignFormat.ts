import type { CodeSignDetails, SharePreflightItem } from '../api/types.ts'
import type { Strings } from '../i18n/strings.ts'

export type BadgeTone = 'ok' | 'warn' | 'bad' | 'muted'

export function isCodeSignIntegrityBroken(integrity: CodeSignDetails['integrity']): boolean {
  return Boolean(integrity && integrity !== 'valid')
}

export function codeSignDetailsBadge(cs: CodeSignDetails): { icon: string; tone: BadgeTone } {
  switch (cs.signature) {
    case 'ok':
      return { icon: 'lock', tone: 'ok' }
    case 'warning':
      return { icon: 'lock', tone: 'warn' }
    default:
      return { icon: 'unlock', tone: 'bad' }
  }
}

export function codeSignDetailsText(cs: CodeSignDetails, strings: Strings): string {
  if (isCodeSignIntegrityBroken(cs.integrity)) {
    const appleSigned = cs.status === 'apple_app_store' || cs.status === 'apple_developer'
    if (cs.status === 'self_signed' || appleSigned) {
      switch (cs.integrity) {
        case 'executable_mismatch':
          return appleSigned
            ? strings.detailsCodeSignAppleBrokenExec
            : strings.detailsCodeSignBrokenExec
        case 'metadata_mismatch':
          return appleSigned
            ? strings.detailsCodeSignAppleBrokenMeta
            : strings.detailsCodeSignBrokenMeta
        case 'mismatch':
          return appleSigned
            ? strings.detailsCodeSignAppleBrokenBoth
            : strings.detailsCodeSignBrokenBoth
      }
    }
  }
  switch (cs.status) {
    case 'apple_app_store':
      return strings.detailsCodeSignAppStore
    case 'apple_developer':
      if (!cs.hasProvisioningProfile) return strings.detailsCodeSignNoProfile
      switch (cs.profileType) {
        case 'enterprise':
          return strings.detailsCodeSignEnterprise
        case 'ad_hoc':
          return cs.profileDeviceCount > 0
            ? strings.detailsCodeSignAdHocDevices(cs.profileDeviceCount)
            : strings.detailsCodeSignAdHoc
        case 'development':
          return cs.profileDeviceCount > 0
            ? strings.detailsCodeSignDevelopmentDevices(cs.profileDeviceCount)
            : strings.detailsCodeSignDevelopment
        case 'app_store_upload':
          return strings.detailsCodeSignAppStoreUpload
        case 'testflight':
          return strings.detailsCodeSignTestFlight
        default:
          return strings.detailsCodeSignDeveloper
      }
    case 'self_signed':
      return strings.detailsCodeSignSelfSigned
    case 'invalid':
      return strings.detailsCodeSignInvalid
    case 'unsigned':
      return strings.detailsCodeSignUnsigned
    default:
      return ''
  }
}

export function codeSignDetailsMetaParts(
  cs: CodeSignDetails,
  strings: Strings,
  formatDate: (iso: string) => string,
): string[] {
  const parts: string[] = []
  if (isCodeSignIntegrityBroken(cs.integrity)) {
    const origin =
      cs.status === 'apple_app_store'
        ? strings.detailsCodeSignOriginAppStore
        : cs.status === 'apple_developer'
          ? strings.detailsCodeSignOriginDeveloper
          : cs.status === 'self_signed'
            ? strings.detailsCodeSignOriginSelfSigned
            : ''
    if (origin) parts.push(`${strings.detailsCodeSignOriginPrefix} ${origin}`)
  }
  if (cs.signer) parts.push(cs.signer)
  if (cs.teamId) parts.push(strings.detailsCodeSignTeam(cs.teamId))
  if (cs.status === 'apple_developer') {
    if (cs.profileExpiresAt) {
      const formatted = formatDate(cs.profileExpiresAt)
      parts.push(
        cs.profileExpired
          ? strings.detailsCodeSignProfileExpired(formatted)
          : strings.detailsCodeSignProfileUntil(formatted),
      )
    }
    if (cs.certExpiresAt && (cs.certExpired || !cs.profileExpiresAt)) {
      const formatted = formatDate(cs.certExpiresAt)
      parts.push(
        cs.certExpired
          ? strings.detailsCodeSignCertExpired(formatted)
          : strings.detailsCodeSignCertUntil(formatted),
      )
    }
  }
  return parts
}

function developerShareReason(item: SharePreflightItem, strings: Strings): string {
  let base: string
  if (!item.hasProvisioningProfile) {
    base = strings.shareSigReasonNoProfile
  } else {
    switch (item.profileType) {
      case 'enterprise':
        base = strings.shareSigReasonEnterprise
        break
      case 'ad_hoc':
        base =
          item.profileDeviceCount > 0
            ? strings.shareSigReasonAdHocDevices(item.profileDeviceCount)
            : strings.shareSigReasonAdHoc
        break
      case 'development':
        base =
          item.profileDeviceCount > 0
            ? strings.shareSigReasonDevelopmentDevices(item.profileDeviceCount)
            : strings.shareSigReasonDevelopment
        break
      case 'app_store_upload':
        base = strings.shareSigReasonAppStoreUpload
        break
      case 'testflight':
        base = strings.shareSigReasonTestFlight
        break
      default:
        base = strings.shareSigReasonDeveloper
        break
    }
  }
  if (item.profileExpired && item.certExpired) {
    return `${base}; ${strings.shareSigExpiredBoth}`
  }
  if (item.profileExpired) {
    return `${base}; ${strings.shareSigExpiredProfile}`
  }
  if (item.certExpired) {
    return `${base}; ${strings.shareSigExpiredCert}`
  }
  return base
}

function integrityReason(integrity: CodeSignDetails['integrity'], strings: Strings): string {
  switch (integrity) {
    case 'executable_mismatch':
      return strings.shareSigReasonIntegrityExec
    case 'metadata_mismatch':
      return strings.shareSigReasonIntegrityMeta
    case 'mismatch':
      return strings.shareSigReasonIntegrityBoth
    default:
      return ''
  }
}

export function shareSignatureReason(item: SharePreflightItem, strings: Strings): string {
  if (item.codeSignStatus === 'apple_app_store' || item.codeSignStatus === 'apple_developer') {
    const broken = integrityReason(item.codeSignIntegrity, strings)
    if (broken) return broken
  }
  switch (item.codeSignStatus) {
    case 'unsigned':
      return strings.shareSigReasonUnsigned
    case 'self_signed':
      return strings.shareSigReasonSelfSigned
    case 'invalid':
      return strings.shareSigReasonInvalid
    case 'apple_developer':
      return developerShareReason(item, strings)
    default:
      return integrityReason(item.codeSignIntegrity, strings) || strings.shareSigReasonOther
  }
}

export function shareSignatureTone(item: SharePreflightItem): 'danger' | 'warning' {
  return item.signature === 'invalid' ? 'danger' : 'warning'
}
