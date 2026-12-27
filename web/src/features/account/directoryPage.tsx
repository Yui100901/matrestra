import { useState } from 'react'
import { App, Input, Pagination } from 'antd'
import { SearchOutlined } from '@ant-design/icons'
import { useListPosition } from '../../patterns/visits'
import { useNavigation } from '../../patterns/Navigation'
import type { Context } from './Workspace'
import s from './account.module.css'

const size = 8

// A successful directory write needs fresh account and directory reads,
// not a new workspace. Keep visit memory only while /me reports the same
// session and space. Expiry or an identity change still clears it all.
export function useDirectoryContext(context: Context): Context {
  const { message } = App.useApp()
  return { ...context, refresh(notice) {
    if (context.client.signal.aborted) return
    if (notice) void message.success(notice)
    context.refreshAccess()
  } }
}

// Keep search and position in this visit only. Recompute the last page from
// the current authorized rows, including after a rename or access change.
export function useDirectoryPage<T>(items: T[] | undefined, label: string, placeholder: string,
  match: (item: T, query: string) => boolean) {
  const { memory } = useNavigation()
  const [keyword, search] = useState(memory.filters?.keyword ?? '')
  const [page, select] = useState(memory.filters?.offset ?? 1)
  const filtered = items?.filter(item => match(item, keyword))
  const total = filtered?.length
  const current = total === undefined ? page : Math.min(page, Math.max(1, Math.ceil(total / size)))
  useListPosition(memory, !!items, { keyword, offset: current })
  const rows = filtered?.slice((current - 1) * size, current * size)
  const input = <Input allowClear maxLength={128} aria-label={'搜索' + label} placeholder={placeholder}
    prefix={<SearchOutlined />} className={s.search} value={keyword}
    onChange={e => { search(e.target.value); select(1) }} />
  const pages = <Pagination aria-label={label + '分页'} simple hideOnSinglePage current={current}
    pageSize={size} showSizeChanger={false} total={total} onChange={select} />
  return { rows, total, input, pages }
}
