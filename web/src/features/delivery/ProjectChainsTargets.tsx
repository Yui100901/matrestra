import { useState } from 'react'
import { Alert, Button, InputNumber, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { DeployTarget } from '../../api/generated'
import { useRead } from '../../patterns/useRead'
import { targetLabel, type ChainScope } from '../engine/ProjectScope'
import { candidates } from './ProjectChainsBatches'
import s from '../../patterns/Fields.module.css'

export default function ProjectChainsTargets({ client, scope, first, more, change, size, resize, groups, busy }: {
  client: Client; scope: ChainScope; first: DeployTarget; more: string[]; change: (ids: string[]) => void
  size: number; resize: (n: number) => void; groups: boolean; busy: boolean
}) {
  const [open, show] = useState(!!more.length)
  const [id, pick] = useState('')
  const teams = useRead(client, 'nodeGroups', open && groups)
  const group = teams.data?.find(g => g.id === id)
  const matching = group && candidates(first, scope.targets, group)
  const available = candidates(first, scope.targets)
  const order = [first, ...more.flatMap(id => available.filter(t => t.id === id))]
  function move(index: number, by: number) {
    const next = more.slice()
    next.splice(index + by, 0, ...next.splice(index, 1))
    change(next)
  }
  if (!available.length) return null
  return <div className={s.note}>
    <div className={s.actions}>
      <Button size="small" aria-expanded={open} onClick={() => show(!open)}>{open ? '收起批次' : '配置分批部署'}</Button>
      <strong>{order.length} 个实例 · {Math.ceil(order.length / size)} 批</strong>
      {!!more.length && <Button size="small" disabled={busy} onClick={() => change([])}>恢复单实例</Button>}
    </div>
    {open && <div className={s.stack}>
      <p>首个实例固定。可追加同一服务、环境及部署阶段的实例。分组按当前可见成员展开，保存后不会因分组变动而自动换机。</p>
      {groups && <div className={s.field}>按服务器组追加
        <Select aria-label="部署服务器组" placeholder="请选择服务器组" showSearch={{ optionFilterProp: 'label' }}
          options={teams.data?.filter(v => v.servers && !v.retired).map(v => ({ value: v.id, label: v.name + ' · 修订 ' + v.revision }))}
          value={id || undefined} onChange={pick} disabled={busy} />
        {teams.error && <Alert type="warning" title={teams.error} />}
        <div className={s.actions}>
          {matching && <Button size="small" disabled={busy || !matching.length} onClick={() =>
            change([...new Set([...more, ...matching.map(v => v.id)])])}>追加匹配实例（{matching.length}）</Button>}
          <Button size="small" onClick={teams.reload} disabled={busy}>刷新服务器组</Button>
        </div>
      </div>}
      <div className={s.field}>其他部署实例
        <Select aria-label="其他部署实例" mode="multiple" showSearch={{ optionFilterProp: 'label' }} value={more} onChange={change}
          disabled={busy} options={available.map(t => ({ value: t.id, label: targetLabel(t, scope) }))} />
      </div>
      <div className={s.actions}>每批最多
        <InputNumber min={1} max={order.length} precision={0} value={Math.min(size, order.length)}
          aria-label="每批实例数" disabled={busy} onChange={v => resize(v ?? 1)} /> 个实例并行执行
      </div>
      {order.map((t, i) => <div className={s.row} key={t.id}>
        <Tag>第 {Math.floor(i / size) + 1} 批</Tag><div className={s.grow}>{targetLabel(t, scope)}</div>
        {i > 0 && <div className={s.actions}>
          <Button size="small" disabled={busy || i === 1} onClick={() => move(i - 1, -1)}>上移</Button>
          <Button size="small" disabled={busy || i === order.length - 1} onClick={() => move(i - 1, 1)}>下移</Button>
        </div>}
      </div>)}
      <span>一批失败后不会继续下一批。已执行的部署需要分别核对。</span>
    </div>}
  </div>
}
