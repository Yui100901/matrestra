import { useRef, useState, type ReactNode } from 'react'
import { Pagination, Select } from 'antd'
import type { Filters } from '../../patterns/visits'
import s from './access.module.css'

export const defaultRecordSize = () => matchMedia('(max-width: 700px)').matches ? 5 : 20
const options = [5, 10, 20].map(value => ({ value, label: '每页 ' + value + ' 条' }))

export function useRecordPages(saved?: Filters) {
  const [page, flip] = useState(saved?.offset ?? 1)
  // Choose a default at entry only. Rotating the phone or restoring a visit
  // must not change which records the user was inspecting.
  const [size, resize] = useState(() => saved?.recordSize ?? defaultRecordSize())
  return { page, flip, size, resize }
}

type Props = ReturnType<typeof useRecordPages> & {
  name: string; current: number; total: number; children: ReactNode
}

export function RecordPages({ name, current, total, size, flip, resize, children }: Props) {
  const list = useRef<HTMLDivElement>(null)
  function start(next: number) {
    flip(next)
    requestAnimationFrame(() => {
      const block = list.current
      if (block && block.getBoundingClientRect().top < 0) block.scrollIntoView({ block: 'start' })
    })
  }
  return <>
    <div className={s.records} ref={list}>{children}</div>
    {total > 5 && <div className={s.controls}>
      <Pagination aria-label={name + '分页'} simple hideOnSinglePage current={current} pageSize={size}
        showSizeChanger={false} total={total} onChange={start} />
      <Select aria-label={name + '每页条数'} value={size} options={options}
        onChange={value => { resize(value); start(1) }} />
    </div>}
  </>
}
