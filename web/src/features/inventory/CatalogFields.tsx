import { useId, useState } from 'react'
import { Alert, Checkbox, Input, Modal, Select, Tag } from 'antd'
import type { CatalogDelta, CatalogEdit, CatalogField, CatalogPage, CatalogSchema, CatalogValue, Resource } from '../../api/generated'
import type { Client } from '../../api/client'
import { Review } from '../../patterns/Review'
import Sensitive from '../../patterns/Sensitive'
import { useAction } from '../../patterns/useAction'
import { checkChoices } from './choices'
import { options } from './labels'
import s from '../../patterns/Fields.module.css'

const types: Record<string, string> = { text: '文本', number: '数字', choice: '下拉选项', tag: '标签' }
const blank: CatalogField = { id: '', type: 'choice', name: '', options: [] }
type Actions = { client: Client; close: () => void; saved: (message: string) => void }

export function FieldEditor({ client, schema, close, saved }: Actions & { schema: CatalogSchema }) {
  const { run, busy, error, clear } = useAction()
  const [value, edit] = useState(blank)
  const [lines, fill] = useState('')
  const help = useId()
  const initial = schema.fields.find(f => f.id === value.id)
  const choices = checkChoices(initial?.options ?? [], lines)
  const field = { ...value, name: value.name.trim(), options: choices.options }
  const invalid = !field.name || (field.type === 'choice' && (!field.options.length || !!choices.problems.length)) ||
    (!initial && schema.fields.length >= 32)
  function choose(v: CatalogField) { edit(v); fill(''); clear() }
  function submit() {
    if (invalid) return
    void run(async () => {
      await client.call('catalogDefine', { field, revision: schema.revision })
      saved('已保存空间字段「' + field.name + '」')
    })
  }
  return <Modal open title="管理字段和标签" onCancel={close} onOk={submit} confirmLoading={busy}
    cancelText="取消" okText="保存定义" okButtonProps={{ disabled: invalid }}>
    <div className={s.stack}>
      <p>本空间共用，已定义 {schema.fields.length} / 32 项。修改名称会同步改变所有资源的显示。不要填写秘密。</p>
      <label className={s.field}>管理已有字段
        <Select aria-label="管理已有字段" value={value.id} onChange={id => choose(schema.fields.find(f => f.id === id) ?? blank)}
          options={[{ value: '', label: '新增字段或标签' }, ...schema.fields.map(f => ({ value: f.id, label: f.name }))]} />
      </label>
      <label className={s.field}>字段名称<Input aria-label="字段名称" maxLength={40} value={value.name}
        placeholder="例如楼层、团队或重点巡检" onChange={e => edit({ ...value, name: e.target.value })} /></label>
      <label className={s.field}>字段类型<Select aria-label="字段类型" options={options(types)} value={value.type}
        disabled={!!initial} onChange={type => { edit({ ...value, type }); fill('') }} /></label>
      {field.type === 'choice' && <>
        {initial && <div>已使用的选项会保留。{initial.options.join('、')}</div>}
        <label className={s.field}>新增选项，每行一项
          <Input.TextArea aria-label="新增选项" value={lines} rows={4} aria-describedby={help}
            aria-invalid={!!choices.problems.length} status={choices.problems.length ? 'error' : undefined}
            onChange={e => fill(e.target.value)} placeholder={'一楼\n二楼'} /></label>
        <div id={help} aria-live="polite">
          <span className={s.muted}>合计 {choices.options.length} / 32 项，每项最多 48 字。忽略空行和首尾空白，行号按输入框原文计算。</span>
          {choices.problems.slice(0, 8).map(v => <div className={s.problem} key={v}>{v}</div>)}
          {choices.problems.length > 8 && <div className={s.problem}>另有 {choices.problems.length - 8} 处，请先修改上述选项。</div>}
        </div>
      </>}
      {field.type === 'tag' && <span className={s.muted}>定义后可为任意获准的资源添加或移除这个标签。</span>}
      {error && <Alert type="error" title={error} />}
    </div>
  </Modal>
}

export function labeledValues(schema: CatalogSchema, values: CatalogValue[]) {
  return values.flatMap(v => {
    const field = schema.fields.find(f => f.id === v.field)
    return field ? [{ name: field.name, type: field.type, value: v.value }] : []
  })
}

export function Labels({ schema, values }: { schema: CatalogSchema; values: CatalogValue[] }) {
  return <div className={s.actions}>
    {labeledValues(schema, values).map(v => v.type === 'tag' ?
      <Tag key={v.name} color="blue" style={{ whiteSpace: 'normal' }}>{v.name}</Tag> :
      <span key={v.name} className={s.muted}>{v.name} · {v.value}</span>)}
  </div>
}

export function ValueInput({ field, value, change }: {
  field: CatalogField; value: string; change: (value: string) => void
}) {
  if (field.type === 'tag') return <span>添加标签「{field.name}」</span>
  if (field.type === 'choice') return <Select aria-label="字段值" placeholder="选择选项" value={value || undefined}
    options={field.options.map(v => ({ value: v, label: v }))} onChange={change} />
  return <Input aria-label="字段值" maxLength={120} inputMode={field.type === 'number' ? 'decimal' : 'text'}
    placeholder={field.type === 'number' ? '输入数字' : '输入普通文本'} value={value} onChange={e => change(e.target.value)} />
}

type EditProps = Actions & { schema: CatalogSchema; page: CatalogPage; items: Resource[] }
export function ProfileEditor({ client, schema, items, page, close, saved }: EditProps) {
  const { busy, run, error, clear } = useAction()
  const [id, pick] = useState(schema.fields[0]!.id)
  const field = schema.fields.find(f => f.id === id)!
  const [value, set] = useState('')
  const [remove, reset] = useState(false)
  const [preview, show] = useState<{ change: CatalogEdit; deltas: CatalogDelta[] }>()
  const next = remove ? '' : field.type === 'tag' ? 'true' : value.trim()
  const batch = items.length > 1
  const invalid = !remove && (!next || (field.type === 'number' && !Number.isFinite(Number(next))))
  const title = batch ? '批量设置资料' : '设置资源资料'
  function inspect() {
    const change = { schemaRevision: schema.revision, patch: [{ field: field.id, value: next }],
      targets: items.map(item => ({ id: item.id, revision: item.revision,
        profileRevision: page.profiles!.find(p => p.id === item.id)!.revision })) }
    void run(async () => show({ change, deltas: await client.call('catalogPreview', change) }))
  }
  if (!preview) return <Modal open title={title} okText="预览资料变更" onOk={inspect} confirmLoading={busy}
    okButtonProps={{ disabled: invalid }} cancelText="取消" onCancel={close}>
    <div className={s.stack}>
      <span className={s.wrap}>{items.map(v => v.name).join('、')} · 共 {items.length} 项</span>
      <label className={s.field}>管理字段<Select aria-label="管理字段" value={field.id}
        options={schema.fields.map(f => ({ value: f.id, label: f.name }))}
        onChange={v => { pick(v); set(''); reset(false); clear() }} /></label>
      {!remove && <div className={s.field}><ValueInput field={field} value={value} change={set} /></div>}
      <Checkbox checked={remove} onChange={e => reset(e.target.checked)}>{field.type === 'tag' ? '移除标签' : '清除此字段'}</Checkbox>
      <div className={s.muted}>只改变所选资料。设备属性、接入身份和权限均保持不变。</div>
      {error && <Alert type="error" title={error} />}
    </div>
  </Modal>
  const display = (list: CatalogValue[]) => {
    const v = list.find(v => v.field === field.id)
    return !v ? '未设置' : field.type === 'tag' ? '已添加' : '「' + v.value + '」'
  }
  const raw = (list: CatalogValue[]) => list.find(v => v.field === field.id)?.value
  const changed = preview.deltas.filter(d => raw(d.before) !== raw(d.after)).length
  const summary = <div className={s.stack}>
    <strong>{field.name} · 变更 {changed} 项，保持原值 {items.length - changed} 项</strong>
    {preview.deltas.map(v => <div key={v.id} className={s.row}>
      <div className={s.grow}>{v.name}<div className={s.code}>{v.id}</div></div>
      <span>{display(v.before)} → {display(v.after)}</span>
    </div>)}
  </div>
  const back = () => { clear(); show(undefined) }
  const submit = async (token: string) => {
    await client.call('catalogApply', { change: preview.change, token })
    saved('资料已保存 · 变更 ' + changed + ' 项')
  }
  if (batch && changed) return <Sensitive client={client} title="核对批量资料" danger="确认后同时更新所有选中项。任一修订或权限变化都会阻止整批提交。"
    verify={proof => client.call('catalogReview', { change: preview.change, proof })} submit={submit} close={back}>{summary}</Sensitive>
  return <Review open title="核对资料变更" action="保存资料" disabled={busy || !changed} error={error}
    close={back} confirm={() => void run(() => submit(''))}>{summary}</Review>
}
