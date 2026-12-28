import { useState } from 'react'
import { Button, Input, Select } from 'antd'
import type { LogSummary } from '../../api/generated'
import { collection, Description } from './Source'
import Search from './Search'
import { useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import type { Context } from '../account/Workspace'
import { useQuery } from '../../patterns/useQuery'
import { has } from '../inventory/labels'
import css from './Viewer.module.css'
import { labels } from './sources'
import { useSavedRuns } from './RunTarget'
import s from '../../patterns/Fields.module.css'

const size = 10
const states = [
  { value: '', label: '全部状态' }, { value: 'follow', label: '后台采集' }, { value: 'warning', label: '待处理' }, { value: 'on', label: '可采集' },
  ...Object.entries(collection).map(([value, label]) => ({ value, label })),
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
  const service = kind === 'service'
  const host = kind === 'file' || kind === 'journal' || kind === 'container' && items.some(v=>v.kind==='container' && v.target.startsWith('server.'))
  const services = useQuery(client, 'serviceList', undefined, service && has(account, 'services.read'))
  const hosts = useQuery(client, 'nodeList', undefined, host && has(account, 'nodes.read'))
  const resources = service ? services.data?.items : hosts.data?.filter(v => v.kind === 'server' && !v.retired)
  const warning = (v: LogSummary) => ['failed', 'denied', 'offline', 'unavailable'].includes(v.collectionState)
  const summary = [
    { key: '', label: '全部来源', count: items.length },
    { key: 'on', label: '可采集', count: items.filter(v => v.available).length },
    { key: 'follow', label: '后台采集', count: items.filter(v => v.follow).length },
    { key: 'warning', label: '待处理', count: items.filter(warning).length },
  ]
  const matches = items.filter(v => (!kind || v.kind === kind)
    && (!filter || (filter === 'on' ? v.available : filter === 'follow' ? v.follow : filter === 'warning' ? warning(v) : filter === v.collectionState))
    && (!term || [v.name, v.target, v.selector, v.id, labels[v.kind]].some(part => part?.toLowerCase().includes(term))))
  const start = Math.min(offset, Math.max(0, Math.floor((matches.length - 1) / size) * size))
  const rows = matches.slice(start, start + size)
  const runs = useSavedRuns({ client, account }, rows)
  useListPosition(memory, true, { keyword, filter, kind, offset: start })
  return <div className={s.stack}>
    <div className={css.metrics}>
      {summary.map(v => <button key={v.key} type="button" aria-pressed={filter === v.key}
        onClick={() => { status(v.key); move(0) }}>
        <span>{v.label}</span><strong>{v.count}</strong>
      </button>)}
    </div>
    <div className={s.fields}>
      <label className={s.field}>查找日志源<Input allowClear value={keyword} aria-label="查找日志源" placeholder="名称、编号或采集位置"
        onChange={e => { search(e.target.value); move(0) }} /></label>
      <div className={s.field}>来源类型<Select aria-label="筛选来源类型" value={kind}
        options={[{ value: '', label: '全部类型' }, ...kinds.map(value => ({ value, label: labels[value] ?? value }))]}
        onChange={value => {
          if (resources?.some(r => r.id === keyword)) search('')
          pick(value)
          move(0)
        }} /></div>
      {!!resources?.length && <div className={s.field}>{service ? '服务' : '服务器'}
        <Select aria-label={service ? '定位服务' : '定位服务器'} allowClear placeholder="查找已登记目标"
          value={resources.find(r => r.id === keyword)?.id} showSearch={{ optionFilterProp: 'label' }}
          options={resources.filter(r => items.some(v => v.kind === kind && v.target === (kind === 'container' ? 'server.' : '') + r.id))
            .map(r => ({ label: r.name + ' · ' + r.id.slice(-8), value: r.id }))}
          onChange={value => { search(value ?? ''); move(0) }} />
      </div>}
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
    <Search key={JSON.stringify([keyword, filter, kind, start, rows.map(v => [v.id, v.revision, v.available, v.canFilter])])}
      client={client} rows={rows} />
    {rows.map(v => <div key={v.id} data-list-row={v.id} className={s.row} role="group" aria-label={'日志源 ' + v.name}>
      <Description item={v} batch={runs} />
      {v.available && <Button onClick={() => watch(v)}>查看日志</Button>}
      {v.canManage && <Button onClick={() => edit(v)}>设置</Button>}
    </div>)}
  </div>
}
