import { useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import { Failure, type Client } from '../../api/client'
import type { Recipient, ServiceIncidentRef } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useQuery } from '../../patterns/useQuery'
import CopyableID from '../../patterns/CopyableID'
import EditorModal from '../../patterns/EditorModal'
import s from '../../patterns/Fields.module.css'
import IncidentChanges, { Activity, occurred, sources } from './IncidentChanges'

const state: Record<string, string> = {
  unclaimed: '待认领', handling: '处理中', recovered: '已恢复，待复盘', reviewed: '已复盘', retired: '地址已移除',
}
const actions: Record<string, string> = { claim: '认领故障', note: '补充记录', transfer: '交接故障', review: '完成复盘' }
const identity = (person: Recipient) => person.id + '/' + person.revision

type Props = {
  client: Client; incident: ServiceIncidentRef; eventAt?: number; title: string; close: () => void
}

export default function IncidentPanel({ client, incident, eventAt, title, close }: Props) {
  const query = useQuery(client, 'serviceIncident', incident)
  const current = query.data
  const { run, busy, error, clear } = useAction()
  const [action, select] = useState('note')
  const [owner, assign] = useState<string>()
  const [source, link] = useState<string>()
  const [task, enter] = useState('')
  const [note, edit] = useState('')
  const [stale, conflict] = useState(false)
  const [notice, report] = useState('')
  const dirty = !!(note || task || owner)
  const discard = useDraft(dirty)
  const target = current?.candidates.find(v => identity(v) === owner)
  const taskID = task.trim()
  const validTask = source ? current?.taskSources.includes(source) && /^[a-zA-Z0-9_.:-]{1,128}$/.test(taskID) : !taskID
  const valid = !!current?.canManage && !stale && validTask && (action === 'note' ? !!(note.trim() || taskID) :
    action === 'transfer' ? !!(note.trim() && target) : action === 'review' && !!current.recoveredAt)
  function leave() {
    if (busy) return
    if (dirty) discard(close, '关闭后会丢失尚未提交的故障记录。', '放弃并关闭')
    else close()
  }
  function refresh() {
    clear()
    report('')
    assign(undefined)
    query.reload()
  }
  function submit(kind: string) {
    if (!current || busy || (kind === 'claim' ? !current.canClaim || dirty || stale : !valid)) return
    const revision = current.revision
    void run(async () => {
      report('')
      try {
        await client.call('serviceIncidentApply', {
          ...incident, action: kind, revision,
          ...(kind === 'transfer' && target ? { ownerId: target.id, ownerRevision: target.revision } : {}),
          ...(kind !== 'claim' ? { note: note.trim(), task: source && taskID ? { source, id: taskID } : undefined } : {}),
        })
      } catch (err) {
        if (err instanceof Failure && (err.status === 409 || err.status === 403)) {
          conflict(true)
          assign(undefined)
          query.reload()
        }
        throw err
      }
      assign(undefined)
      edit('')
      enter('')
      link(undefined)
      select('note')
      report(actions[kind] + '已保存')
      query.reload()
    })
  }
  return <EditorModal width={740} title="故障协作与附近变更" confirmLoading={busy} onCancel={leave}
    footer={<Button disabled={busy} onClick={leave}>关闭详情</Button>}>
    <div className={s.stack}>
      <div className={s.actions}><strong className={s.grow}>{title}</strong>
        <Button disabled={busy} onClick={refresh}>刷新协作记录</Button>
      </div>
      <div>故障编号 <CopyableID value={incident.incidentId} label="复制故障编号" /></div>
      {query.error && <Alert type="warning" title="当前无法查看此故障，请核对服务和权限。" />}
      {error && !stale && <Alert type="error" title={error} />}
      {notice && <span role="status">{notice}</span>}
      {!current && !query.error && <span role="status">正在核对故障…</span>}
      {current && <>
        <div className={s.actions}>
          <Tag color={current.state === 'handling' ? 'blue' : current.reviewedAt ? 'green' : 'default'}>{state[current.state]}</Tag>
          <span className={s.grow}>负责人 · {current.owner || '暂无'}</span>
          {current.canClaim && <Button type="primary" loading={busy} disabled={dirty || stale}
            onClick={() => submit('claim')}>认领故障</Button>}
        </div>
        {!!current.recoveredAt && <div className={s.muted}>恢复于 {occurred(current.recoveredAt)}
          {!!current.reviewedAt && ' · 复盘于 ' + occurred(current.reviewedAt)}
        </div>}
        {stale && <Alert type="warning" title="协作记录或权限已变化，本次操作未保存。请核对最新记录和接手人。"
          action={<Button onClick={() => { clear(); conflict(false) }}>已核对</Button>} />}
        {current.canManage && <div className={s.stack} inert={busy}>
          <div className={s.fields}>
            <label className={s.field}>处理动作
              <Select aria-label="处理动作" value={action} onChange={v => { select(v); assign(undefined); clear(); report('') }}
                options={['note', ...(current.candidates.length ? ['transfer'] : []), ...(current.recoveredAt ? ['review'] : [])]
                  .map(value => ({ value, label: actions[value] }))} />
            </label>
            {action === 'transfer' && <label className={s.field}>接手人
              <Select aria-label="接手人" placeholder="选择有此服务处理权限的成员" value={target && identity(target)}
                onChange={assign} options={current.candidates.map(v => ({
                  value: identity(v), label: v.displayName + ' · ' + v.id.slice(-6),
                }))} />
            </label>}
          </div>
          <label className={s.field}>{action === 'transfer' ? '交接说明（必填）' : action === 'review' ? '复盘结论' : '处理备注'}
            <Input.TextArea aria-label="故障记录" rows={3} maxLength={500} value={note} onChange={e => edit(e.target.value)}
              placeholder="填写现象、处理结果或后续安排。请勿输入口令、密钥等敏感信息。" />
          </label>
          {(current.taskSources.length > 0 || source) && <div className={s.fields}>
            <label className={s.field}>关联任务（可选）
              <Select aria-label="任务来源" allowClear value={source} placeholder="选择任务来源"
                options={current.taskSources.map(value => ({ value, label: sources[value] ?? value }))}
                onChange={v => { link(v); enter('') }} />
            </label>
            {source && <label className={s.field}>任务编号
              <Input aria-label="任务编号" autoComplete="off" maxLength={128} value={task} onChange={e => enter(e.target.value)} />
            </label>}
          </div>}
          <div className={s.actions}>
            <span className={s.grow + ' ' + s.muted}>
              {action === 'review' ? '完成复盘后，协作记录将只读。' : '本服务的查看者均可阅读备注，关联任务按各自权限显示。'}
            </span>
            <Button type="primary" loading={busy} disabled={!valid} onClick={() => submit(action)}>{actions[action]}</Button>
          </div>
        </div>}
        {current.history.length > 0 && <section aria-label="协作历史">
          <strong>协作历史 · {current.history.length} 条</strong>
          {current.history.map(v => <div className={s.row} key={v.revision}>
            <div className={s.grow}>
              <div>{v.actor} · {actions[v.action]}
                {v.action === 'transfer' && ' · ' + (v.previous || '待认领') + ' → ' + v.owner}
              </div>
              <div className={s.muted}>{occurred(v.at)} · 修订 {v.revision}</div>
              {v.note && <div className={s.wrap}>{v.note}</div>}
              {v.task && <Activity item={v.task} />}
            </div>
          </div>)}
        </section>}
        <IncidentChanges client={client} incident={incident} eventAt={eventAt} canHost={current.canHost} />
      </>}
    </div>
  </EditorModal>
}
