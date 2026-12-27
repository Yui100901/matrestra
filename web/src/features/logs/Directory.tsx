import { useState } from 'react'
import { Button, Input, Select, Tag } from 'antd'
import type { LogSummary } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import type { Context } from '../account/Workspace'
import { labels } from './sources'
import { SavedRun, useSavedRuns } from './RunTarget'
import s from '../../patterns/Fields.module.css'

const size = 10
const states = [
  { value: '', label: '全部状态' }, { value: 'on', label: '可采集' },
  { value: 'off', label: '已停用' }, { value: 'unavailable', label: '需核对' },
]

type Props = Pick<Context, 'client' | 'account'> & {
  items: LogSummary[]; watch: (item: LogSummary) => void; edit: (item: LogSummary) => void
}

export default function Directory({ items, watch, edit, client, account }: Props) {
  const { memory } = useNavigation()
  const [keyword, search] = useState(memory.filters?.keyword ?? '')
  const [filter, status] = useState(memory.filters?.filter ?? '')
  const [kind, pick] = useState(memory.filters?.kind ?? '')
  const [offset, move] = useState(memory.filters?.offset ?? 0)
  const term = keyword.trim().toLowerCase()
  const kinds = [...new Set(items.map(v => v.kind))]
  const matches = items.filter(v => (!kind || v.kind === kind)
    && (!filter || filter === (v.available ? 'on' : v.enabled ? 'unavailable' : 'off'))
    && (!term || [v.name, v.target, v.selector, v.id, labels[v.kind]].some(part => part?.toLowerCase().includes(term))))
  const start = Math.min(offset, Math.max(0, Math.floor((matches.length - 1) / size) * size))
  const rows = matches.slice(start, start + size)
  const runs = useSavedRuns({ client, account }, rows)
  useListPosition(memory, true, { keyword, filter, kind, offset: start })
  return <div className={s.stack}>
    <div className={s.fields}>
      <label className={s.field}>查找日志源<Input allowClear value={keyword} aria-label="查找日志源" placeholder="名称、编号或采集位置"
        onChange={e => { search(e.target.value); move(0) }} /></label>
      <div className={s.field}>来源类型<Select aria-label="筛选来源类型" value={kind}
        options={[{ value: '', label: '全部类型' }, ...kinds.map(value => ({ value, label: labels[value] ?? value }))]}
        onChange={value => { pick(value); move(0) }} /></div>
      <div className={s.field}>采集状态<Select aria-label="筛选采集状态" options={states} value={filter}
        onChange={value => { status(value); move(0) }} /></div>
    </div>
    <div className={s.actions}>
      <span className={s.muted} role="status">{matches.length ? '显示 ' + (start + 1) + '–' + (start + rows.length) + '，共 ' + matches.length + ' 个来源' : '没有匹配的日志源'}</span>
      {(keyword || kind || filter) && <Button onClick={() => { search(''); pick(''); status(''); move(0) }}>清除筛选</Button>}
      {matches.length > size && <>
        <Button disabled={!start} onClick={() => move(start - size)}>上一页来源</Button>
        <Button disabled={start + size >= matches.length} onClick={() => move(start + size)}>下一页来源</Button>
      </>}
    </div>
    {rows.map(v => <div key={v.id} data-list-row={v.id} className={s.row} role="group" aria-label={'日志源 ' + v.name}>
      <div className={s.grow}>
        <strong>{v.name}</strong> · {labels[v.kind]}
        <div className={s.code}>{v.target} {v.selector}</div>
        {v.kind === 'task' && <SavedRun target={v.target} batch={runs} />}
        {v.kind === 'device' && v.available && v.canFilter && <div>执行图引用 <CopyableID value={v.id + '@' + v.revision} label="复制日志源及修订" />
          {v.notifyCollector && <Tag>采集人接收通知</Tag>}</div>}
        {v.available ? <Tag color="green">可采集</Tag> : <Tag color="orange">{v.enabled ? '请核对采集授权或模块' : '已停用'}</Tag>}
      </div>
      {v.available && <Button onClick={() => watch(v)}>查看日志</Button>}
      {v.canManage && <Button onClick={() => edit(v)}>设置</Button>}
    </div>)}
  </div>
}
