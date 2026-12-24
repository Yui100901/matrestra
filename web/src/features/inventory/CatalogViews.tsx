import { useState } from 'react'
import { Alert, Button, Input, Modal, Select } from 'antd'
import type { CatalogQuery, CatalogSchema, CatalogValue, CatalogView } from '../../api/generated'
import type { Client } from '../../api/client'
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
          <div className={s.field}><ValueInput field={field} value={value} change={set} /></div>}
      </div>
    </Modal>}
  </div>
}

type Props = {
  client: Client
  query: CatalogQuery
  schema?: CatalogSchema | null
  open: (query: CatalogQuery) => void
  notify: (message: string) => void
}

export function SavedViews({ client, query, schema, open, notify }: Props) {
  const views = useRead(client, 'catalogViews')
  const { run, busy, error, clear } = useAction()
  const [id, choose] = useState('')
  const [draft, edit] = useState<CatalogView>()
  const [remove, deleting] = useState<CatalogView>()
  const current = views.data?.find(v => v.id === id)
  function start(view?: CatalogView) {
    clear()
    edit({ id: view?.id ?? '', name: view?.name ?? '', revision: view?.revision ?? 0, query: { ...query, offset: 0, limit: 0 } })
  }
  function save() {
    if (!draft) return
    void run(async () => {
      const v = await client.call('catalogSaveView', { ...draft, name: draft.name.trim() })
      edit(undefined)
      choose(v.id)
      notify('已保存个人视图「' + v.name + '」')
      open(v.query)
      await views.reload()
    })
  }
  function discard() {
    if (!remove) return
    void run(async () => {
      await client.call('catalogRemoveView', { id: remove.id, revision: remove.revision })
      deleting(undefined)
      choose('')
      notify('已删除个人视图，当前筛选和资源均保留')
      await views.reload()
    })
  }
  const disabled = !schema || query.includeRetired
  return <div className={s.stack}>
    {views.error ? <NextStep kind="error" message={views.error} retry={views.reload} /> :
      <div className={s.actions}>
        {!!views.data?.length && <>
          <label className={s.field}>个人视图
            <Select aria-label="个人视图" placeholder="选择已保存的条件" style={{ minWidth: 168 }} value={current?.id}
              options={views.data.map(v => ({ value: v.id, label: v.name }))} onChange={choose} />
          </label>
          <Button disabled={!current} onClick={() => current && open(current.query)}>打开视图</Button>
        </>}
        <Button disabled={disabled || !views.data || views.data.length >= 40} onClick={() => start()}>保存为视图</Button>
        {current && <>
          <Button disabled={disabled} onClick={() => start(current)}>更新视图</Button>
          <Button danger onClick={() => { clear(); deleting(current) }}>删除视图</Button>
        </>}
      </div>}
    {query.includeRetired && <span className={s.muted}>个人视图只保存当前资源的条件。请先取消包含已删除。</span>}
    {draft && <Modal open title={draft.id ? '更新个人视图' : '保存个人视图'} okText="保存视图" cancelText="取消"
      onCancel={() => edit(undefined)} okButtonProps={{ disabled: !draft.name.trim() }} confirmLoading={busy} onOk={save}>
      <div className={s.stack}>
        <label className={s.field}>视图名称<Input maxLength={48} value={draft.name} onChange={e => edit({ ...draft, name: e.target.value })} /></label>
        <div className={s.note}>
          <div>关键词　{draft.query.keyword || '不限'}</div>
          <div>类别　{kinds[draft.query.kind] ?? (draft.query.kind === 'service' ? '服务' : '全部类别')}</div>
          {schema && <Labels schema={schema} values={draft.query.conditions ?? []} />}
        </div>
        <span>仅本人可用。每次打开都按最新权限重新查询。不会保存所选资源，也不会启动操作。</span>
        {draft.id && <span>将以以上条件替换此视图原先的条件。</span>}
        {error && <Alert type="error" title={error} />}
      </div>
    </Modal>}
    {remove && <Review open title="删除个人视图" action="确认删除" close={() => deleting(undefined)}
      error={error} disabled={busy} confirm={discard}>只删除「{remove.name}」的查询条件，保留全部资源。</Review>}
  </div>
}
