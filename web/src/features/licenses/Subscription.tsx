import { useState, type ReactNode } from 'react'
import { Alert, Button, InputNumber, Select } from 'antd'
import type { LicenseDetail, LicenseLimits } from '../../api/generated'
import { at, day, limit, timing } from './policy'
import s from '../../patterns/Fields.module.css'
import styles from './Subscription.module.css'

const units = [{ value: day, label: '天' }, { value: 3600, label: '小时' }, { value: 60, label: '分钟' }, { value: 1, label: '秒' }]
const maxSeconds = 253402300799
export const validInterval = (v: number) => Number.isSafeInteger(v) && v > 0 && v <= maxSeconds

type IntervalProps = {
  action: string
  state?: string
  seconds: number
  update: (seconds: number) => void
  children?: ReactNode
}

export function Interval({ seconds, action, state, update, children }: IntervalProps) {
  const [unit, set] = useState(() => units.find(u => seconds % u.value === 0)?.value ?? 1)
  const amount = seconds / unit
  return <div className={styles.interval}>
    <div className={s.actions} role="group" aria-label="常用时长">
      <strong>{action === 'issue' ? '订阅' : action === 'renew' ? '续期' : '缩期'}时长</strong>
      {[7, 30, 90, 365].map(n => <Button key={n} size="small" aria-pressed={seconds === n * day}
        type={seconds === n * day ? 'primary' : 'default'} onClick={() => { set(day); update(n * day) }}>{n} 天</Button>)}
      <span className={s.muted}>快捷选项按固定天数计算，1 天为 24 小时。</span>
    </div>
    <div className={s.fields}>
      <label className={s.field}>时长<InputNumber aria-label="时长" className={styles.amount} value={amount || null}
        min={1} max={Math.floor(maxSeconds / unit)} precision={0} onChange={v => update((v ?? 0) * unit)} /></label>
      <label className={s.field}>单位<Select aria-label="时长单位" value={unit} options={units}
        onChange={v => { set(v); update(amount * v) }} /></label>
      {children}
    </div>
    {!validInterval(seconds) && <div className={s.problem} role="status">请输入 1 至 {Math.floor(maxSeconds / unit)} 之间的整数。</div>}
    <div className={s.muted}>{timing(action, state)}</div>
  </div>
}

type LimitProps = {
  value: LicenseLimits
  detail?: LicenseDetail
  edit: (patch: Partial<LicenseLimits>) => void
}

export function Limits({ value, detail, edit }: LimitProps) {
  const t = detail?.license.terms
  const reduce = t && value.seatLimit > 0 && (!t.seatLimit || value.seatLimit < t.seatLimit)
  return <div className={styles.interval}>
    {detail && t && <div className={s.note}>
      已绑定 {detail.bindings.length} / {limit(t.bindingLimit)} 个安装 · 已占用 {detail.occupied} / {limit(t.seatLimit)} 席
      <div className={s.muted}>核对于 {at(detail.asOf)}</div>
    </div>}
    <div className={s.fields}>
      <label className={s.field}>绑定上限
        <InputNumber aria-label="绑定上限" className={styles.amount} min={0} max={2147483647} precision={0}
          value={value.bindingLimit < 0 ? null : value.bindingLimit} onChange={v => edit({ bindingLimit: v ?? -1 })} />
        <span className={s.muted}>每份许可可绑定的安装数，0 表示不限。</span>
      </label>
      <label className={s.field}>并发上限
        <InputNumber aria-label="并发上限" className={styles.amount} min={0} max={2147483647} precision={0}
          value={value.seatLimit < 0 ? null : value.seatLimit} onChange={v => edit({ seatLimit: v ?? -1 })} />
        <span className={s.muted}>可同时占用的席位数，0 表示不限。设备连接不自动占位。</span>
      </label>
    </div>
    {reduce && detail && detail.occupied > value.seatLimit && <Alert type="warning" showIcon
      title={'按上次核对结果，预计释放 ' + (detail.occupied - value.seatLimit) + ' 个并发席位。请在预览中核对实际影响。'} />}
  </div>
}
