// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest'
import { fingerprintProviderModel } from './models'

afterEach(() => { vi.unstubAllGlobals() })
function stream() {
  let writer!: ReadableStreamDefaultController<Uint8Array>
  const body = new ReadableStream<Uint8Array>({start(c) { writer = c }})
  vi.stubGlobal('fetch', async () => new Response(body))
  return { send: (text: string) => writer.enqueue(new TextEncoder().encode(text)), close: () => writer.close() }
}
for (const gap of ['', ' ']) {
  it(`reports progress before EOF and reads the result, separator length ${gap.length}`, async () => {
    const input = stream()
    const progress = vi.fn()
    const task = fingerprintProviderModel(102, 'fixture', new AbortController().signal, progress)
    input.send(`event:${gap}progress\ndata:${gap}{"round":1,"sample":{"index":1,"state":"running"}}\n\n`)
    await vi.waitFor(() => expect(progress).toHaveBeenCalledTimes(1))
    input.send(`event:${gap}progress\r\ndata:${gap}{"round":1,\r\ndata:${gap}"sample":{"index":1,"state":"done"}}\r\n\r`)
    input.send(`\nevent:${gap}result\ndata:${gap}{"model":"fixture","rounds":[]}\n\n`)
    input.close()
    await expect(task).resolves.toMatchObject({model: 'fixture'})
    expect(progress).toHaveBeenLastCalledWith({round: 1, sample: {index: 1, state: 'done'}})
  })
}
it('reports Gin errors rather than missing result', async () => {
  const input = stream()
  const task = fingerprintProviderModel(102, 'fixture', new AbortController().signal, vi.fn())
  input.send('event:error\ndata:{}\n\n'); input.close()
  await expect(task).rejects.toThrow('Fingerprint request failed')
})
