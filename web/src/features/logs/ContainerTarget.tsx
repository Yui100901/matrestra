import { useEffect, useState } from 'react'
import { Button, Select } from 'antd'
import { named, validContainerName } from './sources'
import type { ContainerHost } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import NextStep from '../../patterns/NextStep'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import s from '../../patterns/Fields.module.css'

type Props = Pick<Context, 'client' | 'account'> & {
  initialProject?: string; linked?: boolean; target: string; selector: string; pick: (target: string, selector: string, host?: ContainerHost) => void
}

export const validContainerID = (id: string) => /^[a-f0-9]{64}$/.test(id)

export default function ContainerTarget({ account, client, target, selector, pick, initialProject, linked }: Props) {
  const allowed = ['projects.read', 'delivery.read', 'delivery.artifacts', 'containers.read', 'nodes.read'].every(p => has(account, p))
  const [project, select] = useState(initialProject ?? '')
  const [filter, search] = useState('')
  const [keyword, find] = useState('')
  useEffect(() => {
    const timer = window.setTimeout(() => find(filter.trim()), 250)
    return () => window.clearTimeout(timer)
  }, [filter])
  const projects = useQuery(client, 'projectSearch', { keyword, offset: 0, limit: 100 }, allowed)
  const hosts = useQuery(client, 'containerList', { projectId: project, offset: 0, id: '' }, allowed && !!project)
  const host = hosts.data?.targets.find(v => v.targetId === target && v.projectId === project)
  useEffect(() => {
    if (initialProject && !linked && host) pick(target, selector, host)
  }, [initialProject, linked, host, target, selector, pick])
  if (!allowed) return <div className={s.muted}>请先申请对应项目、交付产物、容器和节点的读取权限。</div>
  return <>
    <div className={s.field}>所属项目
      <Select aria-label="所属项目" placeholder="查找已授权的项目" loading={!projects.data && !projects.error}
        value={project || undefined} showSearch={{ filterOption: false, onSearch: search }}
        options={projects.data?.items.map(v => ({ label: v.name, value: v.id }))}
        onChange={id => { select(id); pick('', '') }} />
      {projects.error && <NextStep kind="error" message={projects.error} retry={projects.reload} />}
    </div>
    {project && <div className={s.field}>部署目标
      <Select aria-label="部署目标" placeholder="选择已配置容器引擎的目标" loading={!hosts.data && !hosts.error}
        showSearch={{ optionFilterProp: 'label' }} value={host?.targetId}
        options={hosts.data?.targets.map(v => ({ label: v.name + ' · ' + (v.stage === 'production' ? '生产' : '测试') + ' · ' + v.targetId.slice(-8), value: v.targetId }))}
        onChange={id => pick(id, named(selector) ? 'name:' : '', hosts.data?.targets.find(t => t.targetId === id))} />
      {target && hosts.data && !host && <span className={s.problem}>此目标不属于当前可见项目，请重新选择。</span>}
      {hosts.error && <NextStep kind="error" message={hosts.error} retry={hosts.reload} />}
      {hosts.data?.targets.length === 0 && <div className={s.muted}>当前项目没有可用容器目标，请核对主机配置和项目授权。</div>}
    </div>}
    {host && <Inventory key={host.targetId + '@' + host.revision} client={client} host={host} selector={selector} choose={id => pick(target, id, host)} />}
  </>
}

// Only an explicit click opens SSH. A different target unmounts the request.
function Inventory({ client, host, selector, choose }: Pick<Props, 'client' | 'selector'> & { host: ContainerHost; choose: (id: string) => void }) {
  const [read, enable] = useState(false)
  const { projectId, targetId, revision } = host
  const q = useQuery(client, 'containerInventory', { projectId, targetId, revision }, read)
  const actual = q.data?.host
  const changed = actual && (actual.targetId !== targetId || actual.projectId !== projectId || actual.revision !== revision ||
    actual.engine !== host.engine || actual.policyRevision !== host.policyRevision || actual.credentialVersion !== host.credentialVersion ||
    actual.fingerprint !== host.fingerprint || actual.stage !== host.stage || actual.platform !== host.platform)
  const value = (v: { id: string; name: string }) => named(selector) ? 'name:' + v.name : v.id
  const rows = !changed && q.data?.containers.filter(v => validContainerID(v.id) && (!named(selector) || validContainerName.test(v.name)))
  return <div className={s.field}>
    <Button loading={read && !q.error && !q.data} onClick={() => { enable(true); q.reload() }}>通过 SSH 查询容器</Button>
    {q.error && <div className={s.problem}>{q.error}</div>}
    {changed && <div className={s.problem}>目标配置有变化，请重新选择项目和部署目标。</div>}
    {rows && (rows.length ?
      <Select aria-label="选择容器" placeholder="按名称或编号开头查找" showSearch={{ optionFilterProp: 'label' }}
        value={rows.find(v => value(v) === selector) && selector} options={rows.map(v => ({ label: v.name + ' · ' + v.id.slice(0, 12), value: value(v) }))}
        onChange={choose} /> : <div className={s.muted}>该目标目前没有可选容器。</div>)}
  </div>
}
