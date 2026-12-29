import { test, expect, request as api } from '@playwright/test'
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { login, settings } from '../seed.mjs'

const env = process.env.LAB_ENV || 'stage'
const { upstream, baseURL } = settings(env)
const protocols = { chat: 'openai', messages: 'anthropic', responses: 'responses', gemini: 'gemini' }
const messages = ['first', 'ready', 'last'].map((content, i) => ({ role: i === 1 ? 'assistant' : 'user', content }))

function input(proto, model, stream, version = 'v1beta') {
  const common = { model, stream, messages }
  switch (proto) {
    case 'chat': return ['/v1/chat/completions', stream ? { ...common, stream_options: { include_usage: true } } : common]
    case 'messages': return ['/v1/messages', { ...common, max_tokens: 80 }]
    case 'responses': return ['/v1/responses', { model, stream, input: messages }]
    case 'gemini': return [`/${version}/models/${model}:${stream ? 'streamGenerateContent?alt=sse' : 'generateContent'}`, {
      contents: messages.map(({ role, content }) => ({ role: role === 'assistant' ? 'model' : role, parts: [{ text: content }] })),
    }]
  }
}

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

function checkResponses(frames, expected, native = false) {
  // The native fixture sends just deltas and completion. Only allow this
  // abbreviated lifecycle on pass-through, never on translated streams.
  if (native && frames[0].type !== 'response.created') {
    const last = frames.at(-1)
    assert.equal(last.type, 'response.completed')
    const item = checkOutput(last.response, expected)
    assert.ok(frames.length > 1, 'missing Responses deltas')
    assert.equal(frames.slice(0, -1).map(frame => {
      assert.equal(frame.type, 'response.output_text.delta')
      assert.equal(frame.output_index, 0)
      assert.equal(frame.content_index, 0)
      assert.equal(frame.item_id, item.id)
      return textDelta(frame.delta)
    }).join(''), expected)
    return last.response.usage
  }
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
  return completed.response.usage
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
  return { ...start.message.usage, ...frames.at(-2).usage }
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
  return frames.at(-1).usageMetadata
}

function checkChat(frames, expected) {
  assert.equal(frames.at(-1), '[DONE]')
  assert.deepEqual(frames.at(-2).choices, [])
  assert.ok(frames.at(-2).usage)
  const stop = frames.at(-3)
  assert.deepEqual(stop.choices, [{ index: 0, delta: {}, finish_reason: 'stop' }])
  const text = frames.slice(0, -3).map(f => {
    assert.equal(f.choices.length, 1)
    const [choice] = f.choices
    assert.equal(choice.index, 0)
    assert.equal(choice.finish_reason, null)
    if (choice.delta.role !== undefined) assert.equal(choice.delta.role, 'assistant')
    return textDelta(choice.delta.content)
  }).join('')
  assert.equal(text, expected)
  return frames.at(-2).usage
}

async function check(res, proto, stream, expected, native) {
  expect(res.status()).toBe(200)
  const mime = res.headers()['content-type']?.split(';')[0].trim()
  expect(mime).toBe(stream ? 'text/event-stream' : 'application/json')
  const frames = stream ? events(await res.text()) : [await res.json()]
  const [reply] = frames
  assert.ok(reply.error == null)
  let usage
  if (proto === 'chat') {
    if (!stream) {
      assert.equal(reply.choices.length, 1)
      const [choice] = reply.choices
      assert.equal(choice.index, 0)
      assert.equal(choice.finish_reason, 'stop')
      assert.equal(choice.message.role, 'assistant')
      assert.equal(choice.message.content, expected)
    }
    const u = stream ? checkChat(frames, expected) : reply.usage
    usage = [u.prompt_tokens, u.completion_tokens]
  } else if (proto === 'responses') {
    if (!stream) checkOutput(reply, expected)
    const u = stream ? checkResponses(frames, expected, native) : reply.usage
    usage = [u.input_tokens, u.output_tokens]
  } else if (proto === 'messages') {
    if (!stream) {
      assert.equal(reply.role, 'assistant')
      assert.equal(reply.stop_reason, 'end_turn')
      assert.deepEqual(reply.content, [{ type: 'text', text: expected }])
    }
    const u = stream ? checkMessages(frames, expected) : reply.usage
    usage = [u.input_tokens, u.output_tokens]
  } else {
    const u = checkGemini(frames, expected)
    usage = [u.promptTokenCount, u.candidatesTokenCount]
  }
  expect(usage).toEqual([4, 2])
}

const wire = (...frames) => frames.map(f => `data: ${f === '[DONE]' ? f : JSON.stringify(f)}\n\n`).join('')

test('Responses parser rejects false success and unaligned output', () => {
  const delta = { type: 'response.output_text.delta', content_index: 0, output_index: 0, delta: 'OK' }
  const item = { type: 'message', role: 'assistant', content: [{ type: 'output_text', text: 'OK' }] }
  const response = { status: 'completed', output: [item] }
  const done = { type: 'response.completed', response }
  const parse = body => checkResponses(events(body), 'OK', true)
  assert.throws(() => checkResponses(events(wire(delta, done)), 'OK', false))
  parse(wire({ ...delta, delta: 'O' }, { ...delta, delta: 'K' }, done))
  parse(wire(delta, done).replace(',"output_index"', ',\ndata: "output_index"').replaceAll('\n', '\r\n'))
  for (const status of ['failed', 'incomplete']) {
    assert.throws(() => parse(wire(delta, { type: `response.${status}` }, done)))
    assert.throws(() => parse(wire(delta, { ...done, response: { ...response, status } })))
  }
  for (const bad of [
    wire(done), wire(delta), wire(delta, done, done), wire(delta, done, delta), wire(delta, done, '[DONE]'),
    wire(delta, { type: 'error' }, done), wire(delta, { error: { message: 'failed' } }, done),
    wire({ ...delta, output_index: 1 }, done), wire({ ...delta, content_index: 1 }, done),
    wire({ ...delta, delta: 'wrong' }, done), wire(delta, { ...done, response: { ...response, output: [] } }),
    wire(delta, { ...done, response: { ...response, output: [{ ...item, content: [{ type: 'output_text', text: 'wrong' }] }] } }),
    wire(delta, done).slice(0, -1), wire(delta) + 'event: response.failed\n' + wire(done),
  ]) assert.throws(() => parse(bad))
})

test('Responses parser binds translated deltas and snapshots to the completed item', () => {
  const part = { type: 'output_text', text: 'OK' }
  const item = { id: 'msg', role: 'assistant', type: 'message', status: 'completed', content: [part] }
  const response = { id: 'resp', status: 'in_progress', output: [] }
  const position = { item_id: item.id, output_index: 0, content_index: 0 }
  const frames = [
    { type: 'response.created', response },
    { type: 'response.in_progress', response },
    { type: 'response.output_item.added', output_index: 0, item: { ...item, status: 'in_progress', content: [] } },
    { type: 'response.content_part.added', ...position, part: { ...part, text: '' } },
    { type: 'response.output_text.delta', ...position, delta: 'OK' },
    { type: 'response.output_text.done', ...position, text: 'OK' },
    { type: 'response.content_part.done', ...position, part },
    { type: 'response.output_item.done', output_index: 0, item },
    { type: 'response.completed', response: { ...response, status: 'completed', output: [item] } },
  ].map((frame, sequence_number) => ({ ...frame, sequence_number }))
  const parse = values => checkResponses(events(wire(...values)), 'OK')
  parse(frames)
  for (const [index, change] of [
    [4, { sequence_number: 3 }], [4, { item_id: 'other' }], [5, { text: 'wrong' }],
    [6, { part: { ...part, text: 'wrong' } }], [7, { item: { ...item, status: 'incomplete' } }],
    [8, { response: { ...frames[8].response, error: { message: 'failed' } } }],
  ]) assert.throws(() => parse(frames.with(index, { ...frames[index], ...change })))
})

test('Chat parser requires deltas, stop, usage and exactly one final DONE', () => {
  const chunk = (delta, finish_reason = null) => ({ choices: [{ index: 0, delta, finish_reason }] })
  const text = chunk({ content: 'OK' })
  const stop = chunk({}, 'stop')
  const usage = { choices: [], usage: { prompt_tokens: 4, completion_tokens: 2 } }
  const parse = (...frames) => checkChat(events(wire(...frames)), 'OK')
  parse(text, stop, usage, '[DONE]')
  for (const bad of [[text, stop, usage], [stop, text, usage, '[DONE]'], [text, stop, stop, usage, '[DONE]'],
    [text, stop, usage, '[DONE]', '[DONE]'], [text, stop, usage, '[DONE]', text], [text, usage, stop, '[DONE]'],
    [chunk({ content: 'not OK' }), stop, usage, '[DONE]']]) assert.throws(() => parse(...bad))
})

test('Messages parser rejects reordered blocks and late data', () => {
  const start = { type: 'message_start', message: { role: 'assistant', content: [] } }
  const block = { type: 'content_block_start', index: 0, content_block: { type: 'text', text: '' } }
  const delta = { type: 'content_block_delta', index: 0, delta: { type: 'text_delta', text: 'OK' } }
  const end = { type: 'content_block_stop', index: 0 }
  const finish = { type: 'message_delta', delta: { stop_reason: 'end_turn' } }
  const stop = { type: 'message_stop' }
  const parse = (...frames) => checkMessages(events(wire(start, block, ...frames)), 'OK')
  parse(delta, end, finish, stop)
  for (const bad of [[end, finish, stop], [delta, finish, end, stop], [delta, end, finish, stop, delta],
    [delta, end, finish, stop, stop], [{ ...delta, index: 1 }, end, finish, stop], [delta, end, finish]]) {
    assert.throws(() => parse(...bad))
  }
})

test('Gemini parser rejects missing, duplicate or premature STOP', () => {
  const content = { role: 'model', parts: [{ text: 'OK' }] }
  const text = { candidates: [{ content }] }
  const stop = { candidates: [{ content: { role: 'model', parts: [] }, finishReason: 'STOP' }] }
  const parse = (...frames) => checkGemini(events(wire(...frames)), 'OK')
  parse(text, stop)
  for (const bad of [[text], [stop, text], [text, stop, stop], [text, stop, { candidates: [] }],
    [{ candidates: [{ content, finishReason: 'MAX_TOKENS' }] }]]) assert.throws(() => parse(...bad))
})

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
    async function exercise(request, ingress, stream, version) {
      const [path, data] = input(ingress, name, stream, version)
      const auth = ingress === 'messages' ? { ...headers, 'anthropic-version': '2023-06-01' } : headers
      const result = await request.post(path, { headers: auth, data, maxRedirects: 0, timeout: 12000 })
      await check(result, ingress, stream, `${mapped}:${stream ? 'sse' : 'json'}:ordered`, ingress === out)
    }
    for (const ingress of Object.keys(protocols)) for (const stream of [false, true]) {
      test(`grid-${ingress}-${out}-${stream ? 'stream' : 'json'}`, async ({ request }) => {
        await exercise(request, ingress, stream)
      })
    }
    if (out === 'gemini') for (const stream of [false, true]) {
      test(`native Gemini v1 ${stream ? 'streamGenerateContent' : 'generateContent'}`, async ({ request }) => {
        await exercise(request, 'gemini', stream, 'v1')
      })
    }
  })
}
