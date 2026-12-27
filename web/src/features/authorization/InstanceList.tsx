import { useState, type ReactNode } from 'react'
import { Input, Pagination } from 'antd'
import { useNavigation } from '../../patterns/Navigation'
import { matchesSearch } from '../../patterns/search'
import { useListPosition } from '../../patterns/visits'
import { LoadState, Panel } from '../../ui'
import s from './access.module.css'

const size = 20

export default function InstanceList<T extends { id: string; name: string }>({ label, items, selected, terms, summary, open, disabled, side }: {
  label: '角色' | '授权组'
  items: T[]
  selected?: string
  terms: (item: T) => string[]
  summary: (item: T) => ReactNode
  open: (id: string) => void
  disabled?: boolean
  side?: boolean
}) {
  const { memory } = useNavigation()
  const [keyword, search] = useState(memory.filters?.keyword ?? '')
  const [page, flip] = useState(memory.filters?.offset ?? 1)
  const filtered = items.filter(row => matchesSearch(keyword, row.name, row.id, ...terms(row)))
  const current = Math.min(page, Math.max(1, Math.ceil(filtered.length / size)))
  useListPosition(memory, true, { keyword, offset: current })
  return <aside className={side ? s.directory : undefined} aria-label={label + '列表'}>
    <Panel title={label + ' · ' + filtered.length}>
      <div className={s.stack}>
        <Input allowClear aria-label={'搜索' + label} placeholder={'搜索' + label + '名称或编号'}
          value={keyword} onChange={e => { search(e.target.value); flip(1) }} />
        <div className={side ? s.stack + ' ' + s.list : s.stack}>
          {!filtered.length && <LoadState state="empty" />}
          {filtered.slice((current - 1) * size, current * size).map(row =>
            <button key={row.id} type="button" aria-label={row.name} className={s.choice} data-list-row={row.id}
              aria-pressed={selected === row.id} onClick={() => open(row.id)} disabled={disabled}>
              {summary(row)}
            </button>)}
        </div>
        {filtered.length > size && <Pagination simple showSizeChanger={false} current={current} pageSize={size}
          total={filtered.length} onChange={flip} />}
      </div>
    </Panel>
  </aside>
}
