import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { PackageDetails, SinfDetails } from '../src/api/types.ts'
import { shouldRefreshCurrentAccountKeyForUnbind } from '../src/views/sinfFormat.ts'

function makeSinf(overrides: Partial<SinfDetails> = {}): SinfDetails {
  return {
    path: 'Payload/Example.app/SC_Info/Example.sinf',
    size: 1_032,
    format: 'game',
    scheme: 'itun',
    userHex: 'f5a41f2d',
    keyId: 6,
    ivivHex: '00112233445566778899aabbccddeeff',
    name: 'Petr Osetrov',
    righ: [],
    privSize: 440,
    privSha256: '0123456789abcdef',
    signSize: 128,
    signZero: false,
    signSha256: 'fedcba9876543210',
    synthetic: false,
    itemMatch: true,
    vendorMatch: true,
    keyMatched: false,
    privVerified: null,
    machoVerify: '',
    userCurrent: true,
    userInKeyring: true,
    userLabel: 'p.osetrov@yandex.ru',
    ...overrides,
  }
}

function makePackageDetails(overrides: Partial<PackageDetails> = {}): PackageDetails {
  return {
    id: '01900000-0000-7000-8000-000000000001',
    appId: '1001',
    source: 'import',
    sourceStore: '',
    name: 'Example App',
    bundle: 'com.example.app',
    developer: 'Example Developer',
    developerUrl: '',
    description: {},
    version: '1.0',
    minimumOs: '16.0',
    releasedAt: '',
    size: 1_024,
    createdAt: '2026-12-08T10:00:00Z',
    canManage: true,
    versions: [],
    codeSign: {
      status: 'apple_app_store',
      integrity: 'valid',
      signature: 'ok',
      signer: 'Apple',
      issuer: 'Apple',
      teamId: 'TEAM',
      identifier: 'com.example.app',
      hasCodeResources: true,
      hasProvisioningProfile: false,
      profileType: '',
      profileDeviceCount: 0,
      profileExpiresAt: '',
      profileExpired: false,
      certExpiresAt: '',
      certExpired: false,
      hasPreEncryptHashes: true,
    },
    fairPlay: {
      encrypted: true,
      sinf: 'bound',
      recipe: 'absent',
      canUnbind: false,
      canBindCurrentAccount: true,
      canBindAnyAccount: true,
      metadata: 'catalog',
      privacy: 'sinf_traces',
      accountHint: 'Petr Osetrov; 0xf5a41f2d',
      portableManifest: 'absent',
      portableRecipeCount: 0,
      portableVerify: '',
      manifestSinfPaths: ['Payload/Example.app/SC_Info/Example.sinf'],
      manifestReplicationCount: 0,
    },
    sinfs: [makeSinf()],
    ...overrides,
  }
}

test('shouldRefreshCurrentAccountKeyForUnbind returns true when current account only misses key generation', () => {
  const details = makePackageDetails()
  assert.equal(shouldRefreshCurrentAccountKeyForUnbind(details, true, false, ''), true)
})

test('shouldRefreshCurrentAccountKeyForUnbind returns false after already refreshing this package', () => {
  const details = makePackageDetails()
  assert.equal(shouldRefreshCurrentAccountKeyForUnbind(details, true, false, details.id), false)
})

test('shouldRefreshCurrentAccountKeyForUnbind returns false for foreign account or matched keys', () => {
  const foreign = makePackageDetails({
    sinfs: [makeSinf({ userCurrent: false, keyMatched: false })],
  })
  assert.equal(shouldRefreshCurrentAccountKeyForUnbind(foreign, true, false, ''), false)

  const privMismatch = makePackageDetails({
    sinfs: [makeSinf({ userCurrent: true, keyMatched: true, privVerified: false })],
  })
  assert.equal(shouldRefreshCurrentAccountKeyForUnbind(privMismatch, true, false, ''), false)
})

test('shouldRefreshCurrentAccountKeyForUnbind returns false when signed out, in service mode, read-only, or already unbindable', () => {
  const details = makePackageDetails()
  assert.equal(shouldRefreshCurrentAccountKeyForUnbind(details, false, false, ''), false)
  assert.equal(shouldRefreshCurrentAccountKeyForUnbind(details, true, true, ''), false)
  assert.equal(
    shouldRefreshCurrentAccountKeyForUnbind(
      makePackageDetails({ canManage: false }),
      true,
      false,
      '',
    ),
    false,
  )
  assert.equal(
    shouldRefreshCurrentAccountKeyForUnbind(
      makePackageDetails({
        fairPlay: { ...details.fairPlay, canUnbind: true },
      }),
      true,
      false,
      '',
    ),
    false,
  )
})
