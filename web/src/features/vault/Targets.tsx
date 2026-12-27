import { useState } from 'react'
import { Button, Select } from 'antd'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { targetParam } from '../../patterns/targetParam'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import s from '../../patterns/Fields.module.css'
import TargetTemplate from './TargetTemplate'

type Props = Pick<Context, 'account' | 'client'> & {
  purpose: string; kind: string; target: string; pick: (target: string) => void
}

// Resolve incoming hints again against this actor's lists. A URL may
// suggest an object, but cannot fill or submit a credential target.
export default function Targets({ account, client, purpose, kind, target, pick }: Props) {
  const { params } = useNavigation()
  const ssh = purpose === 'connection' && kind === 'connection'
  const model = purpose === 'model' && kind === 'connection'
  const nodes = useRead(client, 'nodeList', ssh && has(account, 'nodes.read'))
  const models = useRead(client, 'assistantModels', model && has(account, 'ai.use') && has(account, 'ai.manage'))
  const [node, select] = useState(params.get('node') ?? '')
  const servers = nodes.data?.filter(v => v.kind === 'server' && !v.retired)
  const selected = servers?.find(v => v.id === node)
  const detail = useQuery(client, 'nodeDetail', { id: node }, !!selected)
  const endpoints = detail.data?.endpoints.filter(e => e.transport === 'ssh')
  const suggested = endpoints?.find(e => e.id === params.get('endpoint'))?.id ??
    models.data?.available.find(m => m.id === params.get('model'))?.target
  const template = purpose === 'delivery' && kind === 'job' ? 'git' :
    purpose === 'delivery' && kind === 'connection' ? 'registry' :
    purpose === 'integration' && kind === 'job' ? 'hook' :
    purpose === 'integration' && kind === 'connection' ? 'smtp' : undefined
  if (template) return <TargetTemplate initial={template} target={target} pick={pick} />
  const hint = kind === 'plan' ? '填写已批准计划的固定标识。' :
    ssh ? 'SSH 连接使用节点详情中的端点编号。' :
    model ? '填写模型优先级中的凭据绑定目标（model. 开头），每个候选模型分别授权。' :
    '请使用消费方要求的固定标识。'
  return <>
    <div className={s.muted}>{hint} 可保留手工输入，复核前请核对完整标识。</div>
    <div className={s.fields}>
      {!!servers?.length && <label className={s.field}>服务器
        <Select aria-label="服务器" value={selected?.id} placeholder="选择服务器" showSearch={{ optionFilterProp: 'label' }}
          options={servers.map(v => ({ label: v.name + ' · ' + v.id.slice(-8), value: v.id }))}
          onChange={v => { select(v); pick('') }} />
      </label>}
      {!!endpoints?.length && <label className={s.field}>连接端点
        <Select aria-label="连接端点" value={endpoints.find(v => v.id === target)?.id} placeholder="选择 SSH 端点"
          options={endpoints.map(v => ({ label: v.label + ' · ' + v.id.slice(-8), value: v.id }))} onChange={pick} />
      </label>}
      {!!models.data?.available.length && <label className={s.field}>模型目标
        <Select aria-label="模型目标" placeholder="选择模型" value={models.data.available.find(v => v.target === target)?.target}
          options={models.data.available.map(v => ({ label: v.id + ' · ' + v.model, value: v.target }))} onChange={pick} />
      </label>}
    </div>
    {selected && endpoints?.length === 0 && <span>此服务器还没有 SSH 端点，请先添加端点。</span>}
    {suggested && suggested !== target && <div><Button onClick={() => pick(suggested)}>填入来源页的目标</Button></div>}
  </>
}

export function ConnectionReturn({ account, client }: Pick<Context, 'account' | 'client'>) {
  const { params, hasReturn, returnPath, links } = useNavigation()
  const node = targetParam(params, 'node') ?? ''
  const endpoint = targetParam(params, 'endpoint') ?? ''
  const enabled = !!node && !!endpoint && targetParam(params, 'from') === 'ssh' && has(account, 'nodes.read') && has(account, 'ssh.read') && links.some(v => v.id === 'servers')
  const access = useRead(client, 'capabilities', enabled)
  const allowed = access.data?.objects.some(o => o.id === node && o.module === 'ssh' && o.actions.includes('ssh.read')) &&
    access.data?.objects.some(o => o.id === node && o.module === 'nodes' && o.actions.includes('nodes.read'))
  const query = useQuery(client, 'nodeDetail', { id: node }, !!allowed)
  const target = query.data?.endpoints.find(e => e.id === endpoint && e.transport === 'ssh')
  if (!target || query.data?.kind !== 'server') return null
  return <div className={s.note}>
    <div className={s.actions}>
      <strong className={s.grow}>{query.data.name} · {target.label} · {target.host} · 端口 {target.port}</strong>
      {hasReturn && (returnPath === '/console/nodes' || returnPath === '/console/servers') ? <Button onClick={() => history.back()}>返回 SSH 接入</Button> :
        <PageLink to="servers" label="返回 SSH 接入" params={{ server: node, endpoint, tab: 'ssh' }} />}
    </div>
    请选择连接用途的凭据，分配给实际使用人。核对影响前可直接填入来源页的目标。
  </div>
}
