import { defineConfig } from '@playwright/test'
import { defHttpPort } from './src/api/types.ts'

const defPreviewUrl = `http://127.0.0.1:${defHttpPort}`

export default defineConfig({
  testDir: './tests',
  fullyParallel: false,
  workers: 1,
  use: {
    baseURL: process.env.APPLESEUM_PREVIEW_URL ?? defPreviewUrl,
    screenshot: 'off',
    trace: 'off',
  },
  projects: [
    { name: 'chromium', use: { browserName: 'chromium' } },
    {
      name: 'webkit',
      use: {
        browserName: 'webkit',
        launchOptions: { executablePath: process.env.APPLESEUM_WEBKIT_PATH },
      },
    },
  ],
})
