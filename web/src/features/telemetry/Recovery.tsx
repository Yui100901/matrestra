import { useState } from 'react'
import { Alert, App, Button } from 'antd'
import { Failure, type Client } from '../../api/client'
import type { StoppedEvent } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { Details, Review } from '../../patterns/Review'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel } from '../../ui'
import { ErrorLine } from './common'
import s from '../../patterns/Fields.module.css'

function field(item: StoppedEvent) {
  return item.window ? 'property.' + item.window.key : item.follow!.field
}

function target(item: StoppedEvent) {
  return item.window ?? item.follow!
}

export default function Recovery({ client, direct, refresh }: { client: Client; direct: boolean; refresh: () => Promise<void> }) {
  const [offset, move] = useState(0)
  const [open, expand] = useState(direct)
  const [item, choose] = useState<StoppedEvent>()
  const query = useQuery(client, 'eventRecovery', { offset })
  const action = useAction()
  const { message } = App.useApp()

  function confirm() {
    if (!item) return
    void action.run(async () => {
      try {
        if (item.window) await client.call('eventWindow', { ...item.window, enabled: true })
        else await client.call('eventFollow', { ...item.follow!, enabled: true })
      } catch (err) {
        if (err instanceof Failure && [403, 404, 409].includes(err.status)) {
          choose(undefined)
          void message.warning('配置、设备或权限已变化，请刷新后重新核对。')
          await refresh()
          return
        }
        throw err
      }
      if (client.signal.aborted) return
      void message.success(item.window ? '已恢复告警窗口，个人订阅不变。' : '已恢复我的订阅，只接收后续事件。')
      choose(undefined)
      await refresh()
    })
  }

  if (query.error) return <ErrorLine error={query.error} retry={query.reload} />
  if (!query.data) return direct || offset ? <LoadState state="loading" /> : null
  const { items, more } = query.data
  if (!items.length && !offset && !direct) return null
  if (!open) return <Alert showIcon type="warning" title="有待恢复的告警窗口或个人订阅"
    action={<Button onClick={() => expand(true)}>逐项核对</Button>} />
  return <Panel title="待恢复的告警与订阅" extra={<Button disabled={action.busy} onClick={query.reload}>刷新待恢复项</Button>}>
    <p>模块停用或备份恢复后需要重新确认。只列出你能管理的窗口和本人的订阅，手动关闭的项目不在此列。</p>
    {!items.length && <p>当前没有可见的待恢复项。</p>}
    {items.map(v => {
      const p = target(v)
      const kind = v.window ? '告警窗口' : '我的订阅'
      const changed = p.nodeRevision !== v.currentRevision
      return <div className={s.row} key={JSON.stringify([p.nodeId, kind, field(v)])}>
        <div className={s.grow}>
          <strong>{kind} · {v.name}</strong>
          <div className={s.code}>{field(v)} · {p.nodeId}</div>
          {changed && <div>设备修订已从 {p.nodeRevision} 变为 {v.currentRevision}，请重新配置。</div>}
        </div>
        {changed ? <PageLink to="telemetry" label="查看当前字段" params={{ node: p.nodeId, panel: 'feed', field: field(v) }} /> :
          <Button disabled={action.busy} onClick={() => { action.clear(); choose(v) }}>核对恢复{kind}</Button>}
      </div>
    })}
    {(more || offset > 0) && <div className={s.actions}>
      <Button disabled={!offset} onClick={() => move(offset - 12)}>上一页待恢复项</Button>
      <Button disabled={!more} onClick={() => move(offset + 12)}>下一页待恢复项</Button>
    </div>}
    <Review open={!!item} title={item?.window ? '恢复告警窗口' : '恢复我的订阅'} action="确认恢复"
      confirm={confirm} close={() => { if (!action.busy) choose(undefined) }} disabled={action.busy} error={action.error}>
      {item && <>
        <Details values={[['设备', item.name], ['节点编号', target(item).nodeId], ['设备修订', item.currentRevision],
          ['字段', field(item)], ['配置修订', target(item).revision]]} />
        {item.window
          ? <p>高于 {item.window.above} 持续 {item.window.seconds} 秒时告警，低于 {item.window.below} 时恢复。重新开始观测，不会替任何人恢复订阅。</p>
          : <p>仅恢复我对该字段的订阅，停用期间的事件不补发。</p>}
      </>}
    </Review>
  </Panel>
}
