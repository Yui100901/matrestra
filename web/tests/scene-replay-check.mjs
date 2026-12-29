// Check completed scene replays offline. Never print event bodies or errors
// from the application. Preserve round numbers even if the browser failed.
import { isDeepStrictEqual } from 'node:util'
import { createReadStream } from 'node:fs'
import { createInterface } from 'node:readline'
import { desktop, sizes } from './scene-replay.mjs'

// Keep the normal 20-round release check separate from shorter negative
// control studies. Mixing evidence would make the 400/409 counts misleading.
const files = process.argv.slice(2)
const desktopOnly = files[0] === '--desktop'
if (desktopOnly) files.shift()
const study = files[0]?.startsWith('--controls=')
const count = study ? files.shift().slice('--controls='.length) : '20'
const expected = Number(count)
if (!/^[1-9]\d*$/.test(count) || !Number.isSafeInteger(expected) || !files.length) {
  console.error('supply replay logs and a positive round count')
  process.exit(1)
}
const groups = new Map()
const ids = new Set()
let timedRun
for (const tag of ['iot', 'flows']) for (const { width, height } of desktopOnly ? [desktop] : sizes) {
  groups.set(tag + ' ' + width + 'x' + height, { rounds: 0, previews: 0, failures: 0 })
}

// Only these fixed diagnostics are safe to display. A parser, stream or
// assertion exception may otherwise include a filename or the offending data.
class InvalidRecord extends Error {}
function ok(condition, message) { if (!condition) throw new InvalidRecord(message) }
function same(a, b, message) { ok(isDeepStrictEqual(a, b), message) }
function fields(value, ...keys) {
  ok(value && typeof value === 'object' && !Array.isArray(value) &&
    Object.keys(value).length === keys.length && keys.every(k => Object.hasOwn(value, k)), 'unexpected or missing field')
}
function alias(value) {
  return typeof value === 'string' && /^obj[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value.slice(3)))
}

function identify(e, timed) {
  ok(typeof e.requestId === 'string' && /^[A-Z2-7]{26}$/.test(e.requestId) && !ids.has(e.requestId), 'missing or repeated request ID')
  ids.add(e.requestId)
  if (timed) ok(Number.isSafeInteger(e.sentMs) && e.sentMs >= 0 &&
    Number.isSafeInteger(e.receivedMs) && e.receivedMs >= e.sentMs, 'invalid interval')
}

const changes = new Set(['scenes/preview', 'scenes/review', 'scenes/apply'])
const context = ['projects/detail', 'scenes/catalog', 'scenes/history']
function traffic(events, width, iot, timed) {
  const keys = ['n', 'path', 'width', 'received', 'status', 'requestId']
  if (timed) keys.push('sentMs', 'receivedMs')
  const responses = []
  for (const [i, e] of events.entries()) {
    if (changes.has(e.path)) fields(e, ...keys, 'input')
    else if (e.path === 'engine/version') fields(e, ...keys, 'graph', 'version')
    else {
      ok(context.includes(e.path) || e.path === 'scenes/invoke' ||
        iot && ['nodes', 'nodes/types'].includes(e.path), 'unexpected request path')
      fields(e, ...keys)
    }
    ok(e.status === 200 && e.width === width, 'response or viewport')
    ok(e.n === i + 1, 'missing or repeated request sequence')
    ok(Number.isInteger(e.received) && e.received > 0 && e.received <= events.length &&
      !responses[e.received - 1], 'response sequence')
    responses[e.received - 1] = e
    identify(e, timed)
  }
  for (const path of context) ok(events.some(e => e.path === path), 'missing scene context')
  // Reads can overlap and finish out of order. Compare each clock against
  // its own sequence, allowing ties caused by millisecond rounding.
  if (timed) for (let i = 1; i < events.length; i++) {
    ok(events[i].sentMs >= events[i - 1].sentMs, 'request time order')
    ok(responses[i].receivedMs >= responses[i - 1].receivedMs, 'response time order')
  }
}

function precedes(a, b) {
  ok(a.n < b.n && a.received < b.received && (a.receivedMs === undefined || a.receivedMs <= b.sentMs),
    'dependent request before response')
}

function check(record) {
  const { tag, viewport, events, controls } = record
  ok(!Object.hasOwn(record, 'failed'), 'browser failure')
  if (!study) ok(!Object.hasOwn(record, 'controls'), 'provide --controls=N for a separate control study')
  fields(record, 'tag', 'viewport', 'round', 'events', ...(study ? ['controls'] : []))
  fields(viewport, 'width', 'height')
  ok(Array.isArray(events), 'invalid events')
  const iot = tag === 'iot'
  // The original release traces predate both clocks and environment aliases.
  const timed = study || events.some(e => 'sentMs' in e || 'receivedMs' in e)
  ok(timedRun === undefined || timedRun === timed, 'mixed replay formats')
  traffic(events, viewport.width, iot, timed)
  const calls = events.filter(e => changes.has(e.path) || e.path === 'scenes/invoke')
  const confirm = ['preview', 'review', 'preview', 'apply']
  const path = iot ? [...confirm, 'invoke', 'preview', ...confirm] : ['preview', ...confirm, 'invoke']
  same(calls.map(e => e.path.slice(7)), ['apply', 'apply', ...path, ...confirm], 'request order')
  const versions = events.filter(e => e.path === 'engine/version')
  for (const [i, e] of calls.entries()) {
    if (i) precedes(calls[i - 1], e)
    if (e.path !== 'scenes/review') continue
    for (const delta of [-1, 1, 2]) same(calls[i + delta].input, e.input, 'change differs from review')
  }
  const saved = calls.filter(e => e.path === 'scenes/apply').map(e => e.input)
  same(saved.map(v => v.action), ['template', 'bind', 'publish', ...(iot ? ['bind'] : []), 'disable'], 'writes')
  const [template, initial, publish, replacement] = saved
  fields(saved.at(-1), 'action')
  fields(template, 'action', 'version', 'roles')
  ok(template.version === 0 && Array.isArray(template.roles) && template.roles.length === (iot ? 1 : 0), 'template creation')
  const bindKeys = ['action', 'template', 'version', 'revision', 'bindings']
  if (timed) bindKeys.push('environment')
  fields(initial, ...bindKeys)
  ok(alias(initial.template) && initial.version === 1 && initial.revision === 0 && Array.isArray(initial.bindings), 'initial binding')
  if (timed) ok(alias(initial.environment), 'binding environment')
  fields(publish, 'action', 'instance', 'revision', 'version', 'kind', 'graphVersion', 'entry', 'source', ...(iot ? [] : ['graph']))
  ok(alias(publish.instance) && alias(publish.entry) && publish.revision === 1 &&
    publish.version === 1 && publish.source === 'API', 'published revision or entry')
  if (iot) {
    const [role] = template.roles
    ok(Array.isArray(role) && role.length === 3 && alias(role[0]) && role[1] === 1 && role[2] === 1, 'device role')
    ok(!versions.length && publish.kind === 'action' && publish.graphVersion === 0, 'device action')
    fields(replacement, ...bindKeys, 'instance')
    ok(replacement.instance === publish.instance && replacement.revision === 1, 'binding revision')
    ok(initial.environment === replacement.environment, 'environment changed')
    ok(replacement.template === initial.template && replacement.version === initial.version, 'template changed')
    ok(initial.bindings.length === 1 && Array.isArray(replacement.bindings) && replacement.bindings.length === 1, 'binding count')
    const [a, b] = [initial.bindings[0], replacement.bindings[0]]
    for (const v of [a, b]) {
      fields(v, 'role', 'reference', 'target', 'revision')
      ok(alias(v.role) && alias(v.reference) && alias(v.target) && v.revision === 1, 'binding target')
    }
    ok(a.target !== b.target && a.role === b.role && a.reference !== b.reference, 'replacement target')
    same(calls[7].input, replacement, 'delayed binding target')
  } else {
    const [early, chosen] = versions
    ok(!initial.bindings.length && versions.length === 2, 'flow binding or version count')
    for (const read of versions) {
      precedes(calls[1], read)
      precedes(read, calls[2])
      ok(alias(read.graph) && read.version === 1, 'graph revision')
    }
    ok(early.received > chosen.received && early.graph !== chosen.graph, 'out-of-order read missing')
    ok(publish.kind === 'flow' && publish.graph === chosen.graph, 'wrong graph')
    ok(publish.graphVersion === 1 && chosen.version === publish.graphVersion, 'pinned version')
    same(calls[2].input, publish, 'delayed flow target')
  }
  if (study) {
    ok(Array.isArray(controls), 'invalid controls')
    same(controls.map(c => [c.test, c.status, c.error]), [
      ['missing', 400, 'invalid_input'], ['stale', 409, 'conflict'], ['valid', 200, undefined],
    ], 'control response')
    const change = iot ? replacement : publish
    const missing = { ...change }
    if (iot) missing.bindings = []
    else delete missing.entry
    const stale = { ...change }
    stale[iot ? 'revision' : 'version']--
    same(controls.map(c => c.input), [missing, stale, change], 'control input')
    const index = calls.findIndex(e => e.path === 'scenes/review' && e.input.action === change.action)
    const before = calls[index]
    for (const [i, c] of controls.entries()) {
      fields(c, 'test', 'input', 'after', 'sentMs', 'receivedMs', 'status', 'requestId', ...(i < 2 ? ['error'] : []))
      identify(c, true)
      ok(c.after === before.n - 1, 'control must precede review')
      ok(c.sentMs >= (i ? controls[i - 1] : calls[index - 1]).receivedMs &&
        c.sentMs >= events[c.after - 1].receivedMs && c.receivedMs <= before.sentMs, 'control order')
    }
  }
  timedRun = timed
  return calls.filter(e => e.path === 'scenes/preview').length
}

// scenes.mjs prints a fixed progress line before each successful JSON record.
// Do not silently discard damaged records, arrays or arbitrary console output.
const banners = new Set([
  'iot scene editor, TLS command, reported confirmation, replacement, scoped history and editor layout passed',
  'iot scene editor, TLS command, reported confirmation, replacement, scoped history and narrow layout passed',
  'flows scene editor, pinned entry, graph result, disabled history and no device requests passed',
])
async function read(file, fileNumber) {
  const lines = createInterface({ input: createReadStream(file), crlfDelay: Infinity })
  let number = 0
  for await (const raw of lines) {
    number++
    const line = raw.trim()
    if (!line || banners.has(line)) continue
    let key, group
    try {
      const record = JSON.parse(line)
      const { tag, viewport: { width, height }, round } = record
      ok(typeof tag === 'string' && Number.isInteger(width) && Number.isInteger(height), 'invalid assembly or viewport')
      key = tag + ' ' + width + 'x' + height
      group = groups.get(key)
      ok(group, 'unknown assembly or viewport')
      group.rounds++
      ok(round === group.rounds && round <= expected, 'missing, repeated or out-of-order round')
      // The trace writer emits JSON.stringify with only ASCII tokens and no
      // spaces in keys or values. Reject duplicate keys hidden by JSON.parse
      // (e.g. two conflicting status codes), allowing separator whitespace.
      ok(JSON.stringify(record) === line.replace(/[ \t]/g, ''), 'ambiguous replay record')
      group.previews += check(record)
    } catch (error) {
      const reason = error instanceof InvalidRecord ? error.message : 'invalid record'
      if (group) {
        group.failures++
        console.error(key, 'round', group.rounds, reason)
      } else console.error('file', fileNumber, 'line', number, reason)
      process.exitCode = 1
    }
  }
}
for (const [i, file] of files.entries()) {
  try {
    await read(file, i + 1)
  } catch {
    console.error('cannot read replay file', i + 1)
    process.exitCode = 1
  }
}
for (const [key, { rounds, previews, failures }] of groups) {
  console.log(key, rounds - failures, 'passed of', rounds, 'rounds,', previews, 'verified previews')
  if (rounds !== expected) console.error(key, 'expected', expected, 'rounds')
  if (failures || rounds !== expected) process.exitCode = 1
}
