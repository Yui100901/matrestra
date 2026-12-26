import { Select } from 'antd'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import s from '../../patterns/Fields.module.css'

// A pick is a convenience, never a substitute for provider authorization
// when collecting. In particular an operator can see only their own runs.
export default function Targets({ account, client, kind, target, pick }: Pick<Context, 'account' | 'client'> & {
  kind: string; target: string; pick: (value: string) => void
}) {
  const service = kind === 'service' && has(account, 'services.read')
  const host = ['journal', 'file', 'operation'].includes(kind) && has(account, 'nodes.read')
  const task = kind === 'task' && has(account, 'engine.read')
  const services = useRead(client, 'serviceList', service)
  const servers = useRead(client, 'nodeList', host)
  const tasks = useQuery(client, 'graphTasks', { state: '', before: 0, id: '' }, task)
  const rows = service ? services.data?.items : host ? servers.data?.filter(v => v.kind === 'server' && !v.retired) : tasks.data?.items
  if (!(service || host || task) || services.error || servers.error || tasks.error || rows?.length === 0)
    return <div className={s.muted}>暂无可选目标。可手填目标标识，复核时会检查采集授权。</div>
  return <label className={s.field}>可选目标
    <Select aria-label="可选目标" placeholder={task ? '选择近期运行或手填编号' : '选择目标或手填编号'} loading={!rows}
      value={rows?.find(v => v.id === target)?.id} showSearch={{ optionFilterProp: 'label' }}
      options={rows?.map(v => ({ value: v.id, label: v.name + ' · ' + v.id.slice(-8) }))} onChange={pick} />
  </label>
}
