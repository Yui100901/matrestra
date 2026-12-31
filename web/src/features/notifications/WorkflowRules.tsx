import { useState } from 'react'
import { Button, Select } from 'antd'
import type { NotificationSubscription, NotificationWorkflowOption, NotificationWorkflowRule } from '../../api/generated'
import s from '../../patterns/Fields.module.css'

const modes = [
  { value: 'failure', label: '仅失败' },
  { value: 'recovery', label: '失败与恢复' },
  { value: 'all', label: '全部结果' },
]

export function WorkflowRules({ choices, subscription, busy, save }: {
  choices: NotificationWorkflowOption[]
  subscription: NotificationSubscription
  busy: boolean
  save: (next: NotificationWorkflowRule[]) => void
}) {
  const [project, pick] = useState<string>()
  const [graph, select] = useState('')
  const [mode, change] = useState('failure')
  const rules = subscription.workflows ?? []
  const names = new Map(choices.map(c => [c.projectId, c.projectName]))
  const projectId = project && names.has(project) ? project : undefined
  const graphs = choices.filter(c => c.projectId === projectId)
  const matches = (r: NotificationWorkflowRule) => r.projectId === projectId && (r.graphId ?? '') === graph
  const current = rules.find(matches)
  function submit() {
    if (!projectId || (graph && !graphs.some(c => c.graphId === graph))) return
    save([...rules.filter(r => !matches(r)), { projectId, graphId: graph || undefined, mode }])
  }
  return <section aria-label="执行链订阅" className={s.field}>
    <strong>执行链订阅 · {rules.length} / 64</strong>
    <div className={s.muted}>默认关闭。单条执行链的设置优先于项目。超时、部分失败和待核对按失败提醒。
      {subscription.minimum !== 'normal' && '当前订阅级别会过滤成功和恢复。'}</div>
    <div className={s.fields}>
      <Select aria-label="订阅项目" placeholder="选择项目" showSearch={{ optionFilterProp: 'label' }}
        value={projectId} disabled={busy} onChange={id => { pick(id); select('') }}
        options={Array.from(names, ([value, label]) => ({ value, label }))} />
      <Select aria-label="订阅执行链" value={graph} disabled={!projectId || busy} onChange={select}
        options={[{ value: '', label: '项目内全部执行链' }, ...graphs.map(c => ({ value: c.graphId, label: c.graphName }))]} />
      <Select aria-label="执行提醒方式" value={mode} disabled={busy} options={modes} onChange={change} />
      <Button disabled={busy || !projectId || (graph !== '' && !graphs.some(c => c.graphId === graph)) ||
        (current ? current.mode === mode : rules.length >= 64)} onClick={submit}>
        {current ? '更新执行链订阅' : '添加执行链订阅'}
      </Button>
    </div>
    {rules.map(r => {
      const name = choices.find(c => c.projectId === r.projectId && c.graphId === r.graphId)?.graphName
      return <div className={s.row} key={r.projectId + '/' + (r.graphId ?? '')}>
        <div className={s.grow}>{names.get(r.projectId)} · {name ?? '全部执行链'} · {modes.find(v => v.value === r.mode)?.label}</div>
        <Button disabled={busy} onClick={() => save(rules.filter(v => v !== r))}>取消订阅</Button>
      </div>
    })}
  </section>
}
