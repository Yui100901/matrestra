import assert from 'node:assert/strict'
import test from 'node:test'
import { previewEvidence, previewHint } from '../src/features/scenes/previewEvidence.ts'
import { sceneResponse } from '../src/api/sceneResponse.ts'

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
    requestIdSource: 'body', previewRequestId: null, validation: null,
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

const url = 'https://example.invalid/api/v1/scenes/preview'
const other = 'B'.repeat(26)
function response(header, check = 'template_inputs') {
  const headers = new Headers({ 'X-Matrestra-Scene-Check': check })
  if (header !== undefined) headers.set('X-Request-ID', header)
  return { url, status: 400, redirected: false, headers }
}

test('correlates only valid numbers from the unredirected response for this endpoint', () => {
  for (const [header, body, requestId, requestIdSource] of [
    [id, id, id, 'matched'], [id, undefined, id, 'header'], [undefined, id, id, 'body'],
    [id, other, null, 'mismatch'], [hidden, hidden, null, 'missing'], [undefined, [id], null, 'missing'],
    [id + ', ' + other, null, null, 'missing'], [id, [hidden], id, 'header'], [null, null, null, 'missing'],
  ]) {
    const info = sceneResponse(response(header), url, { code: 'invalid_input', requestId: body, detail: hidden })
    assert.deepEqual(info, { requestId, requestIdSource, validation: requestIdSource === 'matched' ? 'template_inputs' : null })
  }
  for (const override of [{ redirected: true }, { url: url + '?x' }, { url: url.replace('example', 'other') }]) {
    const info = sceneResponse({ ...response(id), ...override }, url, { code: 'invalid_input', requestId: id })
    assert.deepEqual(info, { requestId: null, requestIdSource: 'missing', validation: null })
  }
})

test('never copies raw validation labels, mismatched metadata or review proof', () => {
  const change = { action: 'publish', operation, proof: { code: hidden, password: hidden }, token: hidden }
  const issue = { code: 'invalid_input', requestId: id }
  const check = (status, code, label) => sceneResponse({ ...response(id, label), status }, url, { ...issue, code })
  for (const scene of [check(400, 'invalid_input', hidden), check(400, 'invalid_request'), check(409, 'conflict'),
    check(403, 'permission_denied'), check(400, 'invalid_input', 'binding')]) {
    const raw = previewEvidence(change, instance, { ...sent, previewRequestId: other }, { ...failure, scene })
    assert.ok(!raw.includes(hidden) && !raw.includes(other))
    assert.equal(JSON.parse(raw).validation, null)
    assert.equal(previewHint(change, sent, { ...failure, scene }), '')
  }
  const scene = check(400, 'invalid_input')
  const review = { ...sent, phase: 'review', previewRequestId: other }
  const raw = previewEvidence(change, instance, review, { ...failure, scene })
  assert.ok(!raw.includes(hidden))
  const item = JSON.parse(raw)
  assert.deepEqual([item.path, item.requestId, item.previewRequestId, item.validation], ['scenes/review', id, other, null])
  assert.equal(JSON.parse(previewEvidence(change, instance, sent, { ...failure, scene })).validation, 'template_inputs')
})
