import { useContext, useId, useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { Client } from '../../api/client'
import type { ArtifactFilter } from '../../api/generated'
import { VariableScope } from '../projects/VariableScope'
import { useQuery } from '../../patterns/useQuery'
import s from '../../patterns/Fields.module.css'

export const states: Record<string, string> = { received: '已登记', verified: '核验通过', invalid: '核验异常' }

export default function ArtifactFilters({ client, projectId, apply, disabled, canRead }: {
  client: Client; projectId: string; apply: (fields: ArtifactFilter) => void; disabled: boolean; canRead: boolean
}) {
  const [form, set] = useState<ArtifactFilter>({})
  const [more, expand] = useState(false)
  const { settings, environments } = useContext(VariableScope)
  const sets = useQuery(client, 'variableSets', { id: projectId }, settings && canRead && more)
  const sources = useQuery(client, 'repositories', { id: projectId }, more)
  const aliases = useId()
  const sha = form.commit?.trim()
  const invalid = !!sha && !/^[0-9a-fA-F]{1,64}$/.test(sha)
  const text = (field: keyof ArtifactFilter, label: string, placeholder: string, length = 128) =>
    <label className={s.field}>{label}<Input placeholder={placeholder} aria-label={label} value={form[field] ?? ''} maxLength={length}
      onChange={e => set({ ...form, [field]: e.target.value })} allowClear /></label>
  const select = (field: keyof ArtifactFilter, label: string, options: { value: string; label: string }[]) =>
    <div className={s.field}>{label}<Select aria-label={label} allowClear placeholder="全部" value={form[field]}
      showSearch={{ optionFilterProp: 'label' }} options={options} onChange={value => set({ ...form, [field]: value })} /></div>
  return <form className={s.stack} onSubmit={event => {
    event.preventDefault()
    if (!disabled && !invalid) apply(Object.fromEntries(Object.entries(form).flatMap(([k, v]) => v?.trim() ? [[k, v.trim()]] : [])))
  }}>
    <div className={s.fields}>
      {text('product', '产物名称', '按名称查找', 80)}
      {select('kind', '产物类型', [{ value: 'file', label: '文件' }, { value: 'directory', label: '目录' }])}
      {select('verification', '核验状态', Object.entries(states).map(([value, label]) => ({ value, label })))}
      {text('commit', '提交 SHA', '完整提交号或前缀', 64)}
    </div>
    {more && <div className={s.fields}>
      <label className={s.field}>来源仓库
        <Input aria-label="来源仓库" list={aliases} placeholder="选择或填写历史别名" value={form.repository ?? ''} allowClear
          maxLength={1024} onChange={e => set({ ...form, repository: e.target.value })} />
        <datalist id={aliases}>{(sources.data?.set.items ?? []).flatMap(r => [r.alias, ...(r.submodules ?? []).map(m => r.alias + '/' + m.path)])
          .map(alias => <option key={alias} value={alias} />)}</datalist>
      </label>
      {text('ref', 'Git 引用', '分支、标签或完整 SHA', 512)}
      {settings && canRead && select('setId', '变量集合', (sets.data?.items ?? []).map(v => ({ value: v.id, label: v.name + (v.archived ? ' · 已归档' : '') })))}
      {select('environment', '构建环境', environments.map(v => ({ value: v.id, label: v.name })))}
      {text('nodeId', '构建服务器编号', '填写完整编号')}
      {text('runId', '来源运行编号', '填写完整编号')}
    </div>}
    {more && (sets.error || sources.error) && <Alert type="warning" title={sets.error || sources.error} />}
    {invalid && <span role="alert">请输入 1 至 64 位十六进制提交号。</span>}
    <div className={s.actions}>
      <Button type="primary" htmlType="submit" disabled={disabled || invalid}>应用筛选</Button>
      <Button disabled={disabled} onClick={() => { set({}); apply({}) }}>清除筛选</Button>
      <Button type="link" aria-expanded={more} onClick={() => expand(!more)}>{more ? '收起来源筛选' : '更多来源筛选'}</Button>
    </div>
  </form>
}
