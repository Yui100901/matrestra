import { useState } from 'react'
import { Alert, Button, InputNumber, Switch } from 'antd'
import type { Client } from '../../api/client'
import type { SSHMonitorImpact, SSHMonitorPolicy } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import Sensitive from '../../patterns/Sensitive'
import { Panel } from '../../ui'
import s from '../../patterns/Fields.module.css'

export default function MonitorPolicy({ client }: { client: Client }) {
  const { data, error, reload } = useRead(client, 'sshMonitorPolicy')
  const action = useAction()
  const [draft, edit] = useState<SSHMonitorPolicy>()
  const [review, confirm] = useState<SSHMonitorImpact>()
  const [saved, report] = useState(false)
  const policy = draft ?? data
  const changed = !!draft && !!data && (draft.enabled !== data.enabled || draft.concurrency !== data.concurrency ||
    draft.retentionDays !== data.retentionDays)
  const update = (patch: Partial<SSHMonitorPolicy>) => {
    if (policy) edit({ ...policy, ...patch })
    report(false)
    action.clear()
  }
  async function apply(policy: SSHMonitorPolicy, token?: string) {
    await client.call('sshMonitorApply', { policy, token })
    edit(undefined)
    confirm(undefined)
    report(true)
    await reload()
  }
  const save = () => void action.run(async () => {
    if (!policy) return
    const impact = await client.call('sshMonitorPreview', policy)
    if (impact.samples) confirm(impact)
    else await apply(policy)
  })
  return <Panel title="空间监控策略" extra={<Button disabled={action.busy} onClick={() => {
    edit(undefined); action.clear(); report(false); void reload()
  }}>重新读取</Button>}>
    <div className={s.stack}>
      {(error || action.error) && <Alert type="error" title={error || action.error} />}
      {saved && <Alert type="success" title="监控策略已保存" />}
      {data && policy && <>
        {data.retentionPaused && <Alert type="warning" showIcon title="历史快照已恢复，过期采样的自动清理已暂停"
          description="保存策略将按当前保留设置恢复清理。可保持后台采样关闭，单独核对清理范围。"/>}
        <div className={s.actions}>后台资源采样与定时盘点
          <Switch aria-label="后台资源采样与定时盘点" disabled={action.busy} checked={policy.enabled} onChange={enabled => update({ enabled })} />
        </div>
        <span className={s.muted}>仅采集已单独开启并通过授权核验的服务器。暂停后仍可手动采集，恢复时跳过错过的周期。</span>
        <div className={s.fields}>
          <label className={s.field}>同时采集上限（台）
            <InputNumber aria-label="同时采集上限（台）" disabled={action.busy} min={1} max={10} precision={0} value={policy.concurrency}
              onChange={value => update({ concurrency: value ?? 1 })} />
            <span className={s.muted}>手动和后台采集合计，最多 10 台。实际并行数受后台可用工作线程限制。</span>
          </label>
          <label className={s.field}>历史保留（天）
            <InputNumber aria-label="历史保留（天）" disabled={action.busy} min={0} max={90} precision={0} value={policy.retentionDays}
              onChange={value => update({ retentionDays: value ?? 0 })} />
            <span className={s.muted}>0 表示每台保留最近 3200 条。按天保留时，每台每 24 小时最多 3200 条，每小时清理到期历史。</span>
          </label>
        </div>
        <span>仅影响当前空间的资源采样历史，保留告警事件、巡检报告与基线。涉及清理时会先列出影响范围。</span>
        <div className={s.actions}><Button type="primary" disabled={!changed && !data.retentionPaused} loading={action.busy} onClick={save}>
          {data.retentionPaused && !changed ? '核对并恢复清理' : '保存监控策略'}
        </Button></div>
      </>}
      {review && <Sensitive title="确认清理资源采样历史" client={client} close={() => confirm(undefined)}
        danger="清理后的历史采样无法恢复。若影响范围已发生变化，请重新预览。"
        acknowledge={() => client.call('sshMonitorReview', review)} submit={token => apply(review.policy, token)}>
        <p>本次将清理 {review.servers} 台服务器的 {review.samples} 条资源采样。</p>
        <p>{review.cutoff ? '清理早于 ' + new Date(review.cutoff).toLocaleString() + ' 的采样。' : '每台只保留最近 3200 条。'}</p>
      </Sensitive>}
    </div>
  </Panel>
}
