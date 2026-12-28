import { defineConfig } from '@playwright/test'
import { settings } from './seed.mjs'

export default defineConfig({
  outputDir: `test-results/${process.env.LAB_ENV || 'stage'}`,
  testDir: './e2e', workers: 1, retries: 0, timeout: 45000,
  expect: { timeout: 12000 }, reporter: 'list', forbidOnly: true,
  use: {
    baseURL: settings(process.env.LAB_ENV || 'stage').baseURL,
    channel: process.platform === 'darwin' && !process.env.CI ? 'chrome' : undefined,
    viewport: { width: 1440, height: 960 }, locale: 'en-US',
    screenshot: 'only-on-failure', trace: 'off',
  },
})
