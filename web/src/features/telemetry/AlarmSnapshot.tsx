import type { DeviceEvent } from '../../api/generated'
import { fieldName } from '../../patterns/deviceFields'
import s from '../../patterns/Fields.module.css'

export default function AlarmSnapshot({ event: v }: { event: DeviceEvent }) {
  if (v.kind !== 'sustained' && v.kind !== 'recovery') return null
  const data = v.alarm
  const name = fieldName(v.field.replace(/^property\./, '')).split(' · ')[0]
  return <>
    <div>{name} {data ? v.kind === 'sustained' ?
      data.value + data.unit + '，连续 ' + data.seconds + ' 秒高于 ' + data.above + data.unit :
      '已恢复至 ' + data.value + data.unit + '，低于 ' + data.below + data.unit :
      '历史快照缺失，触发条件与当时的读数未知。'}</div>
    <div className={s.muted}>规则修订 {v.policyRevision || '未知'} · 周期 {v.cycle || '未知'}</div>
  </>
}
