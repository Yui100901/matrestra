import { Input, Select } from 'antd'
import type { FieldSpec } from '../../api/generated'
import s from '../../patterns/Fields.module.css'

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

export function encode(spec: FieldSpec[], values: Values) {
  const entries: [string, unknown][] = []
  for (const f of spec) {
    const v = values[f.key]
    if (v == null || v === '') {
      if (f.required) return
      continue
    }
    if (f.type === 'string') {
      if ([...v].length > f.maxLength || f.choices?.length && !f.choices.includes(v)) return
      entries.push([f.key, v])
    } else if (f.type === 'boolean') {
      if (!['true', 'false'].includes(v)) return
      entries.push([f.key, v === 'true'])
    } else {
      if (!/^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?$/.test(v)) return
      const number = Number(v)
      if (!Number.isFinite(number) || f.type === 'integer' && !Number.isSafeInteger(number) ||
        f.minimum != null && number < f.minimum || f.maximum != null && number > f.maximum) return
      entries.push([f.key, number])
    }
  }
  return JSON.stringify(Object.fromEntries(entries))
}

export default function Inputs({ spec, values, change }: {
  spec: FieldSpec[]; values: Values; change: (v: Values) => void
}) {
  return <div className={s.fields}>
    {spec.map(f => {
      const list = choices(f)
      const set = (v?: string) => change({ ...values, [f.key]: v ?? '' })
      return <label className={s.field} key={f.key}>
        <span>{f.key} · {f.required ? '必填' : '选填'}</span>
        {list?.length ? <Select allowClear aria-label={f.key} placeholder="选择值"
          options={list} onChange={set} value={values[f.key] || undefined} /> :
          <Input aria-label={f.key} value={values[f.key] ?? ''} onChange={e => set(e.target.value)}
            autoComplete="off" placeholder={hint(f)} />}
        <span className={s.muted}>{hint(f)}</span>
      </label>
    })}
  </div>
}
