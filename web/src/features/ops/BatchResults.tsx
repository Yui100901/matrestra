import { useEffect, useState, type ReactNode } from 'react'
import { Input, Progress, Select } from 'antd'
import type { OpsDetail, OpsResult, Server } from '../../api/generated'
import { type Client, reason } from '../../api/client'
import OutcomeGroups from './OutcomeGroups'
import s from '../../patterns/Fields.module.css'
import terminal from './Terminal.module.css'

type Loaded = { id: string; client: Client; data?: OpsDetail; error?: string }

// Poll completed receipts only. Never replay a preview, confirmation or submit.
// Keep the same list and filters mounted while a batch is progressing.
export function useBatchReceipt(client: Client, id?: string) {
  const [loaded, set] = useState<Loaded>()
  const [version, request] = useState(0)
  useEffect(() => {
    if (!id) { set(undefined); return }
    let live = true, timer: number | undefined
    const poll = async () => {
      try {
        const data = await client.call('opsDetail', { id, revision: 0 })
        if (!live || client.signal.aborted) return
        if (data.summary.id !== id) {
          set({ client, id, error: '运行编号不匹配，请重新打开当前记录。' })
          return
        }
        set({ client, id, data })
        if (data.summary.status === 'running') timer = window.setTimeout(poll, document.hidden ? 5000 : 1200)
      } catch (err) {
        if (live && !client.signal.aborted) set({ client, id, error: reason(err) })
      }
    }
    void poll()
    return () => { live = false; window.clearTimeout(timer) }
  }, [client, id, version])
  const current = loaded?.client === client && loaded.id === id ? loaded : undefined
  return { data: current?.data, error: current?.error, reload: () => request(n => n + 1) }
}

type Props = {
  client: Client; servers: Server[]; disabled: boolean; begin?: (ids: string[]) => void
  data: OpsDetail; render: (v: OpsResult, i: number, history: boolean) => ReactNode
}

export default function BatchResults({ data, render, ...options }: Props) {
  const [filter, choose] = useState('all')
  const [keyword, search] = useState('')
  const active = (v: OpsResult) => ['pending', 'inflight', 'running'].includes(v.status)
  const done = data.results.filter(v => !active(v))
  const successes = done.filter(v => v.status === 'success').length
  const stopped = done.filter(v => v.status === 'stopped').length
  const names = new Map(data.targets.map(v => [v.node, v.name]))
  const term = keyword.trim().toLowerCase()
  const visible = data.results.filter(v => (filter === 'all' || (filter === 'active' ? active(v) :
    filter === 'issues' ? !active(v) && !['success', 'stopped'].includes(v.status) : v.status === filter)) &&
    (!term || [v.node, names.get(v.node), v.output, v.stderr].some(text => text?.toLowerCase().includes(term))))
  return <section className={s.stack} aria-label="逐台结果">
    <div className={s.actions}>
      <strong>已完成 {done.length} / {data.results.length} 台</strong>
      <span>成功 {successes} · 异常 {done.length - successes - stopped}{stopped ? ' · 已停止 ' + stopped : ''}</span>
      {data.summary.status === 'running' && <span className={s.muted}>自动刷新中，关闭页面不影响执行。</span>}
    </div>
    <Progress percent={Math.floor(done.length * 100 / Math.max(1, data.results.length))} showInfo={false}
      status={data.summary.status === 'running' ? 'active' : done.length > successes + stopped ? 'exception' : 'normal'} />
    <OutcomeGroups key={data.summary.revision} data={data} {...options} filter={id => { choose('all'); search(id) }} />
    {data.results.length > 1 && <div className={s.fields}>
      <Input allowClear aria-label="搜索执行结果" placeholder="主机名、编号或输出内容" value={keyword} onChange={e => search(e.target.value)} />
      <Select aria-label="筛选执行结果" value={filter} onChange={choose} options={[
        { value: 'all', label: '全部主机' }, { value: 'active', label: '等待或执行中' },
        { value: 'issues', label: '仅异常' }, { value: 'success', label: '仅成功' },
        ...(stopped ? [{ value: 'stopped', label: '仅停止' }] : []),
      ]} />
    </div>}
    {visible.length ? <div className={data.definition.kind === 'command' ? terminal.grid : undefined}>
      {visible.map((v, i) => render(v, i, false))}
    </div> : <span className={s.muted}>当前条件没有匹配的结果。</span>}
  </section>
}
