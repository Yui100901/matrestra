import { argumentProblem } from './dockerArguments.ts'
import type { BuildArgument, ContainerHost, GraphDraft, GraphInput, GraphNode } from '../../api/generated'
import { nodeOf } from './model.ts'
import { productOptions } from '../../api/productPorts.ts'
import type { ChainScope } from './ProjectScope'

export const imageSteps = [
  ['containers.build', '构建镜像'], ['containers.dockerfile', 'Dockerfile 构建镜像'], ['containers.deploy', '部署测试容器'],
  ['containers.push', '推送镜像'], ['containers.pull', '拉取镜像'],
  ['containers.compose', '发布服务栈'], ['containers.record', '登记镜像产物'],
  ['containers.export', '导出镜像'], ['containers.import', '导入镜像'],
] as const

export type DockerfileSettings = { context: string; dockerfile: string; buildArgs?: BuildArgument[] }
export const defaultDockerfile: DockerfileSettings = { context: '.', dockerfile: 'Dockerfile' }

export function validBuildPaths({ context, dockerfile }: DockerfileSettings) {
  function valid(value: string) {
    return !!value && !/[\\:\x00-\x1f\x7f-\x9f]/.test(value) && value.split('/').every(part =>
      !!part && !part.endsWith('.') && part.trim() === part && !['.git', '.lfsconfig'].includes(part.toLowerCase()))
  }
  return (context === '.' || valid(context)) && valid(dockerfile) && dockerfile !== '.dockerignore'
}

function recipe(values?: DockerfileSettings): GraphInput[] {
  return values ? [{ name: 'context', value: values.context }, { name: 'dockerfile', value: values.dockerfile }] : []
}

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
  const directory = type === 'containers.dockerfile'
  const inputs = [...dockerBinding(project.id, host), ...recipe(directory ? defaultDockerfile : undefined)]
  if (!left) return inputs
  const connect = (name: string, port = name) => inputs.push({ name, from: left.id, port })
  if (type === 'containers.build' || directory) {
    const profile = left.type === 'delivery.shell' && project.profiles.find(p => p.id + '@' + p.revision === left.inputs?.find(i => i.name === 'profile')?.value)
    const products = profile ? productOptions(profile.products?.filter(p => p.kind === (directory ? 'directory' : 'file'))) : []
    if (products.length === 1) connect('artifact', products[0]!.value)
    const parameters = left.parameters?.filter(p => p.kind === 'artifact')
    if (parameters?.length === 1) connect('artifact', parameters[0]!.name)
  }
  if (type === 'containers.record' && ['containers.build', 'containers.dockerfile'].includes(left.type)) {
    const source = project.docker.find(h => hostPin(h) === left.inputs?.find(i => i.name === 'target')?.value)
    return [...dockerBinding(project.id, source), { name: 'image', from: left.id, port: 'image' }]
  }
  if (['containers.deploy', 'containers.export', 'containers.push'].includes(type) &&
      ['containers.build', 'containers.dockerfile', 'containers.pull', 'containers.import'].includes(left.type)) {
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
export function withImage(draft: GraphDraft, projectId: string, product: string, host?: ContainerHost, settings?: DockerfileSettings): GraphDraft {
  const [start, build, end] = draft.nodes as [GraphNode, GraphNode, GraphNode]
  const image = { ...(settings?.buildArgs?.length ? { buildArgs: settings.buildArgs } : {}), ...nodeOf('image', settings ? 'containers.dockerfile' : 'containers.build', 490, 0), inputs: [
    ...dockerBinding(projectId, host), ...recipe(settings), ...(product ? [{ name: 'artifact', from: build.id, port: product }] : []),
  ] }
  return {
    nodes: [start, build, image, { ...end, x: 735,
      inputs: [...end.inputs ?? [], { name: 'image', from: image.id, port: 'image' }],
      outputs: [...end.outputs ?? [], { name: 'image', label: '镜像摘要', kind: 'text', required: true }],
    }],
    edges: [{ from: start.id, to: build.id }, { from: build.id, to: image.id }, { from: image.id, to: end.id }],
  }
}

export function imageFromArtifact(projectId: string, host?: ContainerHost, settings?: DockerfileSettings): GraphDraft {
  const start = { ...nodeOf('start', 'engine.start', 0, 0),
    parameters: [{ name: 'artifact', label: settings ? '目录产物' : '可执行产物', kind: 'artifact', required: true }] }
  const image = { ...(settings?.buildArgs?.length ? { buildArgs: settings.buildArgs } : {}), ...nodeOf('image', settings ? 'containers.dockerfile' : 'containers.build', 245, 0), inputs: [
    ...dockerBinding(projectId, host), ...recipe(settings), { name: 'artifact', from: start.id, port: 'artifact' },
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
    if (n.type === 'containers.record') {
      const source = n.inputs?.find(i => i.name === 'image')
      const push = n.inputs?.find(i => i.name === 'manifest')
      if (!/^[a-z][a-z0-9_]{0,39}@[1-9][0-9]*$/.test(value('product') || '') ||
        !nodes.some(v => v.id === source?.from && source.port === 'image' && ['containers.build', 'containers.dockerfile'].includes(v.type) &&
          v.inputs?.some(i => i.name === 'target' && i.value === value('target'))) ||
        push && !nodes.some(v => v.id === push.from && push.port === 'manifest' && v.type === 'containers.push' &&
          v.inputs?.some(i => i.name === 'target' && i.value === value('target'))))
        issue = '请选择镜像产物定义，并绑定同机的镜像构建步骤和可选推送步骤。'
    }
    if (n.type === 'containers.dockerfile' && argumentProblem(n.buildArgs)) issue = argumentProblem(n.buildArgs)
    if (host && n.type === 'containers.push' && !host.registryVersion) issue = '推送镜像需要先配置仓库凭据。'
    if (host && n.type === 'containers.pull' && !host.registry) issue = '拉取镜像需要先配置镜像仓库。'
    if (n.type === 'containers.dockerfile' && !n.inputs?.some(i => (i.name === 'context' || i.name === 'dockerfile') && i.from) &&
        !validBuildPaths({ context: value('context') ?? '', dockerfile: value('dockerfile') ?? '' })) {
      issue = '请填写目录内的相对路径。上下文根目录用 . 表示。'
    }
    return { node: n, host, title: imageSteps.find(([key]) => key === n.type)?.[1],
      issue }
  })
}
