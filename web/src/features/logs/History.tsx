import { useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { Client } from '../../api/client'
import type { LogHistoryQuery, LogSummary } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel } from '../../ui'
import { clock, level, notices } from './logLine'
import s from '../../patterns/Fields.module.css'
import css from './Viewer.module.css'

type Props = { client: Client; source: LogSummary; close: () => void }
const levels = [
  { value: '', label: '全部级别' }, { value: 'normal', label: '普通' },
  { value: 'warning', label: '警告' }, { value: 'error', label: '错误' },
]

export default function History({ client, source, close }: Props) {
  const ref = { id: source.id, revision: source.revision }
  const [filter, search] = useState('')
  const [severity, select] = useState('')
  const [from, since] = useState('')
  const [until, to] = useState('')
  const [query, set] = useState<LogHistoryQuery>(ref)
  const [pages, track] = useState<number[]>([])
  const before = pages.at(-1)
  const result = useQuery(client, 'logHistory', { ...query, before })
  const start = from ? Date.parse(from) : 0
  const end = until ? Date.parse(until) + 999 : 0
  const wrong = !Number.isFinite(start + end) || start < 0 || end < 0 || !!end && start > end
  const invalid = new TextEncoder().encode(filter).length > 128 || /\p{Cc}/u.test(filter)
  const page = result.data
  function refresh(q: LogHistoryQuery) {
    set(q)
    track([])
    result.reload()
  }
  return <Panel title={'历史日志 · ' + source.name} extra={<Button onClick={close}>关闭历史</Button>}>
    <div className={s.stack}>
      {source.canFilter && <>
        <div className={css.filters}>
          <Select aria-label="历史日志级别" value={severity} options={levels} onChange={select} />
          <label>从<Input aria-label="历史开始时间" type="datetime-local" step={1} value={from} onChange={e => since(e.target.value)} /></label>
          <label>至<Input aria-label="历史结束时间" type="datetime-local" step={1} value={until} onChange={e => to(e.target.value)} /></label>
          <label>关键词<Input aria-label="历史关键词" placeholder="搜索脱敏内容" allowClear value={filter} onChange={e => search(e.target.value)} /></label>
          <Button type="primary" disabled={wrong || invalid} onClick={() => refresh({ ...ref, from: start, until: end, level: severity, filter })}>查询历史</Button>
          <Button onClick={() => { search(''); select(''); since(''); to(''); refresh(ref) }}>清空筛选</Button>
        </div>
        {wrong && <Alert type="warning" title="请核对开始与结束时间。" />}
        {invalid && <Alert type="warning" title="关键词最多 128 字节，不能包含控制字符。" />}
      </>}
      <div className={s.actions}>
        <span className={s.muted}>保留 {source.retentionDays} 天 · 按采集顺序从新到旧 · 本机时间{source.canFilter && ' · 级别按文本推断'}</span>
        <Button onClick={() => refresh(query)}>回到最新</Button>
        <Button disabled={!pages.length} onClick={() => track(pages.slice(0, -1))}>较新一页</Button>
        <Button disabled={!page?.before} onClick={() => page?.before && track([...pages, page.before])}>较早一页</Button>
      </div>
      {result.error ? <Alert type="error" title={result.error} /> : !page ? <LoadState state="loading" /> :
        !page.lines.length ? <Alert type="info" title={page.before ? '这段记录没有匹配项，可继续查较早一页。' :
          '未找到匹配记录。留存从开启后开始，时间范围之外的记录会过期。'} /> :
          <div className={css.console}>
            <div key={JSON.stringify([query, before])} role="region" aria-label="历史脱敏记录" tabIndex={0} className={css.window}>
              {page.lines.map(v => <div key={v.sequence} data-level={level(v)} className={css.line}>
                <time dateTime={new Date(v.at).toISOString()}>{clock.format(v.at)}</time>
                <span>{v.notice ? <strong>{notices[v.notice]}</strong> : v.text}</span>
              </div>)}
            </div>
          </div>}
    </div>
  </Panel>
}
