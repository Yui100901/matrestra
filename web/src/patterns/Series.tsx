import type { ReactNode } from 'react'
import { Button } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import s from './Fields.module.css'

export function Series<T>({ label, items, template, change, children, limit = 100 }: {
  label: string; items: T[]; template: () => T; change: (next: T[]) => void; limit?: number
  children: (item: T, update: (next: T) => void, n: number) => ReactNode
}) {
  return <div className={s.stack}>
    {items.map((item, i) => <div key={i} className={s.note}>
      <div className={s.stack}>
        <div className={s.actions}><strong className={s.grow}>{label} {i + 1}</strong>
          <Button size="small" danger onClick={() => change(items.filter((_, j) => i !== j))}>移除{label}</Button>
        </div>
        {children(item, value => change(items.with(i, value)), i + 1)}
      </div>
    </div>)}
    <div><Button icon={<PlusOutlined aria-hidden="true" />} disabled={items.length >= limit} onClick={() => change([...items, template()])}>添加{label}</Button></div>
  </div>
}
