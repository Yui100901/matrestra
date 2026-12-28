import type { ComposeManifest, ContainerHost, ContainerInventory, GraphDraft, GraphInput, GraphNode, StepSpec } from '../../api/generated'
import { arrange, freeId, nodeOf } from './model.ts'
import { dockerBinding, hostPin } from './dockerSteps.ts'
import { composeExample, composePlan, imageToken, pinnedImage, validContainer, validDigest, type Reader } from './composePlan.ts'

export const actions = { deploy: '部署测试容器', push: '推送到私库', compose: 'Docker Compose' }
export type DockerAction = keyof typeof actions
export type Manifest = { content: string; source: string; projectId?: string }
export type Settings = {
  action: DockerAction
  source: 'previous' | 'local' | 'pull' | 'artifact'
  name: string
  tag: string
  digest: string
  artifact?: string
  manifest: Manifest
  managed?: boolean
  frozen?: { key: string; id: string }
  group?: Record<string, string>
}
export const settings = (source: Settings['source'] = 'local'): Settings => ({
  action: 'deploy', source, name: '', tag: '', digest: '', manifest: { content: composeExample, source: '' },
})
export function availableHost(project: string, h: ContainerHost, managed = false) {
  const stage = managed ? !h.disabledControl && !h.targetId.startsWith('server.') &&
    (h.stage === 'test' || h.stage === 'production') : h.stage === 'test'
  return !!project && h.projectId === project && stage && !h.disabledImages && !!h.targetId && !/[@\s]/.test(h.targetId) &&
    Number.isSafeInteger(h.revision) && h.revision > 0 &&
    (h.platform === 'linux/amd64' || h.platform === 'linux/arm64')
}

export function imagesFor(host: ContainerHost, value: ContainerInventory, managed = false) {
  const found = value.host
  if (!availableHost(host.projectId, found, managed) || host.stage !== found.stage || hostPin(found) !== hostPin(host) || host.platform !== found.platform ||
    host.engine !== found.engine || host.fingerprint !== found.fingerprint || host.policyRevision !== found.policyRevision ||
    host.credentialVersion !== found.credentialVersion) return undefined
  return value.images.filter(v => v.platform === host.platform && validDigest(v.id)).map(v => ({
    label: [...v.tags, v.id].join(' · '), value: v.id,
  }))
}

export function dockerEntry(): GraphDraft {
  return { nodes: [nodeOf('start', 'engine.start', 0, 0), nodeOf('end', 'engine.end', 245, 0)],
    edges: [{ from: 'start', to: 'end' }] }
}

export function imageStep(left: GraphNode | undefined, project: string, host?: ContainerHost) {
  const input = (key: string) => left?.inputs?.find(v => v.name === key)?.value
  return !!host && !!left && left.version === 1 &&
    ['containers.build', 'containers.dockerfile', 'containers.pull', 'containers.import'].includes(left.type) &&
    input('project') === project && input('platform') === host.platform && input('target') === hostPin(host)
}

type Options = {
  draft: GraphDraft; index: number; project: string; host?: ContainerHost; catalog: StepSpec[]
  form: Settings; expose?: boolean; reader?: Reader
}
type Result = { definition?: ComposeManifest; key?: string; draft?: GraphDraft; first?: string; error?: string; variables: string[]; needImage: boolean; services: ReturnType<typeof composePlan>['services'] }

// Splice a serial, fail-closed sequence into exactly one edge. This preserves
// branch selectors and all pre-existing ports. Only new project drafts opt in
// to publishing the extra outputs on their own end node.
export function dockerPreset({ draft, index, project, host, catalog, form, expose, reader }: Options): Result {
  const { action, source, name, digest, manifest, tag } = form
  const compose = action === 'compose'
  const managed = compose && !!form.managed
  const { services, definition: spec, error } = compose ? composePlan(manifest.content, host, reader, managed) :
    { services: [{ name, key: name, image: imageToken, after: [] as string[] }], error: '' }
  const needImage = services.some(v => v.image === imageToken)
  const variables = [...new Set(services.map(s => s.image).filter(v => v.startsWith('$VEYOPS_IMAGE_')))]
  const result: Result = { needImage, variables, services: compose ? services : [] }
  const fail = (error: string) => ({ ...result, error })
  if (!host || !availableHost(project, host, managed)) return fail(managed ? '请选择已授权镜像和容器控制的项目服务。' : '请选择当前项目中可执行镜像操作的测试服务器。')
  if (compose && manifest.projectId && manifest.projectId !== project) return fail('仓库清单必须来自当前项目。')
  if (error) return fail(error)
  if (managed && !catalog.some(s => s.type === 'containers.compose' && s.version === 1)) return fail('托管发布步骤尚未安装。')
  if (managed && spec) {
    result.definition = { projectId: project, ...spec }
    result.key = JSON.stringify([hostPin(host), host.policyRevision, host.platform, host.engine, host.fingerprint, host.stage, result.definition])
  }
  if (host.stage === 'production' && needImage && source !== 'local') return fail('生产发布请选择目标机上已有的镜像。')
  for (const key of variables) if (!pinnedImage(form.group?.[key] ?? '', host)) return fail('请为 ' + key + ' 指定目标机镜像 ID 或绑定私库路径@sha256:摘要。')
  const edge = draft.edges[index]
  if (!edge) return fail('请选择一条要插入步骤的连线。')
  const left = draft.nodes.find(n => n.id === edge.from)
  const end = draft.nodes.find(n => n.id === edge.to)
  if (!left || !end || expose && end.type !== 'engine.end') return fail('原有连线已变化，请重新选择。')
  const binding = dockerBinding(project, host)
  const nodes = draft.nodes.slice()
  const edges = draft.edges.filter((_, i) => i !== index)
  const added: GraphNode[] = []
  const inputs: GraphInput[] = []
  const outputs = [...end.outputs ?? []]
  function append(type: string, args: GraphInput[], label: string) {
    const node = { ...nodeOf(freeId({ nodes, edges }, 'docker'), 'containers.' + type, 0, 0), label, inputs: [...binding, ...args] }
    const previous = added.at(-1)
    edges.push(previous ? { from: previous.id, to: node.id } : { ...edge!, to: node.id })
    nodes.splice(nodes.indexOf(end!), 0, node)
    added.push(node)
    return node
  }
  function output(n: GraphNode, port: string, label: string) {
    const name = port + (services.length > 1 && !managed ? inputs.length + 1 : '')
    outputs.push({ name, label, kind: 'text', required: true })
    inputs.push({ name, from: n.id, port })
  }
  const pulled = new Map<string, GraphInput>()
  function pull(value: string): GraphInput {
    const existing = pulled.get(value)
    if (existing) return existing
    const n = append('pull', [{ name: 'manifest', value }], '按摘要拉取镜像')
    const ref = { name: 'image', from: n.id, port: 'image' }
    pulled.set(value, ref)
    return ref
  }
  let shared: GraphInput | undefined
  if (needImage) {
    if (source === 'previous') {
      if (!imageStep(left, project, host)) return fail('上一步必须在同一服务器上构建、导入或拉取镜像。')
      if (!catalog.some(s => s.type === left.type && s.version === left.version)) return fail('上一步镜像来源已不可用。')
      shared = { name: 'image', from: left.id, port: 'image' }
    } else if (source === 'artifact') {
      if (!form.artifact || !/^[A-Z2-7]{26}$/.test(form.artifact)) return fail('请选择此项目的可执行文件。')
      const n = append('build', [{ name: 'artifact', value: form.artifact }], '从可执行产物构建镜像')
      shared = { name: 'image', from: n.id, port: 'image' }
    } else {
      if (source === 'pull' && !host.registry) return fail('请先为目标服务器绑定私库。')
      if (!validDigest(digest)) return fail('请填写 sha256: 开头的完整小写镜像摘要。')
      shared = source === 'pull' ? pull(digest) : { name: 'image', value: digest }
    }
  } else if (expose && imageStep(left, project, host)) return fail('请在清单中用 ' + imageToken + ' 引用本次构建的镜像。')
  if (action === 'push') {
    if (!host.registry || !(host.registryVersion > 0)) return fail('推送前请为目标服务器配置私库和凭据。')
    if (!/^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$/.test(tag)) return fail('请填写有效的镜像标签。')
    output(append('push', [shared!, { name: 'tag', value: tag }], '推送到私库'), 'manifest', '私库清单摘要')
  } else {
    const images: GraphInput[] = []
    for (const service of services) {
      if (!validContainer(service.name)) return fail('容器名为 2 至 120 个字符，以字母或数字开头，可包含 ._-。')
      const pin = variables.includes(service.image) ? form.group![service.image]! : service.image
      if (host.stage === 'production' && pin !== imageToken && !validDigest(pin)) return fail('生产服务需使用本机完整镜像 ID，请先将镜像传入目标机。')
      const image = pin === imageToken ? shared! : validDigest(pin) ?
        { name: 'image', value: pin } : pull(pin.slice(host.registry.length + 1))
      if (managed) {
        images.push({ ...image, name: 'image' + (images.length + 1) })
        continue
      }
      const label = compose ? 'Compose · ' + service.key : '部署测试容器'
      const n = append('deploy', [image, { name: 'name', value: service.name }], label)
      output(n, 'container', compose ? service.key + ' 容器' : '容器标识')
    }
    if (managed) {
      if (!spec || !form.frozen || !validDigest(form.frozen.id) || form.frozen.key !== result.key) return fail('请核对服务列表并固定发布清单。')
      const node = append('compose', [{ name: 'definition', value: form.frozen.id }, ...images], '发布服务栈 · ' + spec.name)
      output(node, 'release', '服务栈发布记录')
    }
  }
  if (added.some(n => !catalog.some(s => s.type === n.type && s.version === n.version))) return fail('所需镜像步骤尚未安装。')
  if (nodes.length > 256) return fail('插入后超过 256 个节点，请拆分执行链。')
  edges.push({ from: added.at(-1)!.id, to: end.id })
  if (expose) nodes[nodes.indexOf(end)] = { ...end, inputs: [...end.inputs ?? [], ...inputs], outputs }
  return { ...result, first: added[0]!.id, draft: arrange({ nodes, edges }) }
}
