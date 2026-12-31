import type { ReactNode } from 'react'
import { Button } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import s from './Home.module.css'

type Props = {
  title: string
  refresh: string
  reload: () => void
  error?: ReactNode
  value?: number
  unit: string
  attention?: boolean
  hint: string
  children: ReactNode
}

export default function Metric({ title, refresh, reload, error, value, unit, attention, hint, children }: Props) {
  return <section className={s.metric} aria-label={title} data-attention={attention && !error || undefined}>
    <div className={s.heading}>
      <h2>{title}</h2>
      <Button aria-label={refresh} title={refresh} type="text" icon={<ReloadOutlined aria-hidden="true" />} onClick={reload} />
    </div>
    {error ? <span role="alert">{error}</span> : value === undefined ? <span role="status">正在读取…</span> : <>
      <div className={s.summary}>
        <div className={s.quantity}><strong className={attention ? s.attention : undefined}>{value}</strong> {unit}</div>
        <div className={s.hint}>{hint}</div>
      </div>
      <div className={s.paths}>{children}</div>
    </>}
  </section>
}
