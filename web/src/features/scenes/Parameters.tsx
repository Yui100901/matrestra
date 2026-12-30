import { createContext, useContext, useLayoutEffect } from 'react'
import { Alert, Button, Checkbox, Input, InputNumber, Select } from 'antd'
import type { FieldSpec, SceneArgument } from '../../api/generated'
import { checkArguments, parameterLimit } from './arguments'
import { option, replaceAt, schema } from './common'
import { fitsTemplate } from './projection'
import s from '../../patterns/Fields.module.css'
import c from './Editor.module.css'

type Props = { label: string; specs: FieldSpec[]; change: (fields: FieldSpec[]) => void }
const types = [option('integer', '整数'), option('number', '数值'), option('boolean', '布尔'), option('string', '文本')]
function field(type: string, key = '', required = true): FieldSpec {
  return { key, type, required, unit: '', maxLength: type === 'string' ? 128 : 0 }
}

export function Parameters({ label, specs, change }: Props) {
  return <div className={s.stack}>
    <div className={s.actions}><strong>{label}</strong>
      <Button size="small" disabled={specs.length >= parameterLimit} onClick={() => change([...specs, field('integer')])}>添加{label}</Button>
    </div>
    {specs.map((f, i) => {
      const edit = (patch: Partial<FieldSpec>) => change(replaceAt(specs, i, { ...f, ...patch }))
      const name = label + (i + 1)
      return <div key={i} className={s.row}>
        <div className={s.grow}>
          <div className={s.fields}>
            <label className={s.field}>{name}名称<Input aria-label={name + '名称'} placeholder="小写字母开头" value={f.key} onChange={e => edit({ key: e.target.value })} /></label>
            <label className={s.field}>类型<Select aria-label={name + '类型'} options={types} value={f.type} onChange={type => change(replaceAt(specs, i, field(type, f.key, f.required)))} /></label>
            {['number', 'integer'].includes(f.type) && <div className={c.bounds}>
              <label className={s.field}>下限<InputNumber aria-label={name + '下限'} value={f.minimum} onChange={minimum => edit({ minimum })} /></label>
              <label className={s.field}>上限<InputNumber aria-label={name + '上限'} value={f.maximum} onChange={maximum => edit({ maximum })} /></label>
              <label className={s.field}>单位<Input aria-label={name + '单位'} value={f.unit} onChange={e => edit({ unit: e.target.value })} /></label>
            </div>}
            {f.type === 'string' && <>
              <label className={s.field}>最长字符数<InputNumber aria-label={name + '长度'} min={1} max={4096} value={f.maxLength} onChange={v => edit({ maxLength: v ?? 1 })} /></label>
              <label className={s.field}>允许值<Select mode="tags" aria-label={name + '允许值'} placeholder="留空允许任意文本" value={f.choices ?? []} onChange={choices => edit({ choices })} /></label>
            </>}
          </div>
          <Checkbox checked={f.required} onChange={e => edit({ required: e.target.checked })}>必填</Checkbox>
        </div>
        <Button size="small" danger onClick={() => change(specs.filter((_, j) => i !== j))}>移除{name}</Button>
      </div>
    })}
  </div>
}

export function Projection({ label, specs, change, all }: Props & { all: FieldSpec[] }) {
  const stale = specs.filter(f => !fitsTemplate(f, all))
  const kept = specs.filter(f => !stale.includes(f))
  if (stale.length) return <Alert type="warning" title={label + '与当前模板不符'} description={<div className={s.stack}>
    {stale.map(f => {
      const current = all.find(v => v.key === f.key)
      return <div className={s.wrap} key={f.key}>
        <div>原字段 · {schema(f)}</div>
        <div>{current ? '当前模板 · ' + schema(current) : '当前模板已移除此字段'}</div>
      </div>
    })}
    {!!kept.length && <div className={s.wrap}>保留字段 · {kept.map(f => f.key).join('、')}</div>}
    <div className={s.actions}>
      <Button onClick={() => change(kept)}>移除失效的{label}</Button>
    </div>
  </div>} />
  if (!all.length) return null
  const choices = all.map(v => specs.find(f => f.key === v.key) ?? v)
  return <label className={s.field}>{label}
    <Select aria-label={label} mode="multiple" value={specs.map(f => f.key)}
      options={choices.map(v => option(v.key, schema(v)))}
      onChange={keys => change(choices.filter(v => keys.includes(v.key)))} />
  </label>
}

// Action and child schemas load independently in their own editors. Keep
// preview blocked while any mounted mapping is incomplete, even on a slow read.
export const ArgumentIssues = createContext<((delta: number) => void) | null>(null)

export function useArgumentIssue(blocked: boolean) {
  const report = useContext(ArgumentIssues)
  useLayoutEffect(() => {
    if (!blocked || !report) return
    report(1)
    return () => report(-1)
  }, [blocked, report])
}

export function Arguments({ from, to, values, change, outputIssue }: {
  from: FieldSpec[]; to?: FieldSpec[]; outputIssue?: string; values: SceneArgument[]; change: (items: SceneArgument[]) => void
}) {
  const { removed, kept, fields, issue, excluded } = checkArguments(from, to ?? [], values)
  useArgumentIssue(!to || !!outputIssue || !!issue || removed.length > 0 || fields.some(f => !!f.issue))
  if (!to) return null
  const controls = fields.map(({ field: f, value, sources, issue, literal }) => {
    const others = values.filter(v => v.key !== f.key)
    const mode = value ? value.from || '$literal' : ''
    const set = (source: string, literal = '') => change(source ? [...others, { key: f.key, from: source === '$literal' ? '' : source,
      literalJson: source !== '$literal' ? '' : f.type === 'string' ? JSON.stringify(literal) : literal }] : others)
    return <div key={f.key} className={s.fields}>
      <label className={s.field}>{schema(f)}
        <Select aria-label={f.key + '取值方式'} value={mode || undefined} allowClear placeholder={f.required ? '选择取值方式' : '留空省略'}
          options={[...sources.map(v => option(v.key, '引用 ' + v.key)), option('$literal', '固定值')]}
          onChange={v => set(v)} />
        {issue && <span className={s.problem}>{issue}</span>}
      </label>
      {mode === '$literal' && <label className={s.field}>固定值
        {f.type === 'boolean' || f.choices?.length ? <Select aria-label={f.key + '固定值'} value={literal || undefined}
          options={(f.type === 'boolean' ? ['true','false'] : f.choices ?? []).map(v => option(v))} onChange={v => set(mode, v)} /> :
          <Input aria-label={f.key + '固定值'} autoComplete="off" value={literal} onChange={e => set(mode, e.target.value)} />}
      </label>}
    </div>
  })
  return <>
    {outputIssue && <Alert type="warning" title={outputIssue} />}
    {issue && <Alert type="warning" title={issue} />}
    {!issue && !!excluded.length && <div className={s.muted}>已省略 {excluded.length} 个使用场景保留名称的选填参数。</div>}
    {!!removed.length && <Alert type="warning" title="目标已移除以下参数，请核对原映射。" description={<div className={s.stack}>
      {removed.map(v => <div className={s.wrap} key={v.key}>{v.key} ← {v.from || '固定值'}</div>)}
      <div><Button onClick={() => change(kept)}>移除失效的参数映射</Button></div>
    </div>} />}
    {controls}
  </>
}
