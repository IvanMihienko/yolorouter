import { test, expect } from '@playwright/test'
import { login, settings } from '../seed.mjs'

const env = process.env.LAB_ENV || 'stage'
const { mock } = settings(env)

async function probe(page, name) {
  const id = await login(page.request, env)
  await page.addInitScript(() => localStorage.setItem('yolorouter-locale', 'en'))
  await page.goto(`/providers/${id}`)
  await page.getByText('Model Mapping', { exact: true }).click()
  await page.getByRole('button', { name: 'Import Models', exact: true }).click()
  await page.getByPlaceholder('Filter by public name or upstream id').fill(name)
  await page.locator('.import-row__name').filter({ hasText: name }).click()
  await page.locator('.import-detail__probe').click()
  return page.locator('.import-detail__probe-report')
}

test('single probe shows both live rounds before the terminal result', async ({ page }) => {
  const report = await probe(page, 'lab-chat')
  const bars = report.getByRole('progressbar')
  await expect(bars).toHaveCount(2)
  await expect(report.locator('.sample-card')).toHaveCount(6)
  await expect(report.locator('.segment.is-running').first()).toBeVisible()
  await expect(report.locator('.import-detail__probe-report__icon--ok')).toHaveCount(7)
  for (const label of ['Audio input', 'Video input', 'File input']) {
    await expect(report.locator('.import-detail__probe-report__entry').filter({ hasText: label })).toContainText('Confirmed')
  }
  await expect(bars.first()).toHaveAttribute('aria-valuenow', '3')
  await expect(bars.last().locator('.is-running').first()).toBeVisible()
  await expect(bars.last()).toHaveAttribute('aria-valuenow', '3')
  await expect(report).toContainText('6/6 accepted')
  await expect(report.locator('.fingerprint footer')).toBeVisible()
})

for (const [model, message] of [['lab-quota', 'Quota / rate limit'], ['lab-broken', 'Incomplete response']]) {
  test(`${model}: show sample diagnostics rather than a generic failure`, async ({ page }) => {
    const report = await probe(page, model)
    await expect(report.locator('.fingerprint footer')).toBeVisible()
    await expect(report.locator('.sample-card.is-error')).toHaveCount(6)
    await expect(report.locator('.sample-card').first()).toContainText(message)
    await expect(report).toContainText('0/6 accepted')
  })
}

test('basic probe failure never starts a fingerprint request', async ({ page }) => {
  const fingerprint = []
  page.on('request', r => { if (r.url().endsWith('/models/fingerprint')) fingerprint.push(r.method()) })
  const report = await probe(page, 'lab-503')
  await expect(report.locator('.import-detail__probe-report__duration')).toBeVisible()
  await expect(report.locator('.fingerprint')).toHaveCount(0)
  expect(fingerprint).toEqual([])
})

for (const [path, terminal] of [['/v1/chat/completions', '[DONE]'], ['/v1/messages', 'message_stop'],
  ['/v1/responses', 'response.completed'], ['/v1beta/models/lab-chat:streamGenerateContent?alt=sse', 'STOP']]) {
  test(`mock stream: ${path}`, async ({ request }) => {
    const response = await request.post(mock + path, { data: { model: 'lab-chat', stream: true } })
    expect(response.status()).toBe(200)
    expect(response.headers()['content-type']).toContain('text/event-stream')
    const body = await response.text()
    expect(body).toContain('PONG')
    expect(body).toContain(terminal)
  })
}

test('mock errors and a cancellable slow request', async ({ request }) => {
  for (const status of [401, 402, 429, 500, 503]) {
    const res = await request.post(mock + '/v1/chat/completions', { data: { model: `lab-${status}` } })
    expect(res.status()).toBe(status)
  }
  await expect(request.post(mock + '/v1/chat/completions', {
    data: { model: 'lab-slow' }, timeout: 300,
  })).rejects.toThrow(/timeout/i)
})
