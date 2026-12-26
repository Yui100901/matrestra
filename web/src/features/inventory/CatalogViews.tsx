import { useState } from 'react'
import { Alert, Button, Input, Modal, Select } from 'antd'
import type { CatalogQuery, CatalogSchema, CatalogValue, CatalogView } from '../../api/generated'
import { type Client, Failure } from '../../api/client'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import { Review } from '../../patterns/Review'
import NextStep from '../../patterns/NextStep'
import { Labels, ValueInput } from './CatalogFields'
import { kinds } from './labels'
import s from '../../patterns/Fields.module.css'

export function Conditions({ schema, values, change }: {
  schema: CatalogSchema; values: CatalogValue[]; change: (conditions: CatalogValue[]) => void
}) {
  const [id, choose] = useState('')
  const [value, set] = useState('')
  const available = schema.fields.filter(f => !values.some(v => v.field === f.id))
  const field = available.find(f => f.id === id)
  const next = field?.type === 'tag' ? 'true' : value.trim()
  const pick = (id: string) => { choose(id); set('') }
  return <div className={s.actions}>
    {values.map(v => {
      const spec = schema.fields.find(f => f.id === v.field)
      return <Button key={v.field} aria-label={'移除条件' + spec?.name} onClick={() => change(values.filter(c => c !== v))}
        style={{ whiteSpace: 'normal', height: 'auto', overflowWrap: 'anywhere', maxWidth: '100%', paddingBlock: 8 }}>
        {spec?.name}{spec?.type !== 'tag' && ' = ' + v.value} ×
      </Button>
    })}
    {available.length > 0 && <Button onClick={() => pick(available[0]!.id)}>添加字段或标签条件</Button>}
    {field && <Modal open title="添加筛选条件" cancelText="取消" okText="应用条件" onCancel={() => pick('')}
      okButtonProps={{ disabled: !next || (field.type === 'number' && !Number.isFinite(Number(next))) }}
      onOk={() => { pick(''); change([...values, { field: field.id, value: next }]) }}>
      <div className={s.stack}>
        <span>只列出同时符合全部条件的资源。字段按完整值匹配。</span>
        <label className={s.field}>筛选字段<Select aria-label="筛选字段" value={id} onChange={pick}
          options={available.map(f => ({ label: f.name, value: f.id }))} /></label>
        {field.type === 'tag' ? <span>仅查看有「{field.name}」标签的资源</span> :
          <label className={s.field}>字段值<ValueInput field={field} value={value} change={set} /></label>}
      </div>
    </Modal>}
  </div>
}

export function useViews(client: Client) {
  return useRead(client, 'catalogViews')
}

type ViewRef = Pick<CatalogView, 'id' | 'revision'>

function differences(old: CatalogQuery, next: CatalogQuery, schema?: CatalogSchema | null) {
  const changes: string[] = []
  function compare(label: string, previous = '', current = '') {
    if (previous === current) return
    changes.push(!previous ? '新增 ' + label + ' · ' + current : !current ? '移除 ' + label + ' · ' + previous :
      '修改 ' + label + ' · ' + previous + ' → ' + current)
  }
  const kind = (v: string) => kinds[v] ?? (v === 'service' ? '服务' : v)
  compare('关键词', old.keyword, next.keyword)
  compare('资源类别', kind(old.kind), kind(next.kind))
  compare('包含已删除', old.includeRetired ? '是' : '', next.includeRetired ? '是' : '')
  const before = new Map(old.conditions?.map(v => [v.field, v.value]))
  const after = new Map(next.conditions?.map(v => [v.field, v.value]))
  for (const id of new Set([...before.keys(), ...after.keys()])) {
    const field = schema?.fields.find(v => v.id === id)
    const describe = (v?: string) => {
      if (!v) return ''
      if (field?.type === 'tag') return '已设置'
      if (field?.type === 'number' && Number.isFinite(Number(v))) return String(Number(v))
      return v
    }
    compare(field?.name ?? id, describe(before.get(id)), describe(after.get(id)))
  }
  return changes
}

type Props = {
  applied?: ViewRef
  views: ReturnType<typeof useViews>
  detach: () => void
  client: Client
  query: CatalogQuery
  pending: boolean
  schema?: CatalogSchema | null
  open: (query: CatalogQuery, view: ViewRef) => void
  notify: (message: string) => void
}

export function SavedViews({ client, query, pending, schema, open, notify, views, applied, detach }: Props) {
  const { run, busy, error, clear } = useAction()
  const [id, choose] = useState(applied?.id ?? '')
  const [draft, edit] = useState<CatalogView>()
  const [remove, deleting] = useState<CatalogView>()
  const current = views.data?.find(v => v.id === id)
  const original = views.data?.find(v => v.id === applied?.id && v.revision === applied.revision)
  const changes = original ? differences(original.query, query, schema) : []
  const mismatch = applied && views.data && !original
  async function recheck(err: unknown): Promise<never> {
    if (err instanceof Failure && err.status === 409) await views.reload()
    throw err
  }
  function start(view?: CatalogView) {
    clear()
    edit({ id: view?.id ?? '', name: view?.name ?? '', revision: view?.revision ?? 0, query: { ...query, offset: 0, limit: 0 } })
  }
  function save() {
    if (!draft || disabled) return
    void run(async () => {
      const v = await client.call('catalogSaveView', { ...draft, name: draft.name.trim() }).catch(recheck)
      edit(undefined)
      choose(v.id)
      notify('已保存个人视图「' + v.name + '」')
      open(v.query, v)
      await views.reload()
    })
  }
  function discard() {
    if (!remove) return
    void run(async () => {
      await client.call('catalogRemoveView', { id: remove.id, revision: remove.revision }).catch(recheck)
      deleting(undefined)
      if (remove.id === applied?.id) detach()
      choose('')
      notify('已删除个人视图，当前筛选和资源均保留')
      await views.reload()
    })
  }
  const disabled = pending || !schema || query.includeRetired
  return <div className={s.stack}>
    {views.error ? <NextStep kind="error" message={views.error} retry={views.reload} /> :
      <div className={s.actions}>
        {!!views.data?.length && <>
          <label className={s.field}>个人视图
            <Select aria-label="个人视图" placeholder="选择已保存的条件" style={{ minWidth: 168 }} value={current?.id}
              options={views.data.map(v => ({ value: v.id, label: v.name }))} onChange={choose} />
          </label>
          <Button disabled={!current} onClick={() => current && open(current.query, current)}>打开视图</Button>
        </>}
        <Button disabled={disabled || !views.data || views.data.length >= 40} onClick={() => start()}>保存为视图</Button>
        {current && <>
          {original && original.id === id && <Button disabled={disabled} onClick={() => start(original)}>更新视图</Button>}
          <Button danger onClick={() => { clear(); deleting(current) }}>删除视图</Button>
        </>}
      </div>}
    {original && schema && <div className={s.wrap}>已打开「{original.name}」 · {pending ? '搜索后可核对条件变化' :
      changes.length ? '已修改 ' + changes.length + ' 项条件' : '条件与视图一致'}</div>}
    {current && current.id !== original?.id && <span className={s.muted}>点「打开视图」后才会应用所选条件。</span>}
    {mismatch && <Alert type="warning" title="原视图已删除或更新。当前条件尚未保存，请重新打开视图或另存。" />}
    {query.includeRetired && <span className={s.muted}>个人视图只保存当前资源的条件。请先取消包含已删除。</span>}
    {draft && <Modal open title={draft.id ? '更新个人视图' : '保存个人视图'} okText="保存视图" cancelText="取消"
      onCancel={() => edit(undefined)} okButtonProps={{ disabled: disabled || !draft.name.trim() || (!!draft.id && !original) }} confirmLoading={busy} onOk={save}>
      <div className={s.stack}>
        <label className={s.field}>视图名称<Input maxLength={48} value={draft.name} onChange={e => edit({ ...draft, name: e.target.value })} /></label>
        <div className={s.note}>
          <div>关键词　{draft.query.keyword || '不限'}</div>
          <div>类别　{kinds[draft.query.kind] ?? (draft.query.kind === 'service' ? '服务' : '全部类别')}</div>
          {schema && <Labels schema={schema} values={draft.query.conditions ?? []} />}
        </div>
        <span>仅本人可用。每次打开都按最新权限重新查询。不会保存所选资源，也不会启动操作。</span>
        {draft.id && original && <div className={s.note}>
          <strong>将更新「{original.name}」 · 修订 {original.revision}</strong>
          {original.name !== draft.name.trim() && <div>修改视图名称 · {original.name} → {draft.name.trim()}</div>}
          {changes.length ? changes.map((v, i) => <div key={i}>{v}</div>) : <div>筛选条件未变</div>}
        </div>}
        {draft.id && !original && <span>视图已变化或不可用。请取消并重新核对。</span>}
        {error && <Alert type="error" title={error} />}
      </div>
    </Modal>}
    {remove && <Review open title="删除个人视图" action="确认删除" close={() => deleting(undefined)}
      error={error} disabled={busy} confirm={discard}>只删除「{remove.name}」的查询条件，保留全部资源。</Review>}
  </div>
}
