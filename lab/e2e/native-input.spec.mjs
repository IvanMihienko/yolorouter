import { test, expect } from '@playwright/test'
import { createHash, randomUUID } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { login, settings } from '../seed.mjs'

const env = process.env.LAB_ENV || 'stage'
const { mock, upstream } = settings(env)
const hash = value => createHash('sha256').update(value).digest('hex')
const sample = name => readFileSync(new URL(name.startsWith('check.')
  ? `../../internal/service/providerclient/media/${name}` : `../fixtures/${name}`, import.meta.url))

// Compare the mock's independent wire observations with the ORIGINAL files.
// This is intentionally independent of the gateway's codecs and manifest.
function examples() {
  const expected = ['user', `text:${hash('first')}`, 'assistant', `text:${hash('ready')}`, 'user']
  const parts = []
  for (const [kind, mime, filename] of [
    ['image_url', 'image/png', 'red.png'], ['input_audio', 'audio/wav', 'check.wav'],
    ['video_url', 'video/mp4', 'check.mp4'], ['file', 'application/pdf', 'check.pdf'],
    ['input_audio', 'audio/mpeg', 'voice.mp3'], ['file', 'text/plain', 'note.txt'],
    ['image_url', 'image/jpeg', 'red.jpg'], ['video_url', 'video/webm', 'clip.webm'],
  ]) {
    const bytes = sample(filename)
    const data = bytes.toString('base64')
    const url = `data:${mime};base64,${data}`
    const source = kind === 'input_audio' ? { format: filename.split('.').pop(), data }
      : kind === 'file' ? { filename, file_data: url } : { url }
    parts.push({ type: kind, [kind]: source })
    expected.push(`${kind}:${mime}:${hash(bytes)}`)
  }
  const url = 'https://example.invalid/fixture.mp4?test=reference'
  parts.push({ type: 'video_url', video_url: { url } }, { type: 'text', text: 'finish' })
  expected.push(`video_url:url:${hash(url)}`, `text:${hash('finish')}`)
  const messages = [{ role: 'user', content: 'first' }, { role: 'assistant', content: 'ready' }, { role: 'user', content: parts }]
  return { messages, expected: expected.join('|') }
}

test('public relay preserves ordered mixed attachments and refuses unknown references locally', async ({ request }) => {
  const provider = await login(request, env)
  async function admin(path, data, method = data ? 'POST' : 'GET') {
    const res = await request.fetch(`/api/admin/${path}`, { method, data, maxRedirects: 0 })
    const reply = await res.json()
    if (!res.ok() || reply.code !== 0) throw Error(`${method} ${path}: ${res.status()} / ${reply.code}`)
    return reply.data
  }
  const count = async () => (await (await request.get(`${mock}/lab/observed`)).json()).count
  if ((await admin(`providers/${provider}`)).base_url !== upstream) throw Error('Unexpected lab provider')
  const name = `lab-native-${randomUUID()}`
  const { id } = await admin('models', { name, output_modalities: ['text'] })
  let keyID
  try {
    const route = await admin(`models/${id}/candidates/test-and-create`, {
      provider_id: provider, provider_model_name: 'lab-observe', input_price: 0, output_price: 0, max_output: 4096,
    })
    expect(route.created).toBe(true)
    await admin(`models/${id}/candidates/${route.candidate.id}/status`, { enabled: true }, 'PATCH')
    await admin(`models/${id}/status`, { enabled: true }, 'PATCH')
    const created = await admin('api-keys', { remark: name, allow_all_models: false, model_ids: [id] })
    keyID = created.api_key.id
    const headers = { Authorization: `Bearer ${created.plaintext_key}` }
    const post = (messages, stream) => request.post('/v1/chat/completions', {
      data: { model: name, messages, stream }, headers, maxRedirects: 0,
    })
    const { messages, expected } = examples()
    const before = await count()
    const result = await post(messages, false)
    expect(result.status()).toBe(200)
    expect((await result.json()).choices[0].message.content).toBe(expected)
    const streamed = await post(messages, true)
    expect(streamed.status()).toBe(200)
    const body = await streamed.text()
    expect(body).toContain(expected)
    expect(body).toContain('[DONE]')
    expect(await count()).toBe(before + 2)
    for (const part of [{ type: 'file', file: { file_id: 'unbound' } }, { type: 'unknown_media' }]) {
      const rejected = await post([{ role: 'user', content: [{ type: 'text', text: 'test' }, part] }], false)
      expect(rejected.status()).toBe(400)
      expect((await rejected.json()).error.type).toBe('invalid_request_error')
    }
    expect(await count()).toBe(before + 2)
  } finally {
    try {
      if (keyID) await admin(`api-keys/${keyID}/revoke`, undefined, 'PATCH')
    } finally {
      await admin(`models/${id}`, undefined, 'DELETE')
    }
  }
})
