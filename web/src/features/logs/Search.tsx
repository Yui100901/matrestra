import { useEffect, useState } from 'react'
import { Button, Input } from 'antd'
import type { LogCursor, LogLine, LogSummary } from '../../api/generated'
import { Client, Failure } from '../../api/client'
import ResourceName from '../../patterns/ResourceName'
import s from '../../patterns/Fields.module.css'

type Request = { rows: LogSummary[]; filter: string; generation: number }
type Result = { lines: LogLine[]; more?: boolean; gap?: boolean; error?: string }
const unavailable = '读取权限或来源已变化，请刷新来源。'
const blocked = (e: unknown) => e instanceof Failure && [401, 403, 404, 409].includes(e.status)

function Matches({ client, request }: { client: Client; request: Request }) {
  const [results, set] = useState<Record<string, Result>>({})
  const [expired, expire] = useState(false)
  useEffect(() => {
    const abort = new AbortController()
    const { signal } = abort
    const active = new Map<string, LogCursor>()
    const timers = new Set<number>()
    const release = (id: string) => {
      const cursor = active.get(id)
      active.delete(id)
      if (cursor) void client.call('logClose', cursor).catch(() => {})
    }
    function display(id: string, result: Result) {
      if (!signal.aborted && !client.signal.aborted) set(old => ({ ...old, [id]: result }))
    }
    // Hits are visible for at most a minute. As with a paused viewer,
    // revalidate their exact subscriptions without pulling more records.
    function renew(id: string, cursor: LogCursor) {
      const timer = window.setTimeout(async () => {
        timers.delete(timer)
        try {
          await client.call('logRenew', cursor, undefined, signal)
          if (!signal.aborted) renew(id, cursor)
        } catch {
          display(id, { lines: [], error: '无法核对读取权限，已清除结果。' })
          release(id)
        }
      }, 5000)
      timers.add(timer)
    }
    const queue = [...request.rows]
    async function worker() {
      while (!signal.aborted && !client.signal.aborted) {
        const row = queue.shift()
        if (!row) break
        const { id, revision } = row
        let keep = false
        try {
          // Let a late open return its token, so cancellation can close it too.
          const cursor = await client.call('logOpen', { id, revision, filter: request.filter, position: 'tail' })
          active.set(id, cursor)
          if (signal.aborted) return
          const page = await client.call('logPoll', cursor, undefined, signal)
          if (signal.aborted) return
          const lines = page.lines.filter(v => !v.notice)
          display(id, { lines: lines.slice(0, 5), more: page.more || lines.length > 5, gap: page.gap })
          if (lines.length) {
            keep = true
            renew(id, page.cursor)
          }
        } catch (e) {
          display(id, { lines: [], error: blocked(e) ? unavailable : '暂时无法采集，请重试或检查来源。' })
        } finally {
          if (!keep) release(id)
        }
      }
    }
    function stop() {
      abort.abort()
      for (const timer of timers) window.clearTimeout(timer)
      for (const id of active.keys()) release(id)
    }
    const timeout = window.setTimeout(() => { stop(); set({}); expire(true) }, 60000)
    void worker()
    void worker()
    return () => { window.clearTimeout(timeout); stop() }
  }, [client, request])
  if (expired) return <span role="status">检索结果已过期，请重新检索。</span>
  return <div role="region" aria-label="跨源检索结果">
    <span className={s.muted} role="status">已检索 {Object.keys(results).length} / {request.rows.length} 个来源 · 结果保留 1 分钟</span>
    {request.rows.map(row => {
      const result = results[row.id]
      return <div key={row.id} className={s.row} data-list-row={row.id}>
        <div className={s.grow}>
          <ResourceName to="logs" name={row.name} params={{ source: row.id }} />
          {!result ? ' · 检索中…' : result.error ? <div role="alert">{result.error}</div> : <>
            {!result.lines.length && ' · 本次窗口未匹配'}
            {result.lines.map(line => <div className={s.code} key={line.sequence}>
              <time>{new Date(line.at).toLocaleString()}</time>　{line.text}
            </div>)}
            {result.gap && <div>记录有缺口</div>}
            {result.more && <div>还有记录，请进入来源查看。</div>}
          </>}
        </div>
      </div>
    })}
  </div>
}

export default function Search({ client, rows }: { client: Client; rows: LogSummary[] }) {
  const [keyword, change] = useState('')
  const [request, start] = useState<Request>()
  const allowed = rows.filter(v => v.available && v.canFilter)
  if (!allowed.length) return null
  const filter = keyword.trim()
  const invalid = new TextEncoder().encode(filter).length > 128 || /\p{Cc}/u.test(filter)
  function search() {
    if (filter && !invalid) start(previous => ({ rows: allowed, filter, generation: (previous?.generation ?? 0) + 1 }))
  }
  return <div className={s.note}>
    <div className={s.stack}>
      <div className={s.actions}>
        <div className={s.grow}>
          <Input aria-label="跨源检索关键词" placeholder="在脱敏记录中查找" allowClear value={keyword} maxLength={128}
            onChange={e => { change(e.target.value); start(undefined) }} onPressEnter={search} />
        </div>
        <Button onClick={search} disabled={!filter || invalid}>跨源检索</Button>
        {request && <Button onClick={() => start(undefined)}>清除结果</Button>}
      </div>
      {invalid ? <span role="alert">关键词不能超过 128 字节，不能包含控制字符。</span> :
        <div className={s.muted}>检索当前页有权筛选的 {allowed.length} 个来源。每个来源读取最近一页，显示最多 5 条匹配。</div>}
      {request && <Matches key={request.generation} client={client} request={request} />}
    </div>
  </div>
}
