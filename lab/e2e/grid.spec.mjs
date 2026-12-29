import { test, expect, request as api } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import { login, settings } from '../seed.mjs'

const env = process.env.LAB_ENV || 'stage'
const { upstream, baseURL } = settings(env)
const protocols = { chat: 'openai', messages: 'anthropic', responses: 'responses', gemini: 'gemini' }
const messages = ['first', 'ready', 'last'].map((content, i) => ({ role: i === 1 ? 'assistant' : 'user', content }))

function input(proto, model, stream) {
  const common = { model, stream, messages }
  switch (proto) {
    case 'chat': return ['/v1/chat/completions', stream ? { ...common, stream_options: { include_usage: true } } : common]
    case 'messages': return ['/v1/messages', { ...common, max_tokens: 80 }]
    case 'responses': return ['/v1/responses', { model, stream, input: messages }]
    case 'gemini': return [`/v1beta/models/${model}:${stream ? 'streamGenerateContent?alt=sse' : 'generateContent'}`, {
      contents: messages.map(({ role, content }) => ({ role: role === 'assistant' ? 'model' : role, parts: [{ text: content }] })),
    }]
  }
}

async function check(res, proto, stream, expected) {
  expect(res.status()).toBe(200)
  const body = await res.text()
  const lines = stream ? body.split(/\r?\n/).filter(s => s.startsWith('data:')).map(s => s.slice(5).trim()) : [body]
  if (stream) expect(res.headers()['content-type']).toContain('text/event-stream')
  const frames = lines.filter(s => s !== '[DONE]').map(s => JSON.parse(s))
  expect(frames.some(f => f.error || f.type === 'response.failed')).toBe(false)
  let text, usage
  if (proto === 'chat') {
    const choices = frames.flatMap(f => f.choices)
    text = choices.map(c => (c.delta ?? c.message)?.content).join('')
    expect(choices.filter(c => c.finish_reason).map(c => c.finish_reason)).toEqual(['stop'])
    if (stream) {
      expect(lines.at(-1)).toBe('[DONE]')
      expect(lines.filter(s => s === '[DONE]')).toHaveLength(1)
    }
    const u = frames.findLast(f => f.usage)?.usage
    usage = [u?.prompt_tokens, u?.completion_tokens]
  } else if (proto === 'responses') {
    const last = stream ? frames.find(f => f.type === 'response.completed')?.response : frames[0]
    expect(last?.status).toBe('completed')
    if (stream) expect(frames.filter(f => f.type === 'response.completed')).toHaveLength(1)
    text = stream ? frames.filter(f => f.type === 'response.output_text.delta').map(f => f.delta).join('')
      : last.output.flatMap(o => o.content ?? []).map(c => c.text).join('')
    usage = [last.usage?.input_tokens, last.usage?.output_tokens]
  } else if (proto === 'messages') {
    if (stream) {
      expect(frames.at(-1)?.type).toBe('message_stop')
      expect(frames.filter(f => f.type === 'message_stop')).toHaveLength(1)
      expect(frames.find(f => f.type === 'message_delta')?.delta.stop_reason).toBe('end_turn')
    } else expect(frames[0].stop_reason).toBe('end_turn')
    text = stream ? frames.map(f => f.delta?.text).join('') : frames[0].content.map(c => c.text).join('')
    const u = Object.assign({}, ...frames.map(f => f.message?.usage ?? f.usage))
    usage = [u.input_tokens, u.output_tokens]
  } else {
    const candidates = frames.flatMap(f => f.candidates ?? [])
    expect(candidates.filter(c => c.finishReason).map(c => c.finishReason)).toEqual(['STOP'])
    text = candidates.flatMap(c => c.content?.parts ?? []).map(p => p.text).join('')
    const u = frames.findLast(f => f.usageMetadata)?.usageMetadata
    usage = [u?.promptTokenCount, u?.candidatesTokenCount]
  }
  expect(text).toBe(expected)
  expect(usage).toEqual([4, 2])
}

for (const [out, provider_type] of Object.entries(protocols)) {
  test.describe(`forced ${out}`, () => {
    let admin, client, name, headers
    const cleanup = []
    const mapped = `lab-grid-${provider_type}`
    test.beforeAll(async () => {
      client = await api.newContext({ baseURL })
      await login(client, env)
      admin = async (path, data, method = data ? 'POST' : 'GET') => {
        const res = await client.fetch(`/api/admin/${path}`, { method, data, maxRedirects: 0 })
        const result = await res.json()
        if (!res.ok() || result.code !== 0) throw Error(`${method} ${path}: ${res.status()} / ${result.code}`)
        return result.data
      }
      name = `grid-${randomUUID()}`
      const base_url = `${upstream.replace(/\/v1$/, '')}/grid/${provider_type}/v1`
      const provider = await admin('providers', { name, provider_type, base_url, management_status: 1,
        key_label: 'fixture', key_plaintext: 'local-fixture-only', test_model: mapped })
      const providerPath = `providers/${provider.id}`
      cleanup.push(() => admin(providerPath, undefined, 'DELETE'))
      const detail = await admin(providerPath)
      expect(detail.base_url).toBe(base_url)
      const key = detail.keys.find(k => k.label === 'fixture')
      const keyPath = `${providerPath}/keys/${key.id}`
      cleanup.push(() => admin(keyPath, undefined, 'DELETE'))
      expect(key.last_test_result).toBe(0)
      if (key.management_status !== 1) await admin(`${keyPath}/status`, { enabled: true }, 'PATCH')
      const { id } = await admin('models', { name, output_modalities: ['text'] })
      cleanup.push(() => admin(`models/${id}`, undefined, 'DELETE'))
      const route = await admin(`models/${id}/candidates/test-and-create`, {
        provider_id: provider.id, provider_model_name: mapped, input_price: 0, output_price: 0, max_output: 4096,
      })
      expect(route.created).toBe(true)
      await admin(`models/${id}/candidates/${route.candidate.id}/status`, { enabled: true }, 'PATCH')
      await admin(`models/${id}/status`, { enabled: true }, 'PATCH')
      const keyData = await admin('api-keys', { remark: name, allow_all_models: false, model_ids: [id] })
      cleanup.push(() => admin(`api-keys/${keyData.api_key.id}/revoke`, undefined, 'PATCH'))
      headers = { Authorization: `Bearer ${keyData.plaintext_key}` }
    })
    test.afterAll(async () => {
      const failures = []
      while (cleanup.length) await cleanup.pop()().catch(err => failures.push(err.message))
      await client?.dispose()
      expect(failures).toEqual([])
    })
    for (const ingress of Object.keys(protocols)) for (const stream of [false, true]) {
      test(`grid-${ingress}-${out}-${stream ? 'stream' : 'json'}`, async ({ request }) => {
        const [path, data] = input(ingress, name, stream)
        const result = await request.post(path, { headers, data, maxRedirects: 0, timeout: 12000 })
        await check(result, ingress, stream, `${mapped}:${stream ? 'sse' : 'json'}:ordered`)
      })
    }
  })
}
