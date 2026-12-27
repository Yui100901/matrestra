import assert from 'node:assert/strict'
import { test } from 'node:test'
import { report } from './scene-report.mjs'

function replay(tag = 'iot') {
  const row = { schema: 2, tag, viewport: { width: 320, height: 840 }, round: 1, events: [] }
  function send(path, data) {
    const n = row.events.length + 1
    row.events.push({ n, path, width: 320, sentMs: n * 10, receivedMs: n * 10 + 1,
      received: n, status: 200, requestId: 'test' + n, ...structuredClone(data) })
  }
  const binding = i => ({ role: 'light', target: 'device' + i, reference: 'ref' + i, revision: 3 })
  const input = { instance: 'new', revision: 1, version: 1 }
  if (tag === 'iot') {
    send('scenes/apply', { input: { action: 'bind', template: 'template', version: 1, revision: 0, bindings: [binding(1)] } })
    Object.assign(input, { action: 'bind', template: 'template', bindings: [binding(2)] })
  } else {
    send('engine/version', { graph: 'old', version: 2, received: 2, receivedMs: 24 })
    send('engine/version', { graph: 'new', version: 3, received: 1 })
    Object.assign(input, { action: 'publish', kind: 'graph', entry: 'start', graph: 'new', graphVersion: 3 })
  }
  for (const action of ['preview', 'review', 'preview', 'apply']) send('scenes/' + action, { input })
  return row
}

async function inspect(row) {
  return report(['unrelated test output', JSON.stringify(row)], 1)
}

test('checks the target, timed review and last preflight before apply', async () => {
  for (const tag of ['iot', 'flows']) assert.equal((await inspect(replay(tag))).passed, 1)
  for (const [tag, failure, edit] of [
    ['iot', 'changed_input', e => { e.at(-1).input.bindings[0].target = 'other' }],
    ['iot', 'wrong_device', e => { e[0].input.bindings[0].target = 'device2' }],
    ['iot', 'changed_input', e => { e.at(-3).input.revision++ }],
    ['iot', 'stale_order', e => { e.at(-2).receivedMs = e.at(-1).sentMs + 1 }],
    ['iot', 'response_or_width', e => { e.at(-1).width = 390 }],
    ['flows', 'wrong_graph', e => { e[1].graph = 'different' }],
    ['flows', 'no_reordering', e => { e[0].received = 1; e[1].received = 2 }],
    ['flows', 'incomplete', e => { e.pop() }],
  ]) {
    const row = replay(tag)
    edit(row.events)
    assert.deepEqual((await inspect(row)).failures, [{ round: 1, reason: failure }])
  }
})

test('separates HTTP errors and failures outside the scene preview', async () => {
  for (const status of [400, 409]) {
    const row = replay()
    row.events.at(-2).status = status
    row.failed = { type: 'TimeoutError' }
    const result = await inspect(row)
    assert.equal(result.failures[0].reason, 'http_' + status)
    assert.equal(result['http' + status], 1)
  }
  const row = replay()
  row.events = [{ n: 1, path: 'projects/detail', status: 500, input: 'redaction sentinel' }]
  row.failed = { type: 'TimeoutError' }
  const result = await inspect(row)
  assert.equal(result.failures[0].reason, 'project_error')
  assert.equal(result.http400, 0)
  assert.ok(!JSON.stringify(result).includes('redaction sentinel'))
})

test('rejects mixed viewports, duplicate or missing rounds', async () => {
  const first = replay()
  const second = replay()
  second.round = 2
  assert.equal((await report([first, second].map(v => JSON.stringify(v)), 2)).passed, 2)
  for (const invalid of [[first, first], [second], [first], [first, { ...second, viewport: { width: 390, height: 844 } }]]) {
    await assert.rejects(() => report(invalid.map(v => JSON.stringify(v)), 2))
  }
})
