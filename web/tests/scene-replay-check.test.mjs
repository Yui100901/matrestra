import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { sizes } from './scene-replay.mjs'

const checker = fileURLToPath(new URL('./scene-replay-check.mjs', import.meta.url))
const secret = 'never-print-this'
const banners = [
  'iot scene editor, TLS command, reported confirmation, replacement, scoped history and editor layout passed',
  'flows scene editor, pinned entry, graph result, disabled history and no device requests passed',
]

// Fresh IDs across both files, but the object aliases and clock restart in every round.
let serial = 0
function requestId() {
  let n = ++serial, id = ''
  while (n) {
    id = String.fromCharCode(65 + n % 26) + id
    n = Math.floor(n / 26)
  }
  return id.padStart(26, 'A')
}

function replay(tag, viewport, round, mode) {
  const iot = tag === 'iot'
  const events = [], controls = mode === 'study' ? [] : undefined
  let time = 0, received = 0
  function send(path, data) {
    const e = { n: events.length + 1, path, width: viewport.width, sentMs: ++time, ...data }
    events.push(e)
    return e
  }
  function reply(e) {
    Object.assign(e, { received: ++received, receivedMs: ++time, status: 200, requestId: requestId() })
  }
  const call = (path, input) => reply(send('scenes/' + path, input ? { input } : {}))
  function confirm(change, delayed = false) {
    if (delayed) call('preview', change)
    call('preview', change)
    if (delayed && controls) {
      const missing = { ...change }
      if (iot) missing.bindings = []
      else delete missing.entry
      const stale = { ...change, [iot ? 'revision' : 'version']: 0 }
      for (const [test, input, status, error] of [
        ['missing', missing, 400, 'invalid_input'], ['stale', stale, 409, 'conflict'], ['valid', change, 200],
      ]) controls.push({ test, after: events.length, input, sentMs: ++time, receivedMs: ++time,
        status, error, requestId: requestId() })
    }
    for (const path of ['review', 'preview', 'apply']) call(path, change)
  }
  const detail = send('projects/detail')
  call('catalog')
  reply(detail)
  call('apply', { action: 'template', version: 0, roles: iot ? [['obj1', 1, 1]] : [] })
  const bind = { action: 'bind', template: 'obj2', version: 1, revision: 0,
    environment: mode === 'legacy' ? undefined : 'obj3',
    bindings: iot ? [{ role: 'obj4', reference: 'obj5', target: 'obj6', revision: 1 }] : [] }
  call('apply', bind)
  call('history')
  if (!iot) {
    const early = send('engine/version', { graph: 'obj7', version: 1 })
    reply(send('engine/version', { graph: 'obj8', version: 1 }))
    reply(early)
  }
  confirm({ action: 'publish', instance: 'obj9', revision: 1, version: 1, kind: iot ? 'action' : 'flow',
    graph: iot ? undefined : 'obj8', graphVersion: iot ? 0 : 1, entry: 'obj10', source: 'API' }, !iot)
  call('invoke')
  if (iot) confirm({ ...bind, instance: 'obj9', revision: 1,
    bindings: [{ role: 'obj4', reference: 'obj11', target: 'obj12', revision: 1 }] }, true)
  confirm({ action: 'disable' })
  call('catalog')
  if (mode === 'legacy') for (const e of events) {
    delete e.sentMs
    delete e.receivedMs
  }
  return { tag, viewport, round, events, controls }
}

function run(t, mode, mutate = () => {}, rewrite = text => text, options = []) {
  const dir = mkdtempSync(join(tmpdir(), 'matrestra-replay-check-'))
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  const study = mode === 'study', rounds = study ? 1 : 20
  const rows = ['iot', 'flows'].map(tag => sizes.flatMap(viewport =>
    Array.from({ length: rounds }, (_, i) => replay(tag, viewport, i + 1, mode))))
  // Parse again so that mutations to one input cannot also change its copies.
  const [iot, flows] = JSON.parse(JSON.stringify(rows))
  mutate(iot[0], flows[0], iot)
  const files = [iot, flows].map((records, i) => {
    const file = join(dir, i + '.jsonl')
    const banner = mode === 'legacy' ? banners[i].replace('editor layout', 'narrow layout') : banners[i]
    const lines = records.flatMap(r => [banner, JSON.stringify(r)])
    writeFileSync(file, '\uFEFF' + rewrite(lines.join('\r\n') + '\r\n', i))
    return file
  })
  const result = spawnSync(process.execPath, [checker, ...options, ...(study ? ['--controls=1'] : []), ...files], { encoding: 'utf8' })
  assert.ok(!result.error)
  assert.ok(![result.stdout, result.stderr].some(s => s.includes(secret) || s.includes('node:')), 'unsafe diagnostic')
  return result
}

for (const mode of ['legacy', 'normal', 'study']) test('accepts complete ' + mode + ' logs', t => {
  const result = run(t, mode, iot => {
    // Two or more events can share a rounded millisecond.
    if (mode !== 'legacy') for (const e of [...iot.events, ...(iot.controls ?? [])]) e.receivedMs = e.sentMs = 0
  })
  assert.equal(result.status, 0)
  assert.equal(result.stderr, '')
  const previews = mode === 'study' ? [7, 5] : [140, 100]
  for (const count of previews) assert.equal(result.stdout.split(' ' + count + ' verified previews').length - 1, 3)
})

for (const [name, mutate] of [
  ['partial timestamps', r => { delete r.events[0].sentMs }],
  ['missing environment', r => { delete r.events[3].input.environment }],
  ['mixed legacy and timed rounds', (_, f) => {
    for (const e of f.events) {
      delete e.sentMs
      delete e.receivedMs
    }
    delete f.events[3].input.environment
  }],
  ['negative duration', r => { r.events[0].receivedMs = 0 }],
  ['out-of-order send time', r => { r.events[1].sentMs = 0 }],
  ['out-of-order response time', r => { r.events[0].receivedMs = 2 }],
  ['premature review', r => { r.events.find(v => v.path === 'scenes/review').sentMs -= 2 }],
  ['premature graph preview', (_, f) => { f.events[7].sentMs = f.events[6].receivedMs }],
  ['repeated response sequence', r => { r.events[0].received = r.events[1].received }],
  ['transport failure on a success', r => { r.events[0].failedMs = 0 }],
  ['unexpected error code', r => { r.events[0].error = secret }],
  ['unreadable request', r => { r.events[0].invalidInput = true }],
  ['partial control study', r => { r.controls = null }],
  ['out-of-order round', r => { r.round = 2 }],
  ['browser failure', r => { r.failed = { type: secret } }],
  ['falsy failure marker', r => { r.failed = false }],
  ['unredacted top-level data', r => { r.token = secret }],
  ['unredacted data', r => { r.events[3].input.bindings[0].name = secret }],
  ['changed environment', r => { r.events[3].input.environment = 'obj13' }],
  ['free-form alias', r => { r.events[3].input.bindings[0].target = secret }],
  ['invalid template capability', r => { r.events[2].input.roles[0][1] = secret }],
  ['unexpected path', r => { r.events.at(-1).path = secret }],
  ['duplicate request across files', (r, f) => { f.events[0].requestId = r.events[0].requestId }],
  ['invalid graph revision', (_, f) => { f.events[5].version = 2 }],
  ['coerced viewport', r => {
    r.viewport.width = '320'
    for (const e of r.events) e.width = '320'
  }],
  ['missing viewport', r => { delete r.viewport }],
]) test('rejects ' + name, t => assert.equal(run(t, 'normal', mutate).status, 1))

for (const [name, mutate] of [
  ['mixed normal round', r => { delete r.controls }],
  ['control reusing a browser ID', r => { r.controls[0].requestId = r.events[0].requestId }],
  ['control leaking a body', r => { r.controls[0].body = secret }],
  ['controls outside the preview window', r => { r.controls[0].sentMs -= 2 }],
  ['wrong stale revision', (_, f) => { f.controls[1].input.version = 1 }],
  ['unexpected success', r => { r.controls[0].status = 200 }],
]) test('rejects ' + name, t => assert.equal(run(t, 'study', mutate).status, 1))

test('rejects malformed, non-object and stray lines without echoing them', t => {
  for (const line of [secret, '["' + secret + '"]', '{"value":"' + secret + '"']) {
    const result = run(t, 'study', undefined, (text, i) => i ? text + line : text)
    assert.equal(result.status, 1)
    assert.match(result.stderr, /line 7/)
  }
})

test('accepts separator whitespace but rejects shadowed status codes', t => {
  const spaced = run(t, 'study', undefined, text => text.replaceAll('":', '": ').replaceAll(',"', ',\t"'))
  assert.equal(spaced.status, 0)
  const duplicate = run(t, 'study', undefined, text => text.replace('"status":200', '"status":400,"status":200'))
  assert.equal(duplicate.status, 1)
  assert.match(duplicate.stderr, /ambiguous replay record/)
})

test('marks incomplete groups even when all supplied records passed', t => {
  const result = run(t, 'normal', (_, __, rows) => rows.pop())
  assert.equal(result.status, 1)
  assert.match(result.stderr, /iot 1440x900 expected 20 rounds/)
})

test('desktop-only evidence requires both paths and cannot stand in for the six-group study', t => {
  const onlyDesktop = text => text.split('\r\n').filter(line => !line.startsWith('{') || line.includes('"width":1440')).join('\r\n')
  assert.equal(run(t, 'normal', undefined, onlyDesktop, ['--desktop']).status, 0)
  assert.equal(run(t, 'normal', undefined, onlyDesktop).status, 1)
  assert.equal(run(t, 'normal', undefined, undefined, ['--desktop']).status, 1)
  assert.equal(run(t, 'normal', (_, __, rows) => rows.pop(), onlyDesktop, ['--desktop']).status, 1)
})

test('checks the response sequence even without historical clocks', t => {
  const result = run(t, 'legacy', r => {
    const [preview, review] = r.events.slice(5, 7)
    const first = preview.received
    preview.received = review.received
    review.received = first
  })
  assert.equal(result.status, 1)
  assert.match(result.stderr, /dependent request before response/)
})

test('does not print a missing filename or an I/O exception', () => {
  const result = spawnSync(process.execPath, [checker, secret + '.jsonl'], { encoding: 'utf8' })
  assert.equal(result.status, 1)
  assert.ok(!result.stderr.includes(secret) && !result.stderr.includes('node:'), 'unsafe file error')
})
