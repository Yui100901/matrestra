import { useState } from 'react'
import { Select } from 'antd'
import type { Client } from '../../api/client'
import type { Account, FieldSpec, OperationRef, ProjectDetail, SceneCatalog, SceneChange, SceneInstance, SceneOperation, SceneTemplate } from '../../api/generated'
import ProjectStart from '../projects/ProjectStart'
import NextStep from '../../patterns/NextStep'
import { useQuery } from '../../patterns/useQuery'
import s from '../../patterns/Fields.module.css'

export type Data = { client: Client; detail: ProjectDetail; catalog: SceneCatalog }
export type Edit = Data & { draft: SceneChange; update: (v: SceneChange) => void }
export const empty: SceneChange = { action: '', template: null, instance: null, operation: null, ref: null }
export const titles: Record<string, string> = { template: '保存场景模板', bind: '确认实例绑定', retire: '停用场景实例', publish: '发布项目操作', disable: '停用项目操作' }
export const sources: Record<string, string> = { API: '控制台', APP: '控制端应用', FLOW_CALL: '上游项目操作', RESOURCE_EVENT: '资源事件' }
export const keyOf = (r: OperationRef) => [r.instanceId, r.key, r.version].join('.')
export const version = (r: OperationRef) => r.key + ' · v' + r.version
export const option = (value: string, label = value) => ({ value, label })
export const schema = (f: FieldSpec) => f.key + ' · ' + (f.required ? '必填' : '选填') + ' · ' +
  ({ integer: '整数', number: '数值', boolean: '布尔', string: '文本' }[f.type] ?? f.type) +
  (f.minimum != null ? ' ≥ ' + f.minimum : '') + (f.maximum != null ? ' ≤ ' + f.maximum : '') +
  (f.unit ? ' ' + f.unit : '') + (f.maxLength ? ' 最多 ' + f.maxLength + ' 字符' : '') +
  (f.choices?.length ? ' · ' + f.choices.join(' / ') : '')
export const templateFor = (items: SceneTemplate[], instance: SceneInstance) => items.find(t =>
  t.id === instance.templateId && t.version === instance.templateVersion)
export const current = (v: SceneInstance, o: SceneOperation) => !v.disabled && !o.disabled && o.bindingRevision === v.revision

export function ProjectChoice({ client, label, value, choose, account, name }: {
  account?: Account; name?: string
  client: Client; label: string; value: string; choose: (id: string) => void
}) {
  const [keyword, find] = useState('')
  const canRead = !account || account.scoped.includes('projects.read')
  const rows = useQuery(client, 'projectSearch', { keyword, offset: 0, limit: 30 }, canRead)
  if (!canRead && account) return <ProjectStart account={account} from="scenes" />
  const items = rows.data?.items.filter(v => !v.retired) ?? []
  if (account && rows.data && !items.length && !keyword && !value) return <ProjectStart account={account} from="scenes" />
  return <div className={s.field}>
    {label}
    <Select aria-label={label} showSearch={{ filterOption: false, searchValue: keyword, onSearch: find }}
      labelRender={v => v.label ?? name ?? '请重新选择项目'}
      loading={!rows.data && !rows.error} placeholder="输入项目名称搜索" value={value || undefined}
      options={items.map(v => option(v.id, v.name))} onChange={id => { find(''); choose(id) }} />
    {rows.error && <NextStep kind="error" message={rows.error} retry={rows.reload} />}
    {rows.data && !items.length && keyword && <NextStep kind="filtered" clear={() => find('')} />}
    {account && !value && !!items.length && <span className={s.muted}>选择项目以查看模板、场景和调用记录。</span>}
  </div>
}

export const replaceAt = <T,>(items: T[], index: number, item: T) => items.map((v, i) => i === index ? item : v)
