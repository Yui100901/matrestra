import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { Capabilities } from '../../api/generated'
import { NodeLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import { businessWords } from '../../patterns/businessWords'
import { matchesSearch, nameTerms } from '../../patterns/search'
import { describe } from '../account/moduleGuide'
import { useRead } from '../../patterns/useRead'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { ScopeDetails } from './ScopeDetails'
import { deadline, objectScope, pointName, roleName, scopeName, type Directory } from './shared'
import s from './access.module.css'

type DecisionProps = { result: Capabilities; data?: Directory }

// Permission simulations can show several members at once. Only the
// personal page shares its filter with a specific console history entry.
export function Decisions(props: DecisionProps) {
  const [query, search] = useState('')
  return <PermissionList {...props} query={query} search={search} />
}

function PermissionList({ result, data, query, search }: DecisionProps & { query: string; search: (value: string) => void }) {
  const q = query.trim().toLowerCase()
  const labels = new Map(result.labels?.map(p => [p.id, p.label]))
  const name = (id: string) => labels.get(id) || (data ? pointName(data, id) : id)
  const terms = (id: string) => [id, describe(id.split('.')[0]!).title, ...businessWords(id)]
  const space = result.permissions.filter(id => matchesSearch(q, name(id), ...terms(id)))
  const objects = result.objects.flatMap(o => {
    const names = nameTerms(o.name)
    const sources = o.sources.filter(v => matchesSearch(q, o.id, ...names, scopeName(o.scope), ...terms(v.permission),
      name(v.permission), v.bindingId, v.roleId, data ? roleName(data, v.roleId) : ''))
    return sources.length ? [{ ...o, sources }] : []
  })
  const groups = new Map<string, typeof objects>()
  for (const o of objects) {
    const group = groups.get(o.module)
    if (group) group.push(o)
    else groups.set(o.module, [o])
  }
  const permissions = new Map<string, string[]>()
  for (const id of space) {
    const key = id.split('.')[0]!
    const list = permissions.get(key)
    if (list) list.push(id)
    else permissions.set(key, [id])
  }
  const modules = [...new Set([...permissions.keys(), ...groups.keys()])].sort()
  const few = objects.length <= 3
  return <div className={s.stack}>
    <Input allowClear data-list-row={data ? undefined : 'permission-filter'} aria-label="筛选有效权限" placeholder="设备名、中文动作、权限键或授权编号"
      value={query} onChange={e => search(e.target.value)} />
    <div className={s.summary}>空间权限 {space.length} 项 · 资源授权 {objects.length} 项
      <div className={s.muted}>空间权限适用于当前空间，资源授权仅适用于列出的对象。标为需审批的动作仍需核对审批。</div>
      {!!objects.length && <div className={s.muted}>设备名称按读取范围显示。重名或未显示名称时，请核对对象编号。</div>}
    </div>
    {!!modules.length && <div className={s.permissions}>
      {modules.map(module => {
        const points = permissions.get(module) ?? []
        const list = groups.get(module) ?? []
        const open = !!q || (points.length > 0 && space.length <= 8) || (list.length > 0 && few)
        return <details key={module} data-permission-module={module} className={s.group} open={open}>
          <summary className={s.branch}>
            <strong>{describe(module).title}</strong> <span className={s.id}>{module}</span>
            <span className={s.totals}>{[
              points.length ? '空间权限 ' + points.length + ' 项' : '',
              list.length ? list.length + ' 个对象' : '',
            ].filter(Boolean).join(' · ')}</span>
          </summary>
          {points.map(id => <div key={id} className={s.point}><strong>{name(id)}</strong><span className={s.id}>{id}</span></div>)}
          {list.map(o => <details key={o.id} className={s.resource} open={!!q || few}>
            <summary>
              {o.name && <><strong>{o.name}</strong> · </>}
              <span title={o.id} className={s.id}>{objectScope(o)}</span> · {new Set(o.sources.map(v => v.permission)).size} 项动作
            </summary>
            <div className={s.muted}>对象编号 <span className={s.id}>{o.id}</span></div>
            <ScopeDetails scope={o.scope} />
            {!data && o.module === 'nodes' && o.actions.includes('nodes.read') &&
              <NodeLink to="nodes" node={o.id} label="节点详情" />}
            {o.sources.map((source, i) =>
              <div className={s.point} key={i}>
                <div>
                  <strong>{name(source.permission)}</strong>
                  <div className={s.id}>{source.permission}</div>
                  <div className={s.muted}>{data && roleName(data, source.roleId) + ' · '}{source.groupId ? '组授权' : '直接授权'} · {deadline(source.endsAt)}</div>
                  <div className={s.id}>来源 {source.bindingId}</div>
                </div>
                {o.conditional.includes(source.permission) ? <Status tone="warning">需核对审批</Status> : <Status tone="success">可用</Status>}
              </div>)}
          </details>)}
        </details>
      })}
    </div>}
    {!space.length && !objects.length && <Alert type="info" showIcon title="当前没有匹配的授权" />}
  </div>
}

export default function Mine({ client, accessCheck, refreshAccess }: Context) {
  const { memory } = useNavigation()
  const [query, search] = useState(memory.filters?.keyword ?? '')
  const { data, error } = useRead(client, 'capabilities', true, String(accessCheck))
  useListPosition(memory, !!data, { keyword: query })
  return <>
    <PageHeader title="我的权限" description="仅列出当前空间允许的动作。操作时会再次核对授权和审批状态。"
      actions={<Button onClick={refreshAccess}>刷新权限</Button>} />
    <Panel title="当前有效权限">
      {error ? <Alert showIcon type="error" title={error} /> : data ? <PermissionList result={data} query={query} search={search} /> : <LoadState state="loading" />}
    </Panel>
  </>
}
