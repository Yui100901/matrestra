import { Select } from 'antd'
import { useQuery } from '../../patterns/useQuery'
import { PageLink } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import { RunPicker } from './RunTarget'
import s from '../../patterns/Fields.module.css'

type Props = Pick<Context, 'account' | 'client'> & {
  kind: string; reviewing: boolean; target: string; pick: (value: string) => void
}

// Suggestions follow the caller's visible resources. The collector still
// checks the target, provider and credential when reviewing and collecting.
export default function Targets(props: Props) {
  if (props.kind === 'task') return <RunPicker {...props} />
  return <ResourceTargets {...props} />
}

function ResourceTargets({ account, client, kind, target, pick }: Props) {
  const service = kind === 'service'
  const device = kind === 'device'
  const operation = kind === 'operation'
  const host = kind === 'file' || kind === 'journal' || operation
  const allowed = device ? has(account, 'telemetry.events') : service ? has(account, 'services.read') :
    host && has(account, 'nodes.read') && (!operation || has(account, 'ops.read'))
  const devices = useQuery(client, 'telemetryNodes', undefined, allowed && device)
  const services = useQuery(client, 'serviceList', undefined, allowed && service)
  const servers = useQuery(client, 'nodeList', undefined, allowed && host)
  const caps = useQuery(client, 'capabilities', undefined, allowed && operation)
  if (!device && !service && !host) return <div className={s.muted}>请填写目标标识，复核时会检查采集授权。</div>
  const name = device ? '设备' : service ? '服务' : operation ? '运维主机' : '服务器'
  if (!allowed || devices.denied || services.denied || servers.denied || caps.denied) return <div className={s.muted}>
    当前账号无权查询{name}。请申请{device ? '设备事件' : operation ? '节点和运维' : service ? '服务' : '节点'}读取权限，或手填目标标识后复核授权。
  </div>
  const failed = [devices, services, servers, caps].find(v => v.error)
  if (failed) return <NextStep kind="error" message={name + '列表读取失败。' + failed.error} retry={failed.reload} />
  const visible = caps.data && new Set(caps.data.objects.filter(v => v.module === 'ops' && v.actions.includes('ops.read')).map(v => v.id))
  const hosts = operation && !visible ? undefined : servers.data?.filter(v =>
    v.kind === 'server' && !v.retired && (!operation || visible?.has(v.id)))
  const rows = device ? devices.data : service ? services.data?.items : hosts
  if (rows?.length === 0) return <div className={s.muted}>
    暂无可选{name}。{device ? '请先登记设备，或核对设备事件的可读范围。' : service ? '请先登记服务，或核对可读范围。' : operation ? '请核对同一台服务器的节点和运维读取范围。' : '请先登记服务器，或核对可读范围。'}
    <PageLink to={service ? 'services' : 'nodes'} label={service ? '前往服务监控' : '前往节点清单'} newTab />
  </div>
  return <label className={s.field}>可选目标
    <Select aria-label="可选目标" placeholder="选择目标或手填编号" loading={!rows}
      value={rows?.find(v => v.id === target)?.id} showSearch={{ optionFilterProp: 'label' }}
      options={rows?.map(v => ({ value: v.id, label: v.name + ' · ' + v.id.slice(-8) }))} onChange={pick} />
  </label>
}
