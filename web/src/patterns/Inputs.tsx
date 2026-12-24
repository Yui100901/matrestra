import { Input, Select } from 'antd'
import { useId } from 'react'
import type { FieldSpec } from '../api/generated'
import { fieldName, problem } from './deviceFields'
import s from './Fields.module.css'

export type Values = Record<string, string>

function choices(f: FieldSpec) {
  if (f.type === 'boolean') return [{ label: '是', value: 'true' }, { label: '否', value: 'false' }]
  return f.choices?.map(value => ({ value, label: value }))
}

function hint(f: FieldSpec) {
  if (f.type === 'string') return '最多 ' + f.maxLength + ' 字符'
  if (f.type === 'boolean') return '布尔值'
  return [f.type === 'integer' ? '整数' : '数值', f.minimum != null && '≥ ' + f.minimum,
    f.maximum != null && '≤ ' + f.maximum, f.unit].filter(Boolean).join(' ')
}

export function inputError(spec: FieldSpec[], values: Values) {
  return spec.map(f => problem(f, values[f.key])).find(Boolean)
}

export function encode(spec: FieldSpec[], values: Values) {
  if (inputError(spec, values)) return
  const entries: [string, unknown][] = []
  for (const f of spec) {
    const v = values[f.key]
    if (v == null || v === '') continue
    entries.push([f.key, f.type === 'string' ? v : f.type === 'boolean' ? v === 'true' : Number(v)])
  }
  return JSON.stringify(Object.fromEntries(entries))
}

export default function Inputs({ spec, values, change }: {
  spec: FieldSpec[]; values: Values; change: (v: Values) => void
}) {
  const prefix = useId()
  return <div className={s.fields}>
    {spec.map(f => {
      const list = choices(f)
      const message = values[f.key] !== undefined && problem(f, values[f.key])
      const help = prefix + f.key
      const set = (v?: string) => change({ ...values, [f.key]: v ?? '' })
      return <label className={s.field} key={f.key}>
        <span>{fieldName(f.key)} · {f.required ? '必填' : '选填'}</span>
        {list?.length ? <Select allowClear aria-label={f.key} aria-describedby={help} aria-invalid={!!message} placeholder="选择值"
          options={list} onChange={set} value={values[f.key] || undefined} /> :
          <Input aria-label={f.key} aria-describedby={help} aria-invalid={!!message} status={message ? 'error' : undefined}
            value={values[f.key] ?? ''} onChange={e => set(e.target.value)}
            autoComplete="off" placeholder={hint(f)} />}
        <span id={help} aria-live="polite" className={message ? s.problem : s.muted}>{message || hint(f)}</span>
      </label>
    })}
  </div>
}
