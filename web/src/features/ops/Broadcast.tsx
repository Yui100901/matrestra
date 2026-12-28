import { useState } from 'react'
import { Alert, Button, Select } from 'antd'
import type { Client } from '../../api/client'
import type { Node, OpsCandidate, OpsDefinition } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { useQuery } from '../../patterns/useQuery'
import CommandInput from './CommandInput'
import s from '../../patterns/Fields.module.css'

export type BroadcastRequest = { definition: OpsDefinition; requestId: string; targets: OpsCandidate[] }

type Props = {
  client: Client; value: OpsDefinition; servers: Node[]; disabled: boolean
  preview: (request: BroadcastRequest) => void
}

// Each submission opens a new, confirmed run. Never forward keyboard text
// or reuse the grant or connection snapshot attached to an earlier receipt.
export default function Broadcast({ client, value: d, servers, disabled, preview }: Props) {
  const [node, choose] = useState('')
  const [requestId] = useState(newRequestId)
  const ids = node ? [node] : d.nodes
  const available = !node || !d.snapshotId && d.nodes.includes(node)
  const check = useQuery(client, 'opsExpand', { nodes: ids, snapshotId: '', kind: 'command', scheduled: false }, available)
  const names = new Map(servers.filter(n => !n.retired).map(n => [n.id, n.name]))
  const catalog = check.data?.commands ?? []
  const targets = check.data?.targets ?? []
  const ready = available && targets.length === ids.length && !check.data?.excluded.length &&
    targets.every((v, i) => v.node === ids[i]) && !!catalog.length
  return <section aria-label="命令广播" className={s.note}>
    <div className={s.stack}>
      <div className={s.actions}>
        <strong className={s.grow}>{node ? '单台命令' : '命令广播'} · {targets.length} / {ids.length} 台通过检查</strong>
        <Button size="small" disabled={disabled} onClick={check.reload}>刷新授权命令</Button>
      </div>
      {d.nodes.length > 1 && !d.snapshotId && <div className={s.field}>接收目标
        <Select aria-label="接收目标" disabled={disabled} value={node} onChange={choose}
          options={[{ value: '', label: '全部目标（' + d.nodes.length + ' 台）' },
            ...d.nodes.map(id => ({ value: id, label: (names.get(id) || '原服务器') + ' · ' + id.slice(0, 6) }))]} />
      </div>}
      {d.snapshotId && <div>{d.segment ? '另开一轮，仅向第 ' + d.segment.index + ' 段广播。' : '按冻结清单整体广播。'}需要单独操作时，请打开对应服务器。</div>}
      <span className={s.muted}>仅接受已授权的命令和预设。每次预检后单独确认，按批次执行，不会保存方案或开启计划。</span>
      {check.error && <Alert type="warning" title={check.error} />}
      {!!check.data?.excluded.length && <div className={s.problem}>有 {check.data.excluded.length} 台未通过检查，请检查授权和接入设置。</div>}
      {check.data && !check.data.excluded.length && !catalog.length && <span>所选目标没有共同授权的命令。</span>}
      {ready && <div className={s.code}>可用命令　{catalog.map(c => c.id).join('、')}</div>}
      <CommandInput key={node} label={node ? '单台命令输入' : '广播命令'} action={node ? '预检单台命令' : '预检广播'}
        commands={catalog} disabled={disabled || !ready} submit={(item, preset) => {
          if (!ready || disabled) return
          const definition = { ...d, name: d.name.trim() || '命令广播 · ' + item.id, nodes: ids, command: item.id,
            preset: preset || undefined, cron: '', zone: '', missed: '',
            batches: node ? [1] : d.batches, threshold: node ? 1 : d.threshold }
          preview({ definition, requestId, targets })
        }} />
    </div>
  </section>
}
