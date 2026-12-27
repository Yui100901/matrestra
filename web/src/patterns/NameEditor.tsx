import { useEffect, useState, type ReactNode } from 'react'
import { Alert, Input } from 'antd'
import EditorModal from './EditorModal'
import s from './Fields.module.css'

type Props = {
  title: string
  label: string
  value: string
  limit: number
  change: (name: string) => void
  busy: boolean
  error: string
  submit: () => void
  close: () => void
  disabled?: boolean
  action?: string
  children?: ReactNode
}

// Keep input owned by the caller so a failed save or a cancelled preview
// can resume the very same name. The caller serializes writes with useAction.
export default function NameEditor({ title, label, value, limit, change, busy, error,
  submit, close, action = '保存', disabled = false, children }: Props) {
  const [trigger] = useState(() => document.activeElement)
  const [touched, touch] = useState(false)
  const empty = !value.trim()
  useEffect(() => () => {
    // The conditional modal can unmount before the close animation finishes.
    if (trigger instanceof HTMLElement && trigger.isConnected && document.activeElement === document.body) {
      trigger.focus({ preventScroll: true })
    }
  }, [trigger])
  function confirm() {
    if (busy) return
    touch(true)
    if (!empty && !disabled) submit()
  }
  return <EditorModal width={480} title={title} okText={action} onOk={confirm} confirmLoading={busy}
    okButtonProps={{ disabled: busy || empty || disabled }} onCancel={() => { if (!busy) close() }}>
    <div className={s.stack}>
      <label className={s.field}>{label}
        <Input aria-label={label} autoFocus maxLength={limit} value={value} disabled={busy}
          status={touched && empty ? 'error' : undefined}
          onBlur={() => touch(true)} onChange={e => change(e.target.value)}
          onPressEnter={e => {
            if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return
            e.preventDefault()
            confirm()
          }} />
      </label>
      {touched && empty && <span role="alert">请填写{label}</span>}
      {error && <Alert type="error" showIcon title={error} />}
      {children}
    </div>
  </EditorModal>
}
