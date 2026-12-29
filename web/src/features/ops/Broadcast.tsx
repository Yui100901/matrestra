import { useState } from 'react'
import { Alert, Button, Select, Switch } from 'antd'
import type { Client } from '../../api/client'
import type { Node, OpsCandidate, OpsDefinition, OpsPreview } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { useQuery } from '../../patterns/useQuery'
import CommandInput from './CommandInput'
import s from '../../patterns/Fields.module.css'

export type BroadcastRequest = { definition: OpsDefinition; requestId: string; targets: OpsCandidate[]; session?: string }

// Both entry points must confirm the exact set, order and revision the operator saw.
export function matchesCommand(plan: OpsPreview, request: Pick<BroadcastRequest, 'definition' | 'targets'>) {
  const d = request.definition
  return plan.requiresConfirmation && plan.action === 'run' && plan.definition.kind === 'command' && d.kind === 'command' &&
    plan.definition.command === d.command && (plan.definition.preset || '') === (d.preset || '') &&
    !plan.definition.cron && !plan.definition.missed && !d.cron && !d.missed && plan.definition.threshold === d.threshold &&
    plan.definition.batches.length === d.batches.length && plan.definition.batches.every((v, i) => v === d.batches[i]) &&
    !plan.excluded?.length && plan.targets.length === request.targets.length && plan.targets.length === d.nodes.length &&
    plan.definition.nodes.length === d.nodes.length && plan.targets.every((v, i) => v.node === d.nodes[i] &&
      v.node === plan.definition.nodes[i] && v.node === request.targets[i]?.node && v.nodeRevision === request.targets[i]?.nodeRevision)
}

type Props = {
  client: Client; value: OpsDefinition; servers: Node[]; disabled: boolean
  session?: string; recipient?: string
  preview: (request: BroadcastRequest) => void
}

// Each submission opens a new, confirmed run. Never forward keyboard text
// or reuse the grant or connection snapshot attached to an earlier receipt.
export default function Broadcast({ client, value: d, servers, disabled, preview, session, recipient }: Props) {
  const [selected, choose] = useState('')
  const node = recipient ?? selected
  const [interactive, enable] = useState(false)
  const [requestId] = useState(newRequestId)
  const ids = node ? [node] : d.nodes
  const available = !node || (!!session || !d.snapshotId) && d.nodes.includes(node)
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
        {!session && !d.id && <label>命令会话 <Switch aria-label="命令会话" checked={interactive} onChange={enable} disabled={disabled} /></label>}
        <Button size="small" disabled={disabled} onClick={check.reload}>刷新授权命令</Button>
      </div>
      {!session && d.nodes.length > 1 && !d.snapshotId && <div className={s.field}>接收目标
        <Select aria-label="接收目标" disabled={disabled} value={node} onChange={choose}
          options={[{ value: '', label: '全部目标（' + d.nodes.length + ' 台）' },
            ...d.nodes.map(id => ({ value: id, label: (names.get(id) || '原服务器') + ' · ' + id.slice(0, 6) }))]} />
      </div>}
      {d.snapshotId && !node && <div>{d.segment ? '另开一轮，仅向第 ' + d.segment.index + ' 段广播。' : '按冻结清单整体广播。'}</div>}
      <span className={s.muted}>{session || interactive ? '逐机实时回显，可请求停止。每轮仅接受授权命令和预设，独立预检并确认。' :
        '仅接受已授权的命令和预设。每次预检后单独确认，按批次执行，不会保存方案或开启计划。'}</span>
      {check.error && <Alert type="warning" title={check.error} />}
      {!!check.data?.excluded.length && <div className={s.problem}>有 {check.data.excluded.length} 台未通过检查，请检查授权和接入设置。</div>}
      {check.data && !check.data.excluded.length && !catalog.length && <span>所选目标没有共同授权的命令。</span>}
      {ready && <div className={s.code}>可用命令　{catalog.map(c => c.id).join('、')}</div>}
      <CommandInput key={node} label={node ? '单台命令输入' : '广播命令'} action={node ? '预检单台命令' : '预检广播'}
        commands={catalog} disabled={disabled || !ready} submit={(item, preset) => {
          if (!ready || disabled) return
          const definition = { ...d, name: d.name.trim() || '命令广播 · ' + item.id, nodes: ids, command: item.id,
            ...(node && session ? { snapshotId: undefined, segment: undefined } : {}),
            preset: preset || undefined, cron: '', zone: '', missed: '',
            batches: node ? [1] : d.batches, threshold: node ? 1 : d.threshold }
          preview({ definition, requestId, targets, session: session ?? (interactive ? 'new' : undefined) })
        }} />
    </div>
  </section>
}
