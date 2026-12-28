import { useEffect, useState } from 'react'
import { Alert, Button, Checkbox, Modal, Tag } from 'antd'
import { SwapOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerOperation } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { active, Code, Summary } from './Common'
import { outcomes } from './Record'
import { executable, prepare, submit, type Attempt, type Receipt } from './imageTransferActions'
import TransferPlan from './TransferPlan'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; projectId: string; hosts: ContainerHost[]; open: (id: string) => void; changed: () => void }

export default function ImageTransfers(props: Props) {
  const [visible, show] = useState(false)
  return <>
    <Button icon={<SwapOutlined aria-hidden />} onClick={() => show(true)}>仓库同步与分发</Button>
    {visible && <Dialog {...props} close={() => show(false)} />}
  </>
}

function Dialog({ client, projectId, hosts, open, changed, close }: Props & { close: () => void }) {
  const [controller, renew] = useState(() => new AbortController())
  const [view, set] = useState<'new' | 'history' | 'preview'>('new')
  const [offset, move] = useState(0)
  const [receipts, display] = useState<Receipt[]>([])
  const [picked, choose] = useState<string[]>([])
  const [progress, report] = useState('')
  const { run, busy, error, clear } = useAction()
  const query = useQuery(client, 'imageTransferHistory', { projectId, id: '', offset }, view === 'history')
  useEffect(() => {
    if (controller.signal.aborted) renew(new AbortController())
    return () => controller.abort()
  }, [controller])
  const history = view === 'history'
  const rows: Receipt[] = history ? (query.data?.items ?? []).map(op => ({ op, label: op.name })) : receipts
  const items = rows.flatMap(row => row.op ? [row.op] : [])
  const selected = items.filter(v => picked.includes(v.id) && executable(v))
  const waiting = items.some(active)
  useEffect(() => {
    if (!waiting || busy) return
    let live = true
    const timer = window.setTimeout(async () => {
      if (history) { query.reload(); return }
      const next = receipts.slice()
      for (const [i, row] of receipts.entries()) {
        if (!live) return
        const op = row.op
        if (!op || !active(op)) continue
        try {
          const response = await client.call('imageTransferHistory', { projectId, id: op.id, offset: 0 }, undefined, controller.signal)
          if (!live) return
          const current = response.items[0]
          if (!current || current.id !== op.id) throw new Error('receipt unavailable')
          next[i] = { label: row.label, op: current }
        } catch {
          next[i] = { label: row.label, error: '无法读取当前回执，请刷新传输记录。' }
        }
      }
      if (live) display(next)
    }, 2500)
    return () => { live = false; window.clearTimeout(timer) }
  }, [busy, waiting, history, receipts, query.data, client, controller, projectId])

  function update(op: ContainerOperation, error?: string) {
    display(list => list.map(r => r.op?.id === op.id ? { label: r.label, op, error } : r))
  }
  function reset(mode: 'new' | 'history', start = 0) {
    set(mode); move(start); report(''); display([]); choose([]); clear()
    if (history && mode === 'history') query.reload()
  }
  function preview(attempts: Attempt[]) {
    void run(async () => {
      set('preview'); display([]); choose([])
      const list: Receipt[] = []
      for (const attempt of attempts) {
        controller.signal.throwIfAborted()
        report('正在预检 ' + (list.length + 1) + ' / ' + attempts.length)
        list.push(await prepare(client, attempt, controller.signal))
        display(list.slice())
      }
      choose(list.flatMap(v => v.op && executable(v.op) ? [v.op.id] : []))
      report('')
    })
  }
  function execute() {
    void run(async () => {
      report('正在逐项提交，已提交的任务会保留在传输记录中。')
      choose([])
      await submit(client, selected, controller.signal, update)
      report('已完成提交核对。执行中的任务会自动刷新回执。')
    })
  }
  const groups = new Map<string, Receipt[]>()
  rows.forEach(row => {
    const batch = row.op?.batchId ?? ''
    groups.set(batch, [...(groups.get(batch) ?? []), row])
  })
  function exit() {
    if (busy) return
    close()
    if (view !== 'new') changed()
  }
  return <Modal open width={800} title="仓库同步与分发" onCancel={exit} closable={!busy} keyboard={!busy} mask={{ closable: false }}
    footer={<div className={s.actions}>
      {view === 'preview' && selected.length > 0 && <Button type="primary" danger={selected.some(v => v.transfer?.replace)}
        disabled={busy} onClick={execute}>确认提交所选 {selected.length} 项</Button>}
      <Button disabled={busy} onClick={exit}>关闭</Button>
    </div>}>
    <div className={s.stack}>
      <div className={s.actions}>
        <Button type={view === 'new' ? 'primary' : 'default'} disabled={busy} onClick={() => reset('new')}>新建传输</Button>
        <Button type={history ? 'primary' : 'default'} disabled={busy} onClick={() => reset('history')}>我的传输记录</Button>
        {history && <Button disabled={busy} onClick={query.reload}>刷新回执</Button>}
      </div>
      {(error || query.error) && <Alert type="error" title={error || query.error} />}
      {view === 'new' ? <TransferPlan client={client} projectId={projectId} hosts={hosts} busy={busy} preview={preview} /> :
        <div className={s.stack}>
          {progress && <Alert type="info" title={progress} />}
          {history && query.data && !rows.length && <span className={s.muted}>当前项目下还没有你的传输记录。</span>}
          {view === 'preview' && !busy && selected.length > 0 &&
            <Alert type={selected.some(v => v.transfer?.replace) ? 'warning' : 'info'}
              title="确认后会逐项写入所选目标。请核对来源摘要、目标标签和替换范围。" />}
          {[...groups].map(([batch, entries]) => {
            const retry = entries.flatMap(r => r.op?.actions.includes('retry') ? [r.op] : [])
            const succeeded = entries.filter(r => r.op?.state === 'success').length
            return <section key={batch || 'errors'} className={s.note}>
              {batch ? <Code label="传输批次" value={batch} /> : <strong>未取得预检回执</strong>}
              <div className={s.actions}>
                <Tag>本页 {entries.length} 项</Tag><Tag color="success">已完成 {succeeded}</Tag>
                {retry.length > 1 && <Button disabled={busy} onClick={() => preview(retry)}>重新预检可重试的 {retry.length} 项</Button>}
              </div>
              {entries.map(({ op, label, error }, i) => <div key={op?.id ?? i} className={s.row}>
                {op && op.transfer ? <>
                  {view === 'preview' && executable(op) && !error && <Checkbox aria-label={'提交 ' + op.name + ' ' + op.host.name}
                    disabled={busy} checked={picked.includes(op.id)}
                    onChange={e => choose(e.target.checked ? [...picked, op.id] : picked.filter(id => id !== op.id))} />}
                  <div className={s.grow}>
                    <Summary item={op} />
                    <div>{op.transfer.sourceRepository}:{op.registryTag} · 第 {op.transfer.attempt} 次 · {op.transfer.platform || '平台未核验'}</div>
                    <Code label="来源清单" value={op.manifest} />
                    <Code label="原目标摘要" value={op.transfer.previous} />
                    {op.transfer.replace && <Tag color="warning">允许替换已核验的目标标签</Tag>}
                    {op.outcome && op.outcome !== 'verified' && <div className={op.state === 'success' ? s.muted : s.problem}>
                      {op.state === 'abandoned' ? '处置说明 · ' + op.outcome : outcomes[op.outcome] ?? op.outcome}
                    </div>}
                    {error && <span className={s.problem}>{error}</span>}
                  </div>
                  <div className={s.actions}>
                    {op.actions.includes('retry') && <Button disabled={busy} onClick={() => preview([op])}>重试预检</Button>}
                    <Button disabled={busy} onClick={() => { close(); open(op.id) }}>操作详情</Button>
                  </div>
                </> : <span className={s.problem}>{label} · {error}</span>}
              </div>)}
            </section>
          })}
          {history && (!!offset || query.data?.more) && <div className={s.actions}>
            <Button disabled={!offset || busy} onClick={() => reset('history', offset - 50)}>上一批</Button>
            <Button disabled={!query.data?.more || busy} onClick={() => reset('history', offset + 50)}>下一批</Button>
          </div>}
        </div>}
    </div>
  </Modal>
}
