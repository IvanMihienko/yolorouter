import { test, expect } from '@playwright/test'
import assert from 'node:assert/strict'
import { createHash, randomUUID } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { login, settings } from '../seed.mjs'

const env = process.env.LAB_ENV || 'stage'
const { mock, upstream } = settings(env)
const hash = value => createHash('sha256').update(value).digest('hex')
const sample = name => readFileSync(new URL(name.startsWith('check.')
  ? `../../internal/service/providerclient/media/${name}` : `../fixtures/${name}`, import.meta.url))

// SSE dispatches a record on a blank line, not on each data field.
function events(body) {
  const records = body.replace(/\r\n?/g, '\n').split(/\n\n+/)
  assert.equal(records.pop(), '', 'unterminated SSE record')
  const frames = []
  for (const record of records) {
    let event
    const data = []
    for (const line of record.split('\n')) {
      if (!line || line.startsWith(':')) continue
      if (line.startsWith('data:')) data.push(line.slice(5).replace(/^ /, ''))
      else if (line.startsWith('event:') && event === undefined) event = line.slice(6).trim()
      else assert.fail('unexpected SSE field')
    }
    if (!data.length && event === undefined) continue
    const payload = data.join('\n')
    const frame = payload === '[DONE]' ? payload : JSON.parse(payload)
    assert.ok(frame === '[DONE]' || (frame && typeof frame === 'object' && !Array.isArray(frame) && frame.error == null))
    if (event !== undefined) assert.equal(event, frame.type, 'SSE event/type mismatch')
    frames.push(frame)
  }
  assert.ok(frames.length, 'empty SSE stream')
  return frames
}

function textDelta(value) {
  assert.ok(typeof value === 'string' && value.length > 0, 'missing text delta')
  return value
}

function checkOutput(response, expected) {
  assert.equal(response.status, 'completed')
  assert.ok(response.error == null && response.incomplete_details == null)
  assert.equal(response.output.length, 1)
  const [item] = response.output
  assert.equal(item.type, 'message')
  assert.equal(item.role, 'assistant')
  if ('status' in item) assert.equal(item.status, 'completed')
  assert.equal(item.content.length, 1)
  assert.equal(item.content[0].type, 'output_text')
  assert.equal(item.content[0].text, expected)
  return item
}

// lab-observe speaks Chat, so Responses always goes through the encoder.
// Check each snapshot independently against the original attachment hashes.
function checkResponses(frames, expected) {
  const [created, progress, added, part] = frames
  const [textDone, partDone, itemDone, completed] = frames.slice(-4)
  const deltas = frames.slice(4, -4)
  assert.ok(deltas.length, 'missing Responses deltas')
  assert.deepEqual(frames.map(f => f.type), [
    'response.created', 'response.in_progress', 'response.output_item.added', 'response.content_part.added',
    ...deltas.map(() => 'response.output_text.delta'), 'response.output_text.done', 'response.content_part.done',
    'response.output_item.done', 'response.completed',
  ])
  for (const [i, frame] of frames.entries()) assert.equal(frame.sequence_number, i)
  const item = checkOutput(completed.response, expected)
  for (const { response } of [created, progress]) {
    assert.equal(response.id, completed.response.id)
    assert.equal(response.status, 'in_progress')
    assert.ok(response.error == null && response.incomplete_details == null)
    assert.deepEqual(response.output, [])
  }
  assert.ok(item.id && item.status === 'completed')
  assert.equal(added.item.id, item.id)
  assert.equal(added.item.status, 'in_progress')
  assert.deepEqual(added.item.content, [])
  assert.equal(added.output_index, 0)
  assert.equal(itemDone.output_index, 0)
  for (const frame of [part, ...deltas, textDone, partDone]) {
    assert.equal(frame.item_id, item.id)
    assert.equal(frame.output_index, 0)
    assert.equal(frame.content_index, 0)
  }
  assert.equal(part.part.type, 'output_text')
  assert.equal(part.part.text, '')
  assert.equal(deltas.map(f => textDelta(f.delta)).join(''), expected)
  assert.equal(textDone.text, expected)
  assert.equal(partDone.part.type, 'output_text')
  assert.equal(partDone.part.text, expected)
  assert.deepEqual(itemDone.item, item)
}

function checkMessages(frames, expected) {
  const [start, block] = frames
  assert.equal(start.type, 'message_start')
  assert.equal(start.message.role, 'assistant')
  assert.deepEqual(start.message.content, [])
  assert.ok(start.message.stop_reason == null)
  assert.equal(block.type, 'content_block_start')
  assert.equal(block.index, 0)
  assert.deepEqual(block.content_block, { type: 'text', text: '' })
  assert.deepEqual(frames.slice(-3).map(f => f.type), ['content_block_stop', 'message_delta', 'message_stop'])
  assert.equal(frames.at(-3).index, 0)
  assert.equal(frames.at(-2).delta.stop_reason, 'end_turn')
  assert.equal(frames.slice(2, -3).map(f => {
    assert.equal(f.type, 'content_block_delta')
    assert.equal(f.index, 0)
    assert.equal(f.delta.type, 'text_delta')
    return textDelta(f.delta.text)
  }).join(''), expected)
}

function checkGemini(frames, expected) {
  const text = frames.map((f, i) => {
    assert.equal(f.candidates.length, 1)
    const [candidate] = f.candidates
    if ('index' in candidate) assert.equal(candidate.index, 0)
    assert.equal(candidate.finishReason, i === frames.length - 1 ? 'STOP' : undefined)
    assert.equal(candidate.content.role, 'model')
    const parts = candidate.content.parts
    if (i < frames.length - 1) assert.ok(parts.length)
    return parts.map(part => {
      assert.ok(!part.thought)
      return textDelta(part.text)
    }).join('')
  }).join('')
  assert.equal(text, expected)
}

async function checkReply(res, proto, stream, expected) {
  expect(res.status()).toBe(200)
  expect(res.headers()['content-type']?.split(';')[0].trim()).toBe(stream ? 'text/event-stream' : 'application/json')
  const frames = stream ? events(await res.text()) : [await res.json()]
  const [reply] = frames
  assert.ok(reply.error == null)
  if (proto === 'gemini') return checkGemini(frames, expected)
  if (proto === 'responses') return stream ? checkResponses(frames, expected) : checkOutput(reply, expected)
  if (proto === 'messages') {
    if (stream) return checkMessages(frames, expected)
    assert.equal(reply.role, 'assistant')
    assert.equal(reply.stop_reason, 'end_turn')
    assert.deepEqual(reply.content, [{ type: 'text', text: expected }])
    return
  }
  if (!stream) {
    assert.equal(reply.choices.length, 1)
    assert.equal(reply.choices[0].finish_reason, 'stop')
    assert.equal(reply.choices[0].message.role, 'assistant')
    assert.equal(reply.choices[0].message.content, expected)
    return
  }
  assert.equal(frames.at(-1), '[DONE]')
  assert.deepEqual(frames.at(-2).choices, [{ index: 0, delta: {}, finish_reason: 'stop' }])
  assert.equal(frames.slice(0, -2).map(f => {
    assert.equal(f.choices.length, 1)
    const [choice] = f.choices
    assert.equal(choice.index, 0)
    assert.equal(choice.finish_reason, null)
    return textDelta(choice.delta.content)
  }).join(''), expected)
}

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
  await checkReply(result, 'gemini', stream, expected.join('|'))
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
    for (const stream of [false, true]) await checkReply(await post(messages, stream), 'chat', stream, expected)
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
          headers: claude ? { ...headers, 'anthropic-version': '2023-06-01' } : headers,
          maxRedirects: 0, data: { model: name, stream, ...(claude
            ? { max_tokens: 512, messages: history } : { input: history }) },
        })
        await checkReply(res, claude ? 'messages' : 'responses', stream, evidence)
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