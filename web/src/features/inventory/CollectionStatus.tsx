import { useEffect, useState } from 'react'
import type { SSHCollection } from '../../api/generated'
import s from '../../patterns/Fields.module.css'

export function localTime(at: number) {
  return new Date(at).toLocaleString('zh-CN', { hour12: false })
}

export default function CollectionStatus({ value }: { value?: SSHCollection | null }) {
  const [now, tick] = useState(Date.now)
  const expires = value?.expiresAt
  useEffect(() => {
    if (!expires || expires <= now) return
    const timer = window.setTimeout(() => tick(Date.now()), Math.max(0, expires - Date.now()))
    return () => window.clearTimeout(timer)
  }, [expires, now])
  if (!value) return null
  const label = value.status === 'ready' ? '采集成功' : value.status === 'partial' ? '部分采集' :
    value.status === 'running' ? '采集中' : '采集失败'
  return <div className={s.muted}>
    {label}{!['partial', 'ready'].includes(value.status) && ' · ' + localTime(value.attemptedAt)}
    {value.sampledAt && <div>最近成功 · {localTime(value.sampledAt)}
      {expires && now >= expires ? ' · 已过期' : ''}</div>}
  </div>
}
