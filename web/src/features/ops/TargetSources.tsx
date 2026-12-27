import { useState } from 'react'
import { Alert, Button, Checkbox, Select } from 'antd'
import type { OpsPlan, Server } from '../../api/generated'
import s from '../../patterns/Fields.module.css'

export default function TargetSources({ servers, plans, apply }: {
  servers: Server[]; plans: OpsPlan[]; apply: (ids: string[]) => void
}) {
  const [id, choose] = useState('')
  const [filters, select] = useState<string[]>([])
  const [skip, exclude] = useState<string[]>([])
  const live = servers.filter(v => !v.retired)
  const tags = [...new Set(live.flatMap(v => v.profile?.tags ?? []))].sort()
  const plan = plans.find(p => p.definition.id === id)?.definition
  const rows = plan ? plan.nodes.flatMap(id => live.find(v => v.id === id) ?? []) :
    filters.length ? live.filter(v => filters.every(tag => v.profile?.tags?.includes(tag))) : []
  const selected = rows.filter(v => !skip.includes(v.id))
  const lost = !!plan && plan.nodes.length !== rows.length
  if (!tags.length && !plans.length) return null
  return <details>
    <summary>从常用方案或标签选取目标</summary>
    <div className={s.stack}>
      {!!plans.length && <div className={s.field}>常用方案<Select allowClear aria-label="复用方案目标" value={id || undefined}
        placeholder="按保存的顺序选取" onChange={v => { choose(v ?? ''); select([]); exclude([]) }}
        options={plans.map(({ definition: v }) => ({ value: v.id, label: v.name + ' · ' + v.nodes.length + ' 台' }))} /></div>}
      {!!tags.length && <div className={s.field}>同时包含标签<Select mode="multiple" aria-label="按服务器标签选取" value={filters}
        placeholder="选择一个或多个标签" onChange={v => { select(v); choose(''); exclude([]) }}
        options={tags.map(tag => ({ value: tag, label: tag }))} /></div>}
      {lost && <Alert type="warning" title="原方案中存在已移除或不可见的服务器，请核对后重新选择。" />}
      {!rows.length && !!filters.length && <span>当前没有符合全部标签的服务器。</span>}
      {!!rows.length && <>
        {rows.map(v => <div key={v.id}>
          <Checkbox checked={!skip.includes(v.id)} onChange={e => exclude(e.target.checked ? skip.filter(id => id !== v.id) : [...skip, v.id])}>
            {v.name} · {v.id.slice(0, 6)}
          </Checkbox>
        </div>)}
        <div><Button disabled={lost || selected.length === 0 || selected.length > 32}
          onClick={() => apply(selected.map(v => v.id))}>替换当前清单（{selected.length}）</Button></div>
        <div className={s.muted}>仅复制当前选中的主机并重新检查授权。最多 32 台，后续标签变化不会自动调整方案。</div>
      </>}
    </div>
  </details>
}
