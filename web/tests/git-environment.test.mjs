import assert from 'node:assert/strict'
import { test } from 'node:test'
import { displayNode, environmentQuery, environmentReviewPlan, layerOrder, moveLayer } from '../src/features/engine/environmentPlan.ts'

const file = { kind: 'file', alias: 'app', path: '.env', commit: 'b'.repeat(40), lockId: 'lock', reference: 'sealed-member' }
const second = { kind: 'set', setId: 'set', revision: 4 }
const input = { name: 'APP_NAME', kind: 'text', setting: { id: 'v', version: 2 }, label: 'optional label' }
const profile = { name: 'profile', kind: 'text', default: 'compile@1' }
const entry = { id: 'start', type: 'engine.start', parameters: [input, profile], environment: [file, second] }

test('preview sends only setting references and immutable layers', () => {
  const query = environmentQuery(entry, 'p', entry.environment, 'stage')
  assert.deepEqual(query.parameters, [{ name: 'APP_NAME', kind: 'text', setting: input.setting, label: '', required: false }])
  assert.equal(query.sources[0].reference, file.reference)
  assert.doesNotMatch(displayNode(entry), /sealed-member/)
  assert.match(displayNode(entry), /\.env/)
  assert.deepEqual(moveLayer(entry.environment, 0, 1), [second, file])
  assert.deepEqual(entry.environment, [file, second])
  assert.equal(moveLayer(entry.environment, 0, -1), entry.environment)
})

test('later layers including explicit same-name pins win without displaying values', () => {
  const order = layerOrder({ sources: [file, second], layers: [
    { kind: 'target', keys: ['A', 'B', 'C'] },
    { kind: 'file', keys: ['A', 'B'] },
    { kind: 'set', keys: ['B', 'C'] },
    { kind: 'pinned', keys: ['C'] },
  ] })
  assert.deepEqual(order.map(v => v.effective), [[], ['A'], ['B'], ['C']])
  assert.deepEqual(order.map(v => v.superseded), [['A', 'B', 'C'], ['B'], ['C'], []])
  assert.deepEqual(order.map(v => v.source), [undefined, file, second, undefined])
})

test('runtime profile, deployment and stack each use the selected entry and target environment', () => {
  const profileStep = { id: 'make', type: 'delivery.shell', inputs: [{ name: 'profile', from: 'start', port: 'profile' }] }
  const deployment = { id: 'install', type: 'delivery.deploy', inputs: [{ name: 'target', value: 'service@3' }] }
  const stack = { id: 'stack', type: 'containers.compose', inputs: [
    { name: 'project', value: 'p' }, { name: 'target', value: 'app@2' }, { name: 'platform', value: 'linux/amd64' },
  ] }
  const alternate = { ...entry, id: 'another', environment: [second] }
  const draft = { nodes: [entry, profileStep, deployment, stack, alternate], edges: [
    { from: 'start', to: 'make' }, { from: 'make', to: 'install' }, { from: 'install', to: 'stack' },
  ] }
  const project = { id: 'p', canBuild: true, canDeploy: true, docker: [],
    profiles: [{ id: 'compile', revision: 1, machine: { environment: 'lab' } }, { id: 'other', revision: 4, machine: { environment: 'staging' } }],
    targets: [{ id: 'service', revision: 3, machine: { environment: 'staging' } }, { id: 'app', revision: 2, machine: { environment: 'prod' } }],
    stackTargets: [{ targetId: 'app', revision: 2, platform: 'linux/amd64' }],
  }
  const all = environmentReviewPlan(draft, 'p', project)
  assert.deepEqual(all.map(v => v.query.environment), ['lab', 'staging', 'prod', undefined])
  const selected = environmentReviewPlan(draft, 'p', project, entry, [{ name: 'profile', value: 'other@4' }])
  assert.deepEqual(selected.map(v => v.query.environment), ['staging', 'prod'])
  assert.ok(selected.every(v => v.entry === 'start'))
  assert.equal(environmentReviewPlan(draft, 'other', project, entry)[0].query.environment, undefined)
  assert.deepEqual(environmentReviewPlan(undefined, 'p', project), [])
})
