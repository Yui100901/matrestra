import assert from 'node:assert/strict'
import { test } from 'node:test'
import { fragment } from '../src/features/delivery/templates.ts'
import { exposeProducts, withBundle } from '../src/features/delivery/artifactBundles.ts'
import { deployInputs, encodeMappings, fillBuild, mappings, matchBuild } from '../src/features/engine/artifactBuilds.ts'
import { resourceSelections } from '../src/features/engine/projectPlan.ts'

const app = { name: 'app', kind: 'file', path: 'dist/app' }
const site = { name: 'www', kind: 'directory', path: 'dist/public' }
const template = fragment({ recipe: 'HISTORY_DEPLOY', target: 'target@1' })
const draft = withBundle(template, app, [{ product: site, target: 'second@2' }])
const start = draft.nodes[0]
const ports = deployInputs(start, draft.nodes)
const item = (product, id) => ({ projectId: 'project', runId: 'run', product, id })
const match = items => matchBuild(ports, items, 'project', 'run')

test('history template uses distinct service pins, sequential receipts, and excludes fixed or unrelated fields', () => {
  assert.equal(template.nodes.length, 3)
  assert.deepEqual(ports.map(v => v.product), [app, site])
  assert.equal(draft.nodes.find(n => n.id === 'product_deploy_2').inputs[1].value, 'second@2')
  assert.ok(draft.edges.some(e => e.from === 'deploy' && e.to === 'product_deploy_2'))
  assert.ok(draft.edges.some(e => e.from === 'product_deploy_2' && e.to === 'end'))
  const inputs = [{ ...ports[0], default: 'pinned' }, { ...ports[1], overrides: ['UPSTREAM'] }, { ...ports[0], name: 'workspace' }]
  assert.deepEqual(deployInputs({ ...start, parameters: inputs }, draft.nodes), [])
  const selected = resourceSelections(draft.nodes, start, [{ name: 'artifact', value: 'one' }, { name: 'artifact_2', value: 'two' }])
  assert.deepEqual(selected.map(v => v.products), [[app], [site]])
})

test('exact run, project and frozen definition select only unambiguous originals', () => {
  const candidates = [item(app, 'a'), item(site, 'b'), { ...item(app, 'bad'), projectId: 'other' },
    { ...item(site, 'bad'), runId: 'other' }, item({ ...site, kind: 'file' }, 'bad'), item({ ...app, path: 'old' }, 'bad')]
  assert.deepEqual(match(candidates).map(x => x.id), ['a', 'b'])
  assert.deepEqual(match([item(site, 'b1'), item(site, 'b2')]).map(x => x.items.length), [0, 2])
  assert.deepEqual(match([item(site, 'b1'), item(site, 'b2')]).map(x => x.id), [undefined, undefined])
})

test('switching builds drops stale automatic matches while preserving corrections and unrelated inputs', () => {
  const fixed = { name: 'version', value: 'unchanged' }
  const manual = { name: 'artifact', value: 'corrected' }
  const first = fillBuild([fixed], match([item(app, 'a'), item(site, 'b')]), [])
  assert.equal(first.filled.length, 2)
  const next = fillBuild([fixed, manual, first.filled[1]], match([item(app, 'new')]), first.filled)
  assert.deepEqual(next.inputs, [fixed, manual])
  assert.deepEqual(next.filled, [])
})

test('public named outputs and new mappings preserve the legacy one-output wire format', () => {
  const build = fragment({ recipe: 'BUILD_ONLY', profile: 'p@1' })
  exposeProducts(build, [app, site])
  assert.deepEqual(build.nodes.at(-1).outputs.map(o => o.name), ['build', 'product_app_id', 'product_www_id'])
  const bindings = ports.map(p => ({ parameter: p.name, end: 'end', output: 'product_' + p.product.name + '_id' }))
  assert.deepEqual(mappings(encodeMappings(bindings)), bindings)
  assert.equal(encodeMappings([bindings[0]]).artifact, bindings[0])
  assert.equal(encodeMappings(bindings).artifact, undefined)
  assert.equal(encodeMappings([]).artifacts, undefined)
})
