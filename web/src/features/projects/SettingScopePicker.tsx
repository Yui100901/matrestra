import { useState, type ReactNode } from 'react'
import { Button, Input, Pagination, Select } from 'antd'
import type { SettingScope } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { useProjectAddress } from '../../patterns/projectTarget'
import { useRead } from '../../patterns/useRead'
import type { Context } from '../account/Workspace'
import { LoadState } from '../../ui'
import s from '../../patterns/Fields.module.css'

type Props = Pick<Context, 'client' | 'account'> & {
  route?: { scope: SettingScope; change: (scope: SettingScope) => void; syncAddress?: boolean }
  children: (scope: SettingScope, label: string) => ReactNode
}

export const layer = (v: SettingScope) => v.setId ? '变量集合' : v.environment ? '环境' : v.projectId ? '项目' : '空间'
export const sameScope = (a: SettingScope, b: SettingScope) => a.projectId === b.projectId && a.environment === b.environment && a.setId === b.setId

export default function SettingScopePicker({ client, account, route, children }: Props) {
  const defaults = account.permissions.includes('projects.defaults')
  const projects = account.scoped.includes('projects.settings') && account.scoped.includes('projects.read')
  const [local, setLocal] = useState<SettingScope>({ projectId: '', environment: '' })
  const scope = route?.scope ?? local
  const change = route?.change ?? setLocal
  const { projectId: selected, environment: env } = scope
  const [query, search] = useState({ keyword: '', offset: 0, limit: 50 })
  const grants = useRead(client, 'capabilities', projects)
  const list = useQuery(client, 'projectSearch', query, projects)
  const allowed = (id: string) => grants.data?.objects.some(v => v.module === 'projects' && v.id === id && v.actions.includes('projects.settings'))
  const detail = useQuery(client, 'projectDetail', { id: selected }, !!selected && !!allowed(selected))
  const options = (list.data?.items ?? []).filter(p => allowed(p.id)).map(p => ({ value: p.id, label: p.name }))
  const collections = useQuery(client, 'variableSets', { id: selected }, !!selected && !!allowed(selected))
  const set = collections.data?.items.find(v => v.id === scope.setId)
  const project = detail.data?.project
  if (project && !options.some(v => v.value === project.id)) options.unshift({ value: project.id, label: project.name })
  if (defaults) options.unshift({ value: '', label: '空间默认' })
  const name = scope.setId ? set && '集合 · ' + set.name : detail.data?.environments.find(v => v.id === env)?.name
  const missing = selected ? !projects || (grants.data && !allowed(selected)) || (project && env && !name) || !!(scope.setId && collections.data && !set) : !!env || !!scope.setId
  const ready = selected ? !!project && (!(env || scope.setId) || !!name) : defaults && !env && !scope.setId
  useProjectAddress(route?.syncAddress ? selected : undefined, ready ? project : undefined,
    !!missing || !!detail.error || !!grants.error)
  const label = project ? project.name + (name ? ' / ' + name : ' / 项目默认') : '空间默认'
  return <div className={s.stack}>
    {projects && <div className={s.fields}>
      <div className={s.field}>选择范围
        <Select aria-label="配置范围" placeholder={selected && !missing && !project && !detail.error ? '正在核对项目…' : '请选择可读项目'}
          loading={!list.data && !list.error}
          value={selected ? project?.id : defaults && !missing ? '' : undefined} options={options}
          onChange={projectId => change({ projectId, environment: '' })} />
      </div>
      {project && <div className={s.field}>选择环境
        <Select aria-label="配置环境" value={missing ? undefined : scope.setId ? 'set:' + scope.setId : env} onChange={key => change(
            key.startsWith('set:') ? { projectId: selected, environment: '', setId: key.slice(4) } : { projectId: selected, environment: key })}
          options={[{ value: '', label: '项目默认' },
          ...detail.data!.environments.map(v => ({ value: v.id, label: v.name })),
          ...(collections.data?.items ?? []).filter(v => !v.archived || v.id === scope.setId).map(v =>
            ({ value: 'set:' + v.id, label: '集合 · ' + v.name + (v.archived ? '（已归档）' : ''), disabled: v.archived }))]} />
      </div>}
    </div>}
    {projects && (query.keyword || (list.data?.total ?? 0) > query.limit || query.offset > 0) &&
      <div className={s.actions}>
        <Input.Search aria-label="搜索配置项目" allowClear onSearch={keyword => search({ ...query, keyword, offset: 0 })} />
        <Pagination simple hideOnSinglePage total={list.data?.total ?? 0} current={query.offset / query.limit + 1}
          pageSize={query.limit} onChange={n => search({ ...query, offset: (n - 1) * query.limit })} />
      </div>}
    {(list.error || grants.error || detail.error || collections.error) && <LoadState state="error" retry={() => { list.reload(); void grants.reload(); detail.reload(); collections.reload() }} />}
    {missing && <div className={s.note}>此项目或环境已不可用或未授予配置读取权限。
      <Button onClick={() => change({ projectId: '', environment: '' })}>{defaults ? '转到空间默认' : '重新选择项目'}</Button></div>}
    {!missing && !selected && !defaults && <div className={s.note}>请选择项目。仅显示获准读取的项目及环境配置。</div>}
    {ready && <div key={JSON.stringify(scope)} className={s.stack}>{children(scope, label)}</div>}
  </div>
}
