import './httpEnvironment.ts'
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { effectScope, ref, watch } from 'vue'
import {
  type Bundle,
  type StoreCheckResult,
  type StoreList,
  type StoreOverview,
  type StorePublishResult,
  type StoreTokenCheckResult,
} from '../src/api/types.ts'
import type { StoreIpaProgress } from '../src/api/storeAdmin.ts'
import { bundleMissingFields } from '../src/api/storeDomain.ts'
import { compareIsoTimestamps, compareVersionStrings } from '../src/api/storeSort.ts'
import { useStoreAddBatch } from '../src/composables/useStoreAddBatch.ts'
import { parseRepoSlug, useStoreAdmin } from '../src/composables/useStoreAdmin.ts'
import { errorText, language } from '../src/i18n/index.ts'

test('parseRepoSlug accepts owner/repo and GitHub URLs and rejects invalid values', () => {
  assert.deepEqual(parseRepoSlug('hyperion-cs/appleseum-store'), {
    owner: 'hyperion-cs',
    repo: 'appleseum-store',
  })
  assert.deepEqual(parseRepoSlug(' https://github.com/my-org/my.store.git/ '), {
    owner: 'my-org',
    repo: 'my.store',
  })
  assert.equal(parseRepoSlug(''), null)
  assert.equal(parseRepoSlug('onlyowner'), null)
  assert.equal(parseRepoSlug('../secret'), null)
  assert.equal(parseRepoSlug('owner/a/b'), null)
})

test('all store_* error codes map to localized messages in ru and en', () => {
  const codes = [
    'store_token_required',
    'store_token_rejected',
    'store_github_unavailable',
    'store_github_rejected',
    'store_repo_empty',
    'store_duplicate_cd_hash',
    'store_duplicate_version',
    'store_invalid_tag',
    'store_no_draft',
    'store_sync_conflict',
    'store_local_changes',
    'store_unsupported_version',
  ]
  const previous = language.value
  try {
    for (const lang of ['ru', 'en'] as const) {
      language.value = lang
      const fallback = errorText('error')
      for (const code of codes) {
        const message = errorText(code)
        assert.ok(message && message !== fallback, `${lang}: missing translation for ${code}`)
      }
    }
  } finally {
    language.value = previous
  }
})

test('useStoreAdmin orchestrates repo management, tokens, IPA checks, tags, app updates, and publish', async (t) => {
  const storage = new Map<string, string>()
  const prior = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {
      getItem: (k: string) => storage.get(k) ?? null,
      setItem: (k: string, v: string) => {
        storage.set(k, v)
      },
      removeItem: (k: string) => {
        storage.delete(k)
      },
    },
  })
  t.after(() => {
    if (prior) Object.defineProperty(globalThis, 'localStorage', prior)
    else Reflect.deleteProperty(globalThis, 'localStorage')
  })

  const baseOverview: StoreOverview = {
    owner: 'hyperion-cs',
    repo: 'appleseum-store',
    hasToken: false,
    tokenSource: 'none',
    hasDraft: false,
    hasLocalChanges: false,
    pendingUploads: 0,
    draftReleaseId: '',
    draftTag: '',
    draftUrl: '',
    latestTag: '2026-12-03-001',
    latestUrl: '',
    syncedAt: '2026-12-03T12:00:00Z',
    releaseNotes: '',
    diff: {
      added: [],
      removed: [],
      categoriesAdded: [],
      categoriesUpdated: [],
      categoriesRemoved: [],
      tagsAdded: [],
      tagsUpdated: [],
      tagsRemoved: [],
      productsAdded: [],
      productsUpdated: [],
      productsRemoved: [],
      bundlesUpdated: [],
    },
    index: {
      version: 2,
      store: {
        id: 'hyperion-cs/appleseum-store',
        name: 'Appleseum Store',
        description: '',
        homepage: '',
        filesUrl: 'https://github.com/hyperion-cs/appleseum-store/releases/download',
      },
      releaseId: '2026-12-03-001',
      iconsSha256: '',
      categories: [],
      tags: [],
      products: [],
      bundles: [
        {
          id: 'com.example.app',
          productId: '',
          appStoreId: 123_456,
          name: 'Example App',
          aliases: [],
          developerName: 'Example Inc',
          developerId: 0,
          icon: '0123456789abcdef.png',
          country: '',
          categories: [],
          tags: [],
          versions: [
            {
              version: '1.0.0',
              build: '100',
              minOs: '14.0',
              releasedAt: '2024-11-18T14:25:00Z',
              cdHash: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
              file: {
                path: '2026-12-03-001/com.example.app-1.0.0-100-11223344.ipa',
                size: 1_048_576,
                sha256: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
              },
            },
          ],
        },
      ],
    },
    draftVersionPaths: [],
    push: null,
  }

  let currentOverview: StoreOverview = structuredClone(baseOverview)
  const requests: Array<{ method: string; path: string; headers?: Record<string, string> }> = []

  t.mock.method(globalThis, 'fetch', async (path: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    requests.push({ method, path, headers: init?.headers as Record<string, string> | undefined })

    if (method === 'GET' && path === '/api/store-admin/stores') {
      const body: StoreList = {
        defRepo: 'hyperion-cs/appleseum-store',
        stores: [
          {
            owner: 'hyperion-cs',
            repo: 'appleseum-store',
            id: 'hyperion-cs/appleseum-store',
            hasToken: currentOverview.hasToken,
            tokenSource: currentOverview.tokenSource,
            releaseId: currentOverview.draftReleaseId || currentOverview.latestTag,
            hasDraft: currentOverview.hasDraft,
            hasLocalChanges: currentOverview.hasLocalChanges,
            pendingUploads: currentOverview.pendingUploads,
            syncedAt: currentOverview.syncedAt,
          },
        ],
      }
      return Response.json(body)
    }
    if (method === 'POST' && path === '/api/store-admin/stores') {
      const added: StoreOverview = {
        ...structuredClone(baseOverview),
        owner: 'acme',
        repo: 'store',
      }
      currentOverview = added
      return Response.json(added, { status: 201 })
    }
    if (method === 'DELETE' && path === '/api/store-admin/stores/acme/store') {
      currentOverview = structuredClone(baseOverview)
      return new Response(null, { status: 204 })
    }
    if (method === 'GET' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store') {
      return Response.json(currentOverview)
    }
    if (method === 'PUT' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store/token') {
      currentOverview = { ...currentOverview, hasToken: true, tokenSource: 'db' }
      const res: StoreTokenCheckResult = { ok: true, canWrite: true, login: 'octocat', error: '' }
      return Response.json(res)
    }
    if (
      method === 'POST' &&
      path === '/api/store-admin/stores/hyperion-cs/appleseum-store/token/check'
    ) {
      const res: StoreTokenCheckResult = { ok: true, canWrite: true, login: 'octocat', error: '' }
      return Response.json(res)
    }
    if (
      method === 'DELETE' &&
      path === '/api/store-admin/stores/hyperion-cs/appleseum-store/token'
    ) {
      currentOverview = { ...currentOverview, hasToken: false, tokenSource: 'none' }
      return new Response(null, { status: 204 })
    }
    if (method === 'POST' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store/sync') {
      currentOverview = { ...currentOverview, syncedAt: '2026-12-04T10:00:00Z' }
      return Response.json(currentOverview)
    }
    if (
      method === 'DELETE' &&
      path ===
        '/api/store-admin/stores/hyperion-cs/appleseum-store/versions/com.example.app/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
    ) {
      return Response.json(currentOverview)
    }
    if (method === 'POST' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store/icons') {
      return Response.json({ icon: 'new-icon.png' })
    }
    if (
      method === 'POST' &&
      path === '/api/store-admin/stores/hyperion-cs/appleseum-store/categories'
    ) {
      const payload = JSON.parse(String(init?.body ?? '{}')) as {
        id: string
        name: string
        aliases: string[]
      }
      currentOverview = {
        ...currentOverview,
        index: {
          ...currentOverview.index!,
          categories: [{ id: payload.id, name: payload.name, aliases: payload.aliases }],
        },
      }
      return Response.json(currentOverview)
    }
    if (
      method === 'DELETE' &&
      path === '/api/store-admin/stores/hyperion-cs/appleseum-store/categories/finance'
    ) {
      currentOverview = {
        ...currentOverview,
        index: {
          ...currentOverview.index!,
          categories: [],
        },
      }
      return Response.json(currentOverview)
    }
    if (
      method === 'POST' &&
      path === '/api/store-admin/stores/hyperion-cs/appleseum-store/products'
    ) {
      const pid = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'
      const payload = JSON.parse(String(init?.body ?? '{}')) as {
        name: string
        aliases: string[]
        icon: string
        country: string
        categories: string[]
        tags: string[]
        bundles: string[]
      }
      currentOverview = {
        ...currentOverview,
        index: {
          ...currentOverview.index!,
          products: [
            {
              id: pid,
              name: payload.name,
              aliases: payload.aliases,
              icon: payload.icon,
              country: payload.country,
              categories: payload.categories,
              tags: payload.tags,
            },
          ],
          bundles: currentOverview.index!.bundles.map((b) =>
            payload.bundles.includes(b.id) ? { ...b, productId: pid } : b,
          ),
        },
      }
      return Response.json(currentOverview)
    }
    if (
      method === 'DELETE' &&
      path ===
        '/api/store-admin/stores/hyperion-cs/appleseum-store/products/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'
    ) {
      currentOverview = {
        ...currentOverview,
        index: {
          ...currentOverview.index!,
          products: [],
          bundles: currentOverview.index!.bundles.map((b) => ({ ...b, productId: '' })),
        },
      }
      return Response.json(currentOverview)
    }
    if (method === 'POST' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store/tags') {
      const tagId = '11111111-1111-4111-8111-111111111111'
      currentOverview = {
        ...currentOverview,
        index: {
          ...currentOverview.index!,
          tags: [
            {
              id: tagId,
              name: 'Main Tag',
              color: 'purple',
              weight: 100,
              aliases: ['Example'],
            },
          ],
          products: currentOverview.index!.products.map((p) => ({ ...p, tags: [tagId] })),
          bundles: currentOverview.index!.bundles.map((b) =>
            b.id === 'com.example.app' ? { ...b, tags: [tagId] } : b,
          ),
        },
      }
      return Response.json(currentOverview)
    }
    if (
      method === 'PUT' &&
      path === '/api/store-admin/stores/hyperion-cs/appleseum-store/bundles/com.example.app'
    ) {
      const payload = JSON.parse(String(init?.body ?? '{}')) as {
        productId: string
        name?: string
        country: string
        categories: string[]
        tags: string[]
        aliases: string[]
      }
      currentOverview = {
        ...currentOverview,
        index: {
          ...currentOverview.index!,
          bundles: currentOverview.index!.bundles.map((b) =>
            b.id === 'com.example.app'
              ? {
                  ...b,
                  productId: payload.productId,
                  name: payload.name || b.name,
                  country: payload.country,
                  categories: payload.categories,
                  tags: payload.tags,
                  aliases: payload.aliases,
                }
              : b,
          ),
        },
      }
      return Response.json(currentOverview)
    }
    if (
      method === 'DELETE' &&
      path ===
        '/api/store-admin/stores/hyperion-cs/appleseum-store/tags/11111111-1111-4111-8111-111111111111'
    ) {
      currentOverview = {
        ...currentOverview,
        index: {
          ...currentOverview.index!,
          tags: [],
          products: currentOverview.index!.products.map((p) => ({ ...p, tags: [] })),
          bundles: currentOverview.index!.bundles.map((b) => ({ ...b, tags: [] })),
        },
      }
      return Response.json(currentOverview)
    }
    if (
      method === 'POST' &&
      path === '/api/store-admin/stores/hyperion-cs/appleseum-store/publish'
    ) {
      currentOverview = { ...currentOverview, hasDraft: false, latestTag: '2026-12-04-001' }
      const pub: StorePublishResult = {
        releaseId: '2026-12-04-001',
        url: 'https://github.com/hyperion-cs/appleseum-store/releases/tag/2026-12-04-001',
      }
      return Response.json(pub)
    }
    throw new Error(`Unexpected fetch: ${method} ${path}`)
  })

  const scope = effectScope()
  t.after(() => scope.stop())
  const errorCode = ref('')
  const store = scope.run(() => useStoreAdmin(errorCode))!

  await store.loadStores()
  assert.equal(store.selectedSlug.value, 'hyperion-cs/appleseum-store')
  assert.equal(store.bundles.value.length, 1)

  await store.saveToken('github_pat_secret')
  assert.equal(store.tokenCheck.value?.canWrite, true)
  assert.equal(store.overview.value?.hasToken, true)

  await store.verifyToken()
  assert.equal(store.tokenCheck.value?.login, 'octocat')

  await store.sync()
  assert.equal(store.overview.value?.syncedAt, '2026-12-04T10:00:00Z')

  const uploadedIcon = await store.uploadIcon(new Blob(['png'], { type: 'image/png' }))
  assert.equal(uploadedIcon?.icon, 'new-icon.png')

  await store.saveCategory({
    prevId: '',
    id: 'finance',
    name: 'Finance',
    aliases: ['Banks'],
  })
  assert.equal(store.categories.value.length, 1)

  await store.saveProduct({
    id: '',
    name: 'Example Product',
    aliases: [],
    icon: 'new-icon.png',
    country: 'ru',
    categories: ['finance'],
    tags: [],
    bundles: ['com.example.app'],
  })
  assert.equal(store.products.value.length, 1)
  assert.equal(
    store.bundlesByProductId.value.get('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa')?.length,
    1,
  )

  await store.saveTag({
    id: '',
    name: 'Main Tag',
    color: 'purple',
    weight: 100,
    aliases: ['Example'],
    products: ['aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'],
    bundles: ['com.example.app'],
  })
  assert.equal(store.tags.value.length, 1)
  assert.equal(store.tags.value[0]?.weight, 100)
  assert.equal(store.bundlesByTagId.value.get('11111111-1111-4111-8111-111111111111')?.length, 1)
  assert.equal(store.productsByTagId.value.get('11111111-1111-4111-8111-111111111111')?.length, 1)
  await store.updateBundle('com.example.app', {
    productId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
    name: 'Renamed Example',
    country: 'ru',
    categories: ['finance'],
    tags: ['11111111-1111-4111-8111-111111111111'],
    aliases: ['PrivateAlias'],
  })
  assert.equal(store.bundles.value[0]?.name, 'Renamed Example')
  assert.deepEqual(store.bundles.value[0]?.aliases, ['PrivateAlias'])
  await store.deleteTag('11111111-1111-4111-8111-111111111111')
  assert.equal(store.tags.value.length, 0)
  await store.deleteProduct('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa')
  assert.equal(store.products.value.length, 0)
  await store.deleteCategory('finance')
  assert.equal(store.categories.value.length, 0)

  await store.removeVersion('com.example.app', 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa')

  const pub = await store.publish()
  assert.equal(pub?.releaseId, '2026-12-04-001')
  assert.equal(store.publishedResult.value?.releaseId, '2026-12-04-001')
  assert.equal(store.overview.value?.hasDraft, false)

  await store.removeToken()
  assert.equal(store.overview.value?.hasToken, false)

  assert.equal(await store.addStore('acme', 'store'), true)
  assert.equal(store.selectedSlug.value, 'acme/store')
  assert.equal(await store.removeStore('acme', 'store'), true)
  assert.equal(store.selectedSlug.value, 'hyperion-cs/appleseum-store')
  assert.equal(errorCode.value, '')
})

test('pushDraft streams server stages and multi-file byte progress over NDJSON', async (t) => {
  const baseOverview: StoreOverview = {
    owner: 'hyperion-cs',
    repo: 'appleseum-store',
    hasToken: true,
    tokenSource: 'db',
    hasDraft: false,
    hasLocalChanges: true,
    pendingUploads: 2,
    draftReleaseId: '2026-12-05-001',
    draftTag: '',
    draftUrl: '',
    latestTag: '',
    latestUrl: '',
    syncedAt: '2026-12-05T10:00:00Z',
    releaseNotes: '',
    diff: {
      added: [],
      removed: [],
      categoriesAdded: [],
      categoriesUpdated: [],
      categoriesRemoved: [],
      tagsAdded: [],
      tagsUpdated: [],
      tagsRemoved: [],
      productsAdded: [],
      productsUpdated: [],
      productsRemoved: [],
      bundlesUpdated: [],
    },
    index: null,
    draftVersionPaths: [],
    push: null,
  }
  const pushedOverview: StoreOverview = {
    ...structuredClone(baseOverview),
    hasDraft: true,
    hasLocalChanges: false,
    pendingUploads: 0,
    draftTag: '2026-12-05-001',
  }

  t.mock.method(globalThis, 'fetch', async (path: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    if (method === 'GET' && path === '/api/store-admin/stores') {
      const body: StoreList = {
        defRepo: 'hyperion-cs/appleseum-store',
        stores: [
          {
            owner: 'hyperion-cs',
            repo: 'appleseum-store',
            id: 'hyperion-cs/appleseum-store',
            hasToken: true,
            tokenSource: 'db',
            releaseId: '2026-12-05-001',
            hasDraft: false,
            hasLocalChanges: true,
            pendingUploads: 2,
            syncedAt: '2026-12-05T10:00:00Z',
          },
        ],
      }
      return Response.json(body)
    }
    if (method === 'GET' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store') {
      return Response.json(baseOverview)
    }
    if (method === 'POST' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store/push') {
      const lines = [
        JSON.stringify({ stage: 'syncing', progress: 0 }),
        JSON.stringify({
          stage: 'uploading',
          progress: 45,
          sent: 4_500,
          total: 10_000,
          fileIndex: 1,
          fileCount: 2,
        }),
        JSON.stringify({ stage: 'updating', progress: 0 }),
        JSON.stringify({ stage: 'done', progress: 100, overview: pushedOverview }),
      ].join('\n')
      const stream = new ReadableStream<Uint8Array>({
        start(controller) {
          controller.enqueue(new TextEncoder().encode(lines + '\n'))
          controller.close()
        },
      })
      return new Response(stream, {
        status: 200,
        headers: { 'content-type': 'application/x-ndjson; charset=utf-8' },
      })
    }
    throw new Error(`Unexpected fetch: ${method} ${path}`)
  })

  const scope = effectScope()
  t.after(() => scope.stop())
  const errorCode = ref('')
  const store = scope.run(() => useStoreAdmin(errorCode))!
  await store.loadStores()

  const seen: StoreIpaProgress[] = []
  scope.run(() => {
    watch(
      store.pushProgress,
      (val) => {
        if (!val) return
        const prev = seen.at(-1)
        if (prev && prev.stage === val.stage && prev.percent === val.percent) return
        seen.push({ ...val })
      },
      { flush: 'sync' },
    )
  })

  const result = await store.pushDraft()
  assert.equal(result?.hasDraft, true)
  assert.equal(result?.hasLocalChanges, false)
  assert.equal(store.pushProgress.value, null)
  assert.deepEqual(
    seen.map((s) => s.stage),
    ['syncing', 'uploading', 'updating'],
  )
  const uploading = seen.find((s) => s.stage === 'uploading')
  assert.equal(uploading?.percent, 45)
  assert.equal(uploading?.sent, 4_500)
  assert.equal(uploading?.total, 10_000)
  assert.equal(uploading?.fileIndex, 1)
  assert.equal(uploading?.fileCount, 2)
})

test('useStoreAddBatch checks multiple IPAs sequentially, detects batch duplicates, and submits valid items', async (t) => {
  const baseOverview: StoreOverview = {
    owner: 'hyperion-cs',
    repo: 'appleseum-store',
    hasToken: true,
    tokenSource: 'db',
    hasDraft: false,
    hasLocalChanges: true,
    pendingUploads: 0,
    draftReleaseId: '2026-12-05-001',
    draftTag: '',
    draftUrl: '',
    latestTag: '',
    latestUrl: '',
    syncedAt: '2026-12-05T10:00:00Z',
    releaseNotes: '',
    diff: {
      added: [],
      removed: [],
      categoriesAdded: [],
      categoriesUpdated: [],
      categoriesRemoved: [],
      tagsAdded: [],
      tagsUpdated: [],
      tagsRemoved: [],
      productsAdded: [],
      productsUpdated: [],
      productsRemoved: [],
      bundlesUpdated: [],
    },
    index: null,
    draftVersionPaths: [],
    push: null,
  }

  const checkByHeader = new Map<string, StoreCheckResult>([
    [
      'alpha.ipa',
      {
        valid: true,
        bundleId: 'com.example.alpha',
        appId: 101,
        name: 'Alpha',
        artistName: 'Maker',
        version: '1.0',
        build: '10',
        minOs: '15.0',
        releasedAt: '2024-11-18T14:25:00Z',
        cdHash: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
        size: 1_000,
        errors: [],
        warnings: [],
        duplicateKind: '',
        needsRepack: false,
      },
    ],
    [
      'alpha-copy.ipa',
      {
        valid: true,
        bundleId: 'com.example.alpha',
        appId: 101,
        name: 'Alpha',
        artistName: 'Maker',
        version: '1.0',
        build: '10',
        minOs: '15.0',
        releasedAt: '2024-11-18T14:25:00Z',
        cdHash: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
        size: 1_000,
        errors: [],
        warnings: [],
        duplicateKind: '',
        needsRepack: false,
      },
    ],
    [
      'alpha-variant.ipa',
      {
        valid: true,
        bundleId: 'com.example.alpha',
        appId: 101,
        name: 'Alpha',
        artistName: 'Maker',
        version: '1.0',
        build: '10',
        minOs: '15.0',
        releasedAt: '2024-11-18T14:25:00Z',
        cdHash: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
        size: 1_100,
        errors: [],
        warnings: [],
        duplicateKind: '',
        needsRepack: false,
      },
    ],
    [
      'fail-add.ipa',
      {
        valid: true,
        bundleId: 'com.example.fail',
        appId: 102,
        name: 'FailApp',
        artistName: 'Maker',
        version: '2.0',
        build: '20',
        minOs: '15.0',
        releasedAt: '2024-11-18T14:25:00Z',
        cdHash: 'cccccccccccccccccccccccccccccccccccccccc',
        size: 1_200,
        errors: [],
        warnings: [],
        duplicateKind: '',
        needsRepack: false,
      },
    ],
  ])

  const addUrls: string[] = []
  t.mock.method(globalThis, 'fetch', async (path: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    const headers = init?.headers as Record<string, string> | undefined
    const disp = headers?.['content-disposition'] ?? headers?.['Content-Disposition'] ?? ''
    if (
      method === 'POST' &&
      path.startsWith('/api/store-admin/stores/hyperion-cs/appleseum-store/check/upload')
    ) {
      for (const [name, res] of checkByHeader) {
        if (disp.includes(name)) return Response.json(res)
      }
      throw new Error(`Unexpected check file: ${disp}`)
    }
    if (
      method === 'POST' &&
      path.startsWith('/api/store-admin/stores/hyperion-cs/appleseum-store/add/upload')
    ) {
      addUrls.push(path)
      if (disp.includes('fail-add.ipa')) {
        return Response.json({ code: 'invalid_package' }, { status: 400 })
      }
      return Response.json({
        ...baseOverview,
        pendingUploads: addUrls.length,
      })
    }
    throw new Error(`Unexpected fetch: ${method} ${path}`)
  })

  const scope = effectScope()
  t.after(() => scope.stop())
  const tagIdExisting = '22222222-2222-4222-8222-222222222222'
  const tagIdSecond = '33333333-3333-4333-8333-333333333333'
  const existingBundles: Bundle[] = [
    {
      id: 'com.example.alpha',
      productId: '44444444-4444-4444-8444-444444444444',
      appStoreId: 101,
      name: 'Alpha',
      aliases: [],
      developerName: 'Maker',
      developerId: 0,
      icon: '',
      country: 'ru',
      categories: ['finance'],
      tags: [tagIdExisting],
      versions: [],
    },
  ]
  const overviews: StoreOverview[] = []
  const batch = scope.run(() =>
    useStoreAddBatch({
      owner: () => 'hyperion-cs',
      repo: () => 'appleseum-store',
      bundles: () => existingBundles,
      onOverview: (next) => overviews.push(next),
    }),
  )!

  batch.enqueueFiles([
    new File(['x'], 'readme.txt'),
    new File(['a1'], 'alpha.ipa'),
    new File(['a2'], 'alpha-copy.ipa'),
    new File(['a3'], 'alpha-variant.ipa'),
    new File(['f1'], 'fail-add.ipa'),
  ])
  await batch.whenChecked()

  assert.equal(batch.items.value.length, 4)
  assert.equal(batch.items.value[0]?.status, 'valid')
  assert.equal(batch.items.value[0]?.productId, '44444444-4444-4444-8444-444444444444')
  assert.equal(batch.items.value[0]?.country, '')
  assert.deepEqual(batch.items.value[0]?.categoryIds, [])
  assert.deepEqual(batch.items.value[0]?.tagIds, [tagIdExisting])
  assert.equal(batch.items.value[1]?.status, 'invalid')
  assert.equal(batch.items.value[1]?.batchDuplicateKind, 'cd_hash')
  assert.equal(batch.items.value[2]?.status, 'duplicate_version')
  assert.equal(batch.items.value[2]?.batchDuplicateKind, 'version')
  assert.equal(batch.items.value[3]?.status, 'valid')

  // Removing alpha-copy.ipa and confirming allowSameVersion on alpha-variant.ipa makes it valid.
  batch.removeItems([batch.items.value[1]!.key])
  assert.equal(batch.items.value.length, 3)
  batch.toggleAllowSameVersion(batch.items.value[1]!.key)
  assert.equal(batch.items.value[1]?.status, 'valid')
  assert.equal(batch.validCount.value, 3)

  // Standalone item retains country and categories; assigning a product clears conflicting fields.
  batch.setItemCountry(batch.items.value[2]!.key, 'KZ')
  batch.setItemCategories(batch.items.value[2]!.key, ['finance', 'bank'])
  batch.setItemTags(batch.items.value[2]!.key, [tagIdSecond])
  assert.equal(batch.items.value[2]?.country, 'kz')
  assert.deepEqual(batch.items.value[2]?.categoryIds, ['finance', 'bank'])

  batch.setItemProduct(batch.items.value[0]!.key, '')
  batch.setItemCountry(batch.items.value[0]!.key, 'KZ')
  batch.setItemCategories(batch.items.value[0]!.key, ['finance', 'bank'])
  assert.equal(batch.items.value[1]?.country, 'kz')
  assert.deepEqual(batch.items.value[1]?.categoryIds, ['finance', 'bank'])

  batch.setItemProduct(batch.items.value[0]!.key, '55555555-5555-4555-8555-555555555555')
  batch.setItemTags(batch.items.value[0]!.key, [tagIdExisting, tagIdSecond])
  assert.equal(batch.items.value[1]?.productId, '55555555-5555-4555-8555-555555555555')
  assert.equal(batch.items.value[1]?.country, '')
  assert.deepEqual(batch.items.value[1]?.categoryIds, [])
  assert.deepEqual(batch.items.value[1]?.tagIds, [tagIdExisting, tagIdSecond])

  const summary = await batch.submitAll()
  assert.equal(summary.addedCount, 2)
  assert.equal(summary.failedCount, 1)
  assert.equal(overviews.length, 2)
  assert.equal(batch.items.value[0]?.status, 'added')
  assert.equal(batch.items.value[1]?.status, 'added')
  assert.equal(batch.items.value[2]?.status, 'add_failed')
  assert.equal(batch.items.value[2]?.errorCode, 'invalid_package')

  assert.equal(addUrls[0]?.includes('productId=55555555-5555-4555-8555-555555555555'), true)
  assert.equal(addUrls[0]?.includes('country='), false)
  assert.equal(addUrls[0]?.includes('categoryIds='), false)
  assert.equal(
    addUrls[0]?.includes(`tagIds=${encodeURIComponent(`${tagIdExisting},${tagIdSecond}`)}`),
    true,
  )
  assert.equal(
    addUrls[1]?.includes(`tagIds=${encodeURIComponent(`${tagIdExisting},${tagIdSecond}`)}`),
    true,
  )
  assert.equal(addUrls[1]?.includes('allowSameVersion=1'), true)
  assert.equal(addUrls[2]?.includes('country=kz'), true)
  assert.equal(addUrls[2]?.includes(`categoryIds=${encodeURIComponent('finance,bank')}`), true)
  assert.equal(addUrls[2]?.includes(`tagIds=${tagIdSecond}`), true)
})

test('useStoreAddBatch keeps hadServerVersionDuplicate sticky across allowSameVersion toggles', async (t) => {
  const seenChecks: boolean[] = []
  t.mock.method(globalThis, 'fetch', async (path: string, init?: RequestInit) => {
    if ((init?.method ?? 'GET') === 'POST' && path.includes('/check/upload')) {
      const allowSame = path.includes('allowSameVersion=1')
      seenChecks.push(allowSame)
      return Response.json({
        valid: allowSame,
        bundleId: 'com.example.dup',
        appId: 500,
        name: 'DupApp',
        artistName: 'Maker',
        developerUrl: '',
        version: '1.0',
        build: '10',
        minOs: '15.0',
        releasedAt: '2024-11-18T14:25:00Z',
        cdHash: 'eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee',
        size: 1_000,
        errors: allowSame ? [] : ['duplicate version'],
        warnings: [],
        duplicateKind: allowSame ? '' : 'version',
        needsRepack: false,
      } satisfies StoreCheckResult)
    }
    throw new Error(`Unexpected fetch: ${init?.method ?? 'GET'} ${path}`)
  })

  const scope = effectScope()
  t.after(() => scope.stop())
  const batch = scope.run(() =>
    useStoreAddBatch({
      owner: () => 'hyperion-cs',
      repo: () => 'appleseum-store',
      bundles: () => [],
      onOverview: () => {},
    }),
  )!

  batch.enqueueFiles([new File(['dup'], 'dup.ipa')])
  await batch.whenChecked()
  const key = batch.items.value[0]!.key
  assert.equal(batch.items.value[0]?.status, 'duplicate_version')
  assert.equal(batch.items.value[0]?.hadServerVersionDuplicate, true)

  batch.toggleAllowSameVersion(key)
  await batch.whenChecked()
  assert.equal(batch.items.value[0]?.status, 'valid')
  assert.equal(batch.items.value[0]?.hadServerVersionDuplicate, true)

  batch.toggleAllowSameVersion(key)
  await batch.whenChecked()
  assert.equal(batch.items.value[0]?.status, 'duplicate_version')
  assert.deepEqual(seenChecks, [false, true, false])
})

test('compareIsoTimestamps sorts by release/added date and keeps missing timestamps last', () => {
  const versions = [
    { version: '10.0.0', releasedAt: '2024-01-10T10:00:00Z' },
    { version: '2.0.0', releasedAt: '2025-05-01T12:00:00Z' },
    { version: '3.0.0', releasedAt: '' },
    { version: '1.10.0', releasedAt: '2025-05-01T12:00:00Z' },
    { version: '1.2.0', releasedAt: '2025-05-01T12:00:00Z' },
  ]

  const desc = [...versions].sort(
    (a, b) =>
      compareIsoTimestamps(a.releasedAt, b.releasedAt, -1) ||
      compareVersionStrings(a.version, b.version) * -1,
  )
  assert.deepEqual(
    desc.map((v) => v.version),
    ['2.0.0', '1.10.0', '1.2.0', '10.0.0', '3.0.0'],
  )

  const asc = [...versions].sort(
    (a, b) =>
      compareIsoTimestamps(a.releasedAt, b.releasedAt, 1) ||
      compareVersionStrings(a.version, b.version),
  )
  assert.deepEqual(
    asc.map((v) => v.version),
    ['10.0.0', '1.2.0', '1.10.0', '2.0.0', '3.0.0'],
  )

  const created = [
    { id: 'old', createdAt: '2026-12-01T08:00:00Z' },
    { id: 'newest', createdAt: '2026-12-08T11:30:00Z' },
    { id: 'mid', createdAt: '2026-12-05T15:00:00Z' },
    { id: 'invalid', createdAt: 'not-a-date' },
  ]
  const createdDesc = [...created].sort((a, b) =>
    compareIsoTimestamps(a.createdAt, b.createdAt, -1),
  )
  assert.deepEqual(
    createdDesc.map((item) => item.id),
    ['newest', 'mid', 'old', 'invalid'],
  )
})

test('loadStores immediately attaches to an active background push without blocking loadStores', async (t) => {
  const activeOverview: StoreOverview = {
    owner: 'hyperion-cs',
    repo: 'appleseum-store',
    hasToken: true,
    tokenSource: 'db',
    hasDraft: true,
    hasLocalChanges: true,
    pendingUploads: 2,
    draftReleaseId: '2026-12-08-001',
    draftTag: '2026-12-08-001',
    draftUrl: '',
    latestTag: '',
    latestUrl: '',
    syncedAt: '2026-12-08T10:00:00Z',
    releaseNotes: '',
    diff: {
      added: [],
      removed: [],
      categoriesAdded: [],
      categoriesUpdated: [],
      categoriesRemoved: [],
      tagsAdded: [],
      tagsUpdated: [],
      tagsRemoved: [],
      productsAdded: [],
      productsUpdated: [],
      productsRemoved: [],
      bundlesUpdated: [],
    },
    index: null,
    draftVersionPaths: [],
    push: {
      stage: 'uploading',
      progress: 40,
      sent: 4_000,
      total: 10_000,
      fileIndex: 1,
      fileCount: 2,
    },
  }
  const doneOverview: StoreOverview = {
    ...structuredClone(activeOverview),
    hasLocalChanges: false,
    pendingUploads: 0,
    push: null,
  }

  let streamController!: ReadableStreamDefaultController<Uint8Array>
  let watchCalled = 0

  t.mock.method(globalThis, 'fetch', async (path: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    if (method === 'GET' && path === '/api/store-admin/stores') {
      const body: StoreList = {
        defRepo: 'hyperion-cs/appleseum-store',
        stores: [
          {
            owner: 'hyperion-cs',
            repo: 'appleseum-store',
            id: 'hyperion-cs/appleseum-store',
            hasToken: true,
            tokenSource: 'db',
            releaseId: '2026-12-08-001',
            hasDraft: true,
            hasLocalChanges: true,
            pendingUploads: 2,
            syncedAt: '2026-12-08T10:00:00Z',
          },
        ],
      }
      return Response.json(body)
    }
    if (method === 'GET' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store') {
      return Response.json(activeOverview)
    }
    if (method === 'GET' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store/push') {
      watchCalled++
      const stream = new ReadableStream<Uint8Array>({
        start(controller) {
          streamController = controller
          controller.enqueue(
            new TextEncoder().encode(
              JSON.stringify({
                stage: 'uploading',
                progress: 75,
                sent: 7_500,
                total: 10_000,
                fileIndex: 2,
                fileCount: 2,
              }) + '\n',
            ),
          )
        },
      })
      return new Response(stream, {
        status: 200,
        headers: { 'content-type': 'application/x-ndjson; charset=utf-8' },
      })
    }
    throw new Error(`Unexpected fetch: ${method} ${path}`)
  })

  const scope = effectScope()
  t.after(() => scope.stop())
  const errorCode = ref('')
  const store = scope.run(() => useStoreAdmin(errorCode))!

  // loadStores must resolve immediately while GET .../push remains open.
  await store.loadStores()
  assert.equal(watchCalled, 1)
  assert.equal(store.pushing.value, true)
  assert.equal(store.busy.value, true)
  assert.equal(store.pushProgress.value?.stage, 'uploading')
  assert.equal(store.pushProgress.value?.percent, 40)

  // Wait for the first streamed chunk to update progress.
  await new Promise<void>((resolve) => {
    const stop = scope.run(() =>
      watch(
        store.pushProgress,
        (prog) => {
          if (prog?.percent === 75) {
            stop()
            resolve()
          }
        },
        { immediate: true },
      ),
    )!
  })
  assert.equal(store.pushProgress.value?.fileIndex, 2)

  // Finish the stream with the final done event.
  streamController.enqueue(
    new TextEncoder().encode(
      JSON.stringify({ stage: 'done', progress: 100, overview: doneOverview }) + '\n',
    ),
  )
  streamController.close()

  await new Promise<void>((resolve) => {
    const stop = scope.run(() =>
      watch(
        store.pushing,
        (pushing) => {
          if (!pushing) {
            stop()
            resolve()
          }
        },
        { immediate: true },
      ),
    )!
  })

  assert.equal(store.pushProgress.value, null)
  assert.equal(store.overview.value?.hasLocalChanges, false)
  assert.equal(store.overview.value?.push, null)
  assert.equal(errorCode.value, '')
})

test('disposing useStoreAdmin scope aborts active push watch stream without setting errorCode', async (t) => {
  const activeOverview: StoreOverview = {
    owner: 'hyperion-cs',
    repo: 'appleseum-store',
    hasToken: true,
    tokenSource: 'db',
    hasDraft: false,
    hasLocalChanges: true,
    pendingUploads: 1,
    draftReleaseId: '2026-12-08-001',
    draftTag: '',
    draftUrl: '',
    latestTag: '',
    latestUrl: '',
    syncedAt: '2026-12-08T10:00:00Z',
    releaseNotes: '',
    diff: {
      added: [],
      removed: [],
      categoriesAdded: [],
      categoriesUpdated: [],
      categoriesRemoved: [],
      tagsAdded: [],
      tagsUpdated: [],
      tagsRemoved: [],
      productsAdded: [],
      productsUpdated: [],
      productsRemoved: [],
      bundlesUpdated: [],
    },
    index: null,
    draftVersionPaths: [],
    push: { stage: 'syncing', progress: 0, sent: 0, total: 0, fileIndex: 0, fileCount: 0 },
  }

  let aborted = false
  let streamStartedResolve!: () => void
  const streamStarted = new Promise<void>((resolve) => {
    streamStartedResolve = resolve
  })

  t.mock.method(globalThis, 'fetch', async (path: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    if (method === 'GET' && path === '/api/store-admin/stores') {
      return Response.json({
        defRepo: 'hyperion-cs/appleseum-store',
        stores: [
          {
            owner: 'hyperion-cs',
            repo: 'appleseum-store',
            id: 'hyperion-cs/appleseum-store',
            hasToken: true,
            tokenSource: 'db',
            releaseId: '2026-12-08-001',
            hasDraft: false,
            hasLocalChanges: true,
            pendingUploads: 1,
            syncedAt: '2026-12-08T10:00:00Z',
          },
        ],
      } satisfies StoreList)
    }
    if (method === 'GET' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store') {
      return Response.json(activeOverview)
    }
    if (method === 'GET' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store/push') {
      streamStartedResolve()
      return await new Promise<Response>((_resolve, reject) => {
        init?.signal?.addEventListener(
          'abort',
          () => {
            aborted = true
            reject(new DOMException('Aborted', 'AbortError'))
          },
          { once: true },
        )
      })
    }
    throw new Error(`Unexpected fetch: ${method} ${path}`)
  })

  const scope = effectScope()
  const errorCode = ref('')
  const store = scope.run(() => useStoreAdmin(errorCode))!
  await store.loadStores()
  await streamStarted

  scope.stop()
  await new Promise((resolve) => setTimeout(resolve, 10))
  assert.equal(aborted, true)
  assert.equal(errorCode.value, '')
})

test('watched push stream failure sets errorCode and refreshes overview without re-attaching', async (t) => {
  const activeOverview: StoreOverview = {
    owner: 'hyperion-cs',
    repo: 'appleseum-store',
    hasToken: true,
    tokenSource: 'db',
    hasDraft: true,
    hasLocalChanges: true,
    pendingUploads: 2,
    draftReleaseId: '2026-12-08-001',
    draftTag: '2026-12-08-001',
    draftUrl: '',
    latestTag: '',
    latestUrl: '',
    syncedAt: '2026-12-08T10:00:00Z',
    releaseNotes: '',
    diff: {
      added: [],
      removed: [],
      categoriesAdded: [],
      categoriesUpdated: [],
      categoriesRemoved: [],
      tagsAdded: [],
      tagsUpdated: [],
      tagsRemoved: [],
      productsAdded: [],
      productsUpdated: [],
      productsRemoved: [],
      bundlesUpdated: [],
    },
    index: null,
    draftVersionPaths: [],
    push: {
      stage: 'uploading',
      progress: 50,
      sent: 5_000,
      total: 10_000,
      fileIndex: 1,
      fileCount: 2,
    },
  }
  const refreshedOverview: StoreOverview = {
    ...structuredClone(activeOverview),
    pendingUploads: 1,
    push: null,
  }

  let overviewCalls = 0
  let watchCalls = 0

  t.mock.method(globalThis, 'fetch', async (path: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    if (method === 'GET' && path === '/api/store-admin/stores') {
      return Response.json({
        defRepo: 'hyperion-cs/appleseum-store',
        stores: [
          {
            owner: 'hyperion-cs',
            repo: 'appleseum-store',
            id: 'hyperion-cs/appleseum-store',
            hasToken: true,
            tokenSource: 'db',
            releaseId: '2026-12-08-001',
            hasDraft: true,
            hasLocalChanges: true,
            pendingUploads: 2,
            syncedAt: '2026-12-08T10:00:00Z',
          },
        ],
      } satisfies StoreList)
    }
    if (method === 'GET' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store') {
      overviewCalls++
      return Response.json(overviewCalls === 1 ? activeOverview : refreshedOverview)
    }
    if (method === 'GET' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store/push') {
      watchCalls++
      const lines = [
        JSON.stringify({ stage: 'uploading', progress: 50, error: 'store_github_unavailable' }),
      ].join('\n')
      return new Response(lines + '\n', {
        status: 200,
        headers: { 'content-type': 'application/x-ndjson; charset=utf-8' },
      })
    }
    throw new Error(`Unexpected fetch: ${method} ${path}`)
  })

  const scope = effectScope()
  t.after(() => scope.stop())
  const errorCode = ref('')
  const store = scope.run(() => useStoreAdmin(errorCode))!
  await store.loadStores()

  await new Promise<void>((resolve) => {
    const stop = scope.run(() =>
      watch(
        store.pushing,
        (pushing) => {
          if (!pushing) {
            stop()
            resolve()
          }
        },
        { immediate: true },
      ),
    )!
  })

  assert.equal(errorCode.value, 'store_github_unavailable')
  assert.equal(overviewCalls, 2)
  assert.equal(watchCalls, 1)
  assert.equal(store.overview.value?.pendingUploads, 1)
  assert.equal(store.pushProgress.value, null)
})

test('discardDraft calls DELETE /draft and updates overview', async (t) => {
  const dirtyOverview: StoreOverview = {
    owner: 'hyperion-cs',
    repo: 'appleseum-store',
    hasToken: false,
    tokenSource: 'none',
    hasDraft: false,
    hasLocalChanges: true,
    pendingUploads: 1,
    draftReleaseId: '2026-12-11-001',
    draftTag: '',
    draftUrl: '',
    latestTag: '2026-12-10-001',
    latestUrl: '',
    syncedAt: '2026-12-10T10:00:00Z',
    releaseNotes: '',
    diff: {
      added: [],
      removed: [],
      categoriesAdded: [],
      categoriesUpdated: [],
      categoriesRemoved: [],
      tagsAdded: [],
      tagsUpdated: [],
      tagsRemoved: [],
      productsAdded: [],
      productsUpdated: [],
      productsRemoved: [],
      bundlesUpdated: [],
    },
    index: null,
    draftVersionPaths: [],
    push: null,
  }
  const cleanOverview: StoreOverview = {
    ...structuredClone(dirtyOverview),
    hasLocalChanges: false,
    pendingUploads: 0,
    draftReleaseId: '',
  }

  let deleteCalls = 0
  t.mock.method(globalThis, 'fetch', async (path: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    if (method === 'GET' && path === '/api/store-admin/stores') {
      return Response.json({
        defRepo: 'hyperion-cs/appleseum-store',
        stores: [
          {
            owner: 'hyperion-cs',
            repo: 'appleseum-store',
            id: 'hyperion-cs/appleseum-store',
            hasToken: false,
            tokenSource: 'none',
            releaseId: '2026-12-11-001',
            hasDraft: false,
            hasLocalChanges: true,
            pendingUploads: 1,
            syncedAt: '2026-12-10T10:00:00Z',
          },
        ],
      } satisfies StoreList)
    }
    if (method === 'GET' && path === '/api/store-admin/stores/hyperion-cs/appleseum-store') {
      return Response.json(dirtyOverview)
    }
    if (
      method === 'DELETE' &&
      path === '/api/store-admin/stores/hyperion-cs/appleseum-store/draft'
    ) {
      deleteCalls++
      return Response.json(cleanOverview)
    }
    throw new Error(`Unexpected fetch: ${method} ${path}`)
  })

  const scope = effectScope()
  t.after(() => scope.stop())
  const errorCode = ref('')
  const store = scope.run(() => useStoreAdmin(errorCode))!
  await store.loadStores()
  assert.equal(store.overview.value?.hasLocalChanges, true)

  const result = await store.discardDraft()
  assert.equal(deleteCalls, 1)
  assert.equal(result?.hasLocalChanges, false)
  assert.equal(store.overview.value?.hasLocalChanges, false)
  assert.equal(store.overview.value?.draftReleaseId, '')
  assert.equal(errorCode.value, '')
})

test('bundleMissingFields flags missing category and country only on standalone bundles', () => {
  assert.deepEqual(bundleMissingFields({ productId: 'prod-1', country: '', categories: [] }), {
    category: false,
    country: false,
  })
  assert.deepEqual(bundleMissingFields({ productId: '', country: '', categories: [] }), {
    category: true,
    country: true,
  })
  assert.deepEqual(bundleMissingFields({ productId: '', country: 'ru', categories: [] }), {
    category: true,
    country: false,
  })
  assert.deepEqual(
    bundleMissingFields({ productId: '', country: '   ', categories: ['finance'] }),
    {
      category: false,
      country: true,
    },
  )
  assert.deepEqual(bundleMissingFields({ productId: '', country: 'ru', categories: ['finance'] }), {
    category: false,
    country: false,
  })
})
