import { readFileSync } from 'node:fs'
import { request } from '@playwright/test'
import { pathToFileURL } from 'node:url'

export function settings(env) {
  if (!['dev', 'stage'].includes(env)) throw Error('Unknown lab target')
  return {
    baseURL: env === 'dev' ? 'http://127.0.0.1:5173' : 'http://127.0.0.1:8082',
    mock: env === 'dev' ? 'http://127.0.0.1:8091' : 'http://127.0.0.1:8092',
    upstream: env === 'dev' ? 'http://127.0.0.1:8091/v1' : 'http://mock:8091/v1',
  }
}
export async function login(api, env, setup = false) {
  const { upstream } = settings(env)
  const data = JSON.parse(readFileSync(new URL(`../.scratch/lab/${env}/admin.json`, import.meta.url)))
  async function call(path, body, method = body ? 'POST' : 'GET') {
    const res = await api.fetch('/api/admin/' + path, {
      method, data: body, maxRedirects: 0, timeout: 15000,
    })
    const result = await res.json()
    if (!res.ok() || result.code !== 0) throw Error(`${path}: HTTP ${res.status()} code ${result.code}`)
    return result.data
  }
  const ready = (await call('auth/state')).initialized
  if (!ready && !setup) throw Error('Initialize lab first')
  await call(ready ? 'auth/login' : 'auth/setup', data)
  const name = `Mock Provider (${env})`
  let provider = (await call('providers')).list?.find(p => p.name === name)
  if (!provider && setup) {
    provider = await call('providers', { name, provider_type: 'openai', base_url: upstream,
      management_status: 1, key_label: 'fixture', key_plaintext: 'local-fixture-only', test_model: 'lab-chat' })
  }
  if (!provider?.id || provider.base_url !== upstream) throw Error('Lab provider mismatch')
  if (setup) {
    const detail = await call(`providers/${provider.id}`)
    const fixture = detail.keys?.find(key => key.label === 'fixture' && key.test_model === 'lab-chat')
    if (!fixture || fixture.last_test_result !== 0) throw Error('Mock verification failed')
    if (fixture.management_status !== 1) {
      await call(`providers/${provider.id}/keys/${fixture.id}/status`, { enabled: true }, 'PATCH')
    }
  }
  return provider.id
}
if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) {
  const env = process.argv[2]
  const { baseURL } = settings(env)
  const api = await request.newContext({ baseURL })
  try { console.log(`${env}: ready, mock provider #${await login(api, env, true)}`) }
  finally { await api.dispose() }
}
