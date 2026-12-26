import CopyValue from './CopyValue'
import { shortID } from './identifier'
import s from './Fields.module.css'

export default function CopyableID({ value, label = '复制标识' }: { value: string; label?: string }) {
  if (!value) return <>—</>
  return <span className={s.identifier}>
    <code title={value} className={s.code}>{shortID(value)}</code>
    <CopyValue label={label} value={value} compact />
  </span>
}
