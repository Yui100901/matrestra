// Check completed scene replays offline. Never print event bodies or errors
// from the application. Preserve round numbers even if the browser failed.
import { ok } from 'node:assert/strict'
import { isDeepStrictEqual } from 'node:util'
import { createReadStream } from 'node:fs'
import { createInterface } from 'node:readline'
import { sizes } from './scene-replay.mjs'

// Keep the normal 20-round release check separate from shorter negative
// control studies. Mixing evidence would make the 400/409 counts misleading.
const files = process.argv.slice(2)
const study = files[0]?.startsWith('--controls=')
const expected = study ? Number(files.shift().slice('--controls='.length)) : 20
ok(Number.isSafeInteger(expected) && expected > 0 && files.length > 0, 'supply replay logs and a positive round count')
const groups = new Map()
const ids = new Set()
for (const tag of ['iot', 'flows']) for (const { width, height } of sizes) {
  groups.set(tag + ' ' + width + 'x' + height, { rounds: 0, previews: 0, failures: 0 })
}

function same(a, b, message) { ok(isDeepStrictEqual(a, b), message) }

function identify(e) {
  ok(typeof e.requestId === 'string' && /^[A-Z2-7]{26}$/.test(e.requestId) && !ids.has(e.requestId), 'missing or repeated request ID')
  ids.add(e.requestId)
  if (study) ok(Number.isSafeInteger(e.sentMs) && e.sentMs >= 0 &&
    Number.isSafeInteger(e.receivedMs) && e.receivedMs >= e.sentMs, 'invalid interval')
}

function check({ tag, viewport, events, controls }) {
  const iot = tag === 'iot'
  const calls = events.filter(e => /^scenes\/(preview|review|apply|invoke)$/.test(e.path))
  const confirm = ['preview', 'review', 'preview', 'apply']
  const path = iot ? [...confirm, 'invoke', 'preview', ...confirm] : ['preview', ...confirm, 'invoke']
  same(calls.map(e => e.path.slice(7)), ['apply', 'apply', ...path, ...confirm], 'request order')
  const versions = events.filter(e => e.path === 'engine/version')
  ok(events.every((e, i) => e.n === i + 1), 'missing or repeated request sequence')
  same(events.map(e => e.received).sort((a, b) => a - b), events.map(e => e.n), 'response sequence')
  for (const path of ['projects/detail', 'scenes/catalog', 'scenes/history']) {
    ok(events.some(e => e.path === path), 'missing scene context')
  }
  for (const e of events) {
    ok(e.status === 200 && e.width === viewport.width, 'response or viewport')
    identify(e)
  }
  for (const [i, e] of calls.entries()) {
    if (e.path !== 'scenes/review') continue
    for (const delta of [-1, 1, 2]) same(calls[i + delta].input, e.input, 'change differs from review')
  }
  const saved = calls.filter(e => e.path === 'scenes/apply').map(e => e.input)
  same(saved.map(v => v.action), ['template', 'bind', 'publish', ...(iot ? ['bind'] : []), 'disable'], 'writes')
  const [template, initial, publish, replacement] = saved
  ok(template.version === 0 && template.roles.length === (iot ? 1 : 0), 'template creation')
  ok(!initial.instance && initial.template && initial.version === 1 && initial.revision === 0, 'initial binding')
  ok(publish.instance && publish.revision === 1 && publish.version === 1 && publish.source === 'API', 'published revision')
  if (iot) {
    ok(!versions.length && publish.kind === 'action' && publish.entry, 'device action')
    ok(replacement.instance === publish.instance && replacement.revision === 1, 'binding revision')
    ok(replacement.template === initial.template && replacement.version === initial.version, 'template changed')
    ok(initial.bindings.length === 1 && replacement.bindings.length === 1, 'binding count')
    const [a, b] = [initial.bindings[0], replacement.bindings[0]]
    ok(a.target && b.target && a.target !== b.target && a.role && a.role === b.role, 'replacement target')
    ok(a.reference && b.reference && a.revision === 1 && b.revision === 1 && a.reference !== b.reference, 'replacement reference')
    same(calls[7].input, replacement, 'delayed binding target')
  } else {
    const [early, chosen] = versions
    ok(!initial.bindings.length && versions.length === 2, 'flow binding or version count')
    ok(early.graph && chosen.graph && early.received > chosen.received && early.graph !== chosen.graph, 'out-of-order read missing')
    ok(publish.kind === 'flow' && publish.graph === chosen.graph && publish.entry, 'wrong graph or empty entry')
    ok(publish.graphVersion === 1 && chosen.version === publish.graphVersion, 'pinned version')
    same(calls[2].input, publish, 'delayed flow target')
  }
  if (study) {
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
    const before = calls.find(e => e.path === 'scenes/review' && e.input.action === change.action)
    for (const [i, c] of controls.entries()) {
      identify(c)
      ok(c.after === before.n - 1, 'control must precede review')
      ok(c.sentMs >= (i ? controls[i - 1] : events[c.after - 1]).receivedMs && c.receivedMs <= before.sentMs, 'control order')
    }
  } else ok(!controls, 'provide --controls=N for a separate control study')
  return calls.filter(e => e.path === 'scenes/preview').length
}

for (const file of files) {
  const lines = createInterface({ input: createReadStream(file), crlfDelay: Infinity })
  let number = 0
  for await (const line of lines) {
    number++
    if (!line.trimStart().startsWith('{')) continue
    let record
    try {
      record = JSON.parse(line)
    } catch {
      throw new Error('Incomplete or malformed scene record at line ' + number)
    }
    const { tag, viewport: { width, height }, round, failed } = record
    const key = tag + ' ' + width + 'x' + height
    const group = groups.get(key)
    ok(group, 'unknown assembly or viewport')
    group.rounds++
    try {
      ok(round === group.rounds, 'missing, repeated or out-of-order round')
      ok(!failed, 'browser failure')
      group.previews += check(record)
    } catch (error) {
      group.failures++
      console.error(key, 'round', group.rounds, error.code === 'ERR_ASSERTION' ? error.message : 'invalid record')
    }
  }
}
for (const [key, { rounds, previews, failures }] of groups) {
  console.log(key, rounds - failures, 'passed of', rounds, 'rounds,', previews, 'verified previews')
  if (failures || rounds !== expected) process.exitCode = 1
}
