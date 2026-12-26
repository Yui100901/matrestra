import { useState } from 'react'
import { Button, Select } from 'antd'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import s from '../../patterns/Fields.module.css'

type Cursor = { before: number; id: string }

// Suggestions follow the caller's visible resources. The collector still
// checks the target, provider and credential when reviewing and collecting.
export default function Targets({ account, client, kind, target, pick }: Pick<Context, 'account' | 'client'> & {
  kind: string; target: string; pick: (value: string) => void
}) {
  const service = kind === 'service' && has(account, 'services.read')
  const operation = kind === 'operation' && has(account, 'ops.read')
  const host = (kind === 'file' || kind === 'journal' || operation) && has(account, 'nodes.read')
  const task = kind === 'task' && has(account, 'engine.read')
  const device = kind === 'device' && has(account, 'telemetry.events')
  const devices = useRead(client, 'telemetryNodes', device)
  const services = useRead(client, 'serviceList', service)
  const servers = useRead(client, 'nodeList', host)
  const caps = useRead(client, 'capabilities', host && operation)
  const allowed = caps.data && new Set(caps.data.objects.filter(v => v.module === 'ops' && v.actions.includes('ops.read')).map(v => v.id))
  const [pages, move] = useState<Cursor[]>([])
  const cursor = pages.at(-1) ?? { before: 0, id: '' }
  const tasks = useQuery(client, 'graphTasks', { state: '', ...cursor }, task)
  const last = tasks.data?.items.at(-1)
  const hosts = operation && !allowed ? undefined : servers.data?.filter(v =>
    v.kind === 'server' && !v.retired && (!operation || allowed?.has(v.id)))
  const rows = device ? devices.data : service ? services.data?.items : host ? hosts : tasks.data?.items
  const selected = rows?.find(v => v.id === target)
  function page(next: Cursor[]) {
    move(next)
    if (selected) pick('')
  }
  return <div className={s.field}>
    {!(service || host || task || device) || devices.error || services.error || servers.error || caps.error || tasks.error || rows?.length === 0 ?
      <div className={s.muted}>暂无可选目标。可手填目标标识，复核时会检查采集授权。</div> :
      <label className={s.field}>可选目标
        <Select aria-label="可选目标" placeholder={task ? '选择运行或手填编号' : '选择目标或手填编号'} loading={!rows}
          value={selected?.id} showSearch={{ optionFilterProp: 'label' }}
          options={rows?.map(v => ({ value: v.id, label: v.name + ' · ' + v.id.slice(-8) }))} onChange={pick} />
      </label>}
    {task && (!!pages.length || tasks.data?.more) && <div className={s.actions}>
      <Button disabled={!pages.length} onClick={() => page(pages.slice(0, -1))}>较新运行</Button>
      <Button disabled={!tasks.data?.more || !last}
        onClick={() => last && page([...pages, { before: last.updatedAt, id: last.id }])}>更早运行</Button>
    </div>}
  </div>
}
