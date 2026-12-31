import { useState } from 'react'
import { Button } from 'antd'
import type { Client } from '../../api/client'
import type { LicenseDetail } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import Segments from '../../patterns/Segments'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel } from '../../ui'
import { at, eventDuration, titles } from './policy'
import s from '../../patterns/Fields.module.css'

const limit = 10

export default function History({ client, data }: { client: Client; data: LicenseDetail }) {
  const [action, filter] = useState('')
  const [pages, turn] = useState<number[]>([])
  const { id, productId, revision } = data.license
  const before = pages.at(-1) ?? 0
  // Reuse the initial detail response. For older records the revision stays
  // stable even when a new renewal arrives while the operator is paging.
  const remote = !!action || !!before
  const page = useQuery(client, 'licenseHistory', { id, productId, action, before, limit }, remote, String(revision))
  const events = remote ? page.data?.events : data.events.slice(0, limit)
  const next = remote ? page.data?.next : data.events.length > limit ? events?.at(-1)?.revision : 0
  return <Panel title="许可变更记录">
    {data.events.length > 1 && <Segments label="筛选许可变更" value={action}
      options={{ '': '全部变更', renew: '仅续期', shorten: '仅缩期', entitlements: '仅权益调整' }}
      change={value => { filter(value); turn([]) }} />}
    {page.error ? <LoadState state="error" retry={page.reload} /> : !events ? <LoadState state="loading" /> :
      !events.length ? <p className={s.muted}>{action ? '没有符合条件的变更。' : '暂无可核对的变更。'}</p> :
        events.map(e => <div className={s.row} key={e.revision}>
          <div className={s.grow}><strong>{titles[e.action.replace('licenses.', '')] ?? e.action} · 修订 {e.revision}</strong>
            <div className={s.muted}>{[at(e.at), eventDuration(e)].filter(Boolean).join(' · ')}</div>
            <div>操作主体 <CopyableID value={e.subject} label="复制主体编号" /></div>
          </div>
          <span>截止 {at(e.expiresAt)}</span>
        </div>)}
    {(!!before || !!next) && <div className={s.actions}>
      <Button disabled={!before} onClick={() => turn(pages.slice(0, -1))}>较新变更</Button>
      <span className={s.muted} aria-live="polite">变更第 {pages.length + 1} 页</span>
      <Button disabled={!next} onClick={() => next && turn([...pages, next])}>更早变更</Button>
    </div>}
  </Panel>
}
