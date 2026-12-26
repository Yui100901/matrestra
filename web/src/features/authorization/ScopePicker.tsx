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
      const options = new Map<string, string>()
      for (const t of matches) {
        const id = t.scope[key]
        // The directory supplies names only for nodes this caller can read.
        if ((key === 'node' || key === 'object') && t.name && t.id === id && t.scope.node === id) {
          options.set(id, t.name + ' · ' + id)
        } else if (!options.has(id)) options.set(id, id)
      }
      return <label key={key} className={s.label}>{labels[i]}
        <Select aria-label={labels[i]} placeholder={'选择' + labels[i]} value={value[key] || undefined}
          disabled={!options.size} showSearch={{ optionFilterProp: 'label' }}
          options={Array.from(options, ([value, label]) => ({ label, value }))}
          onChange={v => {
            const next = { ...emptyScope, [key]: v }
            for (const parent of parents) next[parent] = value[parent]
            change(next)
          }} />
      </label>
    })}
  </div>
}
