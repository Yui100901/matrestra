import { useState } from 'react'
import { Alert, Button } from 'antd'
import type { FanoutLink, GraphSummary } from '../../api/generated'
import type { Client } from '../../api/client'
import { newRequestId } from '../../api/requestId'
import { productLabel } from '../../api/productPorts'
import { Review } from '../../patterns/Review'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = {
  draft: '请分别发布构建链与部署链',
  configured: '已有上游规则，请在触发规则中核对状态',
  unpublished: '有未发布的草稿，请先核对两端修订',
  changed: '已发布内容与原模板不同，请手动配置触发规则',
  restricted: '需要部署链的运行和规则管理权限',
  ready: '可配置构建成功后的部署',
}

export default function FanoutLinks({ client, projectId, graphs, open, rules, revision }: {
  client: Client; projectId: string; graphs: GraphSummary[]; open: (id: string) => void
  rules: (id: string) => void; revision: string
}) {
  const key = JSON.stringify([revision, graphs.map(g => [g.id, g.latest, g.revision])])
  const query = useQuery(client, 'graphFanoutLinks', { id: projectId }, graphs.length > 1, key)
  const [pending, select] = useState<{ link: FanoutLink; requestId: string }>()
  const [notice, show] = useState('')
  const [expanded, expand] = useState(false)
  const { run, busy, error, clear } = useAction()
  const names = new Map(graphs.filter(v => v.projectId === projectId).map(g => [g.id, g]))
  const links = (query.data ?? []).filter(v => names.get(v.build.id)?.latest === v.build.version && names.get(v.deploy.id)?.latest === v.deploy.version)
  const change = pending && links.includes(pending.link) && pending.link.rule
  if (query.error) return <Alert type="warning" title="无法读取产物分发关系" action={<Button onClick={query.reload}>重试</Button>} />
  if (!links.length) return null
  const name = (v: { id: string; version: number }) => names.get(v.id)?.name + (v.version ? ' · v' + v.version : ' · 草稿')
  function confirm() {
    if (!change || !pending) return
    void run(async () => {
      const saved = await client.call('graphRuleApply', { fanout: true, requestId: pending.requestId,
        change: { id: '', revision: 0, action: 'publish', spec: change } })
      if (saved.enabled || saved.spec.graphId !== change.graphId) throw new Error('unexpected rule state')
      show(name(pending.link.deploy) + ' 已保存停用规则。需要自动部署时，请在触发规则中核对并启用。')
      select(undefined)
      query.reload()
    })
  }
  return <details className={s.note} open={expanded} onToggle={e => expand(e.currentTarget.open)}>
    <summary>产物分发关系 · {links.length} 路</summary>
    <div className={s.stack}>
      {notice && <Alert type="success" title={notice} />}
      {links.map(link => <div key={link.deploy.id} className={s.row}>
        <div className={s.grow}>
          <strong>{name(link.build)} → {name(link.deploy)}</strong>
          <div>{productLabel(link.product)}</div>
          <span className={s.muted}>{labels[link.state]}</span>
        </div>
        <div className={s.actions}>
          <Button size="small" onClick={() => open(link.build.id)}>构建画布</Button>
          <Button size="small" onClick={() => open(link.deploy.id)}>部署画布</Button>
          {link.rule && <Button size="small" onClick={() => {
            clear(); select({ link, requestId: newRequestId() })
          }}>创建停用规则</Button>}
          {link.deploy.version > 0 && <Button size="small" onClick={() => { show(''); rules(link.deploy.id) }}>查看触发规则</Button>}
        </div>
      </div>)}
      <div><Button size="small" onClick={query.reload}>刷新分发关系</Button></div>
    </div>
    {pending && change && <Review open title="配置上游成功触发" action="保存停用规则" disabled={busy} error={error}
      close={() => { if (!busy) select(undefined) }} confirm={confirm}>
      <div>构建链 · {name(pending.link.build)}</div>
      <div>部署链 · {name(pending.link.deploy)}</div>
      <strong>{productLabel(pending.link.product)}</strong>
      <div className={s.code}>{change.artifact?.end}.{change.artifact?.output} → {change.entry}.{change.artifact?.parameter}</div>
      <span>这次只保存停用规则。另行启用后，构建成功会按对应版本自动部署该次产物。</span>
    </Review>}
  </details>
}
