import { projectRoute } from '../../patterns/projectRoute.ts'
import type { ResourceHit } from '../../api/generated'
import type { Destination } from '../../patterns/Navigation'

type Source = { label: string; page: string; field: string; parent?: string; catalog?: boolean }
const sources: Record<string, Source> = {
  node: { label: '节点', page: 'nodes', field: 'node', catalog: true },
  server: { label: '服务器', page: 'servers', field: 'server', catalog: true },
  group: { label: '节点分组', page: 'node-groups', field: 'group' },
  device: { label: '设备', page: 'devices', field: 'node' },
  project: { label: '项目', page: 'projects', field: 'project' },
  environment: { label: '环境', page: 'projects', field: 'environment', parent: 'project' },
  service: { label: '服务', page: 'services', field: 'service', catalog: true },
  resource: { label: '目录资源', page: 'catalog', field: 'resource' },
  repository: { label: '代码仓库', page: 'delivery', field: 'repository', parent: 'project' },
  build: { label: '构建记录', page: 'delivery', field: 'build', parent: 'project' },
  artifact: { label: '构建产物', page: 'delivery', field: 'artifact', parent: 'project' },
  image: { label: 'Docker 镜像', page: 'images', field: 'image', parent: 'project' },
  container: { label: '容器操作', page: 'containers', field: 'operation', parent: 'project' },
  graph: { label: '执行图', page: 'engine', field: 'graph' },
  scene: { label: '场景', page: 'scenes', field: 'scene', parent: 'project' },
  plan: { label: '运维计划', page: 'ops', field: 'plan' },
  client: { label: '控制端应用', page: 'clients', field: 'app' },
  product: { label: '产品', page: 'products', field: 'product' },
  version: { label: '产品版本', page: 'products', field: 'version', parent: 'product' },
  license: { label: '许可', page: 'licenses', field: 'license', parent: 'product' },
}

export function searchKinds(links: Destination[]) {
  const pages = new Set(links.map(link => link.id))
  return Object.entries(sources)
    .filter(([, source]) => pages.has(source.page) || source.catalog && pages.has('catalog'))
    .map(([id, source]) => ({ id, label: source.label }))
}

// Only route to a locally installed and currently visible destination. Search
// never supplies paths. Parent and child IDs remain distinct, even when the
// display name (e.g. a repository alias) is reused in multiple projects.
export function resourceTarget(hit: ResourceHit, links: Destination[]) {
  if (!Object.hasOwn(sources, hit.kind) || !hit.id) return
  const source = sources[hit.kind]!
  const { page, field, parent } = hit.catalog ? sources.resource! : source
  const link = links.find(item => item.id === page)
  if (!link || (parent || page === 'devices') && !hit.parentId) return
  const query = new URLSearchParams()
  if (parent) query.set(parent, hit.parentId!)
  if (field === 'environment') query.set('tab', 'environments')
  if (hit.kind === 'image') {
    if (hit.catalog || !hit.parentId || hit.targetId && !/^[A-Za-z0-9_.:-]{1,128}$/.test(hit.targetId)) return
    if (hit.targetId) query.set('target', hit.targetId)
    if (hit.status === 'registry' && /^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$/.test(hit.id)) {
      query.set('view', hit.targetId ? 'registry' : 'project-registry')
      query.set('tag', hit.id)
    } else if (hit.status === 'inventoried' && hit.targetId && /^sha256:[0-9a-f]{64}$/.test(hit.id)) {
      query.set('image', hit.id)
    } else return
  } else query.set(field, page === 'devices' ? hit.parentId! : hit.id)
  return { href: projectRoute(link.href + '?' + query), label: source.label, icon: link.icon }
}

const states: Record<string, string> = {
  inventoried: '近期盘点', registry: '仓库标签',
  active: '有效', enabled: '已启用', disabled: '已停用', draft: '草稿', published: '已发布',
  scheduled: '待发布', expired: '已过期', revoked: '已撤销', suspended: '已暂停', paused: '已暂停',
  pending: '待处理', issued: '已发放', bound: '已绑定', released: '已发布', available: '可用',
  running: '运行中', succeeded: '成功', failed: '失败', cancelled: '已取消', queued: '排队中',
}

export function statusLabel(text?: string) {
  return text && Object.hasOwn(states, text) ? states[text] : text
}
