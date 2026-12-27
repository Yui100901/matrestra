import { Select } from 'antd'
import type { NodeGroup } from '../../api/generated'

type Props = {
  className?: string; label: string; count: number; ungrouped: number; groups: NodeGroup[]
  selected?: string | null; change: (id?: string) => void
}

export function groupOptions(groups: NodeGroup[]) {
  const names = new Set<string>()
  const ambiguous = new Set(['全部', '未分组'])
  for (const g of groups) {
    if (names.has(g.name)) ambiguous.add(g.name)
    names.add(g.name)
  }
  return groups.map(g => ({ value: g.id,
    label: g.name + ' · ' + g.members.length + (ambiguous.has(g.name) ? ' · ' + g.id : ''),
  }))
}

export default function GroupFilter({ className, label, count, ungrouped, groups, selected, change }: Props) {
  const options = [
    { value: '', label: '全部 · ' + count },
    { value: 'none', label: '未分组 · ' + Math.max(0, ungrouped) },
    ...groupOptions(groups),
  ]
  return <Select className={className} aria-label={label} showSearch={{ optionFilterProp: 'label' }}
    virtual={false} options={options} value={selected ?? ''} onChange={value => change(value || undefined)}
    labelRender={item => item.label ?? '分组不可用'}
    optionRender={item => <span style={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}>{item.label}</span>} />
}
