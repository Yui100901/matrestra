import assert from 'node:assert/strict'
import test from 'node:test'
import { filteredReport, groupReport } from '../src/features/ssh/groupComparison.ts'
import { compareFacts, displayFact } from '../src/features/ssh/inspectionFacts.ts'

const names = [{ id: 'a', name: 'Alpha' }, { id: 'b', name: 'Beta' }, { id: 'c', name: 'Gamma' }]
const group = { id: 'fleet', revision: 4, name: 'East', members: names }
const reading = (serverId, sample, status = sample ? 'ready' : 'unavailable') =>
  ({ serverId, sample, collection: { status, attemptedAt: 0 } })
const fact = (kernel, bytes = 0) => ({ kernel, system: 'Linux', swapBytes: bytes, disks: [], source: 'private-value' })
const report = (id, version, when, a, b, c) => ({
  id, version, createdAt: when, scheduled: true,
  items: [a, b, c].map(item => ({ ...item, collection: { ...item.collection, attemptedAt: when - 1, sampledAt: when } })),
})
const baseline = (version, reference) => ({
  version, fields: ['kernel', 'swapBytes'], reportId: 'ref-' + version, referenceId: 'a', confirmedAt: version, sample: fact(reference),
})
const current = report('now', 1, 500, reading('a', fact('new')), reading('b', { kernel: 'different', disks: [] }, 'partial'), reading('c'))
const older = report('older', 1, 400, reading('a', fact('before')), reading('b', fact('different')), reading('c', fact('old')))
const missing = report('gap', 1, 300, reading('a'), reading('b'), reading('c'))
const start = report('start', 1, 200, reading('a', fact('before')), reading('b', fact('first')), reading('c', fact('new')))
const initial = report('initial', 0, 100, reading('a', fact('before')), reading('b', fact('first')), reading('c', fact('new')))
const state = { groupId: group.id, groupRevision: 4, version: 2, baselines: [baseline(2, 'before'), baseline(1, 'new')],
  reports: [current, older, missing, start, initial] }
const view = groupReport(group, names, state, 'now')

test('drift outranks missing data, matching hosts can have changes, and unknown is distinct', () => {
  assert.deepEqual(view.counts, { MATCH: 1, DRIFT: 1, UNKNOWN: 1 })
  assert.equal(view.baselineVersion, 1)
  assert.equal(view.baseline.referenceId, 'a')
  assert.equal(view.source, 'SCHEDULED')
  const [a, b, c] = view.hosts
  assert.equal(a.changes, 1)
  assert.equal(a.status, 'MATCH')
  assert.equal(a.fields.find(f => f.key === 'swapBytes').actual, '0')
  assert.equal(a.fields.find(f => f.key === 'system').status, 'EXCLUDED')
  assert.equal(b.status, 'DRIFT')
  assert.equal(b.fields.find(f => f.key === 'swapBytes').status, 'UNKNOWN')
  assert.equal(b.fields.find(f => f.key === 'kernel').firstDifferentAt, 200)
  assert.equal(c.status, 'UNKNOWN')
  assert.equal(c.sampledAt, null)
  assert.equal(c.lastSuccessfulAt, 400)
  assert.equal(c.fields.find(f => f.key === 'kernel').previous, 'old')
  assert.equal(JSON.stringify(view).includes('private-value'), false)
})

test('filtered JSON contains only selected machines and fields, full report stays intact', () => {
  const pick = (status, search = '', changesOnly = false) => filteredReport(view, { status, search, changesOnly })
  assert.deepEqual(pick('CHANGED').hosts.map(v => v.name), ['Alpha'])
  assert.deepEqual(pick('MISSING').hosts.map(v => v.name), ['Beta', 'Gamma'])
  assert.deepEqual(pick('DRIFT').counts, { MATCH: 0, DRIFT: 1, UNKNOWN: 0 })
  assert.deepEqual(pick('UNKNOWN').hosts.map(v => v.name), ['Gamma'])
  assert.deepEqual(pick('ALL', ' bEtA ').hosts.map(v => v.name), ['Beta'])
  assert.equal(pick('DRIFT', 'Alpha').hosts.length, 0)
  assert.deepEqual(pick('MATCH', '', true).hosts[0].fields.map(v => v.key), ['kernel'])
  assert.ok(view.hosts[0].fields.length > 1)
})

test('pre-baseline reports remain unknown and a filtered-out historical baseline is never substituted', () => {
  const first = groupReport(group, names, state, initial.id)
  assert.equal(first.baselineVersion, null)
  assert.equal(first.counts.UNKNOWN, 3)
  assert.equal(first.hosts[0].fields.find(f => f.key === 'kernel').previous, null)
  const inaccessible = groupReport(group, names, { ...state, baselines: state.baselines.slice(0, 1) }, current.id)
  assert.equal(inaccessible.counts.UNKNOWN, 3)
  assert.equal(inaccessible.baseline, null)
  assert.equal(inaccessible.hosts[0].fields.find(f => f.key === 'kernel').expected, null)
})

test('a return to baseline resets the drift clock, a missing report or sample does not invent success', () => {
  const once = report('ok', 1, 350, reading('a'), reading('b', fact('new')), reading('c'))
  const next = { ...state, reports: [current, older, once, missing, start] }
  assert.equal(groupReport(group, names, next, current.id).hosts[1].fields.find(v => v.key === 'kernel').firstDifferentAt, 400)
  const partial = report('empty', 1, 600, reading('a', { disks: [] }, 'partial'), reading('b'), reading('c', fact('private-value'), 'timeout'))
  const incomplete = groupReport(group, names, { ...state, reports: [partial, ...state.reports] }, partial.id)
  const unmeasured = report('unmeasured', 1, 600, reading('a', { disks: [] }), reading('b'), reading('c', fact('new')))
  const checked = groupReport(group, names, { ...state, reports: [unmeasured, ...state.reports] }, unmeasured.id)
  assert.deepEqual(filteredReport(checked, { status: 'MISSING', search: '', changesOnly: false }).hosts.map(v => v.serverId), ['a', 'b'])
  assert.equal(incomplete.hosts[0].lastSuccessfulAt, 500)
  assert.equal(incomplete.hosts[2].lastSuccessfulAt, 400)
  assert.equal(incomplete.hosts[2].sampledAt, null)
  assert.equal(JSON.stringify(incomplete).includes('private-value'), false)
})

test('wrong group, changed membership, missing rows and duplicate identities are rejected', () => {
  assert.equal(groupReport(group, names, state, 'gone'), undefined)
  assert.equal(groupReport({ ...group, revision: 5 }, names, state, 'now'), undefined)
  assert.equal(groupReport({ ...group, id: 'other' }, names, state, 'now'), undefined)
  assert.equal(groupReport(group, names.slice(1), state, 'now'), undefined)
  assert.equal(groupReport({ ...group, members: [names[0], names[1], { id: 'other' }] }, names, state, 'now'), undefined)
  const repeated = { ...current, items: [current.items[0], current.items[0], current.items[2]] }
  assert.equal(groupReport(group, names, { ...state, reports: [repeated] }, 'now'), undefined)
})

test('shared comparisons preserve per-field history, byte precision and explicitly selected mounts', () => {
  const fixture = (data, time, id = 'base') => ({
    sample: data, baseline: { memoryBytes: 1025, disks: [{ mount: '/', totalBytes: 1048576 }] },
    baselineFields: ['memoryBytes', 'disks'], baselineId: id, collection: { sampledAt: time },
  })
  const fields = compareFacts(fixture({ memoryBytes: 1026, disks: [] }, 500), [
    fixture({ disks: [] }, 400), fixture({ memoryBytes: 1027, disks: [] }, 300), fixture({ memoryBytes: 1028, disks: [] }, 200, 'other'),
  ])
  const memory = fields.find(f => f.key === '内存')
  assert.equal(memory.actual, '1026')
  assert.equal(memory.previous, '1027')
  assert.equal(memory.expected, '1025')
  assert.equal(memory.drift, true)
  assert.equal(memory.changed, true)
  assert.equal(memory.since, 300)
  assert.equal(fields.find(f => f.key === '挂载 /').unknown, true)
  assert.equal(displayFact('交换空间', '0', n => n + ' B'), '0 B')
})
