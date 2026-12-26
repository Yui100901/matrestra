import CopyValue from './CopyValue'
import { shortID } from './identifier'
import s from './Fields.module.css'

export default function CopyableID({ value, label = '复制标识' }: { value: string; label?: string }) {
  return <span className={s.identifier}>
    <span title={value} className={s.code}>{shortID(value)}</span>
    <CopyValue label={label} value={value} compact />
  </span>
}
