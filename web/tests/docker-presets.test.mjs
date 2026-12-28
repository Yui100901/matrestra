import { recordImage, versionSource } from '../src/features/engine/imageProducts.ts'
import { test } from 'node:test'
import assert from 'node:assert/strict'
import * as reader from 'yaml'
import { composeExample, composeLimit, composePlan, imageToken } from '../src/features/engine/composePlan.ts'
import { browseProblem, composeSources } from '../src/features/engine/composeRepository.ts'
import { defaultDockerfile, imageFromArtifact, imagePlan, withImage } from '../src/features/engine/dockerSteps.ts'
import { dockerEntry, dockerPreset, imagesFor, settings } from '../src/features/engine/dockerPresets.ts'
import { fragment } from '../src/features/delivery/templates.ts'

const project = 'projectA'
const host = { projectId: project, name: '测试服务器', targetId: 'server.direct', revision: 3, stage: 'test',
  platform: 'linux/arm64', registry: 'registry.test/ops/demo', registryVersion: 2 }
const image = 'sha256:' + 'a'.repeat(64)
const manifest = 'sha256:' + 'b'.repeat(64)
const remote = host.registry + '@' + manifest
const artifact = 'A'.repeat(26)
const catalog = ['build', 'pull', 'deploy', 'push'].map(kind => ({ type: 'containers.' + kind, version: 1 }))
const preset = (form = {}, change = {}) => dockerPreset({ project, draft: dockerEntry(), index: 0, host, catalog, expose: true, reader,
  form: { ...settings(), digest: image, name: 'sample', ...form }, ...change })
const input = (node, name) => node.inputs.find(i => i.name === name)
const at = (draft, id) => draft.nodes.find(n => n.id === id)
const ordered = draft => {
  const nodes = []
  for (let id = 'start'; id; id = draft.edges.find(e => e.from === id)?.to) {
    assert.ok(nodes.length < draft.nodes.length)
    nodes.push(at(draft, id))
  }
  assert.equal(nodes.length, draft.nodes.length)
  return nodes
}

test('Compose receives exactly one safe document and never silently drops service settings', () => {
  const parse = content => composePlan(content, host, reader)
  assert.deepEqual(parse(composeExample).services, [{ key: 'api', name: 'demo-api-1', image: imageToken, after: [] }])
  for (const field of [
    'privileged: true', 'build: .', 'network_mode: host', 'volumes: [/tmp:/a]', 'command: whoami', 'ports: [8080]',
    'entrypoint: sh', 'restart: always', 'env_file: .env', 'environment: [KEY]', 'cap_add: [ALL]', 'read_only: false',
    'platform: linux/amd64', 'cap_drop: []', 'security_opt: [seccomp:unconfined]', 'extends: other', 'depends_on: [api]',
    'container_name: app;rm', 'container_name: ' + 'a'.repeat(64), 'image: evil',
  ]) assert.ok(parse(composeExample + '\n    ' + field).error, field)
  for (const text of [
    '', '---\n---', 'services: {}', composeExample + '\n---\n' + composeExample, composeExample + '\ninclude: other.yml',
    composeExample + '\nservices: []', '[已脱敏]\n' + composeExample, ' '.repeat(composeLimit) + composeExample,
    'services: { api: &one { image: "$IMAGE" }, db: *one }', 'services: { api: {image: !read /file} }',
    'services:\n  api: {image: "$IMAGE"}\n  api: {image: "$IMAGE"}',
    'services: { api: { image: "$IMAGE", depends_on: [db] }, db: {image: "$IMAGE", depends_on: [api]} }',
    'services: { api: { image: "$IMAGE", container_name: db }, db: {image: "$IMAGE"} }',
  ]) assert.ok(parse(text).error, text.slice(0, 40))
  for (const ref of ['demo:latest', 'other/repo@' + manifest, 'registry.test/ops/demo:tag', '$TOKEN', '$IMAGE:latest',
    '$' + '{IMAGE:-busybox}', '$(whoami)', image + '1', '$' + '{IMAGE:?$(id)}']) {
    assert.ok(parse(composeExample.replace(imageToken, () => ref)).error, ref)
  }
})

test('Compose orders services, pulls a shared pinned image once and keeps full controls on every node', () => {
  const content = [
    'version: "3.9"', 'name: production-name-only', 'services:',
    '  web:', '    image: $VEYOPS_IMAGE', '    depends_on:', '      db: {condition: service_healthy}',
    '  db:', '    image: ' + remote, '    container_name: isolated-db',
    '  queue:', '    image: ' + remote, '    depends_on: [web]', '    platform: linux/arm64',
    '    cap_drop: [ALL]', '    security_opt: [no-new-privileges:true]', '    restart: "no"',
  ].join('\n')
  const result = preset({ action: 'compose', source: 'artifact', artifact, manifest: { content, source: 'file' } })
  assert.equal(result.error, undefined)
  const nodes = ordered(result.draft)
  assert.deepEqual(nodes.map(n => n.type), ['engine.start', 'containers.build', 'containers.pull', 'containers.deploy',
    'containers.deploy', 'containers.deploy', 'engine.end'])
  assert.equal(input(nodes[1], 'artifact').value, artifact)
  assert.equal(input(nodes[2], 'manifest').value, manifest)
  assert.deepEqual(nodes.slice(3, 6).map(n => input(n, 'image').from), [nodes[2].id, nodes[1].id, nodes[2].id])
  assert.deepEqual(nodes.slice(3, 6).map(n => input(n, 'name').value), ['isolated-db', 'production-name-only-web-1', 'production-name-only-queue-1'])
  assert.deepEqual(nodes.at(-1).outputs.map(v => v.name), ['container1', 'container2', 'container3'])
  for (const n of nodes.slice(1, -1)) {
    assert.equal(input(n, 'project').value, project)
    assert.equal(input(n, 'target').value, 'server.direct@3')
    assert.equal(input(n, 'platform').value, host.platform)
  }
  assert.ok(imagePlan(nodes, { id: project, docker: [{ ...host, revision: 4 }] }).every(v => v.issue))
  assert.ok(!JSON.stringify(nodes).includes('services:'))
})

test('a Veyops image group requires each binding independently without substituting any environment', () => {
  const content = ['services:', '  auth:', '    image: $VEYOPS_IMAGE_AUTH', '  queue:',
    '    image: $' + '{VEYOPS_IMAGE_QUEUE:?required}'].join('\n')
  const form = { action: 'compose', manifest: { content, source: '' }, group: { $VEYOPS_IMAGE_AUTH: image } }
  assert.match(preset(form).error, /QUEUE/)
  form.group.$VEYOPS_IMAGE_QUEUE = remote
  const graph = ordered(preset(form).draft)
  assert.equal(input(graph[1], 'image').value, image)
  assert.equal(input(graph[2], 'manifest').value, manifest)
  assert.equal(input(graph[3], 'image').from, graph[2].id)
  assert.ok(preset(form, { host: { ...host, registry: 'other/registry' } }).error)
  assert.equal(JSON.stringify(graph).includes('VEYOPS_IMAGE'), false)
})

test('new chains export the built image and the deploy or push result, preserving upstream artifact ports', () => {
  const base = fragment({ recipe: 'BUILD_ONLY', profile: 'profile@2', product: 'product_tool_id', repository: true })
  const built = withImage(base, project, 'product_tool_id', host)
  const history = imageFromArtifact(project, host)
  for (const draft of [built, history]) {
    const original = JSON.stringify(draft)
    const insert = form => preset({ source: 'previous', ...form }, { draft, index: draft.edges.length - 1 })
    const nodes = ordered(insert({}).draft)
    assert.equal(input(nodes.at(-2), 'image').from, 'image')
    assert.equal(input(nodes.at(-1), 'image').from, 'image')
    assert.equal(input(nodes.at(-1), 'container').from, nodes.at(-2).id)
    assert.equal(input(nodes.at(-3), 'artifact').port, draft === built ? 'product_tool_id' : 'artifact')
    assert.ok(insert({ action: 'compose', manifest: { content: composeExample.replace(imageToken, image), source: '' } }).error)
    const pushed = ordered(insert({ action: 'push', tag: 'stable_1' }).draft)
    assert.equal(input(pushed.at(-2), 'tag').value, 'stable_1')
    assert.equal(input(pushed.at(-1), 'manifest').from, pushed.at(-2).id)
    assert.equal(JSON.stringify(draft), original)
  }
})

test('edge insertion retains branch conditions, unrelated links and output contracts', () => {
  const draft = dockerEntry()
  draft.edges = [{ from: 'start', to: 'end', when: 'ok' }, { from: 'start', to: 'docker1', when: 'default' }]
  draft.nodes.push({ id: 'docker1', type: 'engine.wait', version: 1, sources: [] })
  const original = JSON.stringify(draft)
  const { draft: next, first } = preset({ source: 'pull', digest: manifest }, { draft, expose: false })
  assert.equal(first, 'docker2')
  assert.ok(next.edges.some(e => e.when === 'ok' && e.to === first))
  assert.ok(next.edges.some(e => e.when === 'default' && e.to === 'docker1'))
  assert.equal(at(next, 'end').inputs, undefined)
  assert.equal(input(at(next, 'docker3'), 'image').from, first)
  assert.equal(JSON.stringify(draft), original)
})

test('an optional Dockerfile step must be installed and pinned to the same host before reusing its output', () => {
  const draft = imageFromArtifact(project, host, defaultDockerfile)
  const built = at(draft, 'image')
  assert.equal(built.type, 'containers.dockerfile')
  const insert = types => preset({ source: 'previous' }, { index: 1, draft, catalog: types })
  assert.equal(insert(catalog).draft, undefined)
  const types = [...catalog, { type: built.type, version: 1 }]
  assert.equal(input(ordered(insert(types).draft).at(-2), 'image').from, built.id)
  input(built, 'platform').value = 'linux/amd64'
  assert.equal(insert(types).draft, undefined)
})

test('workspace, directory output and Dockerfile context stay pinned across Compose or push expansion', () => {
  const product = 'product_bundle_id'
  const base = fragment({ recipe: 'BUILD_ONLY', profile: 'prepare@2', product, workspace: true })
  const draft = withImage(base, project, product, host, { context: 'release', dockerfile: 'ci/Custom' })
  const types = [...catalog, { type: 'containers.dockerfile', version: 1 }]
  const insert = form => preset({ source: 'previous', ...form }, { index: draft.edges.length - 1, draft, catalog: types })
  for (const form of [{ action: 'push', tag: 'build-123' }, { action: 'compose' }]) {
    const result = insert(form)
    assert.equal(result.error, undefined)
    const [start, shell, build, downstream, end] = ordered(result.draft)
    assert.deepEqual(start.parameters.map(p => p.name), ['workspace'])
    assert.equal(input(shell, 'workspace').port, 'workspace')
    assert.equal(input(shell, 'repository'), undefined)
    assert.equal(input(build, 'artifact').from, shell.id)
    assert.equal(input(build, 'artifact').port, product)
    assert.equal(input(build, 'context').value, 'release')
    assert.equal(input(build, 'dockerfile').value, 'ci/Custom')
    assert.equal(input(downstream, 'target').value, input(build, 'target').value)
    assert.equal(input(downstream, 'image').from, build.id)
    assert.equal(input(end, 'image').from, build.id)
    assert.equal(input(end, form.action === 'push' ? 'manifest' : 'container').from, downstream.id)
  }
})

test('no host, stale revision, missing step, invalid name, production, anonymous push and cross-project input fail closed', () => {
  const bad = (...args) => assert.equal(preset(...args).draft, undefined)
  for (const change of [{ stage: 'production' }, { disabledImages: true }, { projectId: 'other' }, { revision: 0 }, { targetId: '' }, { platform: 'darwin/amd64' }])
    bad({}, { host: { ...host, ...change } })
  bad({}, { host: undefined })
  bad({}, { index: -1 })
  bad({}, { catalog: [] })
  bad({ source: 'pull' }, { host: { ...host, registry: '' } })
  bad({ source: 'previous' })
  bad({ source: 'previous' }, { index: 1, draft: imageFromArtifact(project, { ...host, revision: 2 }) })
  bad({ source: 'artifact', artifact: 'wrong' })
  bad({ action: 'push', tag: 'latest' }, { host: { ...host, registryVersion: 0 } })
  bad({ action: 'push', tag: 'a;$(id)' })
  bad({ name: 'old name' })
  bad({ digest: 'latest' })
  bad({ action: 'compose', manifest: { content: composeExample, projectId: 'elsewhere' } })
  const draft = dockerEntry()
  for (let i = 0; i < 254; i++) draft.nodes.push({ id: 'item' + i })
  bad({}, { draft })
})

test('repository selection stays on this exact project, revision, root pin, origin and commit', () => {
  const item = { alias: 'main', origin: 'git-repository', directory: 'source', ref: 'default' }
  const page = { canCheckout: true, canManage: true, set: { projectId: project, revision: 1, items: [item] } }
  const pin = { ...item, kind: 'branch', commit: 'a'.repeat(40) }
  const lock = { projectId: project, revision: 1, id: artifact, createdAt: 0, pins: [pin, { ...pin, directory: 'source/dep' }] }
  const options = composeSources(project, page, [lock])
  const full = 'a'.repeat(64)
  assert.equal(composeSources(project, page, [{ ...lock, pins: [{ ...pin, commit: full }] }])[0].query.commit, full)
  assert.equal(composeSources(project, page, [{ ...lock, pins: [{ ...pin, commit: '0'.repeat(40) }] }]).length, 0)
  assert.equal(options.length, 1)
  assert.deepEqual(options[0].query, { projectId: project, revision: 1, action: 'tree', alias: item.alias,
    commit: pin.commit, kind: 'sha', ref: pin.commit })
  assert.ok(options[0].description.includes(pin.commit))
  const regular = composeSources(project, { ...page, canManage: false }, [lock])[0].query
  assert.equal(regular.kind, undefined)
  assert.equal(regular.commit, pin.commit)
  for (const change of [{ projectId: 'other' }, { revision: 2 }, { pins: [{ ...pin, origin: 'other' }] }])
    assert.deepEqual(composeSources(project, page, [{ ...lock, ...change }]), [])
  assert.deepEqual(composeSources(project, { ...page, canCheckout: false }, [lock]), [])
  assert.deepEqual(composeSources('other', page, [lock]), [])
  const file = { ...regular, action: 'file', path: 'compose.yml' }
  const data = { commit: pin.commit, content: composeExample }
  assert.equal(browseProblem(data, file), '')
  for (const change of [{ commit: 'b'.repeat(40) }, { failure: 'changed' }, { binary: true }, { truncated: true },
    { content: '' }, { content: '[已脱敏]' }, { content: 'x'.repeat(composeLimit + 1) }])
    assert.ok(browseProblem({ ...data, ...change }, file))
})

test('on-demand inventory rejects stale engines and emits only matching immutable image IDs', () => {
  const inventory = { host, images: [
    { id: image, tags: ['repo:moveable'], platform: host.platform },
    { id: manifest, tags: [], platform: 'linux/amd64' }, { id: 'latest', tags: [], platform: host.platform },
  ] }
  assert.deepEqual(imagesFor(host, inventory), [{ label: 'repo:moveable · ' + image, value: image }])
  for (const change of [{ stage: 'production' }, { targetId: 'other' }, { fingerprint: 'new' }, { engine: 'other' },
    { projectId: 'other' }, { revision: 4 }, { policyRevision: 2 }, { credentialVersion: 3 }, { disabledImages: true }])
    assert.equal(imagesFor(host, { ...inventory, host: { ...host, ...change } }), undefined)
})

const stackYAML = [
  'name: shop',
  'services:',
  '  api:',
  '    image: ' + imageToken,
  '    ports: ["8000:80", "0.0.0.0:10053:53/udp"]',
  '    depends_on:',
  '      db: { condition: service_healthy }',
  '    environment:',
  '      THE_KEY: $' + '{DB_KEY}',
  '  db:',
  '    image: ' + image,
  '    read_only: true',
  '    volumes: ["records:/data"]',
  '    environment: ["FROM_SET", "COPY=$' + '{PROJECT}"]',
  'volumes:',
  '  records: {}',
].join('\n')
const stackHost = { ...host, targetId: 'project-service-id' }
const stackCatalog = [...catalog, { type: 'containers.compose', version: 1 }]
const stack = (extra, selected = stackHost, content = stackYAML) => preset({
  action: 'compose', managed: true, manifest: { content, source: '' }, ...extra,
}, { host: selected, catalog: stackCatalog })

test('managed Compose pins service order, explicit host ports, volume access and variable names only', () => {
  const state = stack()
  assert.match(state.error, /固定发布清单/)
  const [db, service] = state.definition.services
  assert.equal(state.definition.projectId, project)
  assert.equal(db.name, 'db')
  assert.equal(db.readOnly, true)
  assert.deepEqual(db.volumes, ['records:/data:rw'])
  assert.deepEqual(db.environment, [{ name: 'FROM_SET', variable: 'FROM_SET' }, { name: 'COPY', variable: 'PROJECT' }])
  assert.equal(service.name, 'api')
  assert.deepEqual(service.environment, [{ name: 'THE_KEY', variable: 'DB_KEY' }])
  assert.deepEqual(service.ports, ['127.0.0.1:8000:80/tcp', '0.0.0.0:10053:53/udp'])
  assert.deepEqual(service.depends, [{ name: 'db', healthy: true }])
  const frozen = { id: manifest, key: state.key }
  const d = stack({ frozen, digest: manifest }).draft
  const [, release, end] = ordered(d)
  assert.equal(release.type, 'containers.compose')
  assert.equal(input(release, 'image1').value, image)
  assert.equal(input(release, 'image2').value, manifest)
  assert.equal(input(release, 'definition').value, manifest)
  assert.equal(input(end, 'release').from, release.id)
  assert.doesNotMatch(JSON.stringify(d), /THE_KEY|records|DB_KEY|8000:80/)
  assert.ok(stack({ frozen }, { ...stackHost, revision: 4 }).error)
  assert.ok(stack({ frozen }, stackHost, stackYAML.replace('shop', 'other')).error)
  assert.ok(stack({ frozen }, host).error)
  assert.ok(stack({ frozen }, { ...stackHost, disabledControl: true }).error)
  assert.ok(imagePlan(d.nodes, { id: project, docker: [stackHost] })[0].issue)
  assert.equal(imagePlan(d.nodes, { id: project, docker: [], stackTargets: [stackHost] })[0].issue, '')
})

test('managed Compose prevents mutable input, host binds, overbroad networking and plaintext variables', () => {
  for (const [old, change] of [
    ['name: shop', ''], ['records:/data', '/tmp:/data'], ['records:/data', 'records:/proc'],
    ['records: {}', 'records: { external: true }'], ['records: {}', 'unused: {}'],
    ['8000:80', '0.0.0.0:65536:80'], ['8000:80', '10.0.0.1:80:80'],
    ['8000:80', '10053:8000/udp'], ['    ports:', '    network_mode: none\n    ports:'],
    ['read_only: true', 'network_mode: host'], ['read_only: true', 'privileged: true'],
    ['$' + '{DB_KEY}', 'sample-private-value'], ['COPY=$' + '{PROJECT}', 'COPY=sample-private-value'],
    ['COPY=$' + '{PROJECT}', 'FROM_SET'], ['service_healthy', 'unknown'],
  ]) {
    const value = stack({}, stackHost, stackYAML.replace(old, change))
    assert.ok(value.error && !value.definition && !value.draft, change)
    assert.doesNotMatch(value.error, /sample-private-value/)
  }
})

test('production stacks require selected local images while test stacks can consume a single pull', () => {
  const prod = { ...stackHost, stage: 'production' }
  const frozen = { id: manifest, key: stack({}, prod).key }
  assert.ok(stack({ frozen }, prod).draft)
  assert.ok(stack({ frozen, source: 'pull' }, prod).error)
  assert.ok(stack({ frozen }, prod, stackYAML.replace(image, remote)).error)
  const pulled = ordered(stack({ frozen: { id: manifest, key: stack().key }, source: 'pull' }).draft)
  assert.equal(pulled[1].type, 'containers.pull')
  assert.equal(input(pulled[2], 'image2').from, pulled[1].id)
})

test('project image registration keeps direct build and push evidence on the same host', () => {
  const draft = imageFromArtifact(project, host)
  const change = { draft, index: 1 }
  const pushed = preset({ action: 'push', source: 'previous', tag: 'rev1' }, change).draft
  const recorded = recordImage(pushed, project, host, 'shop@12')
  const [start, build, push, registration, end] = ordered(recorded)
  assert.equal(registration.type, 'containers.record')
  assert.equal(input(registration, 'product').value, 'shop@12')
  assert.equal(input(registration, 'image').from, build.id)
  assert.equal(input(registration, 'manifest').from, push.id)
  assert.equal(start.type, 'engine.start')
  assert.equal(end.type, 'engine.end')
  assert.ok(imagePlan(recorded.nodes, { id: project, docker: [host] }).every(n => !n.issue))
  assert.equal(recordImage(pushed, project, { ...host, revision: 4 }, 'shop@12'), undefined)
  assert.equal(recordImage(pushed, project, host, 'bad@00'), undefined)
  assert.equal(pushed.nodes.length, 4)
  const stack = recordImage(imageFromArtifact(project, host, { context: '.', dockerfile: 'Dockerfile' }), project, host, 'shop@1')
  assert.equal(ordered(stack)[2].type, 'containers.record')
  assert.equal(input(ordered(stack)[2], 'manifest'), undefined)
})

test('version reuse compares platform, engine identity, registry repository and project', () => {
  const local = { ...host, engine: 'one', fingerprint: 'pin' }
  const version = { host: local, image, manifest, registration: { pushedBy: 'push' } }
  const other = { ...local, engine: 'two', fingerprint: 'other' }
  assert.deepEqual(versionSource(version, local), { source: 'local', digest: image })
  assert.deepEqual(versionSource(version, other), { source: 'pull', digest: manifest })
  assert.equal(versionSource(version, other, false), undefined)
  assert.equal(versionSource(version, { ...other, stage: 'production' }), undefined)
  assert.equal(versionSource(version, { ...other, registry: other.registry + '2' }), undefined)
  assert.equal(versionSource(version, { ...local, projectId: 'test' }), undefined)
  assert.equal(versionSource(version, { ...local, platform: 'linux/amd64' }), undefined)
  assert.equal(versionSource({ ...version, registration: {} }, other), undefined)
})
