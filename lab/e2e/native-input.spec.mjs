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

// The lab provider only speaks Chat. A Gemini ingress must therefore pass
// through the IR, and the observed types must be Chat parts, not Gemini parts.
async function checkTranslatedInput(request, headers, name, stream) {
  const parts = [{ text: 'inspect' }]
  const expected = ['user', `text:${hash('inspect')}`]
  for (const [mimeType, filename, chatKind] of [
    ['video/mp4', 'check.mp4', 'video_url'],
    ['application/pdf', 'check.pdf', 'file'],
    ['image/png', 'red.png', 'image_url'],
    ['audio/wav', 'check.wav', 'input_audio'],
  ]) {
    const bytes = sample(filename)
    parts.push({ inlineData: { mimeType, data: bytes.toString('base64') } })
    expected.push(`${chatKind}:${mimeType}:${hash(bytes)}`)
    parts.push({ text: filename })
    expected.push(`text:${hash(filename)}`)
  }
  const action = stream ? 'streamGenerateContent?alt=sse' : 'generateContent'
  const result = await request.post(`/v1beta/models/${name}:${action}`, {
    headers, maxRedirects: 0, data: { contents: [{ role: 'user', parts }] },
  })
  expect(result.status()).toBe(200)
  if (stream) expect(result.headers()['content-type']).toContain('text/event-stream')
  const events = stream
    ? (await result.text()).split(/\r?\n/).filter(line => line.startsWith('data:')).map(line => JSON.parse(line.slice(5)))
    : [await result.json()]
  const candidates = events.flatMap(event => event.candidates ?? [])
  const answer = candidates.flatMap(candidate => candidate.content?.parts ?? []).map(part => part.text ?? '').join('')
  expect(answer).toBe(expected.join('|'))
  expect(candidates.some(candidate => candidate.finishReason === 'STOP')).toBe(true)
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
    for (const stream of [false, true]) {
      await test.step(`Gemini to Chat (stream=${stream})`, () => checkTranslatedInput(request, headers, name, stream))
    }
    expect(await count()).toBe(before + 4)
    // A text-only control must be visible to the counter too. Otherwise a
    // stripped request could slip through the zero-dispatch assertion.
    const control = await post([{ role: 'user', content: 'control' }], false)
    expect(control.status()).toBe(200)
    expect(await count()).toBe(before + 5)
    // R02: the same independent Chat observer must see bytes from both
    // Responses audio variants and Messages documents, in both modes.
    const audio = sample('voice.mp3')
    const pdf = sample('check.pdf')
    const audioParts = [
      { type: 'input_audio', audio_url: `data:audio/mpeg;base64,${audio.toString('base64')}` },
      { type: 'input_audio', input_audio: { format: 'mp3', data: audio.toString('base64') } },
    ]
    let sent = before + 5
    for (const stream of [false, true]) {
      for (const part of [...audioParts, { type: 'document', source: {
        type: 'base64', media_type: 'application/pdf', data: pdf.toString('base64'),
      } }]) {
        const claude = part.type === 'document'
        const text = value => ({ type: claude ? 'text' : 'input_text', text: value })
        const history = [{ role: 'user', content: [text('first'), part, text('last')] }]
        const evidence = ['user', `text:${hash('first')}`, claude
          ? `file:application/pdf:${hash(pdf)}` : `input_audio:audio/mpeg:${hash(audio)}`, `text:${hash('last')}`].join('|')
        const res = await request.post(claude ? '/v1/messages' : '/v1/responses', {
          headers, maxRedirects: 0, data: { model: name, stream, ...(claude
            ? { max_tokens: 512, messages: history } : { input: history }) },
        })
        expect(res.status()).toBe(200)
        if (stream) {
          const sse = await res.text()
          expect(sse).toContain(evidence)
          expect(sse).toContain(claude ? 'message_stop' : 'response.completed')
        } else {
          const reply = await res.json()
          const blocks = claude ? reply.content : reply.output.flatMap(item => item.content ?? [])
          expect(blocks.map(block => block.text).join('')).toBe(evidence)
        }
        expect(await count()).toBe(++sent)
      }
    }
    await admin(`models/${id}`, { name, input_modalities: ['text', 'image', 'audio', 'file'] }, 'PATCH')
    const incompatible = await post(messages, true)
    expect(incompatible.status()).toBe(400)
    const error = (await incompatible.json()).error
    expect(error.type).toBe('invalid_request_error')
    expect(error.message).toMatch(/video/i)
    expect(await count()).toBe(sent)
  } finally {
    try {
      if (keyID) await admin(`api-keys/${keyID}/revoke`, undefined, 'PATCH')
    } finally {
      await admin(`models/${id}`, undefined, 'DELETE')
    }
  }
})