import { useState } from 'react'
import { Alert, Button } from 'antd'
import type { Space, SpaceImpact, SpaceLifecycle, SpaceTransition, SpaceWork } from '../../api/generated'
import Sensitive from '../../patterns/Sensitive'
import { useAction } from '../../patterns/useAction'
import { LoadState, Panel, Status } from '../../ui'
import type { Context } from './Workspace'
import s from './spaceLifecycle.module.css'

const states: Record<string, string> = { active: '正常运行', draining: '已停写，排空中', archived: '已归档' }
const actions = {
  pause: { label: '暂停写入', notice: '已暂停写入', effect: '停止接收业务写入、定时调度和新派发，关闭日志订阅，撤销未使用的审批。控制应用的令牌和授权码将失效。已发出的操作仍可回报结果。' },
  archive: { label: '归档空间', notice: '空间已归档', effect: '归档后保留数据和审计记录。该空间继续停写，管理员可以从其他空间恢复。' },
  resume: { label: '恢复写入', notice: '已恢复写入', effect: '重新核验权限和计划，只执行后续周期。停写期间错过的指令不会补发，设备需要重新连接。' },
}
type Action = keyof typeof actions

const counts: [keyof SpaceWork, string][] = [
  ['running', '进行中'], ['queued', '排队任务'], ['leased', '已领取任务'], ['events', '待投递事件'], ['receipts', '待收回执'],
  ['review', '待核对'], ['approvals', '待处理审批'], ['subscriptions', '日志订阅'], ['devices', '在线设备'], ['plans', '定时计划'],
]

function Work({ value }: { value: SpaceWork }) {
  return <dl className={s.counts}>
    {counts.map(([key, label]) => <div key={key}>
      <dt>{label}</dt><dd data-pending={key !== 'plans' && value[key] > 0}>{value[key]}</dd>
    </div>)}
  </dl>
}

type Props = Pick<Context, 'client' | 'refresh'> & {
  space: Space
  value?: SpaceLifecycle
  error?: string
  reload: () => void
}

export default function SpaceControls({ client, refresh, space, value, error, reload }: Props) {
  const [draft, set] = useState<{ action: Action; change: SpaceTransition; impact: SpaceImpact }>()
  const task = useAction()
  const v = value
  if (!v) return <LoadState state={error ? 'error' : 'loading'} retry={reload} />
  const check = (action: Action) => void task.run(async () => {
    const change = { action, id: space.id, stamp: v.stamp }
    const impact = await client.call('spacePreview', change)
    if (impact.before.stamp === change.stamp && !client.signal.aborted) set({ action, change, impact })
  })
  const stopped = v.state !== 'active'
  const preview = draft?.impact.before.stamp === v.stamp ? draft : undefined
  const done = () => { set(undefined); task.clear(); reload() }
  return <Panel title="空间状态与归档" extra={<Status tone={stopped ? 'warning' : 'success'}>{states[v.state]}</Status>}>
    <div className={s.stack}>
      {v.primary ? <div>这是安装时创建的主空间，始终保留写入和恢复入口。</div> : <>
        <Work value={v.work} />
        {v.state === 'active' && <div>{v.canPause
          ? '归档前请先暂停写入，等待在途操作结束。'
          : '请先确保另一活跃空间有长期平台管理员，同时具备此空间的管理员身份。'}</div>}
        {v.state === 'draining' && (v.canArchive
          ? <Alert type="success" showIcon title="在途操作已结束，可以归档。" />
          : <Alert type="warning" showIcon title="仍有在途操作，暂不能归档" description={
            <div>请等待已发出的操作回报，核对未确认结果。设备断开或会话到期后将退出排空。定时计划保留配置，不阻止归档。</div>} />)}
        {v.state === 'archived' && <div>已保留原有数据和审计记录。恢复后，定时计划将从下一周期开始。</div>}
        <div className={s.row}>
          {v.state === 'active' && <Button danger disabled={!v.canPause || task.busy} onClick={() => check('pause')}>暂停写入</Button>}
          {v.state === 'draining' && <Button danger disabled={!v.canArchive || task.busy} onClick={() => check('archive')}>归档空间</Button>}
          {v.canResume && <Button type="primary" disabled={task.busy} onClick={() => check('resume')}>恢复写入</Button>}
          <Button onClick={done} disabled={task.busy}>刷新状态</Button>
          {v.changedAt > 0 && <span>上次变更 {new Date(v.changedAt).toLocaleString('zh-CN')}</span>}
        </div>
      </>}
      {task.error && <Alert showIcon type="error" title={task.error} description="请刷新状态后重新核对。" />}
    </div>
    {preview && <Sensitive client={client} title={actions[preview.action].label} close={done}
      danger={actions[preview.action].effect}
      unchanged={async () => (await client.call('spacePreview', preview.change)).before.stamp === preview.change.stamp}
      verify={proof => client.call('spaceReview', { change: preview.change, proof })}
      submit={async token => {
        await client.call('spaceApply', { change: preview.change, token })
        refresh(space.name + ' · ' + actions[preview.action].notice)
      }}>
      <strong>{space.name} · {space.slug}</strong>
      <div>{states[v.state]} → {states[preview.impact.after]} · 空间修订 {v.revision}</div>
      <Work value={preview.impact.before.work} />
    </Sensitive>}
  </Panel>
}
