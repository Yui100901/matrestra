import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Spin, Tag } from 'antd'
import type { Node, OpsCommandSession, OpsDetail, OpsEcho } from '../../api/generated'
import { type Client, reason } from '../../api/client'
import { PageLink } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { results } from './CommandOutput'
import Broadcast, { type BroadcastRequest } from './Broadcast'
import { manualCopy } from './Versions'
import s from '../../patterns/Fields.module.css'
import terminal from './Terminal.module.css'

type Props = {
  client: Client; detail: OpsDetail; servers: Node[]; disabled: boolean
  preview: (request: BroadcastRequest) => void
}
type Live = { client: Client; run: string; data?: OpsCommandSession; error?: string }

// Poll by receipt cursor. Clear buffered lines immediately when switching
// account, losing the session grant or navigating to another command.
function useSession(client: Client, run: string, revision: number) {
  const [state, update] = useState<Live>()
  useEffect(() => {
    let live = true, timer: number | undefined
    let echo: OpsEcho[] = []
    const poll = async () => {
      try {
        const data = await client.call('opsCommandSession', { run, after: echo.length })
        if (!live || client.signal.aborted) return
        if (data.run !== run || data.after !== echo.length + data.echo.length) throw new Error('会话进度已变化，请重新核对。')
        echo = echo.concat(data.echo)
        update({ client, run, data: { ...data, echo } })
        if (data.status === 'running') timer = window.setTimeout(poll, document.hidden ? 2000 : 450)
      } catch (err) {
        if (live && !client.signal.aborted) update({ client, run, error: reason(err) })
      }
    }
    void poll()
    return () => { live = false; window.clearTimeout(timer) }
  }, [client, run, revision])
  return state?.client === client && state.run === run ? state : undefined
}

function LiveOutput({ lines }: { lines: OpsEcho[] }) {
  const area = useRef<HTMLPreElement>(null)
  const follow = useRef(true)
  useEffect(() => {
    const element = area.current
    if (element && follow.current) element.scrollTop = element.scrollHeight
  }, [lines.length])
  return <pre className={terminal.output} ref={area} dir="ltr" onScroll={event => {
    const el = event.currentTarget
    follow.current = el.scrollHeight - el.scrollTop - el.clientHeight < 30
  }}>{lines.length ? lines.map((v, i) => <span key={i}>{v.output}
    {v.stderr && <span className={terminal.stderr}>{v.stderr}</span>}</span>) : '等待完整输出行…'}</pre>
}

const state: Record<string, string> = { ...results, paused: '已暂停', stopped: '已停止' }

export default function CommandSession({ client, detail, servers, disabled, preview }: Props) {
  const id = detail.summary.id
  const [revision, refresh] = useState(0)
  const response = useSession(client, id, revision)
  const [recipient, focus] = useState(detail.definition.nodes.length === 1 ? detail.definition.nodes[0] ?? '' : '')
  const action = useAction()
  const data = response?.data
  if (response?.error) return <Alert type="warning" title={response.error} description="会话已暂停显示，请核对当前授权和主机配置。"
    action={<Button onClick={() => refresh(n => n + 1)}>重新读取</Button>} />
  if (!data) return <div className={s.row}><Spin />核对命令会话…</div>
  const names = new Map(servers.map(n => [n.id, n.name]))
  const running = data.status === 'running'
  const send = (node?: string) => void action.run(async () => {
    await client.call('opsCommandStop', { run: id, node })
    refresh(n => n + 1)
  })
  const pending = data.targets.filter(v => ['pending', 'inflight'].includes(v.status) && !v.stopping)
  const next = !running && ['success', 'failed', 'stopped'].includes(data.status) && detail.summary.status === data.status &&
    !data.rounds.some(v => ['running', 'review', 'paused'].includes(v.status))
  const nodes = data.definition.nodes
  return <section aria-label="命令会话" className={s.stack}>
    <div className={s.actions}>
      <strong>命令会话 · {detail.definition.command} {detail.definition.preset}</strong>
      <Tag>{state[data.status]}</Tag>
      <span className={s.grow}>{data.targets.length} 台接收</span>
      {running && data.targets.length > 1 && <Button danger loading={action.busy} disabled={disabled || !pending.length}
        onClick={() => send()}>停止全部</Button>}
    </div>
    {!!action.error && <Alert type="warning" title={action.error} />}
    {running && <div className={s.muted}>回显按完整行脱敏。停止请求发出后请等待主机确认，已发生的操作不会撤销。</div>}
    {data.limited && <div className={s.problem}>实时回显已达上限，结束后请核对逐机回执。</div>}
    {nodes.length > 1 && <div className={s.actions}>
      <Button type={!recipient ? 'primary' : 'default'} onClick={() => focus('')}>全部目标（{nodes.length}）</Button>
      {nodes.map(node => <Button key={node} type={recipient === node ? 'primary' : 'default'} onClick={() => focus(node)}>
        {names.get(node) || '服务器'} · {node.slice(0, 6)}
      </Button>)}
    </div>}
    {running && <div className={terminal.grid}>
      {data.targets.filter(v => !recipient || v.node === recipient).map(v => <div key={v.node}>
        <div className={terminal.terminal}>
          <div className={terminal.bar}>
            <strong>{names.get(v.node) || v.node}</strong>
            {v.stopping ? '正在停止' : state[v.status]}
            {pending.some(item => item.node === v.node) && <Button size="small" loading={action.busy}
              disabled={disabled} onClick={() => send(v.node)}>停止本机</Button>}
          </div>
          <LiveOutput lines={data.echo.filter(e => e.node === v.node)} />
        </div>
      </div>)}
    </div>}
    {recipient && !data.targets.some(v => v.node === recipient) && <div className={s.muted}>本轮未向这台服务器发送命令。</div>}
    {next && <Broadcast key={recipient} client={client} servers={servers} session={data.session} recipient={recipient}
      value={manualCopy(data.definition, ' 续发')} disabled={disabled} preview={preview} />}
    {data.rounds.length > 1 && <details>
      <summary>会话记录 · 最近 {data.rounds.length} 轮</summary>
      {data.rounds.map(v => <div key={v.id} className={s.actions}>
        <strong>{v.command} {v.preset}</strong>
        <span className={s.grow}>{new Date(v.at).toLocaleString()} · {v.count} 台 · {state[v.status]}</span>
        {v.id === id ? '当前轮次' : <PageLink to="ops" params={{ run: v.id }} label="查看回执" />}
      </div>)}
    </details>}
  </section>
}
