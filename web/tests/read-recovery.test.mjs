import test from 'node:test'
import assert from 'node:assert/strict'
import { requestWithReadRecovery } from '../src/api/readRecovery.ts'

const busy = () => Response.json({ code: 'storage_busy' }, { status: 503 })
const options = (method = 'GET') => ({ method, signal: new AbortController().signal })

test('list loading recovers from temporary database contention', async () => {
  let reads = 0
  const init = options()
  const result = await requestWithReadRecovery('/ops', init, async (path, request) => {
    assert.equal(path, '/ops')
    assert.equal(request, init)
    return ++reads === 1 ? busy() : Response.json({ items: [] })
  })
  assert.equal(reads, 2)
  assert.deepEqual(await result.json(), { items: [] })
})

test('persistent storage contention returns the last failure intact', async () => {
  let reads = 0
  const result = await requestWithReadRecovery('/servers', options(), async () =>
    Response.json({ code: 'storage_busy', requestId: String(++reads) }, { status: 503 }))
  assert.equal(reads, 3)
  assert.equal(result.status, 503)
  assert.deepEqual(await result.json(), { code: 'storage_busy', requestId: '3' })
})

test('never repeats writes, ambiguous failures, throttling or expired sessions', async () => {
  for (const [method, result] of [
    ['POST', busy()], ['DELETE', busy()], ['PUT', busy()], ['GET', new Response('proxy', { status: 503 })],
    ['GET', Response.json({ code: 'unavailable' }, { status: 503 })],
    ['GET', Response.json({ code: 'storage_busy' }, { status: 429 })],
    ['GET', Response.json({ code: 'authentication_required' }, { status: 401 })],
  ]) {
    let calls = 0
    assert.equal(await requestWithReadRecovery('/check', options(method), async () => { calls++; return result }), result)
    assert.equal(calls, 1)
    assert.ok(await result.text())
  }
  let calls = 0
  await assert.rejects(requestWithReadRecovery('/check', options(), async () => { calls++; throw new Error('offline') }), /offline/)
  assert.equal(calls, 1)
})

test('a discarded workspace cannot retry with its old session', async () => {
  const controller = new AbortController()
  let reads = 0
  await assert.rejects(requestWithReadRecovery('/ops', { ...options(), signal: controller.signal }, async () => {
    reads++
    setTimeout(() => controller.abort(), 20)
    return busy()
  }), { name: 'AbortError' })
  assert.equal(reads, 1)
})
