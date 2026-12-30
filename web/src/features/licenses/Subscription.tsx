import { useState, type ReactNode } from 'react'
import { Alert, Button, InputNumber, Select } from 'antd'
import type { License, LicenseDetail, LicenseLimits } from '../../api/generated'
import { at, day, limit, monthRule, requiredUnit, resetRule, timing } from './policy'
import s from '../../patterns/Fields.module.css'
import styles from './Subscription.module.css'

const fixed = [{ value: day, label: '天' }, { value: 3600, label: '小时' }, { value: 60, label: '分钟' }, { value: 1, label: '秒' }]
const maxSeconds = 253402300799
const maxMonths = 1200
const month = 'months'
type Unit = number | typeof month

export function validInterval(seconds: number, months?: number, current?: License, action?: string) {
  const required = requiredUnit(current)
  if (months === undefined) return required !== month && Number.isSafeInteger(seconds) && seconds > 0 && seconds <= maxSeconds
  const held = action === 'renew' && required === month ? current?.terms.durationMonths ?? 0 : 0
  return seconds === 0 && required !== 'fixed' && Number.isSafeInteger(months) && months > 0 && months + held <= maxMonths
}

type IntervalProps = {
  action: string
  current?: License
  seconds: number
  months?: number
  update: (seconds: number, months?: number) => void
  children?: ReactNode
}

export function Interval({ seconds, months, action, current, update, children }: IntervalProps) {
  const [scale, set] = useState(() => fixed.find(u => seconds % u.value === 0)?.value ?? 1)
  const unit = months !== undefined ? month : scale
  const required = requiredUnit(current)
  const amount = months ?? seconds / scale
  const max = unit === month ? maxMonths : Math.floor(maxSeconds / scale)
  function change(u: Unit, value: number) {
    if (u === month) update(0, value)
    else { set(u); update(value * u) }
  }
  function presets(u: Unit, values: number[]) {
    return values.map(n => {
      const active = u === month ? months === n : months === undefined && seconds === n * u
      const label = n + (u === month ? ' 个月' : ' 天')
      return <Button key={label} size="small" aria-pressed={active} type={active ? 'primary' : 'default'}
        onClick={() => change(u, n)}>{label}</Button>
    })
  }
  return <div className={styles.interval}>
    <div className={s.actions} role="group" aria-label="常用时长">
      <strong>{action === 'issue' ? '订阅' : action === 'renew' ? '续期' : '缩期'}时长</strong>
      {required !== 'fixed' && presets(month, [1, 3, 12])}
      {required !== month && presets(day, [7, 30, 90, 365])}
      {required && <span className={s.muted}>未激活，仅可按{required === month ? '月' : '固定时长'}调整。</span>}
    </div>
    <div className={s.fields}>
      <label className={s.field}>时长<InputNumber aria-label="时长" className={styles.amount} value={amount || null}
        min={1} max={max} precision={0} onChange={v => change(unit, v ?? 0)} /></label>
      <label className={s.field}>单位<Select<Unit> aria-label="时长单位" value={unit}
        options={[{ value: month, label: '个月', disabled: required === 'fixed' },
          ...fixed.map(u => ({ ...u, disabled: required === month }))]}
        onChange={v => change(v, amount)} /></label>
      {children}
    </div>
    {!validInterval(seconds, months, current, action) && <div className={s.problem} role="status">
      {required && (required === month) !== (unit === month) ? '请按原计时方式重新选择时长。' :
        unit === month ? '请输入正整数月数。单次调整及未激活的累计时长最多为 1200 个月。' : '请输入 1 至 ' + max + ' 之间的整数。'}
    </div>}
    <div className={s.muted}>
      {timing(action, current?.state)}{unit === month ? monthRule : '按固定时长计算，1 天为 24 小时。'}
      {unit !== month && current?.state === 'active' && resetRule}
    </div>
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
