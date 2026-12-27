import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import { ArrowDownOutlined, ClearOutlined, PauseOutlined, PlayCircleOutlined, SearchOutlined } from '@ant-design/icons'
import type { LogCursor, LogLine, LogSummary } from '../../api/generated'
import { Client, Failure, reason } from '../../api/client'
import { Panel } from '../../ui'
import { useAction } from '../../patterns/useAction'
import s from '../../patterns/Fields.module.css'
import css from './Viewer.module.css'

const clock = new Intl.DateTimeFormat('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })

function level(v: LogLine) {
  if (v.notice) return 'notice'
  if (/\b(error|fatal|panic|exception|err|failed|critical)\b|错误|失败|异常|\bstatus=5\d\d\b/i.test(v.text)) return 'error'
  if (/\b(warn|warning|timeout|degraded)\b|告警|超时|\bstatus=4\d\d\b/i.test(v.text)) return 'warning'
  return 'normal'
}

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
  const [severity, narrow] = useState('')
  const [from, since] = useState('')
  const [to, until] = useState('')
  const [updated, received] = useState(0)
  const [wrap, wrapping] = useState(true)
  const start = from ? Date.parse(from) : 0
  const end = to ? Date.parse(to) + 999 : Infinity
  const wrongRange = !(start <= end)
  const invalid = new TextEncoder().encode(filter).length > 128 || /\p{Cc}/u.test(filter)
  const keep = (v: LogLine) => !source.canFilter ||
    (v.at >= start && v.at <= end && (!severity || severity === level(v) || !!v.notice))
  const visible = lines.filter(keep)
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
          received(Date.now())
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
  }, [lines, paused, from, to, severity, wrap])
  function follow(enabled: boolean) {
    hold.current = !enabled
    pause(!enabled)
  }
  function restart() {
    if (invalid) return
    received(0)
    set([])
    mark(false)
    fail('')
    note(false)
    follow(true)
    open({ filter, position })
  }
  async function deliver(download: boolean) {
    const v = cursor.current
    if (!v) return
    const result = download ? await client.call('logExport', v) : await client.call('logRenew', v)
    if (cursor.current?.token !== v.token) return
    if ('lines' in result) {
      const a = document.createElement('a')
      const link = URL.createObjectURL(new Blob([format(result.lines.filter(keep))], { type: 'text/plain;charset=utf-8' }))
      a.href = link
      a.download = 'matrestra-' + source.id + '.log'
      a.click()
      window.setTimeout(() => URL.revokeObjectURL(link), 3000)
    } else {
      await navigator.clipboard.writeText(format(visible))
      note(true)
    }
  }
  return <Panel title={source.name} extra={<Button onClick={close}>关闭查看</Button>}>
    <div className={s.stack}>
      <div className={css.controls}>
        <Select aria-label="开始位置" value={position} options={[{ value: 'tail', label: '最近 100 条' }, { value: 'start', label: '窗口起点' }]} onChange={choose} />
        {source.canFilter && <Input prefix={<SearchOutlined />} allowClear maxLength={128} aria-label="筛选日志"
          placeholder="关键词，回车重新订阅" value={filter} status={invalid ? 'error' : undefined}
          onChange={e => type(e.target.value)} onPressEnter={restart} />}
        <Button onClick={restart} disabled={invalid}>重新订阅</Button>
      </div>
      {source.canFilter && <>
        {invalid && <span role="alert" className={s.problem}>关键词不能超过 128 字节，不能包含控制字符。</span>}
        <div className={css.filters}>
          <Select aria-label="按日志级别筛选" value={severity} onChange={narrow}
            options={[{ value: '', label: '全部级别' }, { value: 'error', label: '错误' }, { value: 'warning', label: '警告' }, { value: 'normal', label: '其他记录' }]} />
          <label>从<Input aria-label="日志开始时间" type="datetime-local" step={1} value={from} onChange={e => since(e.target.value)} /></label>
          <label>至<Input aria-label="日志结束时间" type="datetime-local" step={1} value={to} onChange={e => until(e.target.value)} /></label>
          {(from || to || severity) && <Button type="text" aria-label="重置范围" icon={<ClearOutlined />} onClick={() => { narrow(''); since(''); until('') }}>重置范围</Button>}
        </div>
        {wrongRange && <span className={s.problem} role="alert">开始时间不能晚于结束时间。</span>}
      </>}
      {gap && <Alert type="warning" title="记录有缺口，部分内容已过期、轮转或截断。" />}
      {(failure || error) && <Alert type="error" title={failure || error} />}
      <div className={css.console}>
        <div className={css.bar}>
          <Tag color={failure ? 'error' : paused ? 'warning' : updated ? 'green' : 'default'}>
            {failure ? '读取异常' : paused ? '已暂停' : updated ? '实时' : '连接中'}
          </Tag>
          <span>显示 {visible.length} / {lines.length}</span>
          {updated > 0 && <span>最近读取 {new Date(updated).toLocaleTimeString()}</span>}
          {request.filter && <span>关键词「{request.filter}」</span>}
          <div className={css.tools}>
            <Button size="small" onClick={() => wrapping(!wrap)} aria-pressed={wrap}>{wrap ? '取消换行' : '自动换行'}</Button>
            <Button size="small" aria-label={paused ? '跟随日志' : '暂停跟随'} icon={paused ? <PlayCircleOutlined /> : <PauseOutlined />} onClick={() => follow(paused)}>
              {paused ? '跟随日志' : '暂停跟随'}
            </Button>
            <Button size="small" icon={<ArrowDownOutlined />} onClick={() => {
              if (region.current) region.current.scrollTop = region.current.scrollHeight
            }}>到底部</Button>
          </div>
        </div>
        {!failure && <div ref={region} tabIndex={0} role="region" aria-label="脱敏记录"
          className={css.window} data-wrap={wrap}
          onScroll={e => {
            const el = e.currentTarget
            if (!paused && el.scrollHeight - el.clientHeight - el.scrollTop > 36) follow(false)
          }}>
          {!visible.length && <span className={css.empty}>{lines.length ? '当前窗口没有符合条件的记录。' : '等待新记录…'}</span>}
          {visible.map(v => <div key={v.sequence} data-level={level(v)} className={css.line}>
            <time dateTime={new Date(v.at).toISOString()}>{clock.format(v.at)}</time>
            <span>{v.notice ? <strong>{notices[v.notice]}</strong> : v.text}</span>
          </div>)}
        </div>}
      </div>
      <div className={s.actions}>
        <Button disabled={!!failure || !visible.length || busy} onClick={() => void run(() => deliver(false))}>复制脱敏内容</Button>
        {source.canExport && <Button disabled={!!failure || !visible.length || busy} onClick={() => void run(() => deliver(true))}>导出窗口</Button>}
        {copied && <span role="status">已复制</span>}
        <span className={s.muted}>保留最近 512 条，向上滚动暂停跟随。{source.canFilter && '级别按文本推断，时间筛选仅作用于当前窗口。'}</span>
      </div>
    </div>
  </Panel>
}
