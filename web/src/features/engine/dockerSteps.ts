import type { ContainerHost, GraphDraft, GraphInput, GraphNode } from '../../api/generated'
import { nodeOf } from './model.ts'
import { productOptions } from '../../api/productPorts.ts'
import type { ChainScope } from './ProjectScope'

export const imageSteps = [
  ['containers.build', '构建镜像'], ['containers.deploy', '部署测试容器'],
  ['containers.push', '推送镜像'], ['containers.pull', '拉取镜像'],
  ['containers.compose', '发布服务栈'],
  ['containers.export', '导出镜像'], ['containers.import', '导入镜像'],
] as const

type Project = Pick<ChainScope, 'id' | 'profiles' | 'docker' | 'stackTargets'>
export const hostPin = (host: ContainerHost) => host.targetId + '@' + host.revision
export const hostLabel = (host: ContainerHost) => host.name + (host.stage === 'production' ? ' · 生产' : '') + ' · ' + host.platform + ' · 修订 ' + host.revision
export const locationFields = ['project', 'target', 'platform']
export function dockerBinding(project: string, host?: ContainerHost): GraphInput[] {
  return [
    { name: 'project', value: project }, ...(host ? [
      { name: 'target', value: hostPin(host) }, { name: 'platform', value: host.platform },
    ] : []),
  ]
}

export function dockerInputs(type: string, project: Project, left?: GraphNode): GraphInput[] {
  const host = project.docker.length === 1 ? project.docker[0] : undefined
  const inputs = dockerBinding(project.id, host)
  if (!left) return inputs
  const connect = (name: string, port = name) => inputs.push({ name, from: left.id, port })
  if (type === 'containers.build') {
    const profile = left.type === 'delivery.shell' && project.profiles.find(p => p.id + '@' + p.revision === left.inputs?.find(i => i.name === 'profile')?.value)
    const products = profile ? productOptions(profile.products?.filter(p => p.kind === 'file')) : []
    if (products.length === 1) connect('artifact', products[0]!.value)
    const parameters = left.parameters?.filter(p => p.kind === 'artifact')
    if (parameters?.length === 1) connect('artifact', parameters[0]!.name)
  }
  if (['containers.deploy', 'containers.export', 'containers.push'].includes(type) &&
      ['containers.build', 'containers.pull', 'containers.import'].includes(left.type)) {
    const source = project.docker.find(h => hostPin(h) === left.inputs?.find(i => i.name === 'target')?.value)
    if (source) return [...dockerBinding(project.id, source), { name: 'image', from: left.id, port: 'image' }]
    connect('image')
  }
  if (type === 'containers.import' && left.type === 'containers.export') connect('package')
  if (type === 'containers.pull' && left.type === 'containers.push') connect('manifest')
  return inputs
}

// The build-only recipe already exposes the chosen artifact. Insert the
// image step before its end and expose the resulting digest by name as well.
export function withImage(draft: GraphDraft, projectId: string, product: string, host?: ContainerHost): GraphDraft {
  const [start, build, end] = draft.nodes as [GraphNode, GraphNode, GraphNode]
  const image = { ...nodeOf('image', 'containers.build', 490, 0), inputs: [
    ...dockerBinding(projectId, host), ...(product ? [{ name: 'artifact', from: build.id, port: product }] : []),
  ] }
  return {
    nodes: [start, build, image, { ...end, x: 735,
      inputs: [...end.inputs ?? [], { name: 'image', from: image.id, port: 'image' }],
      outputs: [...end.outputs ?? [], { name: 'image', label: '镜像摘要', kind: 'text', required: true }],
    }],
    edges: [{ from: start.id, to: build.id }, { from: build.id, to: image.id }, { from: image.id, to: end.id }],
  }
}

export function imageFromArtifact(projectId: string, host?: ContainerHost): GraphDraft {
  const start = { ...nodeOf('start', 'engine.start', 0, 0),
    parameters: [{ name: 'artifact', label: '可执行产物', kind: 'artifact', required: true }] }
  const image = { ...nodeOf('image', 'containers.build', 245, 0), inputs: [
    ...dockerBinding(projectId, host), { name: 'artifact', from: start.id, port: 'artifact' },
  ] }
  const end = { ...nodeOf('end', 'engine.end', 490, 0),
    inputs: [{ name: 'image', from: image.id, port: 'image' }],
    outputs: [{ name: 'image', label: '镜像摘要', kind: 'text', required: true }] }
  return { nodes: [start, image, end], edges: [{ from: start.id, to: image.id }, { from: image.id, to: end.id }] }
}

export function imagePlan(nodes: GraphNode[], project: Project) {
  return nodes.filter(n => imageSteps.some(([type]) => n.type === type)).map(n => {
    const value = (name: string) => n.inputs?.find(i => i.name === name)?.value
    const dynamic = n.inputs?.some(i => locationFields.includes(i.name) && !!i.from)
    const managed = n.type === 'containers.compose'
    const targets = managed ? project.stackTargets ?? [] : project.docker
    const host = targets.find(h => hostPin(h) === value('target') && h.platform === value('platform') && project.id === value('project'))
    let issue = ''
    if (!dynamic && !host) issue = 'Docker 服务器、平台或版本已变化，请重新选择并发布。'
    if (managed && (!host || dynamic || !/^sha256:[a-f0-9]{64}$/.test(value('definition') || '')))
      issue = '请核对项目服务、服务器修订与固定清单。可通过 Docker 预设重新导入。'
    if (host && n.type === 'containers.push' && !host.registryVersion) issue = '推送镜像需要先配置仓库凭据。'
    if (host && n.type === 'containers.pull' && !host.registry) issue = '拉取镜像需要先配置镜像仓库。'
    return { node: n, host, title: imageSteps.find(([key]) => key === n.type)?.[1],
      issue }
  })
}
