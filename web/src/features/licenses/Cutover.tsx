import { Alert, Checkbox, Input } from 'antd'
import type { LicenseCutover } from '../../api/generated'
import s from '../../patterns/Fields.module.css'

export const blankCutover = (): LicenseCutover => ({
  reference: '', previousState: '', expiresAt: 0, stoppedAt: 0, offlineUntil: 0,
  registrationDenied: false, renewalDenied: false, heartbeatDenied: false,
})

export function ready(c: LicenseCutover) {
  return /^LC-[0-9A-F]{16}$/.test(c.reference) && c.previousState === 'active' &&
    c.registrationDenied && c.renewalDenied && c.heartbeatDenied &&
    c.stoppedAt > 0 && c.offlineUntil > 0 && c.expiresAt >= Math.max(c.stoppedAt, c.offlineUntil) + 1000
}

const times = [['stoppedAt', '旧端停用时间'], ['offlineUntil', '旧离线授权最晚截止'], ['expiresAt', '旧合同截止时间']] as const
const checks = [['registrationDenied', '旧端已拒绝登记、兑换与补发'], ['renewalDenied', '旧端已拒绝续期'], ['heartbeatDenied', '旧端已拒绝心跳']] as const

export default function Cutover({ value, edit }: { value: LicenseCutover; edit: (next: LicenseCutover) => void }) {
  return <>
    <Alert type="warning" showIcon title="每份旧许可只转入一次，签发即开始计时"
      description="请先在旧端逐项核验，保留拒绝记录。仅使用台账为该许可分配的固定匿名编号，不填旧密钥或客户资料。所有时间按 UTC 填写。未查明离线截止时请暂停转入。" />
    <div className={s.fields}>
      <label className={s.field}>匿名台账编号<Input aria-label="匿名台账编号" autoComplete="off" maxLength={19}
        placeholder="LC- 加 16 位大写十六进制字符" value={value.reference}
        onChange={e => edit({ ...blankCutover(), reference: e.target.value.trim().toUpperCase() })} /></label>
      {times.map(([key, label]) => <label key={key} className={s.field}>{label}（UTC）
        <Input aria-label={label} type="datetime-local" step="0.001" max="9999-12-31T23:59:59.999"
          value={value[key] ? new Date(value[key]).toISOString().slice(0, -1) : ''}
          onChange={e => edit({ ...value, [key]: e.target.valueAsNumber || 0 })} />
      </label>)}
    </div>
    <Checkbox checked={value.previousState === 'active'} onChange={e => edit({ ...value, previousState: e.target.checked ? 'active' : '' })}>
      已核实停用前许可有效
    </Checkbox>
    {checks.map(([key, label]) => <Checkbox key={key} checked={value[key]}
      onChange={e => edit({ ...value, [key]: e.target.checked })}>{label}</Checkbox>)}
    <div className={s.muted}>系统按签发时的剩余整秒结转。旧端尚未停用、离线授权未结束或剩余不足一秒时，服务端会拒绝转入。</div>
  </>
}
