import { Select } from 'antd'
import s from './Fields.module.css'

type Props = { value?: number; change: (days: number) => void; disabled?: boolean }

export default function LogRetention({ value = 0, change, disabled }: Props) {
  const days = [...new Set([0, 1, 3, 7, 14, 30, value])].sort((a, b) => a - b)
  return <label className={s.field}>日志留存
    <Select aria-label="日志留存" value={value} disabled={disabled} onChange={change}
      options={days.map(n => ({ value: n, label: n ? '留存 ' + n + ' 天' : '只看实时窗口' }))} />
    <span className={s.muted}>{value ? '从保存后开始，将脱敏记录加密保存在平台本机，可按时间回看。' :
      '实时窗口最多显示最近 512 行。需要跨天查询时可开启留存。'}</span>
  </label>
}
