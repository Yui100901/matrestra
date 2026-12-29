import assert from 'node:assert/strict'
import test from 'node:test'
import { previewEvidence } from '../src/features/scenes/previewEvidence.ts'

const hidden = 'do-not-include'
const id = 'ABCDEFGH234567ABCDEFGH2345'
const sent = { phase: 'initial', sequence: 2, width: 320, height: 840, sentAt: 0 }
const failure = { status: 400, code: 'invalid_input', message: hidden, issue: { requestId: id, detail: hidden } }
const instance = { id: hidden, templateId: hidden, name: hidden, environment: hidden, templateVersion: 3, revision: 8,
  bindings: [2, 4].map(targetRevision => ({ role: hidden, entry: hidden, reference: hidden, target: hidden, targetRevision })) }
const operation = { kind: 'flow', name: hidden, ref: { instanceId: hidden, key: hidden, version: 5 }, bindingRevision: 7,
  graphId: hidden, graphVersion: 9, entry: hidden, source: 'API', inputs: [hidden], effects: [hidden], callerProject: hidden }

test('summarizes a failed rebind without object identifiers or free text', () => {
  const raw = previewEvidence({ action: 'bind', instance }, undefined, sent, failure)
  assert.ok(!raw.includes(hidden))
  assert.deepEqual(JSON.parse(raw), {
    path: 'scenes/preview', action: 'bind', phase: 'initial', sequence: 2, width: 320, height: 840,
    sentAt: '1970-01-01T00:00:00.000Z', status: 400, code: 'invalid_input', requestId: id,
    templateVersion: 3, instanceRevision: 8, bindingCount: 2, distinctTargets: 1, targetRevisions: [2, 4],
  })
})

test('separates catalog and submitted revisions on a failed pinned flow recheck', () => {
  const raw = previewEvidence({ action: 'publish', operation }, instance, { ...sent, phase: 'recheck' },
    { ...failure, status: 409, code: 'conflict' })
  assert.ok(!raw.includes(hidden))
  const r = JSON.parse(raw)
  assert.deepEqual([r.phase, r.status, r.code, r.source], ['recheck', 409, 'conflict', 'API'])
  assert.deepEqual([r.instanceRevision, r.bindingRevision, r.operationVersion, r.graphVersion], [8, 7, 5, 9])
  assert.deepEqual([r.inputCount, r.outputCount], [1, 0])
  assert.ok(r.hasEntry && r.hasGraph)
})

test('counts projected fields without exposing their names or values', () => {
  const op = { ...operation, inputs: null, outputs: [{ key: hidden }, { choices: [hidden] }] }
  const raw = previewEvidence({ action: 'publish', operation: op }, instance, sent, failure)
  assert.ok(!raw.includes(hidden))
  const r = JSON.parse(raw)
  assert.deepEqual([r.inputCount, r.outputCount], [0, 2])
})

test('drops invalid server fields and bounds the target list', () => {
  const raw = previewEvidence({ action: 'publish', operation: { ...operation, graphVersion: hidden, entry: '', source: hidden } },
    { ...instance, bindings: Array(65).fill({ targetRevision: hidden }) }, sent,
    { ...failure, code: hidden, issue: { requestId: [id] } })
  assert.ok(!raw.includes(hidden))
  const r = JSON.parse(raw)
  assert.deepEqual([r.requestId, r.code, r.source, r.graphVersion, r.hasEntry], [null, 'other', 'other', null, false])
  assert.equal(r.bindingCount, 65)
  assert.deepEqual(r.targetRevisions, Array(64).fill(null))
  for (const requestId of [hidden, id + 'A', id.toLowerCase(), null, undefined]) {
    const output = previewEvidence({ action: 'bind', instance }, undefined, sent, { ...failure, issue: { requestId } })
    assert.equal(JSON.parse(output).requestId, null)
  }
})

test('does not enable diagnostics for unrelated actions or first saves', () => {
  for (const change of [{ action: 'bind', instance: { ...instance, id: '' } }, { action: 'retire', instance },
    { action: 'disable', operation }, { action: 'publish', operation: { ...operation, kind: 'action' } }]) {
    assert.equal(previewEvidence(change, instance, sent, failure), '')
  }
})
