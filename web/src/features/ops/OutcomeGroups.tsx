import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Checkbox, Input } from 'antd'
import type { Client } from '../../api/client'
import type { OpsDetail, OpsResult, Server } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { shortID } from '../../patterns/identifier'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client; data: OpsDetail; servers: Server[]; disabled: boolean
  begin?: (ids: string[]) => void; filter: (value: string) => void
}

// Never infer a failure from an output string or a missing reply.
function outcome(v: OpsResult, blocked: boolean) {
  switch (v.status) {
    case 'pending': return blocked ? '派发前已阻断' : ''
    case 'success': case 'stopped': case 'inflight': case 'running': return ''
    case 'blocked': return !v.attempt && v.evidence ? '已结束，未派发' : '执行前已阻断'
    case 'failed':
      if (v.evidence) return '人工核对失败'
      return v.exit >= 0 ? '退出码 ' + v.exit : '信号 ' + -v.exit
    case 'timeout': return '执行超时'
    default: return '待核对'
  }
}

export default function OutcomeGroups({ client, data, servers, disabled, begin, filter }: Props) {
  const [selected, set] = useState<string[]>([])
  const [manual, show] = useState('')
  const [note, report] = useState('')
  const { run, error, busy } = useAction()
  const live = useRef(false)
  useEffect(() => { live.current = true; return () => { live.current = false } }, [])
  if (data.results.length < 2 || data.summary.status === 'running') return null
  const groups = new Map<string, string[]>()
  const visible = new Map(servers.filter(v => !v.retired).map(v => [v.id, v]))
  const eligible = new Set<string>()
  for (const v of data.results) {
    const label = outcome(v, data.summary.status === 'blocked')
    if (!label || !visible.has(v.node)) continue
    groups.set(label, [...(groups.get(label) ?? []), v.node])
    if (label !== '待核对') eligible.add(v.node)
  }
  if (!groups.size) return null
  const ordered = data.targets.map(v => v.node).filter(id => eligible.has(id) && selected.includes(id))
  const locked = busy || disabled
  function useList(ids: string[], copy: boolean) {
    show('')
    report('')
    void run(async () => {
      // A stale run page is not authority to export a list or reuse its targets.
      const [latest, current] = await Promise.all([
        client.call('opsDetail', { id: data.summary.id, revision: 0 }),
        client.call('serverList', undefined),
      ])
      if (!live.current || client.signal.aborted) return
      const names = new Map(current.filter(v => !v.retired).map(v => [v.id, v]))
      if (latest.summary.id !== data.summary.id || latest.summary.revision !== data.summary.revision ||
        ids.some(id => !names.has(id) || names.get(id)?.revision !== visible.get(id)?.revision ||
          !latest.targets.some(t => t.node === id))) {
        report('回执或服务器已变化，请刷新进度后重新选择。')
        return
      }
      if (!copy) { begin?.(ids); return }
      const text = ids.map(id => names.get(id)?.name + '\t' + id).join('\n')
      try {
        await navigator.clipboard.writeText(text)
        report('已复制 ' + ids.length + ' 台服务器')
      } catch { show(text) }
    })
  }
  return <section className={s.note} aria-label="异常服务器">
    <strong>按原因核对服务器</strong>
    {Array.from(groups, ([reason, ids]) => <div key={reason} className={s.stack}>
      <div className={s.actions}>
        <strong>{reason} · {ids.length} 台</strong>
        <Button size="small" aria-label={'复制名单 · ' + reason} disabled={locked} onClick={() => useList(ids, true)}>复制名单</Button>
      </div>
      {ids.map(id => <div key={id} className={s.actions}>
        {begin && eligible.has(id) && <Checkbox aria-label={'选择 ' + visible.get(id)?.name + ' ' + shortID(id)}
          checked={selected.includes(id)} disabled={locked}
          onChange={e => set(e.target.checked ? [...selected, id] : selected.filter(v => v !== id))} />}
        <Button type="link" size="small" title="定位此台回执" onClick={() => filter(id)}>
          {visible.get(id)?.name} · {shortID(id)}
        </Button>
      </div>)}
    </div>)}
    {groups.has('待核对') && <span className={s.muted}>结果未知的目标请先核对，避免重复执行。</span>}
    {begin && !!eligible.size && <div className={s.actions}>
      <Button disabled={locked || !ordered.length} onClick={() => useList(ordered, false)}>用所选 {ordered.length} 台新建命令</Button>
      <span className={s.muted}>仅复制目标顺序，请重新选择命令并预检。原批次保持不变。</span>
    </div>}
    {error && <Alert type="error" title={error} />}
    {note && <div role="status">{note}</div>}
    {manual && <Input.TextArea aria-label="请手动复制服务器名单" value={manual} readOnly autoSize={{ maxRows: 5 }} onFocus={e => e.target.select()} />}
  </section>
}
