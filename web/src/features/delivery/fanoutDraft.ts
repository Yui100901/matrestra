import type { BuildProduct, BuildProfile, DeployTarget, FanoutPreview, FanoutRoute, FanoutSpec, ProjectService } from '../../api/generated'
import type { ChainScope } from '../engine/ProjectScope'
import { sameProduct } from '../engine/artifactBuilds.ts'
import { productPort } from '../../api/productPorts.ts'
import { sameService } from './ProjectChainsBatches.ts'

export type RouteDraft = { name?: string; product?: BuildProduct; first?: string; more: string[]; batch: number }

const pin = (t: { id: string; revision: number }) => t.id + '@' + t.revision
export const routeName = (v: RouteDraft, index: number, target?: DeployTarget) =>
  v.name ?? ('部署 · ' + (target?.name || v.product?.name || '第 ' + (index + 1) + ' 路')).slice(0, 100)

export function eligibleTargets(scope: ChainScope, services: ProjectService[], routes: RouteDraft[], index: number) {
  const used = new Set(routes.flatMap((v, i) => index === i ? [] : [v.first, ...v.more]))
  const product = routes[index]?.product
  return scope.targets.filter(t => {
    if (t.projectId !== scope.id || used.has(pin(t))) return false
    if (!(t.stage === 'test' && scope.canDeploy || t.stage === 'production' && t.probe && scope.canExecute)) return false
    const names = services.find(s => s.projectId === scope.id && s.service === t.service)?.products ?? []
    return !names.length || !!product && names.includes(product.name)
  })
}

export function distribution(scope: ChainScope, services: ProjectService[], name: string, profile: BuildProfile | undefined,
  routes: RouteDraft[], repository: boolean, lockId?: string): { error: string; spec?: FanoutSpec } {
  if (!scope.canBuild || !scope.canReadArtifacts || !(scope.canDeploy || scope.canExecute)) return { error: '需要本项目构建、产物和部署权限。' }
  if (!profile || profile.projectId !== scope.id || (profile.products?.length ?? 0) < 2)
    return { error: '请选择能输出至少两种文件或目录的构建配置。' }
  if (!name.trim()) return { error: '请填写构建链名称。' }
  if (routes.length < 2 || routes.length > 6) return { error: '请设置 2 至 6 路部署。' }
  const planned: FanoutRoute[] = []
  const names = new Set([name.trim().toLowerCase()])
  for (const [i, v] of routes.entries()) {
    const prefix = '第 ' + (i + 1) + ' 路'
    const product = profile.products?.find(p => v.product && sameProduct(p, v.product))
    if (!product) return { error: prefix + '请选择当前构建输出的产物。' }
    const available = eligibleTargets(scope, services, routes, i)
    const first = available.find(t => pin(t) === v.first)
    if (!first || !v.first) return { error: prefix + '请选择匹配该产物且尚未使用的服务实例。' }
    const label = routeName(v, i, first).trim()
    if (!label || names.has(label.toLowerCase())) return { error: prefix + '请填写不重复的部署链名称。' }
    names.add(label.toLowerCase())
    const targets = [v.first, ...v.more]
    if (new Set(targets).size !== targets.length || v.more.some(id => !available.some(t => pin(t) === id && sameService(first, t))))
      return { error: prefix + '存在重复、不可见或修订已变化的实例，请重新选择。' }
    const batch = Math.min(v.batch, targets.length)
    if (!Number.isInteger(batch) || batch < 1) return { error: prefix + '请核对每批实例数。' }
    const parallel = batch > 1 ? Math.floor(targets.length / batch) + Number(targets.length % batch > 1) : 0
    if (targets.length + 2 * parallel + 2 > 256) return { error: prefix + '超过 256 个节点，请减少实例或拆成多路。' }
    planned.push({ name: label, product, targets, batch })
  }
  if (new Set(planned.map(v => v.product.name)).size < 2) return { error: '请分发至少两种不同产物。' }
  return { error: '', spec: { projectId: scope.id, profile: pin(profile), name: name.trim(), repository,
    ...(repository && lockId && { lockId }), routes: planned } }
}

// Match the server's compiled fragment to the displayed request. A delayed
// preview from an earlier edit can never authorize the new selection.
export function samePreview(v: FanoutSpec, p: FanoutPreview) {
  if (!/^[a-f0-9]{64}$/.test(p.digest) || p.deploy.length !== v.routes.length) return false
  const build = p.build.nodes.filter(n => n.type === 'delivery.shell')
  const start = p.build.nodes.find(n => n.type === 'engine.start')
  const repo = start?.parameters?.find(i => i.kind === 'repository')
  const end = p.build.nodes.find(n => n.type === 'engine.end')
  if (start?.sources?.join() !== 'MANUAL' || v.repository !== !!repo || (repo?.default ?? '') !== (v.lockId ?? '') ||
    build.length !== 1 || build[0]!.inputs?.find(i => i.name === 'profile')?.value !== v.profile) return false
  return v.routes.every((route, i) => {
    const nodes = p.deploy[i]!.nodes
    const entry = nodes.find(n => n.type === 'engine.start')
    const port = entry?.parameters?.find(p => p.name === 'artifact')
    const targets = nodes.filter(n => n.type === 'delivery.deploy')
    return entry?.sources?.join() === 'MANUAL,UPSTREAM' && port?.product && sameProduct(route.product, port.product) &&
      end?.inputs?.some(input => input.port === productPort(route.product.name) && input.from === build[0]!.id) &&
      targets.length === route.targets.length && targets.every((n, j) =>
        n.inputs?.find(v => v.name === 'target')?.value === route.targets[j] &&
        n.inputs?.some(v => v.name === 'artifact' && v.from === entry.id && v.port === port.name))
  })
}
