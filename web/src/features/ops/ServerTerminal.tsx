import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Modal, Radio, Select, Tag } from 'antd'
import { Failure, type Client, reason } from '../../api/client'
import type { Device, OpsDiagnosticChange, OpsDiagnosticReceipt, Server, Ticket } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { connected } from '../../patterns/deviceSession'
import { PageLink } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import s from '../../patterns/Fields.module.css'
import terminal from './Terminal.module.css'

type Props = { client: Client; servers: Server[]; agents?: Device[]; now: number; ssh: boolean; close: () => void }
type Review = { change: OpsDiagnosticChange; ticket: Ticket }
type Row = OpsDiagnosticReceipt
const commands = [
  { value: 'uptime', label: '运行时长' }, { value: 'kernel', label: '系统版本' }, { value: 'disk', label: '系统盘用量' },
]
const states: Record<string, string> = {
  ready: '预检通过', offline: '离线', rejected: '已拒绝', queued: '排队中', offered: '待开始', running: '处理中',
  success: '成功', failed: '失败', timeout: '已超时', unknown: '结果未知', cancelled: '已取消',
}
const reasons: Record<string, string> = {
  revision: '服务器修订已变化，请刷新后重选。', permission: '缺少本机运维命令授权。', policy: '命令未在当前策略开放。',
  protected: '生产主机保护已阻断操作。', ssh: '核对 SSH 主机信任、使用授权、凭据版本和生产保护。',
  capability: '请核对设备入口、内置服务器版本和本机 --diagnostics 开关。', identity: '请检查登记、准入和撤销状态。',
  offline: '本次不会排队补发。', busy: '已有诊断在处理，请先核对该机回执。', changed: '执行前的通道、策略或授权已变化。',
  expired: '超时前未开始执行。', receipt: '未收到确定结果，请核对原回执。', interrupted: '空间停用或恢复，禁止补发。',
  operator: '执行前已取消。',
}
const pending = (v: Row) => ['queued', 'offered', 'running'].includes(v.status)
const channelName = (v: string) => v === 'agent' ? '节点代理' : 'SSH'

function Receipt({ row: v, busy, read, cancel }: {
  row: Row; busy: boolean; read: () => void; cancel: () => void
}) {
  return <div className={s.stack}>
    <div className={s.actions}>
      <strong className={s.grow}>{v.name} · {channelName(v.channel)}</strong>
      <Tag color={v.status === 'ready' || v.status === 'success' ? 'green' : pending(v) ? 'blue' : 'orange'}>{states[v.status]}</Tag>
    </div>
    <div className={s.muted}>节点 {v.nodeId} · 修订 {v.nodeRevision} · 能力 v{v.capability} · 策略修订 {v.policyRevision}
      {v.channel === 'agent' ? ' · 会话代次 ' + v.generation : ' · SSH 修订 ' + v.bindingRevision}</div>
    {v.reason && <span>{reasons[v.reason]}</span>}
    <div className={terminal.terminal}>
      <div className={terminal.bar}><strong>{v.command}</strong>{v.createdAt ? new Date(v.createdAt).toLocaleString() : '只读 · 无参数 · 限时 8 秒'}</div>
      {v.output && <pre className={terminal.output} dir="ltr">{v.output}</pre>}
    </div>
    {v.createdAt > 0 && <>
      <span className={s.code}>操作号 {v.id} · 执行人 {v.member}</span>
      <div className={s.actions}>
        <Button disabled={busy} size="small" onClick={read}>核对本机回执</Button>
        {['queued', 'offered'].includes(v.status) && <Button disabled={busy} size="small" onClick={cancel}>取消本机任务</Button>}
      </div>
    </>}
  </div>
}

// Never retain tickets in navigation state or browser storage. A failed
// submission is followed by a receipt lookup, never another apply request.
export default function ServerTerminal({ client, servers, agents, now, ssh, close }: Props) {
  const action = useAction()
  const [command, select] = useState('uptime')
  const agent = (server: Server) => agents?.find(v => v.node.id === server.id && v.node.revision === server.revision)
  const [channels, choose] = useState<Record<string, string>>(() => Object.fromEntries(servers.map(v => {
    const hasSSH = ssh && v.endpoints.some(e => e.transport === 'ssh')
    if (!ssh || agents && !hasSSH && v.typeId === 'builtin.server') return [v.id, 'agent']
    return [v.id, agents && v.typeId === 'builtin.server' && (!agent(v) || agent(v)?.id) ? '' : 'ssh']
  })))
  const [review, check] = useState<Review>()
  const token = useRef('')
  const [rows, show] = useState<Row[]>([])
  const [batch, open] = useState('')
  const [uncertain, lost] = useState(false)
  const [notice, warn] = useState('')
  const [history, view] = useState('')
  const active = rows.some(pending)
  const count = rows.filter(v => v.status === 'ready').length
  const busy = action.busy
  useEffect(() => () => {
    if (token.current) void client.call('cancelConfirmation', { token: token.current }).catch(() => {})
  }, [client])
  useEffect(() => {
    if (!batch || !active || busy || uncertain || notice) return
    const controller = new AbortController()
    const timer = window.setTimeout(async () => {
      try {
        const page = await client.call('opsDiagnosticRead', { id: batch }, undefined, controller.signal)
        if (!controller.signal.aborted) show(page.items)
      } catch (err) {
        if (controller.signal.aborted) return
        if (err instanceof Failure && err.status === 403) show([])
        warn(reason(err))
      }
    }, 2500)
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [client, batch, rows, active, busy, uncertain, notice])
  function reset() {
    if (token.current) void client.call('cancelConfirmation', { token: token.current }).catch(() => {})
    token.current = ''
    action.clear(); check(undefined); show([]); open(''); view(''); lost(false); warn('')
  }
  function preview(list: Server[]) {
    const change = { requestId: newRequestId(), command, targets: list.map(v => ({
      nodeId: v.id, nodeRevision: v.revision, channel: channels[v.id]!,
    })) }
    void action.run(async () => {
      const page = await client.call('opsDiagnosticPreview', change)
      if (!page.ticket) throw new Error()
      token.current = page.ticket.token
      check({ change, ticket: page.ticket })
      show(page.items)
    })
  }
  function apply() {
    if (!review || !rows.length || !count) return
    const id = rows[0]!.id
    void action.run(async () => {
      token.current = ''
      check(undefined); show([]); open(id)
      try {
        const page = await client.call('opsDiagnosticApply', { change: review.change, token: review.ticket.token })
        show(page.items)
      } catch (err) {
        if (err instanceof Failure && err.status < 500) {
          open('')
          warn(reason(err) + '。请重新预检。')
        } else {
          lost(true)
          warn('提交结果不明，请先核对原操作号。不会自动重新执行。')
        }
      }
    })
  }
  function refresh(row?: Row, cancel = false) {
    const id = row?.id ?? batch
    void action.run(async () => {
      const page = await client.call(cancel ? 'opsDiagnosticCancel' : 'opsDiagnosticRead', { id, nodeId: row?.nodeId })
      const receipt = page.items[0]
      if (row && receipt) show(rows.map(v => v.nodeId === row.nodeId && v.id === row.id ? receipt : v))
      else show(page.items)
      lost(false)
      warn(cancel && receipt?.status !== 'cancelled' ? '任务已开始或已结束，无法取消。请核对回执。' : '')
    })
  }
  function recent(v: Server) {
    void action.run(async () => {
      const page = await client.call('opsDiagnosticRead', { id: '', nodeId: v.id })
      view(v.name); show(page.items)
    })
  }
  const editing = !batch && !review && !history
  return <Modal open title="模拟终端" width={980} onCancel={close} closable={!busy} mask={{ closable: !busy }}
    footer={<div className={s.actions}>
      {editing ? <Button type="primary" disabled={busy || servers.some(v => !channels[v.id])}
        onClick={() => preview(servers)}>预检广播</Button> : <>
        {review && <Button type="primary" disabled={busy || !count} onClick={apply}>确认执行 {count} 台</Button>}
        {batch && <Button disabled={busy} onClick={() => refresh()}>核对批次回执</Button>}
        <Button disabled={busy || uncertain} onClick={reset}>{review ? '返回修改' : '重新选择'}</Button>
      </>}
      <Button disabled={busy} onClick={close}>关闭</Button>
    </div>}>
    <div className={s.stack}>
      {editing && <>
        <div className={s.actions}>
          <strong>只读诊断</strong>
          <Radio.Group aria-label="只读诊断" options={commands} value={command} onChange={e => select(e.target.value)} disabled={busy} />
        </div>
        <span className={s.muted}>每台只走一个通道。先预检，再确认。自定义 SSH 命令请返回「群体控制」。</span>
        <div className={terminal.grid}>{servers.map(v => {
          const d = agent(v)
          return <div key={v.id} className={s.stack}>
            <div><strong>{v.name}</strong> · 修订 {v.revision}</div>
            <div className={s.field}>接入通道
              <Select aria-label={v.name + ' 接入通道'} disabled={busy} placeholder="选择一个通道" value={channels[v.id] || undefined}
                options={[...(ssh ? [{ value: 'ssh', label: 'SSH' }] : []),
                  ...(agents ? [{ value: 'agent', label: '节点代理' }] : [])]}
                onChange={channel => choose({ ...channels, [v.id]: channel })} />
            </div>
            {channels[v.id] === 'agent' && <span className={s.muted}>{!d?.id ? '未登记或无查阅权限' :
              !connected(d, now) || !d.nodeAgent ? '代理离线' : d.agentDiagnostics ? '已开启诊断 · 会话代次 ' + d.generation : '未开启只读诊断'}</span>}
            <div className={s.actions}>
              <Button disabled={busy || !channels[v.id]} onClick={() => preview([v])}>只发本机</Button>
              <Button disabled={busy} onClick={() => recent(v)}>最近回执</Button>
            </div>
          </div>
        })}</div>
      </>}
      {review && <div className={s.note}>
        <strong>预检通过 {count} / {rows.length} 台 · 只执行通过项</strong>
        <div>执行人 {rows[0]?.member} · 请在 {new Date(review.ticket.expiresAt).toLocaleTimeString()} 前确认。</div>
        <span>命令仅查询本机状态。任务开始后无法撤回，超时或失联均不切换通道。</span>
      </div>}
      {batch && <div role="status" className={s.note}>
        <strong>成功 {rows.filter(v => v.status === 'success').length} 台 · 处理中 {rows.filter(pending).length} 台 ·
          待核对 {rows.filter(v => v.status === 'unknown').length} 台</strong>
        <div className={s.code}>操作号 {batch}</div>
        {!uncertain && rows.some(v => v.id === batch && v.createdAt > 0) &&
          <PageLink to="audit" params={{ cause: batch }} label="查看批次审计" newTab />}
      </div>}
      {history && <strong>{history} · 本人最近 10 条回执{!rows.length && ' · 暂无记录'}</strong>}
      {!!rows.length && <div className={terminal.grid}>{rows.map(v => <Receipt key={v.id + v.nodeId} row={v} busy={busy}
        read={() => refresh(v)} cancel={() => refresh(v, true)} />)}</div>}
      {notice && <Alert type="warning" title={notice} />}
      {action.error && <Alert type="error" title={action.error} />}
    </div>
  </Modal>
}
