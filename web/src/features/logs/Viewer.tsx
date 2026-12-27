import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import type { LogCursor, LogLine, LogSummary } from '../../api/generated'
import { Client, Failure, reason } from '../../api/client'
import { Panel } from '../../ui'
import { useAction } from '../../patterns/useAction'
import s from '../../patterns/Fields.module.css'
import css from './Viewer.module.css'

const notices: Record<string, string> = { rotation: '来源已轮转', truncated: '文件已截断', gap: '记录有缺口' }
const format = (lines: LogLine[]) => lines.map(v => new Date(v.at).toISOString() + '  ' + (notices[v.notice] || v.text)).join('\n')
type Props = { client: Client, source: LogSummary, close: () => void, reload: () => Promise<void> }

export default function Viewer({ client, source, close, reload }: Props) {
  const [filter, type] = useState('')
  const [position, choose] = useState('tail')
  const [request, open] = useState({ filter: '', position: 'tail' })
  const [paused, pause] = useState(false)
  const [lines, set] = useState<LogLine[]>([])
  const [gap, mark] = useState(false)
  const [failure, fail] = useState('')
  const [copied, note] = useState(false)
  const { busy, error, run } = useAction()
  const cursor = useRef<LogCursor | undefined>(undefined)
  const region = useRef<HTMLDivElement>(null)
  const hold = useRef(false)

  useEffect(() => {
    let stopped = false
    let state = ''
    function changed(next: string) {
      if (state !== next) void reload()
      state = next
    }
    let timer: number
    let current: LogCursor | undefined
    const release = (v: LogCursor) => { void client.call('logClose', v).catch(() => {}) }
    async function read() {
      try {
        if (!current) {
          current = await client.call('logOpen', { id: source.id, revision: source.revision, ...request })
          if (stopped) { release(current); return }
          cursor.current = current
        }
        if (hold.current) {
          await client.call('logRenew', current)
          if (!stopped) { fail(''); timer = window.setTimeout(read, 1500) }
          return
        }
        const page = await client.call('logPoll', current)
        if (stopped) return
        fail('')
        changed('ok')
        if (!hold.current) {
          cursor.current = current = page.cursor
          if (page.gap) mark(true)
          if (page.lines.length) set(old => [...old, ...page.lines].slice(-512))
        }
        timer = window.setTimeout(read, page.more ? 250 : 1500)
      } catch (err) {
        if (stopped || client.signal.aborted) return
        changed('error')
        if (err instanceof Failure && [400, 401, 403, 404, 409].includes(err.status)) {
          set([])
          cursor.current = undefined
          if (current) release(current)
          fail('订阅失效或授权变化，记录可能有缺口。请刷新来源并重新订阅。')
        } else {
          fail(reason(err) + '。正在从上次位置重连。')
          timer = window.setTimeout(read, 3000)
        }
      }
    }
    void read()
    return () => {
      stopped = true
      window.clearTimeout(timer)
      cursor.current = undefined
      if (current) release(current)
    }
  }, [source.id, source.revision, client, request, reload])
  useEffect(() => {
    if (region.current && !paused) region.current.scrollTop = region.current.scrollHeight
  }, [lines, paused])
  function restart() {
    set([])
    mark(false)
    fail('')
    note(false)
    pause(hold.current = false)
    open({ filter, position })
  }
  async function deliver(download: boolean) {
    const v = cursor.current
    if (!v) return
    const result = download ? await client.call('logExport', v) : await client.call('logRenew', v)
    if (cursor.current?.token !== v.token) return
    if ('lines' in result) {
      const a = document.createElement('a')
      const link = URL.createObjectURL(new Blob([format(result.lines)], { type: 'text/plain;charset=utf-8' }))
      a.href = link
      a.download = 'matrestra-' + source.id + '.log'
      a.click()
      window.setTimeout(() => URL.revokeObjectURL(link), 3000)
    } else {
      await navigator.clipboard.writeText(format(lines))
      note(true)
    }
  }
  return <Panel title={source.name} extra={<Button onClick={close}>关闭查看</Button>}>
    <div className={s.stack}>
      <div className={s.fields}>
        <Select aria-label="开始位置" value={position} options={[{ value: 'tail', label: '最近 100 条' }, { value: 'start', label: '窗口起点' }]} onChange={choose} />
        {source.canFilter && <Input allowClear maxLength={128} aria-label="筛选日志" placeholder="关键词" value={filter} onChange={e => type(e.target.value)} onPressEnter={restart} />}
      </div>
      <div className={s.actions}>
        <Button onClick={restart}>重新订阅</Button>
        <Button onClick={() => pause(hold.current = !paused)}>{paused ? '跟随日志' : '暂停跟随'}</Button>
        <Tag>{paused ? '已暂停' : '跟随日志'}</Tag>
      </div>
      {gap && <Alert type="warning" title="记录有缺口，部分内容已过期、轮转或截断。" />}
      {(failure || error) && <Alert type="error" title={failure || error} />}
      {!failure && <div ref={region} tabIndex={0} role="region" aria-label="脱敏记录" className={css.window}>
        {!lines.length && '等待新记录…'}
        {lines.map(v => <div key={v.sequence}><time>{new Date(v.at).toLocaleTimeString()}</time>{v.notice ? <strong>{notices[v.notice]}</strong> : v.text}</div>)}
      </div>}
      <div className={s.actions}>
        <Button disabled={!!failure || !lines.length || busy} onClick={() => void run(() => deliver(false))}>复制脱敏内容</Button>
        {source.canExport && <Button disabled={!!failure || !lines.length || busy} onClick={() => void run(() => deliver(true))}>导出窗口</Button>}
        {copied && <span role="status">已复制</span>}
      </div>
      <div className={s.muted}>保留最近 512 条。暂停时仍会核对权限，超过一分钟未连接需重新订阅。</div>
    </div>
  </Panel>
}
