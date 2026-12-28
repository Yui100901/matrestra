import { useState } from 'react'
import { Button, Input, Select } from 'antd'
import type { OpsSummary, Server } from '../../api/generated'
import { actions } from './Definition'
import { Runs } from './Plan'
import s from '../../patterns/Fields.module.css'

export default function RunHistory({ items, servers, state }: {
  items: OpsSummary[]; servers: Server[]; state: (v: OpsSummary) => string | undefined
}) {
  const [term, search] = useState('')
  const [source, classify] = useState('')
  const [status, choose] = useState('')
  const [page, go] = useState(0)
  const names = new Map(servers.map(s => [s.id, s.name]))
  const key = term.trim().toLowerCase()
  const shown = items.filter(v => {
    const group = v.hostNode ? 'host' : v.due ? 'scheduled' : 'batch'
    if (source && source !== group) return false
    if (status === 'active' && v.status !== 'running') return false
    if (status === 'attention' && (v.stopped || !(v.failed || v.unconfirmed || ['paused', 'review', 'blocked'].includes(v.status)))) return false
    if (status === 'done' && (v.status !== 'success' || !!v.stopped)) return false
    if (status === 'stopped' && !v.stopped && v.status !== 'stopped') return false
    return !key || [v.id, v.name, v.planId, actions[v.kind], state(v), v.hostNode, names.get(v.hostNode ?? '')]
      .some(x => x?.toLowerCase().includes(key))
  })
  const size = 10
  const offset = Math.min(page, Math.max(0, Math.ceil(shown.length / size) - 1))
  function clear() { search(''); choose(''); classify(''); go(0) }
  const options = (items: Record<string, string>) => Object.entries(items).map(([value, label]) => ({ value, label }))
  return <div className={s.stack}>
    <Input aria-label="搜索执行历史" value={term} placeholder="任务名称、编号、方案编号或单机名称" allowClear
      onChange={event => { search(event.target.value); go(0) }} />
    <div className={s.fields}>
      <Select aria-label="筛选执行来源" value={source} onChange={v => { classify(v); go(0) }}
        options={options({ '': '全部来源', host: '单机命令', batch: '手动批次', scheduled: '计划触发' })} />
      <Select aria-label="筛选运行结果" value={status} onChange={v => { choose(v); go(0) }}
        options={options({ '': '全部结果', active: '执行中', attention: '异常或待处理', done: '成功', stopped: '已结束' })} />
    </div>
    <div className={s.actions}>
      <span role="status">近期记录匹配 {shown.length} / {items.length}</span>
      {(term || status || source) && <Button onClick={clear}>清除历史筛选</Button>}
      {shown.length > size && <>
        <Button disabled={!offset} onClick={() => go(offset - 1)}>上一页运行</Button>
        <span>运行第 {offset + 1} 页</span>
        <Button disabled={(offset + 1) * size >= shown.length} onClick={() => go(offset + 1)}>下一页运行</Button>
      </>}
    </div>
    <Runs runs={shown.slice(offset * size, offset * size + size)} state={state} />
  </div>
}
