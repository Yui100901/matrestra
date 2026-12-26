import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { commands } from './commerce.mjs'
import { api, assign, enable, member } from './live.mjs'
import { sensor, sensorSchema } from './sensor-fixture.mjs'

export async function root(admin, url, runtime) {
  const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
  await api(admin, url, 'login', { space: 'default', handle: 'root', password })
  await api(admin, url, 'me/password/skip', {})
  return password
}

export const optional = JSON.parse(readFileSync('assemblies/complete.json', 'utf8'))
  .map(m => m.id).filter(id => !['platform', 'iam'].includes(id))

// Each run gets its own temporary host. Bookmarks use real objects from
// this installation. Never copy session cookies or tokens into the URLs.
export async function fixtures(admin, url, runtime) {
  const password = await root(admin, url, runtime)
  await enable(admin, url, ...optional)
  const type = await api(admin, url, 'nodes/types/publish', {
    definition: { name: '路径复测', kind: 'device', schema: { ...sensorSchema,
      actions: [{ key: 'reset', risk: 'high', access: 'free', inputs: [], outputs: [] }] } },
  })
  const { node } = await sensor(admin, password, runtime, url, type, '门厅样本')
  const spec = { name: '复测组', members: [{ id: node.id, revision: node.revision, sceneRole: '测点' }] }
  const { token } = await api(admin, url, 'nodes/groups/review', { group: spec, proof: { password } })
  const group = await api(admin, url, 'nodes/groups/save', { group: spec, token })
  const serverType = await api(admin, url, 'nodes/types/publish', {
    definition: { name: '复测主机', kind: 'server', schema: { properties: [], actions: [], events: [] } },
  })
  const server = await api(admin, url, 'nodes/save', { change: {
    action: 'create', name: '导航主机', typeId: serverType.id, version: 1,
    endpoints: [{ label: '回环', host: '127.0.0.1', port: 1, transport: 'ssh', capabilities: [] }],
  } })
  const { endpoints: [endpoint] } = await api(admin, url, 'nodes/detail', { id: server.id })
  // A freeze deep link must name a pending high-risk snapshot requested
  // by someone other than the reviewer. No action is approved or executed.
  const reader = await admin.context().browser().newPage()
  const actor = await member(admin, reader, url, 'reader', '复测成员', 'default')
  await assign(admin, url, actor.id, '冻结申请', ['nodes.groups', 'nodes.read', 'nodes.manage'])
  await api(reader, url, 'nodes/groups/freeze', group)
  await reader.close()
  const [snapshot] = await api(admin, url, 'nodes/groups/snapshots', { id: group.id })
  const graph = await api(admin, url, 'engine/save', { name: '独立演练', draft: {
    nodes: [
      { id: 'start', type: 'engine.start', version: 1, sources: ['MANUAL'], x: 0, y: 0 },
      { id: 'end', type: 'engine.end', version: 1, sources: [], x: 200, y: 0 },
    ],
    edges: [{ from: 'start', to: 'end' }],
  } })
  const policy = { name: '独立监控', owner: '值班室', intervalSeconds: 30, failures: 2, enabled: false,
    addresses: [{ source: 'http', label: '本机', target: url + '/readyz', timeoutMs: 2000, expectedStatus: 200 }] }
  const review = await api(admin, url, 'services/review', { policy, proof: { password } })
  const service = await api(admin, url, 'services/apply', { policy, token: review.token })
  const otherProject = await api(admin, url, 'projects/apply', { change: { action: 'create', name: 'A 其他项目' } })
  const project = await api(admin, url, 'projects/apply', { change: { action: 'create', name: '复测项目' } })
  const product = await commands(admin, url, password)('products', { action: 'create', name: '复测产品' })
  const role = await api(admin, url, 'iam/roles', { name: '复测分组', permissions: ['nodes.read'] })
  const { objects } = await api(admin, url, 'me/capabilities')
  const { scope } = objects.find(o => o.id === node.id && o.actions.includes('nodes.read'))
  const grant = await api(admin, url, 'iam/groups', { name: '只读成员组', roleId: role.id,
    roleRevision: role.revision, memberIds: [actor.id], scopes: [scope] })
  return { node, server, endpoint, snapshot, graph, service, project, otherProject, product, actor, grant, scope }
}

// This list is deliberately independent of the production menu. A missing
// page, a renamed link or a wrong permission must fail the regression.
export function paths({ node, server, endpoint, snapshot, graph, service, project, product, actor, grant }) {
  const week = { day: '2026-06-21', zone: 'UTC' }
  const device = { node: node.id }
  const target = { project: project.id }
  const productLink = { product: product.id }
  const binding = 'iam.roles iam.bindings'
  const personal = new Set(['security', 'capabilities', 'references', 'notifications'])
  function entry(id, label, requires, endpoint, body, query = { bookmark: '入口/' + id }) {
    const path = '/console/' + id
    return { id, label, path, personal: personal.has(id), permissions: requires ? requires.split(' ') : [],
      endpoint, body, bookmark: path + '?' + new URLSearchParams(query) }
  }
  const legacy = [
    entry('home', '工作台', '', 'me'),
    entry('tasks', '任务中心', 'actions.read', 'actions/tasks', {}, { source: 'actions', state: 'pending' }),
    entry('calendar', '计划周历', 'services.read', 'services/week', week, { ...week, conflicts: 0, inactive: 0, page: 1 }),
    entry('catalog', '资源目录', 'catalog.read', 'catalog/search', {}),
    entry('nodes', '节点清单', 'nodes.read', 'nodes', undefined, device),
    entry('node-types', '节点类型', 'nodes.types', 'nodes/types', undefined, { kind: 'server' }),
    entry('node-groups', '节点分组', 'nodes.groups nodes.read', 'nodes/groups', undefined, { snapshot: snapshot.id }),
    entry('devices', '设备接入', 'identity.read', 'devices', undefined, device),
    entry('vault', '凭据管理', 'vault.manage', 'vault', undefined, { node: server.id, endpoint: endpoint.id }),
    entry('telemetry', '设备观测', 'telemetry.read', 'telemetry/nodes', undefined, { ...device, panel: 'history', field: 'temperature' }),
    entry('actions', '设备动作', 'actions.read', 'actions/nodes', undefined, device),
    entry('batches', '群组控制', 'batches.read', 'batches/list', {}, { view: 'history' }),
    entry('scenes', '场景与操作', 'scenes.read projects.read', 'scenes/catalog', { id: project.id }, target),
    entry('projects', '项目工作台', 'projects.read', 'projects/search', {}, target),
    entry('settings', '分层配置', 'projects.defaults', 'projects/settings', {}, target),
    entry('engine', '执行图', 'engine.read', 'engine', undefined, { graph: graph.id }),
    entry('services', '服务监控', 'services.read', 'services', undefined, { service: service.id }),
    entry('containers', '容器与应用迁移', 'containers.read projects.read delivery.read delivery.artifacts', 'containers', { projectId: project.id }, target),
    entry('delivery', '项目交付', 'delivery.read projects.read', 'delivery/overview',
      { projectId: project.id }, { ...target, panel: 'repos' }),
    // A former calendar target may already have been removed.
    entry('ops', '分批运维', 'ops.read', 'ops', undefined, { plan: 'retired-plan' }),
    entry('logs', '统一日志', 'logs.read', 'logs'),
    entry('ai', 'AI 助手', 'ai.use', 'ai/status', undefined, { section: 'reviews' }),
    entry('clients', '控制端应用', 'clients.read', 'clients/list', {}),
    entry('references', '我的引用', 'vault.use', 'vault/references'),
    entry('products', '产品与版本', 'products.read', 'products', undefined, productLink),
    entry('licenses', '商业许可', 'licenses.read', 'licenses/search', { productId: product.id, limit: 10 }, productLink),
    entry('members', '成员管理', 'iam.members', 'iam/members'),
    entry('roles', '角色管理', 'iam.roles', 'iam/authorization'),
    entry('grants', '授权记录', binding, 'iam/authorization', undefined, { member: actor.id }),
    entry('effective', '权限试算', binding + ' iam.members', 'iam/effective-permissions/preview',
      { memberId: actor.id }, { member: actor.id }),
    entry('audit', '空间审计', 'platform.audit', 'iam/audit/search', {}, { target: node.id }),
    entry('spaces', '空间管理', 'platform.spaces', 'spaces', { slug: 'default', name: '复测重名' }),
    entry('modules', '模块管理', 'platform.modules', 'modules', undefined, { module: 'delivery', check: 'git_sources' }),
    entry('security', '个人安全', '', 'me/sessions'),
    entry('capabilities', '我的权限', '', 'me/capabilities'),
  ]
  assert.equal(legacy.length, 35)
  const all = [...legacy,
    entry('ssh', 'SSH 主机连接', 'ssh.read nodes.read', 'ssh/detail', { id: server.id }),
    entry('grant-groups', '授权组', binding, 'iam/authorization', undefined, { group: grant.id }),
    entry('delegation', '委派上限', binding + ' iam.delegation', 'iam/authorization'),
    entry('inbox', '通知与告警', 'notices.read', 'notices/list', { all: true }),
    entry('notifications', '邮件通知', 'notifications.receive', 'notifications/email'),
    entry('device-overview', '设备总览', 'identity.read', 'devices/overview', {}),
  ]
  assert.equal(new Set(all.map(p => p.id)).size, 41)
  return all
}
