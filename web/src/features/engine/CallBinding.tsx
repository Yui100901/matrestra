import { useState } from 'react'
import { Alert, Button, Select } from 'antd'
import type { Client } from '../../api/client'
import type { GraphInput } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import type { ChainScope } from './ProjectScope'
import s from '../../patterns/Fields.module.css'

export default function CallBinding({ client, project, inputs, update, children }: {
  client: Client; project: ChainScope; inputs: GraphInput[]; update: (next: GraphInput[]) => void; children: React.ReactNode
}) {
  const [advanced, toggle] = useState(inputs.some(v => !!v.from))
  const graph = inputs.find(i => i.name === 'graph')?.value
  const entry = inputs.find(i => i.name === 'entry')?.value
  const graphs = project.graphs.filter(g => g.latest && g.id !== project.current)
  const selected = graphs.find(g => g.id === graph)
  const live = useQuery(client, 'graphVersion', { id: selected?.id ?? '', version: selected?.latest ?? 0 }, !!selected && !advanced)
  const entries = live.data?.plan.draft.nodes.filter(n => n.type === 'engine.start' && n.sources?.includes('FLOW_CALL'))
  function select(id?: string, start?: string) {
    update([...(id ? [{ name: 'graph', value: id }] : []), ...(start ? [{ name: 'entry', value: start }] : [])])
  }
  return <>
    <div className={s.actions}>
      <strong>子流调用</strong>
      <Button size="small" onClick={() => toggle(!advanced)}>{advanced ? '按项目选择' : '高级绑定'}</Button>
      <Button size="small" onClick={() => { project.refreshGraphs(); live.reload() }}>刷新子流</Button>
    </div>
    {advanced ? children : <>
      <div className={s.field}>已发布子流
        <Select aria-label="已发布子流" value={graph || undefined} allowClear showSearch={{ optionFilterProp: 'label' }}
          options={graphs.map(v => ({ value: v.id, label: v.name + ' · v' + v.latest }))} onChange={id => select(id)} />
      </div>
      <div className={s.field}>调用入口
        <Select aria-label="调用入口" value={entry || undefined} disabled={!entries?.length}
          options={entries?.map(n => ({ value: n.id, label: (n.label || n.id) + ' · ' + n.id }))}
          onChange={value => select(graph ?? undefined, value ?? undefined)} />
      </div>
      {(live.error || graph && !selected || entries && (!entries.length || entry && !entries.some(v => v.id === entry))) &&
        <Alert type="warning" title={live.error || '指定子流或入口不可用。请在子流开始节点允许“执行图调用”，发布后刷新。'} />}
    </>}
    <div className={s.note}>
      父图发布后，在子流的触发规则中选择此父图版本并启用调用规则。调用仅启动子流，成功表示已受理，请单独查看子流结果。
      {selected && <a href={'/console/projects?tab=delivery&project=' + encodeURIComponent(project.id) + '&panel=chains&chain=' + selected.id}
        target="_blank" rel="noopener noreferrer">打开子流</a>}
    </div>
  </>
}
