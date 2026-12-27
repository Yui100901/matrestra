import { useId, useState } from 'react'
import { Alert, Button, Checkbox, Input, Modal, Select, Tag } from 'antd'
import type { CatalogDelta, CatalogEdit, CatalogField, CatalogPage, CatalogSchema, CatalogValue, Resource } from '../../api/generated'
import type { Client } from '../../api/client'
import { useDraft } from '../../patterns/useDraft'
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
  const changed = !!lines || value.name !== (initial?.name ?? '') || value.type !== (initial?.type ?? blank.type)
  const discard = useDraft(changed || busy)
  const choices = checkChoices(initial?.options ?? [], lines)
  const field = { ...value, name: value.name.trim(), options: choices.options }
  const invalid = !field.name || (field.type === 'choice' && (!field.options.length || !!choices.problems.length)) ||
    (!initial && schema.fields.length >= 32)
  function choose(v: CatalogField) {
    if (busy) return
    function reset() { edit(v); fill(''); clear() }
    if (changed) discard(reset)
    else reset()
  }
  function submit() {
    if (invalid) return
    void run(async () => {
      await client.call('catalogDefine', { field, revision: schema.revision })
      saved('已保存空间字段「' + field.name + '」')
    })
  }
  return (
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
      <div className={s.actions}>
        <Button type="primary" disabled={invalid || !changed} loading={busy} onClick={submit}>保存定义</Button>
        <Button disabled={busy} onClick={close}>取消</Button>
      </div>
    </div>
  )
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

export function ValueInput({ field, value, change, label = '字段值' }: {
  label?: string
  field: CatalogField; value: string; change: (value: string) => void
}) {
  if (field.type === 'tag') return <span>添加标签「{field.name}」</span>
  if (field.type === 'choice') return <Select aria-label={label} placeholder="选择选项" value={value || undefined}
    options={field.options.map(v => ({ value: v, label: v }))} onChange={change} />
  return <Input aria-label={label} maxLength={120} inputMode={field.type === 'number' ? 'decimal' : 'text'}
    placeholder={field.type === 'number' ? '输入数字' : '输入普通文本'} value={value} onChange={e => change(e.target.value)} />
}

type EditProps = Actions & { schema: CatalogSchema; page: CatalogPage; items: Resource[] }
type Row = { id: string; value: string; remove: boolean }
const row = (id = ''): Row => ({ id, value: '', remove: false })

function patchValue(field: CatalogField | undefined, input: Row) {
  if (!field) return
  if (input.remove) return { field: field.id, value: '' }
  const value = field.type === 'tag' ? 'true' : input.value.trim()
  if (!value || Array.from(value).length > 120 || /\p{Cc}/u.test(value)) return
  if (field.type === 'number' && (!Number.isFinite(Number(value)) || Math.abs(Number(value)) > 1e15 ||
    !/^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$/.test(value))) return
  return { field: field.id, value }
}

function Changes({ deltas, fields }: { deltas: CatalogDelta[]; fields: CatalogField[] }) {
  const raw = (list: CatalogValue[], field: CatalogField) => list.find(v => v.field === field.id)?.value
  function display(list: CatalogValue[], field: CatalogField) {
    const v = raw(list, field)
    return !v ? '未设置' : field.type === 'tag' ? '已添加' : '「' + v + '」'
  }
  return <div className={s.stack}>
    {fields.map(f => {
      const count = deltas.filter(d => raw(d.before, f) !== raw(d.after, f)).length
      return <strong key={f.id}>{f.name} · 变更 {count} 项，保持原值 {deltas.length - count} 项</strong>
    })}
    {deltas.map(v => <div key={v.id} className={s.note}>
      <strong>{v.name}</strong>{v.requiresConfirmation && <Tag color="orange">覆盖或清除已有值</Tag>}
      <div className={s.code}>{v.id}</div>
      {fields.map(f => <div key={f.id}>{f.name} · {display(v.before, f)}
        {raw(v.before, f) === raw(v.after, f) ? '（保持原值）' : ' → ' + display(v.after, f)}</div>)}
    </div>)}
    <span>未列出的字段和标签保留各自的原值。</span>
  </div>
}

export function ProfileEditor({ client, schema, items, page, close, saved }: EditProps) {
  const { busy, run, error, clear } = useAction()
  const [rows, set] = useState<Row[]>(() => [row(schema.fields[0]!.id)])
  const [preview, show] = useState<{ change: CatalogEdit; deltas: CatalogDelta[]; changed: number }>()
  const fields = new Map(schema.fields.map(f => [f.id, f]))
  const patch = rows.flatMap(v => patchValue(fields.get(v.id), v) ?? [])
  const batch = items.length > 1
  const invalid = patch.length !== rows.length || new Set(rows.map(v => v.id)).size !== rows.length
  const title = batch ? '批量设置属性' : '设置资源属性'
  async function save(change: CatalogEdit, changed: number, token = '') {
    await client.call('catalogApply', { change, token })
    saved('属性已保存 · 变更 ' + changed + ' 项')
  }
  function inspect() {
    if (invalid) return
    const change = { schemaRevision: schema.revision, patch,
      targets: items.map(item => ({ id: item.id, revision: item.revision,
        profileRevision: page.profiles!.find(p => p.id === item.id)!.revision })) }
    void run(async () => {
      const deltas = await client.call('catalogPreview', change)
      const changed = deltas.filter(d => JSON.stringify(d.before) !== JSON.stringify(d.after)).length
      if (!batch && changed && !deltas.some(d => d.requiresConfirmation)) await save(change, changed)
      else show({ change, deltas, changed })
    })
  }
  if (!preview) return <Modal open title={title} okText={batch ? '预览属性变更' : '保存属性'} onOk={inspect} confirmLoading={busy}
    okButtonProps={{ disabled: invalid }} cancelText="取消" onCancel={() => { if (!busy) close() }}>
    <div className={s.stack}>
      <span className={s.wrap}>{items.map(v => v.name).join('、')} · 共 {items.length} 项</span>
      {!batch && <div className={s.code}>{items[0]?.id}</div>}
      {rows.map((v, i) => {
        const field = fields.get(v.id)
        const suffix = i ? ' ' + (i + 1) : ''
        const available = schema.fields.filter(f => f.id === v.id || !rows.some(r => r.id === f.id))
        function replace(next: Row) { if (busy) return; clear(); set(rows.map((item, n) => i === n ? next : item)) }
        return <div key={i} className={s.stack + ' ' + s.note}>
          <label className={s.field}>管理字段{suffix}<Select aria-label={'管理字段' + suffix} value={v.id || undefined}
            placeholder="选择要更改的字段或标签" options={available.map(f => ({ value: f.id, label: f.name }))}
            onChange={id => replace(row(id))} /></label>
          {field && <>
            {!v.remove && (field.type === 'tag' ? <span>添加标签「{field.name}」</span> :
              <label className={s.field}>字段值{suffix}<ValueInput field={field} value={v.value} label={'字段值' + suffix}
                change={value => replace({ ...v, value })} /></label>)}
            {v.value && !patchValue(field, v) && <span className={s.problem}>{field.type === 'number'
              ? '请输入绝对值不超过 10¹⁵ 的有效数字' : '请填写有效内容，最多 120 字'}</span>}
            <Checkbox checked={v.remove} onChange={e => replace({ ...v, remove: e.target.checked })}>
              {field.type === 'tag' ? '移除标签' : '清除此字段'}{suffix}</Checkbox>
          </>}
          {rows.length > 1 &&
            <Button disabled={busy} onClick={() => { clear(); set(rows.filter((_, j) => i !== j)) }}>不更改第 {i + 1} 项</Button>}
        </div>
      })}
      {rows.length < schema.fields.length &&
        <Button disabled={busy || rows.some(r => !r.id)} onClick={() => set([...rows, row()])}>再添加一个字段或标签</Button>}
      <div className={s.muted}>未选择的字段和标签保留原值。设备属性、接入身份和权限均保持不变。</div>
      {error && <Alert type="error" title={error} />}
    </div>
  </Modal>
  const edited = preview.change.patch.map(v => fields.get(v.field)!)
  const { change, deltas, changed } = preview
  const summary = <Changes deltas={deltas} fields={edited} />
  const back = () => { if (!busy) { clear(); show(undefined) } }
  if (deltas.some(d => d.requiresConfirmation)) return <Sensitive client={client} title={batch ? '核对批量属性' : '核对属性变更'}
    danger="标记的资源将覆盖或清除已有值。任何一项的修订或权限变化都会阻止本次提交。"
    acknowledge={() => client.call('catalogReview', { change })}
    submit={token => save(change, changed, token)} close={back}>{summary}</Sensitive>
  return <Review open title={changed ? '核对属性变更' : '属性没有变化'} action="保存属性" disabled={busy || !changed} error={error}
    close={back} confirm={() => void run(() => save(change, changed))}>{summary}</Review>
}
