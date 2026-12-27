import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { Client } from '../../api/client'
import type { SubscriptionItem } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { fieldName } from '../../patterns/deviceFields'
import NextStep from '../../patterns/NextStep'
import { Details, Review } from '../../patterns/Review'
import { useAction } from '../../patterns/useAction'
import type { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel, Status } from '../../ui'
import s from '../../patterns/Fields.module.css'

function label(field: string) {
  return (field.startsWith('event.') ? '事件 · ' : '属性 · ') + fieldName(field.slice(field.indexOf('.') + 1))
}

export function ReviewFollow({ item, renew, busy, close, confirm }: {
  item: SubscriptionItem; renew: boolean; busy: boolean; close: () => void; confirm: () => void
}) {
  const { name, follow } = item
  return <Review open title={renew ? '确认恢复订阅' : '确认取消订阅'} action={renew ? '恢复本人订阅' : '确认退订'}
    danger={renew ? undefined : '仅取消你对该字段的订阅。其他字段和其他成员的订阅不受影响，已收到的记录仍按权限保留。'}
    disabled={busy} close={() => { if (!busy) close() }} confirm={confirm}>
    {renew && <p>仅恢复本人对当前设备和字段的订阅。保存后开始接收新事件，停用期间的事件不会补发。</p>}
    <Details values={[['设备', name], ['节点编号', follow.nodeId], ['订阅字段', label(follow.field)]]} />
  </Review>
}

export default function Subscriptions({ client, query, keyword, search, offset, move, refresh }: {
  client: Client; query: ReturnType<typeof useQuery<'eventSubscriptions'>>; keyword: string
  search: (value: string) => void; offset: number; move: (value: number) => void; refresh: () => void
}) {
  const [draft, edit] = useState(keyword)
  const [review, select] = useState<{ item: SubscriptionItem; renew: boolean }>()
  const [result, show] = useState('')
  const action = useAction()
  const { data, error } = query
  function apply({ item, renew }: { item: SubscriptionItem; renew: boolean }) {
    if (!data?.items.includes(item)) return
    void action.run(async () => {
      try {
        await client.call('eventFollow', { ...item.follow, enabled: renew })
        show(renew ? '本人订阅已恢复，开始接收新事件。' : '已取消本人对该字段的订阅。')
        if (!renew && data.items.length === 1 && offset) move(Math.max(0, offset - 12))
      } finally {
        select(undefined)
        refresh()
      }
    })
  }
  function clear() {
    edit('')
    search('')
    move(0)
  }
  function choose(item: SubscriptionItem, renew: boolean) {
    show('')
    action.clear()
    select({ item, renew })
  }
  return <Panel title="我的订阅" extra={<Button onClick={refresh} disabled={action.busy}>刷新订阅</Button>}>
    <div className={s.stack}>
      {action.error && <Alert type="error" title={action.error} description="请核对最新订阅状态后再操作。" />}
      {result && <span role="status">{result}</span>}
      {error ? <NextStep kind="error" message={'订阅清单读取失败。' + error} retry={refresh} /> : !data ? <LoadState state="loading" /> : <>
        <div className={s.actions}>
          <strong>{data.active} 项有效订阅</strong>
          {data.pending > 0 && <Status tone="warning">{data.pending} 项待确认</Status>}
          <PageLink to="telemetry" label="去订阅字段" params={{ panel: 'feed', subscribe: '1' }} />
        </div>
        {data.active + data.pending === 0 ?
          <span className={s.muted}>当前可见范围内还没有订阅。选择设备和字段后即可在这里核对。</span> : <>
          <form className={s.actions} onSubmit={e => { e.preventDefault(); search(draft.trim()); move(0) }}>
            <Input aria-label="筛选我的订阅" className={s.grow} placeholder="设备名、编号或字段" value={draft}
              maxLength={100} allowClear onChange={e => edit(e.target.value)} onClear={clear} />
            <Button htmlType="submit">筛选订阅</Button>
          </form>
          {!data.items.length && <NextStep kind="filtered" clear={clear} />}
          {data.items.map(item => {
            const f = item.follow
            const revised = item.previousNodeRevision !== undefined
            const id = f.nodeId + '-' + f.field
            return <div key={id} data-list-row={'subscription-' + id} className={s.row}>
              <div className={s.grow}>
                <strong>{item.name}</strong> <Status tone={f.enabled ? 'success' : 'warning'}>
                  {f.enabled ? '生效中' : revised ? '设备已变更' : item.state === 'paused' ? '模块停用后待恢复' : '设备或授权已变更，待确认'}
                </Status>
                <div>{label(f.field)}</div>
                {revised && <div>设备修订已从 {item.previousNodeRevision} 变为 {f.nodeRevision}，请重新核对字段。</div>}
                <div className={s.code}>{f.nodeId}</div>
              </div>
              <PageLink to="telemetry" label={revised ? '查看当前字段' : '查看字段'}
                params={{ node: f.nodeId, panel: 'feed', field: f.field, subscribe: '1' }} />
              {!f.enabled && !revised && <Button disabled={action.busy} onClick={() => choose(item, true)}>核对恢复</Button>}
              <Button disabled={action.busy} onClick={() => choose(item, false)}>取消订阅</Button>
            </div>
          })}
          {(offset > 0 || data.next > 0) && <div className={s.actions}>
            <span>共 {data.matched} 项</span>
            <Button disabled={!offset} onClick={() => move(Math.max(0, offset - 12))}>上一页订阅</Button>
            <Button disabled={!data.next} onClick={() => move(data.next)}>下一页订阅</Button>
          </div>}
          {review && data.items.includes(review.item) && <ReviewFollow {...review} busy={action.busy}
            close={() => select(undefined)} confirm={() => apply(review)} />}
        </>}
      </>}
    </div>
  </Panel>
}
