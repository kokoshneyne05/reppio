import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { CodeSignDetails, SharePreflightItem } from '../src/api/types.ts'
import {
  codeSignDetailsBadge,
  codeSignDetailsMetaParts,
  codeSignDetailsText,
  shareSignatureReason,
  shareSignatureTone,
} from '../src/composables/useCodeSignFormat.ts'
import { en, ru } from '../src/i18n/strings.ts'

function makeDetails(overrides: Partial<CodeSignDetails> = {}): CodeSignDetails {
  return {
    status: 'apple_app_store',
    integrity: 'valid',
    signature: 'ok',
    signer: 'Apple iPhone OS Application Signing',
    issuer: 'Apple iPhone Certification Authority',
    teamId: 'TEAM123456',
    identifier: 'com.example.app',
    hasCodeResources: true,
    hasProvisioningProfile: false,
    profileType: '',
    profileDeviceCount: 0,
    profileExpiresAt: '',
    profileExpired: false,
    certExpiresAt: '',
    certExpired: false,
    hasPreEncryptHashes: false,
    ...overrides,
  }
}

function makePreflightItem(overrides: Partial<SharePreflightItem> = {}): SharePreflightItem {
  return {
    id: '01900000-0000-7000-8000-000000000001',
    name: 'Example App',
    icon: '',
    canManage: true,
    fairPlay: 'open',
    sinfUserHex: '',
    accountHint: '',
    canUnbind: false,
    signature: 'warning',
    codeSignStatus: 'apple_developer',
    codeSignIntegrity: 'valid',
    hasProvisioningProfile: true,
    profileType: 'enterprise',
    profileDeviceCount: 0,
    profileExpired: false,
    certExpired: false,
    ...overrides,
  }
}

test('codeSignDetailsBadge maps signature status to badge icon and tone', () => {
  assert.deepEqual(codeSignDetailsBadge(makeDetails({ signature: 'ok' })), {
    icon: 'lock',
    tone: 'ok',
  })
  assert.deepEqual(
    codeSignDetailsBadge(
      makeDetails({
        status: 'apple_developer',
        signature: 'warning',
        hasProvisioningProfile: true,
        profileType: 'enterprise',
      }),
    ),
    { icon: 'lock', tone: 'warn' },
  )
  assert.deepEqual(
    codeSignDetailsBadge(
      makeDetails({
        status: 'apple_developer',
        signature: 'invalid',
        hasProvisioningProfile: true,
        profileType: 'app_store_upload',
      }),
    ),
    { icon: 'unlock', tone: 'bad' },
  )
  assert.deepEqual(
    codeSignDetailsBadge(
      makeDetails({
        status: 'self_signed',
        signature: 'invalid',
      }),
    ),
    { icon: 'unlock', tone: 'bad' },
  )
})

test('codeSignDetailsText formats profile types and Russian plurals in RU and EN', () => {
  assert.equal(
    codeSignDetailsText(
      makeDetails({
        status: 'apple_developer',
        hasProvisioningProfile: true,
        profileType: 'enterprise',
      }),
      ru,
    ),
    'Корпоративный сертификат (Enterprise In-House)',
  )
  assert.equal(
    codeSignDetailsText(
      makeDetails({
        status: 'apple_developer',
        hasProvisioningProfile: true,
        profileType: 'ad_hoc',
        profileDeviceCount: 1,
      }),
      ru,
    ),
    'Сборка Ad Hoc (1 устройство в профиле)',
  )
  assert.equal(
    codeSignDetailsText(
      makeDetails({
        status: 'apple_developer',
        hasProvisioningProfile: true,
        profileType: 'ad_hoc',
        profileDeviceCount: 2,
      }),
      ru,
    ),
    'Сборка Ad Hoc (2 устройства в профиле)',
  )
  assert.equal(
    codeSignDetailsText(
      makeDetails({
        status: 'apple_developer',
        hasProvisioningProfile: true,
        profileType: 'ad_hoc',
        profileDeviceCount: 5,
      }),
      ru,
    ),
    'Сборка Ad Hoc (5 устройств в профиле)',
  )
  assert.equal(
    codeSignDetailsText(
      makeDetails({
        status: 'apple_developer',
        hasProvisioningProfile: true,
        profileType: 'development',
        profileDeviceCount: 21,
      }),
      ru,
    ),
    'Сборка для разработки (21 устройство в профиле)',
  )
  assert.equal(
    codeSignDetailsText(
      makeDetails({
        status: 'apple_developer',
        hasProvisioningProfile: true,
        profileType: 'development',
        profileDeviceCount: 1,
      }),
      en,
    ),
    'Development build (1 device in profile)',
  )
  assert.equal(
    codeSignDetailsText(
      makeDetails({
        status: 'apple_developer',
        hasProvisioningProfile: true,
        profileType: 'app_store_upload',
      }),
      en,
    ),
    'App Store Connect upload build (not for direct install)',
  )
  assert.equal(
    codeSignDetailsText(
      makeDetails({
        status: 'apple_developer',
        hasProvisioningProfile: true,
        profileType: 'testflight',
      }),
      en,
    ),
    'TestFlight beta build',
  )
  assert.equal(
    codeSignDetailsText(
      makeDetails({
        status: 'apple_developer',
        hasProvisioningProfile: false,
      }),
      ru,
    ),
    'Сертификат разработчика без профиля (provisioning profile)',
  )
})

test('codeSignDetailsMetaParts includes expiry metadata for developer builds', () => {
  const parts = codeSignDetailsMetaParts(
    makeDetails({
      status: 'apple_developer',
      signer: 'Apple Distribution: Org',
      teamId: 'TEAM123',
      hasProvisioningProfile: true,
      profileType: 'app_store_upload',
      profileExpiresAt: '2027-09-15T15:51:52Z',
      certExpiresAt: '2027-09-15T15:51:52Z',
    }),
    ru,
    (iso) => iso.slice(0, 10),
  )
  assert.deepEqual(parts, ['Apple Distribution: Org', 'Команда TEAM123', 'Профиль до 2027-09-15'])

  const expiredParts = codeSignDetailsMetaParts(
    makeDetails({
      status: 'apple_developer',
      signer: 'Apple Distribution: Org',
      teamId: 'TEAM123',
      hasProvisioningProfile: true,
      profileType: 'enterprise',
      profileExpiresAt: '2025-01-01T00:00:00Z',
      profileExpired: true,
      certExpiresAt: '2025-02-01T00:00:00Z',
      certExpired: true,
    }),
    en,
    (iso) => iso.slice(0, 10),
  )
  assert.deepEqual(expiredParts, [
    'Apple Distribution: Org',
    'Team TEAM123',
    'Profile expired 2025-01-01',
    'Certificate expired 2025-02-01',
  ])
})

test('shareSignatureReason prioritizes broken integrity and formats developer warnings', () => {
  const brokenDev = makePreflightItem({
    signature: 'invalid',
    codeSignStatus: 'apple_developer',
    codeSignIntegrity: 'executable_mismatch',
    profileType: 'enterprise',
  })
  assert.equal(shareSignatureReason(brokenDev, ru), 'Нарушена целостность кода')
  assert.equal(shareSignatureTone(brokenDev), 'danger')

  const upload = makePreflightItem({
    signature: 'invalid',
    profileType: 'app_store_upload',
  })
  assert.equal(
    shareSignatureReason(upload, ru),
    'Сборка для App Store Connect — напрямую не установится',
  )
  assert.equal(shareSignatureTone(upload), 'danger')

  const expiredAdHoc = makePreflightItem({
    signature: 'invalid',
    profileType: 'ad_hoc',
    profileDeviceCount: 5,
    profileExpired: true,
    certExpired: true,
  })
  assert.equal(
    shareSignatureReason(expiredAdHoc, ru),
    'Сборка Ad Hoc (только для 5 устройств из профиля); профиль и сертификат истекли',
  )
  assert.equal(shareSignatureTone(expiredAdHoc), 'danger')

  const enterprise = makePreflightItem({
    signature: 'warning',
    profileType: 'enterprise',
  })
  assert.equal(
    shareSignatureReason(enterprise, en),
    'Enterprise certificate (requires trusting profile)',
  )
  assert.equal(shareSignatureTone(enterprise), 'warning')
})
