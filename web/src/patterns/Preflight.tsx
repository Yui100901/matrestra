import { useId, type ReactNode } from 'react'
import { Button } from 'antd'
import css from './Preflight.module.css'
import s from './Fields.module.css'

type Props = {
  label: string
  target: string
  risk: boolean
  reason?: string
  busy: boolean
  settings: string
  preview: () => void
  children: ReactNode
}

export default function Preflight({ label, target, risk, reason, busy, settings, preview, children }: Props) {
  const id = useId()
  return <div className={css.group}>
    <div className={css.check}>
      <div id={id} aria-live="polite">
        <strong>{target}</strong>
        {risk && <strong className={s.problem}> · 含高风险动作</strong>}
        {reason && <div className={s.muted}>{reason}</div>}
      </div>
      <Button type="primary" onClick={preview} aria-describedby={id} loading={busy} disabled={!!reason}>{label}</Button>
    </div>
    <details className={css.options}>
      <summary>{settings}</summary>
      <div className={s.stack}>{children}</div>
    </details>
  </div>
}
