import { useState } from 'react'
import { Alert, Button, Select } from 'antd'
import type { Client } from '../../api/client'
import type { Node, NodeGroup, OpsCandidate, OpsDefinition, OpsExpansion } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { shortID } from '../../patterns/identifier'
import { PageLink } from '../../patterns/Navigation'
import { LoadState } from '../../ui'
import s from '../../patterns/Fields.module.css'

export const reasons: Record<string, string> = {
  command_mismatch: '同名命令的实际参数与首台服务器不一致',
  command_disabled: '命令或参数预设未启用', lifecycle_disabled: '重启和下线已停用',
  not_server: '非服务器节点', unconfigured: '未配置 SSH 接入', untrusted: 'SSH 指纹未核验或接入已失效',
  permission: '缺少操作或 SSH 权限', credential: '缺少可用的连接凭据引用', production: '生产保护，仅允许受控读取',
}

export function Exclusions({ rows = [] }: { rows?: OpsCandidate[] }) {
  if (!rows.length) return null
  return <div className={s.note}>
    <strong>已排除 {rows.length} 项</strong>
    {rows.map(v => <div className={s.row} key={v.node}>
      <span className={s.grow} title={v.node}>{v.name} · {shortID(v.node)}</span>
      {v.duplicateOf ? <span title={v.duplicateOf}>同一 SSH 主机，保留 {shortID(v.duplicateOf)}</span> : reasons[v.reason ?? ''] || '未通过检查'}
    </div>)}
  </div>
}

export function FixedList({ draft, batches, nodes, value, change }: {
  draft: OpsDefinition, batches: number[], nodes: Node[], value?: OpsExpansion, change: (d: OpsDefinition) => void
}) {
  const order = batches.flatMap((count, i) => Number.isInteger(count) && count > 0 && count <= 8 ? Array<number>(count).fill(i + 1) : [])
  function move(i: number, offset: number) {
    const next = [...draft.nodes]
    const [item] = next.splice(i, 1)
    if (item) {
      next.splice(i + offset, 0, item)
      change({ ...draft, nodes: next })
    }
  }
  return <div className={s.stack}>
    <div>
      <strong>{value ? value.group + ' · 修订 ' + value.revision : '固定清单'}</strong>
      <span className={s.muted} title={draft.snapshotId}> · 快照 {shortID(draft.snapshotId || '')}</span>
      {draft.nodes.map((id, i) => {
        const item = value?.targets.find(v => v.node === id)
        const name = item?.name || nodes.find(n => n.id === id)?.name || '原主机'
        return <div key={id} className={s.row}>
          <div className={s.grow} title={id}>
            <strong>{order.length === draft.nodes.length ? '第 ' + order[i] + ' 批' : '待分批'}</strong> · {name}
            <div className={s.muted}>{shortID(id)}{item && ' · 修订 ' + item.nodeRevision}</div>
          </div>
          <Button size="small" aria-label={'上移第 ' + (i + 1) + ' 台'} disabled={!i} onClick={() => move(i, -1)}>上移</Button>
          <Button size="small" aria-label={'下移第 ' + (i + 1) + ' 台'} disabled={i === draft.nodes.length - 1} onClick={() => move(i, 1)}>下移</Button>
        </div>
      })}
    </div>
    <Exclusions rows={value?.excluded} />
  </div>
}

type Props = {
  client: Client
  draft: OpsDefinition
  initialGroup?: string
  servers: Node[]
  adopt: (snapshot: string, value: OpsExpansion) => void
}

function Snapshots({ client, draft, group, adopt }: Props & { group: NodeGroup }) {
  const snapshots = useQuery(client, 'nodeSnapshots', { id: group.id })
  const [id, pick] = useState('')
  const { busy, error, run } = useAction()
  const mine = snapshots.data?.filter(v => v.mine && group.revision === v.group.revision) ?? []
  const current = mine.find(v => v.id === id)
  const waiting = !!current?.highRisk?.length && !current.approvedAt
  const preview = useQuery(client, 'opsExpand', { snapshotId: id, kind: draft.kind, scheduled: !!draft.missed },
    !!current && !waiting && !snapshots.error)
  const value = preview.data
  return <>
    <div className={s.actions}>
      <Button loading={busy} onClick={() => void run(async () => {
        const frozen = await client.call('nodeFreeze', group)
        pick(frozen.id)
        snapshots.reload()
      })}>冻结当前成员</Button>
      <Button disabled={busy} onClick={snapshots.reload}>刷新快照</Button>
      修订 {group.revision} · {group.members.length} 个成员
    </div>
    {(error || snapshots.error) && <Alert type="error" title={error || snapshots.error} />}
    {mine.length > 0 && <div className={s.field}>我的冻结快照
      <Select aria-label="我的冻结快照" value={current?.id} placeholder="选择已有快照或冻结当前成员" onChange={pick}
        options={mine.map(v => ({ value: v.id, label: new Date(v.createdAt).toLocaleString() + ' · ' + shortID(v.id) }))} />
    </div>}
    {waiting && <Alert type="warning" title="含高风险能力，需另一位审批人在节点分组复核后刷新快照。" />}
    {preview.error && <Alert type="error" title={preview.error} />}
    {current && !waiting && !value && !preview.error && <LoadState state="loading" />}
    {value && <>
      <div>
        <strong>可选用 {value.targets.length} 台主机</strong>
        {value.targets.map((v, i) => <div key={v.node} className={s.row} title={v.node}>
          {i + 1}. {v.name} · {shortID(v.node)} · 修订 {v.nodeRevision}
        </div>)}
      </div>
      <Exclusions rows={value.excluded} />
      {value.tooMany && <Alert type="error" title="可用主机超过 32 台，请拆分分组后重新冻结。不会截取前 32 台。" />}
      <Button type="primary" disabled={value.tooMany || !value.targets.length || busy}
        onClick={() => adopt(id, value)}>采用固定清单</Button>
    </>}
  </>
}

export default function GroupSource(props: Props) {
  const groups = useRead(props.client, 'nodeGroups')
  const [id, pick] = useState<string>(props.initialGroup || '')
  const servers = new Set(props.servers.map(v => v.id))
  const options = groups.data?.filter(v => !v.retired && v.members.some(m => servers.has(m.id)))
  const group = options?.find(v => v.id === id)
  return <>
    <div className={s.muted}>冻结不下发命令。按编号展开，每个已核验的 SSH 主机只保留首个符合条件的服务器。采用后可调整顺序。</div>
    {groups.error ? <Alert type="error" title={groups.error} /> : !options ? <LoadState state="loading" /> :
      !options.length ? <div>还没有包含成员的分组。<PageLink to="servers" params={{ view: 'groups' }} label="前往服务器分组" /></div> :
        <div className={s.field}>来源分组<Select aria-label="来源分组" value={id} onChange={pick} placeholder="请选择分组"
          options={options.map(v => ({ value: v.id, label: v.name }))} /></div>}
    {group && <Snapshots {...props} key={group.id} group={group} />}
  </>
}
