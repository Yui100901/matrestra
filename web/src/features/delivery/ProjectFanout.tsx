import { useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { BuildProfile, DeployTarget, FanoutPreview, ProjectService } from '../../api/generated'
import { productLabel, productPort } from '../../api/productPorts'
import { sameProduct } from '../engine/artifactBuilds'
import { pin, targetLabel, type ChainScope } from '../engine/ProjectScope'
import ProjectChainsTargets from './ProjectChainsTargets'
import { ProjectLink } from './ProjectLink'
import { distribution, eligibleTargets, routeName, samePreview, type RouteDraft } from './fanoutDraft'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client; scope: ChainScope; profile?: BuildProfile; name: string; repository: boolean; lockId?: string
  services: ProjectService[]; groups: boolean; defaultBatch: number; requestId: string; busy: boolean; error: string
  run: (fn: () => Promise<void>) => Promise<void>; saved: (id: string, preflight: boolean) => void; cancel: () => void
}

export default function ProjectFanout({ client, scope, profile, name, repository, lockId, services, groups, defaultBatch,
  requestId, busy, error, run, saved, cancel }: Props) {
  const [routes, setRoutes] = useState<RouteDraft[]>(() => [0, 1].map(i => ({
    product: profile?.products?.length === 2 ? profile.products[i] : undefined, more: [], batch: defaultBatch,
  })))
  const [result, set] = useState<{ key: string; value: FanoutPreview }>()
  const input = distribution(scope, services, name, profile, routes, repository, lockId)
  const { spec } = input
  const key = JSON.stringify(spec)
  const prepared = spec && result?.key === key ? result.value : undefined
  const valid = !!spec && !!prepared && samePreview(spec, prepared)
  function submit() {
    if (!spec || busy) return
    void run(async () => {
      if (!prepared) {
        const value = await client.call('graphFanoutPreview', spec)
        set({ key, value })
      } else if (valid) {
        const created = await client.call('graphFanoutCreate', { requestId, spec, digest: prepared.digest })
        saved(created.build, false)
      }
    })
  }
  return <div className={s.stack} role="region" aria-label="按产物分别分发">
    <span>用一次构建输出多种产物。每路单独创建部署链，可独立部署已有版本，也可在发布后配置上游成功触发。</span>
    {spec && prepared ? <div className={s.note}>
      <div className={s.stack}>
        <strong>核对分发计划 · 1 条构建链和 {spec.routes.length} 条部署链</strong>
        <span>构建 · {spec.name} · {profile?.name} · 修订 {profile?.revision} · {profile && scope.machineName(profile.machine)}</span>
        <span>{!spec.repository ? '从空目录构建' : spec.lockId ? '锁定仓库版本 · ' + spec.lockId : '启动时选择锁定的仓库提交'}</span>
        {spec.routes.map((route, i) => <div key={i}>
          <strong>{route.name} · {productLabel(route.product)}</strong>
          <div className={s.code}>end.{productPort(route.product.name)} → start.artifact</div>
          {route.targets.map((value, j) => {
            const t = scope.targets.find(v => pin(v) === value)
            return t && <div key={value}><Tag>第 {1 + Math.floor(j / route.batch)} 批</Tag>
              {t.stage === 'production' && <Tag color="orange">生产环境</Tag>}{targetLabel(t, scope)} · 修订 {t.revision}</div>
          })}
        </div>)}
        <span>确认后只保存草稿，并打开构建画布。各链需要分别发布。创建停用的触发规则和启用规则都需另行操作。</span>
        {!valid && <Alert type="warning" title="返回的入口或目标与当前选择不一致，请返回修改并重新预览。" />}
      </div>
    </div> : <>
      {routes.map((v, i) => {
        const prefix = '第 ' + (i + 1) + ' 路'
        const update = (patch: Partial<RouteDraft>) => {
          set(undefined)
          setRoutes(rows => rows.map((row, j) => j === i ? { ...row, ...patch } : row))
        }
        const available = eligibleTargets(scope, services, routes, i)
        const first = available.find(t => pin(t) === v.first)
        const selectTarget = (t?: DeployTarget) => update({ first: t && pin(t), more: [] })
        const product = profile?.products?.find(p => v.product && sameProduct(v.product, p))
        const extra = v.more.flatMap(id => available.filter(t => pin(t) === id).map(t => t.id))
        return <div className={s.note} key={i} role="group" aria-label={prefix + '部署'}>
          <div className={s.stack}>
            <div className={s.actions}>
              <strong className={s.grow}>{prefix}部署</strong>
              {routes.length > 2 && <Button size="small" disabled={busy} onClick={() => {
                set(undefined); setRoutes(routes.filter((_, j) => i !== j))
              }}>移除{prefix}</Button>}
            </div>
            <div className={s.fields}>
              <div className={s.field}>接收产物
                <Select aria-label={prefix + '产物'} value={product?.name} placeholder="选择本次构建的输出"
                  options={profile?.products?.map(p => ({ value: p.name, label: productLabel(p) }))}
                  disabled={busy || !profile} onChange={id => update({ product: profile?.products?.find(p => p.name === id), first: undefined, more: [] })} />
              </div>
              <div className={s.field}>部署服务
                <Select aria-label={prefix + '服务'} value={first && pin(first)} allowClear showSearch={{ optionFilterProp: 'label' }}
                  options={available.map(t => ({ value: pin(t), label: targetLabel(t, scope) }))}
                  placeholder="选择匹配的服务实例" disabled={busy || !product} onChange={id => selectTarget(available.find(t => pin(t) === id))} />
                {product && !available.length && <span className={s.muted}>暂无可选实例。请核对服务关联和权限，或先清空其他路线的服务。</span>}
                {scope.addService && <div><Button size="small" disabled={busy || !product}
                  onClick={() => scope.addService?.(selectTarget)}>为{prefix}添加服务</Button></div>}
              </div>
              <label className={s.field}>部署链名称<Input aria-label={prefix + '部署链名称'} disabled={busy}
                value={routeName(v, i, first)} maxLength={100} onChange={e => update({ name: e.target.value })} /></label>
            </div>
            {first && <ProjectChainsTargets key={pin(first)} client={client} scope={{ ...scope, targets: available }}
              first={first} more={extra} change={ids => update({ more: ids.flatMap(id => available.filter(t => t.id === id).map(pin)) })}
              size={v.batch} resize={batch => update({ batch })} groups={groups} busy={busy} />}
            {first && extra.length !== v.more.length && <Button disabled={busy} onClick={() => update({ more: [] })}>重选已变更的额外实例</Button>}
          </div>
        </div>
      })}
      <div className={s.actions}>
        <Button disabled={busy || routes.length >= 6} onClick={() => {
          set(undefined); setRoutes([...routes, { more: [], batch: defaultBatch }])
        }}>再加一路部署</Button>
        <span className={s.muted}>最多 6 路。一个服务实例只能接收一路产物。</span>
        {!scope.addService && <ProjectLink project={scope.id} panel="services" label="查看项目服务" />}
      </div>
    </>}
    {input.error && <span className={s.muted}>{input.error}</span>}
    {error && <Alert type="warning" title={error} description="请核对构建配置、服务修订和当前授权，再重新预览。" />}
    <div className={s.actions}>
      <Button type="primary" disabled={!spec || !!prepared && !valid} loading={busy} onClick={submit}>
        {prepared ? '创建草稿并打开构建链' : '预览分发计划'}</Button>
      {prepared && <Button disabled={busy} onClick={() => set(undefined)}>返回修改</Button>}
      <Button disabled={busy} onClick={cancel}>取消</Button>
    </div>
  </div>
}
