import { useEffect, useState } from 'react'
import { Alert, Button, Input, Modal, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { NodeGroup, Server, SSHMaintenance } from '../../api/generated'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { Panel } from '../../ui'
import MaintenanceEditor, { type MaintenanceRow } from './MaintenanceEditor'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; servers: Server[]; groups: NodeGroup[] }
type Coverage = { window: SSHMaintenance; rows: MaintenanceRow[]; status: 'active' | 'scheduled' | 'ended' }
const state = { active: '维护中', scheduled: '已计划', ended: '已结束' }
const timestamp = (at: number) => new Date(at).toLocaleString()

function coverage(rows: MaintenanceRow[], now: number) {
  const groups = new Map<string, Coverage>()
  for (const row of rows) for (const window of row.windows) {
    const status = window.endedAt || window.endsAt <= now ? 'ended' : window.startsAt > now ? 'scheduled' : 'active'
    const key = window.id + '.' + (window.endedAt ?? 0)
    const item = groups.get(key) ?? { window, status, rows: [] as MaintenanceRow[] }
    item.rows.push(row)
    groups.set(key, item)
  }
  const rank = { active: 0, scheduled: 1, ended: 2 }
  return [...groups.values()].sort((a, b) => rank[a.status] - rank[b.status] ||
    (a.status === 'ended' ? b.window.startsAt - a.window.startsAt : a.window.startsAt - b.window.startsAt))
}

export default function MaintenanceWindows({ client, servers, groups }: Props) {
  const { params } = useNavigation()
  const ids = params.get('nodes')?.split(',') ?? []
  const incomingGroup = params.get('group')
  const invalid = params.getAll('nodes').length > 1 || params.getAll('group').length > 1 ||
    ids.length > 0 && params.has('group') || ids.some(id => !id) || new Set(ids).size !== ids.length
  const { data, reload, error } = useRead(client, 'sshMaintenanceWindows')
  const [selection, select] = useState(() => invalid ? '' : ids.length ? 'picked' : incomingGroup ? 'group.' + incomingGroup : '')
  const [draft, edit] = useState<{ rows: MaintenanceRow[]; group?: NodeGroup }>()
  const [ending, end] = useState<Coverage>()
  const [filter, show] = useState('all')
  const [search, find] = useState('')
  const action = useAction()
  useEffect(() => {
    if (draft || ending) return
    const timer = window.setInterval(() => { if (!document.hidden) void reload() }, 15000)
    return () => window.clearInterval(timer)
  }, [reload, draft, ending])
  const current = new Map(servers.map(v => [v.id, v]))
  const rows = (data ?? []).flatMap(v => {
    const node = current.get(v.target.nodeId)
    return node && node.revision === v.target.nodeRevision ? [{ ...v, id: node.id, name: node.name }] : []
  })
  const writable = new Map(rows.filter(v => v.canManage).map(v => [v.id, v]))
  const group = groups.find(v => 'group.' + v.id === selection)
  const targets = group ? group.members.map(m => m.id) : selection === 'picked' ? ids : undefined
  const selected = targets ? targets.map(id => writable.get(id)).filter((v): v is MaintenanceRow => !!v)
    : rows.filter(v => v.canManage && 'server.' + v.id === selection)
  const complete = targets ? targets.length === selected.length && selected.length <= 32 &&
    (!group || group.members.every(m => writable.get(m.id)?.target.nodeRevision === m.revision)) : !selection.startsWith('group.')
  const items = coverage(rows, Date.now())
  const matches = items.filter(v => (filter === 'all' || v.status === filter) &&
    [v.window.reason, ...v.rows.map(r => r.name)].join(' ').toLowerCase().includes(search.trim().toLowerCase()))
  return <Panel title="维护窗口" extra={<Button onClick={() => void reload()}>刷新窗口</Button>}>
    <div className={s.stack}>
      {error && <Alert type="error" title={error} />}
      {invalid && <Alert type="warning" title="维护入口参数不完整，请重新选择范围。" />}
      <div className={s.muted}>按当前可见且 SSH 接入有效的服务器汇总。每台保留最近 12 个已结束窗口，重叠窗口分别生效。</div>
      {!!writable.size && <div className={s.actions}>
        <Select aria-label="维护范围" className={s.grow} placeholder="选择服务器或分组" showSearch={{ optionFilterProp: 'label' }}
          value={selection || undefined} onChange={select} options={[
            ...(!invalid && ids.length ? [{ value: 'picked', label: '所选服务器 · ' + ids.length + ' 台' }] : []),
            ...groups.map(g => ({ value: 'group.' + g.id, label: '分组 · ' + g.name + ' · ' + g.members.length + ' 台' })),
            ...rows.filter(v => v.canManage).map(v => ({ value: 'server.' + v.id, label: '服务器 · ' + v.name + ' · ' + v.id.slice(0, 6) })),
          ]} />
        <Button type="primary" disabled={!complete || !selected.length}
          onClick={() => edit({ rows: selected, group })}>新建窗口</Button>
      </div>}
      {data && selection && (!complete || !selected.length) && <Alert type="warning" title="请检查分组成员、服务器授权及 SSH 接入。每次可维护 1 至 32 台服务器。" />}
      {targets && complete && !!selected.length && <span className={s.muted}>将维护 {selected.map(v => v.name).join('、')}</span>}
      <div className={s.actions}>
        <Input className={s.grow} placeholder="按服务器或原因搜索" aria-label="搜索维护窗口" allowClear value={search} onChange={e => find(e.target.value)} />
        <Select aria-label="维护状态" value={filter} onChange={show} options={[{ value: 'all', label: '全部状态' },
          ...Object.entries(state).map(([value, label]) => ({ value, label }))]} />
      </div>
      {data && !matches.length && <span className={s.muted}>没有匹配的维护窗口。</span>}
      {!data && !error && <span>正在核对维护窗口…</span>}
      {matches.map(item => {
        const w = item.window
        return <div key={w.id + '.' + (w.endedAt ?? 0)} className={s.row}>
          <div className={s.grow}>
            <Tag color={item.status === 'active' ? 'orange' : item.status === 'scheduled' ? 'blue' : 'default'}>{state[item.status]}</Tag>
            <strong>{w.reason}</strong>
            <div>{timestamp(w.startsAt)} 至 {timestamp(w.endsAt)}</div>
            {!!w.endedAt && <div className={s.muted}>{timestamp(w.endedAt)} 提前结束或取消</div>}
            <details><summary>可见范围 · {item.rows.length} 台 · {item.rows.map(v => v.name).join('、')}</summary>
              {item.rows.map(r => <div key={r.id} className={s.actions}>
                <PageLink to="servers" params={{ server: r.id, tab: 'metrics' }} label={r.name} />
                <span>关联 {r.windows.find(v => v.id === w.id)?.serviceCount ?? 0} 个服务地址</span>
                {!r.canManage && <Tag>只读</Tag>}
              </div>)}
            </details>
          </div>
          {item.status !== 'ended' && item.rows.every(v => v.canManage) && <Button onClick={() => { action.clear(); end(item) }}>
            {item.status === 'active' ? '提前结束' : '取消计划'}
          </Button>}
        </div>
      })}
      {draft && <MaintenanceEditor {...draft} client={client} close={() => edit(undefined)} refresh={reload} />}
      {ending && <Modal open title="结束或取消维护窗口" okText="确认" cancelText="返回" confirmLoading={action.busy} onCancel={() => end(undefined)}
        onOk={() => void action.run(async () => {
          await client.call('sshInspection', { action: 'end', targets: ending.rows.map(({ target, revision }) =>
            ({ target, revision, windowId: ending.window.id })) })
          end(undefined)
          await reload()
        })}>
        <strong>{ending.window.reason}</strong>
        <p>仅结束以下服务器的本次窗口，其他重叠窗口仍然生效。</p>
        <p>{ending.rows.map(v => v.name).join('、')}</p>
        {action.error && <Alert type="error" title={action.error} />}
      </Modal>}
    </div>
  </Panel>
}
