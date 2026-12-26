import { Select } from 'antd'
import type { PermissionTarget, Scope } from '../../api/generated'
import { matchesSearch, nameTerms } from '../../patterns/search'
import { ScopeDetails } from './ScopeDetails'
import { dimensions, emptyScope, ScopeLabels, scopeKey, selectDimension, wildcard } from './scopeLabels'
import s from './access.module.css'

export { emptyScope }

export default function ScopePicker({ value, targets, change }: {
  value: Scope; targets: PermissionTarget[]; change: (scope: Scope) => void
}) {
  const labels = new ScopeLabels(targets)
  const selected = scopeKey(value)
  const choices = [...labels.choices].map(([key, scope]) => ({
    value: key, label: labels.text(scope), words: labels.terms(scope),
  }))
  return <div className={s.stack}>
    <label className={s.label}>查找具体资源
      <Select aria-label="查找具体资源" placeholder="输入名称、编号或范围" allowClear disabled={!choices.length}
        showSearch={{ filterOption: (q, v) => matchesSearch(q, ...(v?.words ?? [])) }} options={choices}
        value={labels.choices.has(selected) ? selected : undefined}
        optionRender={v => <span className={s.scopeOption}>{v.label}</span>}
        onChange={key => change(labels.choices.get(key) ?? emptyScope)} />
    </label>
    <div className={s.fields}>
      {dimensions.map(([key, title], i) => {
        const parents = dimensions.slice(0, i)
        const matches = targets.filter(t => !wildcard(t.scope) && parents.every(([k]) => value[k] === t.scope[k]))
        const options = new Map<string, string>()
        for (const t of matches) {
          const id = t.scope[key]
          const label = (key === 'node' || key === 'object') && t.name && t.id === id ? t.name + ' · ' + id : id
          options.set(id, !options.has(id) || options.get(id) === label ? label : id)
        }
        return <label key={key} className={s.label}>{title}
          <Select aria-label={title} placeholder={'选择' + title} value={options.has(value[key]) ? value[key] : undefined}
            disabled={!options.size} showSearch={{ filterOption: (q, v) => matchesSearch(q, ...nameTerms(v?.label)) }}
            options={Array.from(options, ([value, label]) => ({ label, value }))}
            optionRender={v => <span className={s.scopeOption}>{v.label}</span>}
            onChange={id => change(selectDimension(value, key, id, targets))} />
        </label>
      })}
    </div>
    {labels.choices.has(selected) && <ScopeDetails scope={value} label={labels.text(value)} />}
  </div>
}
