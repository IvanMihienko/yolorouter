// Dedicated ephemeral browser context: do not replace an operator session on 127.0.0.1.
import { chromium } from '@playwright/test'
import { login, settings } from './seed.mjs'

const env = process.argv[2]
const { baseURL } = settings(env)
const browser = await chromium.launch({
  headless: process.env.LAB_HEADLESS === '1',
  channel: process.platform === 'darwin' ? 'chrome' : undefined,
})
try {
  const context = await browser.newContext({ baseURL })
  const id = await login(context.request, env)
  const page = await context.newPage()
  await page.goto(`/providers/${id}`)
  await page.getByRole('heading', { name: `Mock Provider (${env})` }).waitFor()
  console.log(`Lab ${env} ready on ${baseURL}`)
  if (process.env.LAB_HEADLESS !== '1') await page.waitForEvent('close', { timeout: 0 })
} finally {
  await browser.close()
}
