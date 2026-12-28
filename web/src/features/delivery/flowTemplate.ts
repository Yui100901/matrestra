import type { BuildProfile, DeployTarget, GraphDraft, GraphInput, GraphNode, GraphPort, ProjectService } from '../../api/generated'
import { productLabel, productPort } from '../../api/productPorts.ts'
import { append, nodeOf, specFor } from '../engine/model.ts'
import type { ChainScope } from '../engine/ProjectScope'
import { fragment } from './templates.ts'

export const recipes = {
  BUILD_DISTRIBUTE: '构建并部署', PARALLEL_DEPLOY: '并行构建后部署', BUILD_ONLY: '仅构建', HISTORY_DEPLOY: '部署历史产物',
}
export type FlowRecipe = keyof typeof recipes
type Route = { product: string; target: string }
export type FlowSelection = {
  recipe: FlowRecipe; label: string; source: 'repository' | 'workspace' | 'empty'; input: string
  builds: string[]; check: string; checkInput: string; routes: Route[]
}
const pin = (v: BuildProfile | DeployTarget) => v.id + '@' + v.revision
export const emptyRoute = (): Route => ({ product: '', target: '' })
export function initialFlow(recipe: FlowRecipe): FlowSelection {
  return { recipe, label: recipes[recipe], source: 'repository', input: '',
    builds: recipe === 'PARALLEL_DEPLOY' ? ['', ''] : recipe === 'HISTORY_DEPLOY' ? [] : [''],
    check: '', checkInput: '', routes: recipe === 'BUILD_ONLY' ? [] : [emptyRoute()] }
}

export function flowProducts(scope: ChainScope, v: FlowSelection) {
  return v.builds.flatMap((id, i) => {
    const p = scope.profiles.find(p => p.projectId === scope.id && pin(p) === id)
    return p?.products?.map(product => ({ value: id + '/' + product.name,
      label: p.name + ' · ' + productLabel(product), product,
      from: v.recipe === 'PARALLEL_DEPLOY' ? 'build_' + (i + 1) : 'build', port: productPort(product.name) })) ?? []
  })
}

export function flowTargets(scope: ChainScope, services: ProjectService[], v: FlowSelection, index: number) {
  const product = flowProducts(scope, v).find(p => p.value === v.routes[index]?.product)?.product
  return scope.targets.filter(t => {
    if (!scope.canReadArtifacts || t.projectId !== scope.id || t.remove ||
      !(t.stage === 'test' && scope.canDeploy || t.stage === 'production' && t.probe && scope.canExecute)) return false
    if (v.routes.some((other, i) => index !== i && other.target === pin(t))) return false
    const registered = services.find(s => s.service === t.service && s.projectId === scope.id)
    return v.recipe === 'HISTORY_DEPLOY' || !registered?.products?.length || !!product && registered.products.includes(product.name)
  })
}

export function flowInput(v: FlowSelection): GraphPort | undefined {
  const port = v.recipe === 'HISTORY_DEPLOY' ? { name: 'artifact', kind: 'artifact', label: '历史产物' } :
    v.source === 'workspace' ? { name: 'workspace', kind: 'artifact', label: '历史工作目录' } :
      v.source === 'repository' ? { name: 'repository', kind: 'repository', label: '仓库锁定版本' } : undefined
  return port && { ...port, required: true, ...(v.input && { default: v.input }) }
}

type FlowResult = { error: string; added?: GraphDraft; next?: GraphDraft }
// Assemble only installed, versioned project operations. No node is activated
// until its owner explicitly configures an entry and publishes this graph.
export function flowTemplate(scope: ChainScope, services: ProjectService[], draft: GraphDraft, v: FlowSelection): FlowResult {
  const fail = (error: string): FlowResult => ({ error })
  const parallel = v.recipe === 'PARALLEL_DEPLOY', history = v.recipe === 'HISTORY_DEPLOY'
  const ports = flowProducts(scope, v)
  if (!v.label.trim() || [...v.label].length > 100) return fail('请填写入口名称。')
  if (parallel ? v.builds.length < 2 || v.builds.length > 6 : v.builds.length !== (history ? 0 : 1) || v.check)
    return fail('请核对构建分支。')
  if (v.recipe === 'BUILD_ONLY' ? v.routes.length : !v.routes.length || v.routes.length > 6 || history && v.routes.length !== 1)
    return fail('请核对部署目标数量。')
  if (!history && !scope.canBuild) return fail('需要本项目的构建权限。')
  if (!history && v.source === 'workspace' && !scope.canReadArtifacts) return fail('需要本项目的产物读取权限。')
  if (new Set(v.builds.filter(Boolean)).size !== v.builds.filter(Boolean).length) return fail('并行分支请使用不同的构建配置。')
  const profile = (id: string) => scope.profiles.find(p => p.projectId === scope.id && pin(p) === id)
  if (v.builds.some(id => !profile(id)) || v.check && !profile(v.check)) return fail('请选择当前项目有效的构建配置。')
  const directory = ports.find(p => p.value === v.checkInput && p.product.kind === 'directory')
  if (v.check && v.checkInput && !directory) return fail('请重新选择供汇合检查使用的目录产物。')
  const field = flowInput(v)
  const entry = { ...nodeOf('start', 'engine.start', 0, 0), label: v.label.trim(), parameters: field ? [field] : [] }
  const nodes: GraphNode[] = [entry], edges: GraphDraft['edges'] = []
  const edge = (from: string, to: string) => edges.push({ from, to })
  const shell = (id: string, binding: string, x: number, y: number, check = false) => {
    const p = profile(binding)!
    const inputs: GraphInput[] = [{ name: 'profile', value: binding }]
    if (check && directory) inputs.push({ name: 'workspace', from: directory.from, port: directory.port })
    else if (field) inputs.push({ name: field.name, from: entry.id, port: field.name })
    nodes.push({ ...nodeOf(id, 'delivery.shell', x, y), label: (check ? '汇合检查 · ' : '') + p.name, inputs })
  }
  let prior = entry.id, column = 1
  if (v.recipe === 'BUILD_ONLY') {
    const result = fragment({ recipe: v.recipe, profile: v.builds[0]!, repository: v.source === 'repository',
      workspace: v.source === 'workspace', target: '', product: '' })
    result.nodes[0] = entry
    return merge(result)
  }
  if (parallel) {
    nodes.push({ ...nodeOf('parallel', 'engine.parallel', 245, 0), label: '并行构建' })
    edge(prior, 'parallel')
    v.builds.forEach((binding, i) => {
      const id = 'build_' + (i + 1)
      shell(id, binding, 490, i * 140)
      edge('parallel', id)
      edge(id, 'join')
    })
    nodes.push({ ...nodeOf('join', 'engine.join', 735, 0), label: '全部构建成功' })
    column = 4
    prior = 'join'
    if (v.check) {
      shell('check', v.check, 245 * column++, 0, true)
      edge(prior, 'check')
      prior = 'check'
    }
  } else if (!history) {
    shell('build', v.builds[0]!, 245 * column++, 0)
    edge(prior, 'build')
    prior = 'build'
  }
  const physical = new Set<string>()
  const end = nodeOf('end', 'engine.end', 245 * (column + v.routes.length), 0)
  end.inputs = []
  end.outputs = []
  for (const [i, route] of v.routes.entries()) {
    const output = ports.find(p => p.value === route.product)
    if (!history && !output) return fail('请选择要部署的构建产物。')
    const target = flowTargets(scope, services, v, i).find(t => pin(t) === route.target)
    if (!target) return fail('请选择有权部署且与产物匹配的服务实例。')
    const key = target.machine.target + '/' + target.path
    if (physical.has(key)) return fail('不能在同一流程重复部署到同一位置。')
    physical.add(key)
    const id = 'deploy_' + (i + 1)
    nodes.push({ ...nodeOf(id, 'delivery.deploy', 245 * column++, 0), label: '部署 · ' + target.name, inputs: [
      { name: 'target', value: pin(target) },
      { name: 'artifact', from: history ? entry.id : output!.from, port: history ? 'artifact' : output!.port },
    ] })
    edge(prior, id)
    prior = id
    end.inputs.push({ name: id, from: id, port: 'deployment' })
    end.outputs.push({ name: id, kind: 'text', label: target.name, required: true })
  }
  nodes.push(end)
  edge(prior, end.id)
  return merge({ nodes, edges })

  function merge(fragment: GraphDraft): FlowResult {
    if (fragment.nodes.some(n => !specFor(n, scope.catalog))) return fail('模板所需步骤不可用，请核对当前模块。')
    if (draft.nodes.length + fragment.nodes.length > 256 || draft.edges.length + fragment.edges.length > 1024)
      return fail('追加后超出画布容量，请减少分支或新建执行链。')
    const next = append(draft, fragment)
    return { error: '', next, added: { nodes: next.nodes.slice(draft.nodes.length), edges: next.edges.slice(draft.edges.length) } }
  }
}
