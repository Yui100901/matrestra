import assert from 'node:assert/strict'
import { test } from 'node:test'
import { fragment } from '../src/features/delivery/templates.ts'
import { flowTemplate, initialFlow } from '../src/features/delivery/flowTemplate.ts'
import { deliveryInput, fromEntry, projectPlan, resolvedDelivery, resourceSelections } from '../src/features/engine/projectPlan.ts'
import { append, addition, delay } from '../src/features/engine/model.ts'
import { asTemplate, duplicateNode, extract, presetSelection } from '../src/features/engine/fragments.ts'
import { bindingValue, selectBinding, templatePlan, templateReady } from '../src/features/engine/templatePlan.ts'
import { compatibleVariables, pinVariables, runVariables } from '../src/features/engine/variables.ts'
import { defaultDockerfile, dockerInputs, imageFromArtifact, imagePlan, validBuildPaths, withImage } from '../src/features/engine/dockerSteps.ts'
import { batches, candidates, firstRelease, preferredProduct, runtimeChoices } from '../src/features/delivery/ProjectChainsBatches.ts'
import { matchingRuns, runEvidence, stepReason } from '../src/features/engine/runEvidence.ts'
import { matchesRetry, retryFailure } from '../src/features/engine/retry.ts'
import { deliveryPanel, projectScope } from '../src/features/projects/projectSections.ts'
import { chainList, initialFilter } from '../src/features/delivery/ProjectChainList.ts'
import { registeredLock, registeredTarget } from '../src/features/delivery/chainResources.ts'
import { entryResource } from '../src/features/engine/resourceBinding.ts'

test('the project editor appends a dormant flow without losing live bindings or leaking a parallel output', () => {
  const projectId = 'project'
  const profile = (id, products) => ({ projectId, id, revision: 1, name: id, products })
  const machine = { target: 'server' }
  const scope = { id: projectId, canBuild: true, canReadArtifacts: true, canDeploy: true, canExecute: false,
    catalog: ['engine.start', 'engine.end', 'engine.parallel', 'engine.join', 'delivery.shell', 'delivery.deploy'].map(type => ({ type, version: 1 })),
    targets: ['front', 'back'].map(id => ({ stage: 'test', name: id, id, revision: 1, service: id, projectId, machine, path: '/' + id })),
    profiles: [profile('ui', [{ name: 'site', kind: 'directory', path: 'dist' }]),
      profile('app', [{ name: 'bin', kind: 'file', path: 'bin' }]), profile('verify', [])] }
  const v = { ...initialFlow('PARALLEL_DEPLOY'), builds: ['ui@1', 'app@1'], input: 'locked', check: 'verify@1',
    checkInput: 'ui@1/site', routes: [{ product: 'app@1/bin', target: 'back@1' }, { product: 'ui@1/site', target: 'front@1' }] }
  const draft = delay()
  draft.nodes[0].sources = ['MANUAL']
  const plan = (values, patch = {}, services = []) => flowTemplate({ ...scope, ...patch }, services, draft, { ...v, ...values })
  const { added, next } = plan({})
  assert.equal(added.nodes[0].id, 'start_2')
  assert.deepEqual(added.nodes[0].sources, [])
  assert.equal(added.nodes[0].parameters[0].default, 'locked')
  assert.deepEqual(next.nodes.slice(0, draft.nodes.length), draft.nodes)
  const input = (id, port) => added.nodes.find(n => n.id === id).inputs.find(i => i.name === port)
  assert.equal(input('build_1', 'repository').from, 'start_2')
  assert.equal(input('build_2', 'repository').from, 'start_2')
  assert.deepEqual(input('check', 'workspace'), { name: 'workspace', from: 'build_1', port: 'product_site_id' })
  assert.equal(input('deploy_1', 'artifact').from, 'build_2')
  assert.ok(added.edges.some(e => e.from === 'deploy_1' && e.to === 'deploy_2'))
  assert.ok(plan({ checkInput: 'app@1/bin' }).error)
  assert.ok(plan({ builds: ['ui@1', 'ui@1'] }).error)
  assert.ok(plan({ routes: [v.routes[0], v.routes[0]] }).error)
  assert.ok(plan({}, { targets: scope.targets.map(t => ({ ...t, stage: 'production', probe: true })) }).error)
  assert.ok(plan({}, { profiles: scope.profiles.map(p => ({ ...p, projectId: 'other' })) }).error)
  assert.ok(plan({}, {}, [{ projectId, service: 'front', products: ['other'] }]).error)
  assert.ok(plan({}, { targets: scope.targets.map(t => ({ ...t, revision: 2 })) }).error)
  assert.ok(plan({}, { catalog: scope.catalog.filter(s => s.type !== 'engine.join') }).error)
  assert.ok(plan({}, { canBuild: false }).error)
  for (const recipe of ['BUILD_ONLY', 'HISTORY_DEPLOY', 'BUILD_DISTRIBUTE']) {
    const selected = initialFlow(recipe)
    if (selected.builds.length) selected.builds = ['app@1']
    if (selected.routes.length) selected.routes = [v.routes[0]]
    const result = flowTemplate(scope, [], draft, selected)
    assert.equal(result.error, '')
    assert.deepEqual(result.added.nodes[0].sources, [])
  }
})
import { restoreRequest, sameDraft } from '../src/features/engine/versionRestore.ts'
import { currentChoice, sourceInputs, sourceRequest } from '../src/features/engine/artifactLaunch.ts'
import { distribution, eligibleTargets, samePreview } from '../src/features/delivery/fanoutDraft.ts'

test('fanout fixes the actual product, project, instance revision, environment, stage and batch', () => {
  const app = { name: 'app', path: 'app', kind: 'file' }, web = { name: 'site', path: 'dist', kind: 'directory' }
  const profile = { projectId: 'p', id: 'profile', revision: 4, products: [app, web] }
  const a = { projectId: 'p', service: 'api', stage: 'test', id: 'a', revision: 1, machine: { environment: 'east' } }
  const b = { ...a, id: 'b', service: 'web' }, c = { ...a, id: 'c' }
  const scope = { id: 'p', canBuild: true, canDeploy: true, canExecute: true, canReadArtifacts: true, targets: [a, b, c,
    { ...a, id: 'foreign', projectId: 'q' }, { ...a, id: 'prod', stage: 'production', probe: true },
    { ...a, id: 'unsafe', stage: 'production' }, { ...a, id: 'west', machine: { environment: 'west' } }] }
  const services = [{ projectId: 'p', service: 'api', products: ['app'] }, { projectId: 'p', service: 'web', products: ['site'] }]
  const routes = [{ product: app, first: 'a@1', more: ['c@1'], batch: 4 }, { product: web, first: 'b@1', more: [], batch: 1 }]
  const prepare = (changes, rows = routes, build = profile) => distribution({ ...scope, ...changes }, services, 'build', build, rows, true, 'lock')
  assert.deepEqual(eligibleTargets(scope, services, routes, 0).map(v => v.id), ['a', 'c', 'prod', 'west'])
  assert.deepEqual(eligibleTargets({ ...scope, canExecute: false }, services, routes, 0).map(v => v.id), ['a', 'c', 'west'])
  assert.deepEqual(eligibleTargets(scope, services, routes, 1).map(v => v.id), ['b'])
  const { spec } = prepare()
  assert.equal(spec.profile, 'profile@4')
  assert.equal(spec.lockId, 'lock')
  assert.equal(spec.routes[0].batch, 2)
  assert.deepEqual(spec.routes[0].targets, ['a@1', 'c@1'])
  assert.deepEqual(spec.routes[1].product, web)
  for (const patch of [{ canBuild: false }, { canReadArtifacts: false }, { id: 'other' }, { targets: [{ ...a, revision: 2 }, b, c] }])
    assert.equal(prepare(patch).spec, undefined)
  for (const more of [['c@2'], ['west@1'], ['b@1'], ['prod@1'], ['foreign@1'], ['a@1']])
    assert.equal(prepare({}, [{ ...routes[0], more }, routes[1]]).spec, undefined)
  assert.equal(prepare({}, routes, { ...profile, products: [app, { ...web, path: 'other' }] }).spec, undefined)
  assert.equal(prepare({}, routes.slice(1)).spec, undefined)
  const preview = { digest: 'a'.repeat(64),
    build: { nodes: [{ type: 'engine.start', sources: ['MANUAL'], parameters: [{ kind: 'repository', default: 'lock' }] },
      { type: 'delivery.shell', id: 'build', inputs: [{ name: 'profile', value: 'profile@4' }] },
      { type: 'engine.end', inputs: [app, web].map(p => ({ from: 'build', port: 'product_' + p.name + '_id' })) }] },
    deploy: spec.routes.map(r => ({ nodes: [
      { type: 'engine.start', id: 'start', sources: ['MANUAL', 'UPSTREAM'], parameters: [{ name: 'artifact', product: r.product }] },
      ...r.targets.map(value => ({ type: 'delivery.deploy', inputs: [{ name: 'target', value }, { name: 'artifact', from: 'start', port: 'artifact' }] })),
    ] })),
  }
  assert.equal(samePreview(spec, preview), true)
  assert.equal(samePreview({ ...spec, lockId: 'different' }, preview), false)
  assert.equal(samePreview({ ...spec, profile: 'profile@5' }, preview), false)
  assert.equal(samePreview({ ...spec, routes: spec.routes.toReversed() }, preview), false)
  preview.deploy[1].nodes[1].inputs[0].value = 'a@1'
  assert.equal(samePreview(spec, preview), false)
})

test('catalog launch pins one manual product field without silently changing release, project or sibling inputs', () => {
  const product = { name: 'bundle', kind: 'directory', path: 'dist' }
  const launch = { choice: { id: 'chain', version: 3, entry: 'start', digest: 'plan', parameter: 'artifact' },
    artifact: { id: 'origin', digest: 'source', projectId: 'p', product } }
  const graph = { id: 'chain', latest: 3, projectId: 'p', versions: [{ version: 3, digest: 'plan' }], actions: ['engine.run'] }
  assert.equal(currentChoice(launch, graph), true)
  for (const patch of [{ latest: 4 }, { id: 'copy' }, { actions: ['engine.read'] }, { projectId: 'q' }, { versions: [{ version: 3, digest: 'new' }] }])
    assert.equal(currentChoice(launch, { ...graph, ...patch }), false)
  const artifact = { name: 'artifact', value: 'origin' }, sibling = { name: 'other', value: 'field' }
  const inputs = sourceInputs(launch, [sibling, { ...artifact, value: 'changed' }])
  assert.deepEqual(inputs, [artifact, sibling])
  const draft = fragment({ recipe: 'HISTORY_DEPLOY', target: 'service@1' })
  draft.nodes[0].sources = ['MANUAL']
  draft.nodes[0].parameters[0].product = { ...product }
  const version = { available: true, release: graph.versions[0], plan: { draft, digest: 'plan' } }
  assert.deepEqual(sourceRequest(launch, version, 'start', inputs),
    { projectId: 'p', id: 'origin', parameter: 'artifact', plan: 'plan', digest: 'source' })
  assert.equal(sourceRequest(launch, version, 'another', inputs), undefined)
  for (const list of [[], [artifact, artifact], [sibling], [{ ...artifact, value: 'other' }]])
    assert.equal(sourceRequest(launch, version, 'start', list), undefined)
  assert.equal(sourceRequest(launch, { ...version, available: false }, 'start', inputs), undefined)
  draft.nodes[0].parameters[0].product.path = 'other'
  assert.equal(sourceRequest(launch, version, 'start', inputs), undefined)
  draft.nodes[0].parameters[0].product = product
  draft.nodes[0].sources = ['UPSTREAM']
  assert.equal(sourceRequest(launch, version, 'start', inputs), undefined)
})

test('restore confirmation pins the original graph, release digest, latest publication and current revision', () => {
  const source = { available: true, release: { version: 1, digest: 'v1' }, plan: { draft: addition(), digest: 'v1' } }
  const graph = { id: 'g', projectId: 'p', revision: 8, latest: 4, actions: ['engine.edit'], canRestore: true,
    versions: [source.release], draft: delay() }
  assert.deepEqual(restoreRequest(graph, source, graph), {
    id: 'g', projectId: 'p', revision: 8, latest: 4, version: 1, digest: 'v1',
  })
  assert.equal(restoreRequest(graph, source), undefined)
  assert.equal(restoreRequest(graph, { ...source, available: false }, graph), undefined)
  for (const patch of [{ id: 'g2' }, { projectId: 'q' }, { revision: 9 }, { latest: 5 }, { canRestore: false },
    { actions: ['engine.read'] }, { draft: addition() }, { versions: [{ version: 1, digest: 'other' }] }])
    assert.equal(restoreRequest(graph, source, { ...graph, ...patch }), undefined)
  assert.equal(sameDraft(graph.draft, { ...graph.draft, nodes: graph.draft.nodes.toReversed() }), true)
  assert.equal(sameDraft(graph.draft, { ...graph.draft, edges: graph.draft.edges.toReversed() }), false)
})

test('inline registration pins the returned first target only while its grant and revision still match', () => {
  const machine = { projectId: 'p', environment: 'qa', reference: 'link', target: 'node', targetRevision: 3,
    purpose: 'AUTOMATE', capability: 2, entry: 'delivery', field: 'summary' }
  const service = { projectId: 'p', service: 'orders', name: 'Orders', revision: 4, firstTargetId: 'new' }
  const target = { projectId: 'p', service: 'orders', name: 'Orders', revision: 1, id: 'new', machine }
  const page = { canConfigure: true, services: [service], targets: [target] }
  const selected = (patch = {}, scope = {}) => registeredTarget('p', { service, machine }, { ...page, targets: [{ ...target, ...patch }], ...scope })
  assert.equal(selected().id, 'new')
  for (const patch of [{ id: 'recreated' }, { revision: 2 }, { remove: true }, { projectId: 'other' }, { service: 'other' }])
    assert.equal(selected(patch), undefined)
  for (const key of Object.keys(machine)) assert.equal(selected({ machine: { ...machine, [key]: 'changed' } }), undefined, key)
  assert.equal(selected({}, { canConfigure: false }), undefined)
  assert.equal(selected({}, { services: [{ ...service, revision: 5 }] }), undefined)
  assert.equal(registeredTarget('p', { service: { ...service, firstTargetId: '' }, machine }, page), undefined)
})

test('inline checkout rechecks the complete revision in runnable history, including submodules', () => {
  const main = { alias: 'app', origin: 'git', directory: 'src', ref: 'main' }
  const set = { projectId: 'p', revision: 3, items: [{ ...main, submodules: [{ path: 'sub', origin: 'vendor' }] }] }
  const lock = { projectId: 'p', revision: 3, id: 'lock', digest: 'set', pins: [
    { ...main, commit: 'a' }, { alias: 'app/sub', origin: 'vendor', commit: 'b' },
  ] }
  assert.equal(registeredLock('p', set, lock, [lock]), 'lock')
  for (const row of [{ id: 'other' }, { revision: 4 }, { projectId: 'other' }, { digest: 'other' },
    { pins: [lock.pins[0]] }, { pins: [lock.pins[0], { ...lock.pins[1], origin: 'other' }] }])
    assert.equal(registeredLock('p', set, lock, [{ ...lock, ...row }]), undefined)
  assert.equal(registeredLock('p', set, lock, []), undefined)
})

test('node resource creation updates only the linked entry default and never replaces a setting', () => {
  const graph = runtimeChoices(fragment({ recipe: 'BUILD_DISTRIBUTE', repository: true, target: 'old@2' }), false, true)
  const [start, shell, deploy] = graph.nodes
  const bound = entryResource(graph, deploy)
  assert.equal(bound.key, 'target')
  const next = bound.apply('new@1')
  assert.equal(next.nodes[0].parameters.find(p => p.name === 'target').default, 'new@1')
  assert.equal(start.parameters.find(p => p.name === 'target').default, 'old@2')
  assert.equal(next.nodes[2], deploy)
  assert.equal(next.edges, graph.edges)
  assert.equal(entryResource(graph, shell).apply('lock').nodes[0].parameters[0].default, 'lock')
  assert.equal(entryResource({ ...graph, edges: [] }, shell), undefined)
  const unsafe = { ...shell, inputs: [...shell.inputs, { name: 'workspace', value: 'tree' }] }
  assert.equal(entryResource(graph, unsafe), undefined)
  const extra = { ...shell, inputs: [{ name: 'profile', from: start.id, port: 'target' }] }
  assert.equal(entryResource({ ...graph, nodes: [...graph.nodes, extra] }, deploy), undefined)
  start.parameters[0].setting = { id: 'fixed' }
  assert.equal(entryResource(graph, shell), undefined)
})

test('cross-project bindings isolate the selected entry and invalidate product choices on a profile change', () => {
  const source = { projectId: 'alpha', id: 'origin', revision: 5, latest: 1 }
  const target = { projectId: 'beta', id: 'copy', revision: 8, latest: 3 }
  const query = { source, target }
  const entry = { index: 2, fields: [
    { key: 'p1', kind: 'profile' }, { key: 'p2', kind: 'product', parent: 'p1' }, { key: 'p3', kind: 'seconds' },
  ], issues: [] }
  const values = { p1: 'target@3', p2: 'product_app_id', p3: '3', ignored: 'old' }
  const plan = templatePlan(query, entry, values)
  assert.deepEqual(plan.bindings, [{ key: 'p1', value: values.p1 }, { key: 'p2', value: values.p2 }, { key: 'p3', value: '3' }])
  assert.equal(plan.entry, 2)
  const stale = selectBinding(entry, values, 'p1', 'target@4')
  assert.deepEqual(entry.fields.filter(f => !bindingValue(f, stale)).map(f => f.key), ['p2'])
  assert.equal(bindingValue(entry.fields[1], { p2: 'product_app_id' }), undefined)
  assert.equal(bindingValue(entry.fields[2], { p3: '86400' }), '86400')
  assert.equal(bindingValue(entry.fields[2], { p3: '86401' }), undefined)
  assert.equal(templatePlan(query, { ...entry, fields: [{ key: 'p1', kind: 'unrecognized' }] }, values), undefined)
  assert.equal(stale.p2, undefined)
  assert.equal(values.p2, 'product_app_id')
  assert.equal(templatePlan(query, entry, stale), undefined)
  assert.equal(templatePlan({ source, target: { ...target, projectId: source.projectId } }, entry, values), undefined)
  assert.equal(templatePlan(query, { ...entry, issues: ['unsupported'] }, values), undefined)
  const sets = { ...entry, fields: [{ key: 'p1', kind: 'variables', options: [{ value: 'target@4' }] }] }
  assert.equal(templatePlan(query, sets, values), undefined)
  assert.equal(templatePlan(query, sets, stale).bindings[0].value, 'target@4')
  for (const p3 of ['0', '86401', '1.5', '1e3', '-1']) assert.equal(templatePlan(query, entry, { ...values, p3 }), undefined)
  const fragment = asTemplate(delay())
  const preview = { fragment, digest: 'a'.repeat(64), issues: [] }
  const empty = { nodes: [], edges: [] }
  assert.equal(templateReady(empty, preview), true)
  assert.equal(templateReady(fragment, preview), false)
  assert.equal(templateReady(empty, { ...preview, issues: ['blocked'] }), false)
  assert.equal(templateReady(empty, { ...preview, digest: '' }), false)
  assert.equal(templateReady(empty, { ...preview, fragment: { nodes: fragment.nodes, edges: null } }), false)
  const enabled = delay()
  enabled.nodes[0].sources = ['MANUAL']
  assert.equal(templateReady(empty, { ...preview, fragment: enabled }), false)
  assert.equal(templateReady(empty, { ...preview, fragment: { ...fragment, edges: [{ from: 'left', to: 'right' }] } }), false)
})

test('single-machine retries require the failed batch and its exact target, artifact and receipt', () => {
  const run = { id: 'batch', graphId: 'chain', version: 4, status: 'partial', source: 'MANUAL' }
  const attempt = { node: 'deploy_2', operation: 'job', status: 'failed', retryCandidate: true }
  const previous = { id: 'job', jobId: 'job', runId: run.id, status: 'failed', phase: 'aborted',
    target: { projectId: 'p', id: 'two', revision: 3 }, artifact: { projectId: 'p', id: 'web' },
    input: { projectId: 'p', targetId: 'two', revision: 3, artifactId: 'web' } }
  const p = { previous, batch: run.id, graphId: run.graphId, version: run.version, node: attempt.node }
  const matches = (change = {}) => matchesRetry({ ...p, previous: { ...previous, ...change } }, 'p', run, attempt)
  assert.equal(matches(), true)
  assert.equal(matches({ phase: 'confirmed', reason: 'health_failed' }), true)
  for (const change of [{ phase: 'unknown' }, { phase: 'confirmed' }, { reason: 'source_corrupt' }, { runId: 'other' }, { id: 'wrong' },
    { jobId: 'other' }, { target: { ...previous.target, revision: 4 } }, { target: { ...previous.target, id: 'one' } },
    { artifact: { ...previous.artifact, projectId: 'other' } }, { artifact: { ...previous.artifact, id: 'other' } }])
    assert.equal(matches(change), false)
  assert.equal(matchesRetry({ ...p, version: 5 }, 'p', run, attempt), false)
  assert.equal(retryFailure({ ...run, source: 'UPSTREAM' }, attempt), false)
  assert.equal(retryFailure({ ...run, status: 'running' }, attempt), false)
  assert.equal(retryFailure(run, { ...attempt, retryRunId: 'child' }), false)
  const checked = { ...run, status: 'cancelled' }
  const review = { ...attempt, status: 'review' }
  assert.equal(retryFailure(checked, review), false)
  assert.equal(retryFailure(checked, { ...review, checked: true }), true)
  const retryOf = { operation: 'job', runId: run.id }
  const evidence = runEvidence({ run, retryOf: { ...retryOf, secret: 'no' }, steps: [],
    attempts: [{ ...attempt, retryRunId: 'child', raw: 'sensitive' }] })
  assert.deepEqual(evidence.retryOf, retryOf)
  assert.equal(evidence.attempts[0].retryRunId, 'child')
  assert.ok(!JSON.stringify(evidence).includes('sensitive'))
})


test('project links preserve only stable context for the same project', () => {
  const input = new URLSearchParams('project=app&from=scenes&environment=prod&focusService=api_v2&service=edit&run=run&attempt=job')
  assert.deepEqual(projectScope(input, 'app'), { from: 'scenes', environment: 'prod', focusService: 'api_v2' })
  assert.deepEqual(projectScope(input, 'other'), {})
  input.append('focusService', 'other')
  input.append('environment', 'test')
  input.set('from', 'https://example.invalid/')
  assert.deepEqual(projectScope(input, 'app'), {})
  input.append('project', 'app')
  input.set('environment', 'prod')
  assert.deepEqual(projectScope(input, 'app'), {})
})

test('project chains search revisions and latest activities without mutating source order', () => {
  const a = { id: 'a', name: 'API', latest: 1, revision: 3, publishedRevision: 2, recent: { id: 'RunA', startedAt: 10, status: 'partial' } }
  const b = { id: 'b', name: '清单', latest: 0, revision: 2 }
  const c = { id: 'c', name: 'web', latest: 1, revision: 1, publishedRevision: 1, recent: { id: 'RunC', startedAt: 20, status: 'success' } }
  const all = [a, b, c]
  assert.deepEqual(chainList(all, { ...initialFilter, search: 'runa', state: 'failed' }), [a])
  assert.deepEqual(chainList(all, { ...initialFilter, state: 'unpublished' }), [a])
  assert.deepEqual(chainList(all, { ...initialFilter, state: 'draft' }), [b])
  assert.deepEqual(chainList(all, { ...initialFilter, order: 'recent' }), [c, a, b])
  assert.deepEqual(all, [a, b, c])
})

const chain = fragment({ recipe: 'BUILD_DISTRIBUTE', profile: 'compile@3', target: 'service@5', repository: true, product: 'product_web_id' })
const target = { id: 'service', revision: 5, stage: 'production', machine: { target: 'server-b' } }
const profile = { id: 'compile', revision: 3, machine: { target: 'server-a' }, products: [{ name: 'web' }] }
const resources = { profiles: [profile], targets: [target], canBuild: true, canDeploy: false, canExecute: true }

test('service output preference respects named order, explicit overrides and missing matches', () => {
  const options = [{ value: 'product_web_id' }, { value: 'product_web2_id' }]
  assert.equal(preferredProduct(options, ['web2', 'web']), 'product_web2_id')
  assert.equal(preferredProduct(options, ['web2'], 'product_web_id'), 'product_web_id')
  assert.equal(preferredProduct(options, ['web2'], ''), '')
  assert.equal(preferredProduct(options.slice(0,1), ['web2']), '')
  assert.equal(preferredProduct(options.slice(0,1), []), 'product_web_id')
})

test('first release shares pins but isolates build, build-and-deploy and historical deployment', () => {
  const graph = firstRelease({ profile: 'compile@3', target: 'service@5', product: 'product_web_id', repository: true }, [], 1)
  const entries = graph.nodes.filter(n => n.type === 'engine.start')
  assert.deepEqual(entries.map(v => v.label), ['构建并部署', '仅构建', '部署已有产物'])
  assert.equal(new Set(graph.nodes.map(n => n.id)).size, graph.nodes.length)
  assert.deepEqual(entries.map(v => fromEntry(graph, v.id).map(n => n.type)), [
    ['engine.start', 'delivery.shell', 'delivery.deploy', 'engine.end'],
    ['engine.start', 'delivery.shell', 'engine.end'],
    ['engine.start', 'delivery.deploy', 'engine.end'],
  ])
  const selected = runtimeChoices(graph, true, true)
  for (const entry of selected.nodes.filter(n => n.type === 'engine.start')) {
    const available = fromEntry(selected, entry.id)
    const ids = new Set(available.map(n => n.id))
    const plan = projectPlan(resolvedDelivery(available, entry, []), resources)
    assert.ok(plan.every(row => row.issue === ''))
    for (const node of available) for (const input of node.inputs ?? []) {
      if (input.from) assert.ok(ids.has(input.from))
    }
  }
})

test('run preview resolves manual target and profile references and catches stale revisions', () => {
  const manual = runtimeChoices(chain, true, true)
  assert.equal(deliveryInput(manual.nodes, 'start', 'target'), 'target')
  assert.equal(deliveryInput(manual.nodes, 'start', 'profile'), 'profile')
  const values = [{ name: 'target', value: 'service@2' }, { name: 'profile', value: 'compile@1' }]
  const resolved = resolvedDelivery(manual.nodes, manual.nodes[0], values)
  assert.ok(projectPlan(resolved, resources).every(v => /修订/.test(v.issue)))
  assert.ok(projectPlan(chain.nodes, resources).every(v => !v.issue))
})

test('image rebuild links select one existing artifact without mixing detail pages', () => {
  const id = 'A'.repeat(26)
  const parse = extra => deliveryPanel(new URLSearchParams('panel=chains&artifact=' + id + extra))
  assert.equal(parse('&recipe=BUILD_IMAGE'), 'chains')
  assert.equal(parse(''), '')
  assert.equal(parse('&recipe=BUILD_IMAGE&deployment=' + id), '')
  assert.equal(parse('&recipe=BUILD_IMAGE&artifact=' + id), '')
  assert.equal(parse('&recipe=BUILD_IMAGE&recipe=BUILD_IMAGE'), '')
  assert.equal(deliveryPanel(new URLSearchParams({artifact: id})), 'artifacts')
})

test('run filters combine status, entry and version, export allows only evidence fields', () => {
  const run = { id: 'run', entry: 'Build', status: 'success', version: 2, actor: 'private', inputs: ['private'] }
  const history = [run, { ...run, version: 1 }, { ...run, status: 'failed' }]
  assert.deepEqual(matchingRuns(history, ' bUilD ', 'success', 2), [run])
  const json = runEvidence({ run, steps: [{ node: 'task', outputs: ['private'] }],
    attempts: [{ operation: 'operation-id', logs: ['private'] }] })
  assert.equal(json.attempts[0].operation, 'operation-id')
  assert.doesNotMatch(JSON.stringify(json), /private|inputs|outputs|logs|actor/)
  assert.match(stepReason('call_rejected', 1), /子流未启动/)
  assert.match(stepReason('retry_exit_75', 2), /第 2 次/)
})

test('resource review checks the effective inputs once per artifact and distinguishes runtime outputs', () => {
  const { nodes } = imageFromArtifact('project', { targetId: 'docker', revision: 2, platform: 'linux/amd64' })
  const [entry] = nodes
  entry.parameters[0].default = 'old'
  nodes.push({ id: 'fixed', type: 'delivery.deploy', inputs: [{ name: 'artifact', value: 'fresh' }] })
  assert.deepEqual(resourceSelections(nodes, entry, []).map(v => v.id), ['old', 'fresh'])
  const [item, extra] = resourceSelections(nodes, entry, [{ name: 'artifact', value: 'fresh' }])
  assert.equal(extra, undefined)
  assert.equal(item.executable, true)
  assert.deepEqual(item.platforms, ['linux/amd64'])
  assert.deepEqual(item.labels, ['可执行产物', 'image', 'fixed'])
  assert.deepEqual(resourceSelections(chain.nodes, chain.nodes[0], []), [])
})

test('project execution reviews only the selected entry and every reachable branch', () => {
  const both = append(chain, chain)
  const selected = fromEntry(both, 'start')
  assert.deepEqual(selected, chain.nodes)
  assert.equal(projectPlan(selected, resources).length, 2)
  const branched = { ...both, edges: [...both.edges, { from: 'start', to: both.nodes[5].id, when: 'false' }] }
  assert.equal(projectPlan(fromEntry(branched, 'start'), resources).length, 4)
})

test('build and deploy use a named output on the same or different servers', () => {
  const [build, deploy] = projectPlan(chain.nodes, resources)
  assert.equal(build.profile, profile)
  assert.equal(build.issue, '')
  assert.equal(deploy.target, target)
  assert.equal(deploy.issue, '')
  assert.equal(deploy.product, 'web')
  assert.equal(deploy.transfer, '跨机部署')
  assert.equal(projectPlan(chain.nodes, { ...resources, targets: [{ ...target, machine: profile.machine }] })[1].transfer, '同机部署')
})

test('a changed revision or missing project permission is never silently accepted', () => {
  const issue = extra => projectPlan(chain.nodes, { ...resources, ...extra }).map(v => v.issue)
  assert.match(issue({ profiles: [{ ...profile, revision: 4 }] })[0], /修订/)
  assert.match(issue({ targets: [{ ...target, revision: 6 }] })[1], /修订/)
  assert.match(issue({ profiles: [{ ...profile, products: [] }] })[1], /产物/)
  assert.match(issue({ canBuild: false })[0], /构建权限/)
  assert.match(issue({ canExecute: false, canDeploy: true })[1], /生产执行权限/)
  assert.match(issue({ targets: [{ ...target, stage: 'test' }] })[1], /测试部署权限/)
})

test('copying an entry or a project preset keeps activation and revisions isolated', () => {
  const original = addition()
  original.nodes[0].sources = ['MANUAL', 'CRON']
  const template = asTemplate(original)
  const copy = duplicateNode(original, original.nodes[0])
  assert.deepEqual(template.nodes[0].sources, [])
  assert.deepEqual(copy.draft.nodes.at(-1).sources, [])
  assert.deepEqual(original.nodes[0].sources, ['MANUAL', 'CRON'])
  assert.equal(copy.draft.nodes.length, original.nodes.length + 1)
  assert.notEqual(copy.id, original.nodes[0].id)
  assert.deepEqual(copy.draft.edges, original.edges)
})

test('a library selection follows complete paths, preserving pins and rejecting external inputs and private bindings', () => {
  const original = addition()
  original.nodes[0].sources = ['MANUAL']
  const draft = append(original, delay())
  const catalog = draft.nodes.map(({ type, version }) => ({ type, version }))
  const inspect = () => presetSelection(draft, ['start'], catalog)
  const { draft: path } = inspect()
  assert.deepEqual(path, asTemplate(original))
  assert.deepEqual(draft.nodes[0].sources, ['MANUAL'])
  assert.ok(presetSelection(draft, [], catalog).error)
  assert.ok(presetSelection(draft, ['start', 'start'], catalog).error)
  draft.edges.push({ from: 'delay', to: 'end' })
  assert.match(inspect().error, /共享/)
  draft.edges.pop()
  draft.nodes[1].inputs.push({ name: 'invalid', from: 'delay', port: 'x' })
  assert.match(inspect().error, /共享/)
  draft.nodes[1].inputs.pop()
  draft.nodes[0].environment = [{ kind: 'set' }]
  assert.match(inspect().error, /环境来源/)
  delete draft.nodes[0].environment
  draft.nodes[1].buildArgs = [{ name: 'a' }]
  assert.match(inspect().error, /构建参数/)
  delete draft.nodes[1].buildArgs
  draft.nodes[0].parameters[0].setting = { id: 'locked' }
  assert.match(inspect().error, /变量集合/)
  delete draft.nodes[0].parameters[0].setting
  catalog[1].inputs = [{ name: 'right', kind: 'credential' }]
  assert.match(inspect().error, /凭据/)
})

test('extract a continuous selection with typed inputs and named outputs intact', () => {
  const original = addition()
  const catalog = [{ type: 'engine.add', version: 1, outputs: [{ name: 'value', kind: 'number', required: true }] }]
  const { draft, error } = extract(original, ['plus'], catalog)
  assert.equal(error, '')
  assert.deepEqual(draft.nodes[0].parameters, original.nodes[0].parameters)
  assert.deepEqual(draft.nodes[0].sources, ['MANUAL', 'FLOW_CALL'])
  assert.equal(draft.nodes[1].inputs[0].from, draft.nodes[0].id)
  assert.equal(draft.nodes[2].outputs[0].kind, 'number')
  assert.equal(draft.nodes[2].inputs[0].from, 'plus')
  assert.equal(original.nodes[1].inputs[0].from, 'start')
  const split = append(delay(), delay())
  assert.match(extract(split, ['delay', split.nodes[4].id], []).error, /连续/)
  assert.match(extract(original, ['plus'], []).error, /无法解析/)
})

test('extracting deployment promotes the selected build product to a subflow input', () => {
  const catalog = [{ type: 'delivery.deploy', version: 1, outputs: [{ name: 'deployment', kind: 'text' }] }]
  const { draft } = extract(chain, ['deploy'], catalog)
  const input = draft.nodes[0].parameters[0]
  assert.equal(input.name, 'product_web_id')
  assert.equal(input.kind, 'artifact')
  assert.equal(draft.nodes[1].inputs[0].from, draft.nodes[0].id)
})

test('variable sets pin revisions only and cannot overwrite fixed or restricted inputs on a run', () => {
  const ports = [
    { name: 'PORT', kind: 'number', default: '80' },
    { name: 'DEBUG', kind: 'boolean', setting: { id: 'debug', version: 2 } },
    { name: 'BRANCH', kind: 'text', overrides: ['API'] },
  ]
  const settings = [
    { name: 'PORT', kind: 'number', value: '8080', id: 'port', version: 4 },
    { name: 'DEBUG', kind: 'boolean', value: 'true', id: 'debug', version: 3 },
    { name: 'BRANCH', kind: 'text', value: 'dev', id: 'branch', version: 1 },
    { name: 'REGION', kind: 'text', value: 'east', id: 'region', version: 1 },
    { name: 'PASSWORD', kind: 'text', value: 'bad', id: 'hidden', version: 1 },
  ]
  const pinned = pinVariables(ports, compatibleVariables(settings, ports, true))
  assert.equal(pinned.length, 4)
  assert.equal(pinned[0].default, undefined)
  assert.equal(pinned[1].setting.version, 3)
  assert.equal(pinned[2].overrides, undefined)
  assert.equal(JSON.stringify(pinned).includes('8080'), false)
  assert.deepEqual(runVariables([], compatibleVariables(settings, ports, false)), [{ name: 'PORT', value: '8080' }])
})

test('Dockerfile builds pin directory sources, context and target for downstream image steps', () => {
  const server = { projectId: 'project', targetId: 'server.direct', revision: 3, platform: 'linux/amd64' }
  const project = { id: server.projectId, docker: [server], profiles: [{ ...profile, products: [
    { name: 'web', kind: 'directory' }, { name: 'app', kind: 'file' },
  ] }] }
  const source = fragment({ recipe: 'BUILD_ONLY', profile: 'compile@3', product: 'product_web_id' })
  const draft = withImage(source, project.id, 'product_web_id', server, defaultDockerfile)
  const step = draft.nodes[2]
  assert.equal(step.type, 'containers.dockerfile')
  assert.deepEqual(step.inputs, dockerInputs(step.type, project, source.nodes[1]))
  assert.equal(step.inputs.find(i => i.name === 'artifact').port, 'product_web_id')
  assert.equal(draft.nodes.at(-1).inputs.at(-1).from, 'image')
  for (const type of ['deploy', 'push', 'export']) {
    const inputs = dockerInputs('containers.' + type, project, step)
    assert.equal(inputs.find(i => i.name === 'target').value, 'server.direct@3')
    assert.deepEqual(inputs.at(-1), { name: 'image', from: 'image', port: 'image' })
  }
  const historical = imageFromArtifact(project.id, server, { context: 'web', dockerfile: 'ci/Release' })
  const artifact = 'A'.repeat(26)
  const [selected] = resourceSelections(historical.nodes, historical.nodes[0], [{ name: 'artifact', value: artifact }])
  assert.equal(selected.id, artifact)
  assert.equal(selected.directory, true)
  assert.equal(selected.executable, false)
  assert.deepEqual(selected.platforms, ['linux/amd64'])
  assert.equal(imagePlan(historical.nodes, project)[0].issue, '')
  historical.nodes[1].inputs.find(i => i.name === 'dockerfile').value = '../escape'
  assert.match(imagePlan(historical.nodes, project)[0].issue, /相对路径/)
  for (const context of ['', 'a/..', '/root', 'app/.git', 'C:/Windows', 'x\\y', 'nested//dir']) {
    assert.equal(validBuildPaths({ ...defaultDockerfile, context }), false)
  }
})

test('executable artifacts feed Docker builds and never select a directory by accident', () => {
  const server = { projectId: 'project', targetId: 'server.direct', revision: 3, platform: 'linux/amd64' }
  const project = { id: server.projectId, docker: [server], profiles: [{ ...profile, products: [
    { name: 'web', kind: 'directory' }, { name: 'app', kind: 'file' },
  ] }] }
  const base = fragment({ recipe: 'BUILD_ONLY', profile: 'compile@3', product: 'product_app_id' })
  const image = withImage(base, project.id, 'product_app_id', server)
  const step = image.nodes[2]
  assert.equal(step.type, 'containers.build')
  assert.deepEqual(step.inputs, dockerInputs(step.type, project, base.nodes[1]))
  assert.equal(step.inputs.find(i => i.name === 'artifact').port, 'product_app_id')
  assert.equal(image.nodes.at(-1).inputs.at(-1).from, 'image')
  assert.equal(imagePlan(image.nodes, project)[0].issue, '')
  assert.match(imagePlan(image.nodes, { ...project, docker: [{ ...server, revision: 4 }] })[0].issue, /版本/)
  const destination = { ...server, targetId: 'other' }
  const multiple = { ...project, docker: [server, destination] }
  for (const type of ['deploy', 'push', 'export']) {
    const inputs = dockerInputs('containers.' + type, multiple, step)
    assert.equal(inputs.find(i => i.name === 'target').value, 'server.direct@3')
    assert.deepEqual(inputs.at(-1), { name: 'image', from: 'image', port: 'image' })
  }
  const offline = dockerInputs('containers.import', multiple, { type: 'containers.export', id: 'archive' })
  assert.equal(offline.some(v => v.name === 'target'), false)
  assert.equal(offline.at(-1).port, 'package')
  const remote = dockerInputs('containers.pull', multiple, { type: 'containers.push', id: 'publish' })
  assert.equal(remote.at(-1).port, 'manifest')
  const rebuilt = imageFromArtifact(project.id, server)
  assert.equal(rebuilt.nodes[0].parameters[0].kind, 'artifact')
  assert.equal(rebuilt.nodes[1].inputs.find(i => i.name === 'artifact').from, rebuilt.nodes[0].id)
  assert.equal(imagePlan(rebuilt.nodes, project)[0].host, server)
})

test('server group selection expands only matching project, environment, stage and service instances', () => {
  const a = { ...target, projectId: 'p', service: 'site', machine: { target: 'a', environment: 'prod' } }
  const b = { ...a, id: 'b', machine: { target: 'b', environment: 'prod' } }
  const group = { servers: true, members: [{ id: 'b' }, { id: 'c' }] }
  const all = [a, b, { ...b, service: 'api' }, { ...b, projectId: 'other' }, { ...b, stage: 'test' },
    { ...b, machine: { target: 'c', environment: 'other' } }, { ...b, machine: { target: 'd', environment: 'prod' } }]
  assert.deepEqual(candidates(a, all, group), [b])
  assert.deepEqual(candidates(a, all, { ...group, retired: true }), [])
  assert.deepEqual(candidates(a, all, { ...group, servers: false }), [])
})

test('batch plans keep the build before every wave, join before continuing and never export a branch-local receipt', () => {
  const hosts = Array.from({ length: 5 }, (_, i) => ({ ...target, name: 'service', id: 'host' + i }))
  const plan = batches(chain, hosts, 2)
  const deployments = plan.nodes.filter(n => n.type === 'delivery.deploy')
  assert.equal(plan.nodes.filter(n => n.type === 'engine.parallel').length, 2)
  assert.equal(plan.nodes.filter(n => n.type === 'engine.join').length, 2)
  assert.equal(plan.nodes.filter(n => n.type === 'delivery.shell').length, 1)
  assert.deepEqual(deployments.map(n => n.inputs.find(i => i.name === 'target').value), hosts.map(t => t.id + '@5'))
  assert.equal(deployments.every(n => n.inputs.find(i => i.name === 'artifact').from === 'build'), true)
  assert.deepEqual(plan.nodes.at(-1).outputs.map(p => p.name), ['build'])
  assert.deepEqual(plan.edges.filter(e => e.from === 'join1'), [{ from: 'join1', to: 'batch2' }])
  assert.deepEqual(plan.edges.filter(e => e.from === 'join2'), [{ from: 'join2', to: 'deploy5' }])
  assert.equal(batches(chain, hosts, 1).nodes.some(n => n.type === 'engine.parallel'), false)
  assert.equal(batches(chain, [target], 1), chain)
  const history = batches(fragment({ recipe: 'HISTORY_DEPLOY', target: 'old@3' }), hosts, 3)
  assert.ok(history.nodes.filter(n => n.type === 'delivery.deploy').every(n => n.inputs.find(i => i.name === 'artifact').from === 'start'))
})

test('a build can restore exactly one historical directory or accept an upstream directory', () => {
  const profile = 'archive@9'
  const draft = fragment({ recipe: 'BUILD_ONLY', profile, workspace: true, repository: true })
  const [entry, build] = draft.nodes
  assert.deepEqual(entry.parameters.map(p => [p.name, p.kind, p.required]), [['workspace', 'artifact', true]])
  assert.deepEqual(build.inputs.find(i => i.name === 'workspace'), { name: 'workspace', from: entry.id, port: 'workspace' })
  assert.ok(!build.inputs.some(i => i.name === 'repository'))
  entry.parameters[0].default = 'previous'
  const [saved] = resourceSelections(draft.nodes, entry, [])
  assert.equal(saved.directory, true)
  assert.equal(saved.id, 'previous')
  const [override] = resourceSelections(draft.nodes, entry, [{ name: 'workspace', value: 'different' }])
  assert.equal(override.id, 'different')
  assert.equal(override.directory, true)
  entry.parameters = []
  build.inputs[1] = { name: 'workspace', from: 'earlier', port: 'product_build_id' }
  assert.deepEqual(resourceSelections(draft.nodes, entry, []), [])
  build.inputs[1] = { name: 'workspace', value: 'pinned' }
  assert.equal(resourceSelections(draft.nodes, entry, [])[0].directory, true)
  const release = firstRelease({ profile, target: 'service@3', workspace: true }, [], 1)
  const starts = release.nodes.filter(n => n.type === 'engine.start')
  assert.deepEqual(starts.map(n => n.parameters[0].name), ['workspace', 'workspace', 'artifact'])
})
