import { Select } from 'antd'
import type { PermissionTarget, Scope } from '../../api/generated'
import s from './access.module.css'

const keys = ['project', 'environment', 'node', 'object'] as const
const labels = ['项目', '环境', '节点', '资源']
export const emptyScope = { project: '', environment: '', node: '', object: '' }

export default function ScopePicker({ value, targets, change }: {
  value: Scope; targets: PermissionTarget[]; change: (scope: Scope) => void
}) {
  return <div className={s.fields}>
    {keys.map((key, i) => {
      const parents = keys.slice(0, i)
      const matches = targets.filter(t => parents.every(k => value[k] === t.scope[k]))
      const values = [...new Set(matches.map(t => t.scope[key]))]
      return <label key={key} className={s.label}>{labels[i]}
        <Select aria-label={labels[i]} placeholder={'选择' + labels[i]} value={value[key] || undefined}
          disabled={!values.length} options={values.map(value => ({ label: value, value }))}
          onChange={v => {
            const next = { ...emptyScope, [key]: v }
            for (const parent of parents) next[parent] = value[parent]
            change(next)
          }} />
      </label>
    })}
  </div>
}
