import type { PropsWithChildren, ReactNode } from 'react'
import { Alert, Modal } from 'antd'
import s from './Review.module.css'

type Props = PropsWithChildren<{
  open: boolean
  title: string
  action: string
  danger?: string
  error?: string
  close: () => void
  confirm: () => void
  disabled?: boolean
}>

export function Review({ open, title, action, danger, error, close, confirm, disabled, children }: Props) {
  return <Modal open={open} title={title} okText={action} cancelText="取消" onOk={confirm} onCancel={close}
    okButtonProps={{ danger: Boolean(danger), disabled }}
    focusable={{ focusTriggerAfterClose: true }} destroyOnHidden>
    <div className={s.review}>
      {danger && <Alert showIcon type="warning" title={danger} />}
      {children}
      {error && <Alert showIcon type="error" title={error} />}
    </div>
  </Modal>
}

export function Details({ values }: { values: [string, ReactNode][] }) {
  return <dl className={s.details}>{values.map(([name, value]) =>
    <div key={name}><dt>{name}</dt><dd>{value}</dd></div>)}</dl>
}
