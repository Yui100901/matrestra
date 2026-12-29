import CopyableID from '../../patterns/CopyableID'
import { useEffect, useState } from 'react'
import { Alert, Button } from 'antd'
import EditorModal from '../../patterns/EditorModal'
import { useDraft } from '../../patterns/useDraft'
import { useListPosition } from '../../patterns/visits'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { newRequestId } from '../../api/requestId'
import { type Client, reason } from '../../api/client'
import type { SceneInvocation, SceneOperation } from '../../api/generated'
import Inputs, { encode, type Values } from '../../patterns/Inputs'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel, Status } from '../../ui'
import { Pager, time } from '../telemetry/common'
import { keyOf, sources, version } from './common'
import { Description } from './Editor'
import s from '../../patterns/Fields.module.css'

const labels: Record<string,string> = {
  pending: '等待执行', computing: '流程运行中', ready: '等待子操作', running: '执行中', queued: '排队中',
  sent: '已发送', received: '已送达', success: '执行成功', succeeded: '执行成功', partial: '部分执行成功',
  failed: '执行失败', blocked: '已阻止', cancelled: '已撤回', unknown: '结果待核实', skipped: '已跳过',
  target: '目标执行失败', timeout: '超过时限', revoked: '授权已失效', offline: '设备离线', branch: '未选择此分支',
  restored: '快照恢复后待核对',
  denied: '无权下发', disabled: '模块停用', changed: '目标已变化', unsent: '未能送达', parent: '上游操作已停止',
  output: '返回值不符合范围', none: '无需确认', confirmed: '状态已确认', superseded: '已被后续操作替代',
  executed: '已核实执行', not_executed: '已核实未执行', license: '许可失效', transport: '连接中断',
}
const label = (key: string) => labels[key] ?? key
function Phase({ state }: { state: string }) {
  return <Status tone={['success','succeeded'].includes(state) ? 'success' : state === 'failed' ? 'danger' :
    ['skipped','partial','unknown','blocked'].includes(state) ? 'warning' : 'neutral'}>{label(state)}</Status>
}

export function Invoke({ client, item, name, close, accepted }: {
  client: Client; item: SceneOperation; name: string; close: () => void; accepted: (v: SceneInvocation) => void
}) {
  const [values, edit] = useState<Values>({})
  const discard = useDraft(Object.keys(values).length > 0)
  const fields = item.inputs ?? []
  const inputsJson = encode(fields, values)
  const [key, reset] = useState(() => newRequestId())
  const { run, busy, error, clear } = useAction()
  return <EditorModal title={'调用 ' + name} okText="确认调用" cancelText="取消" onCancel={() => { if (!busy) Object.keys(values).length ? discard(close) : close() }}
    confirmLoading={busy} okButtonProps={{ disabled: !inputsJson }}
    onOk={() => inputsJson && run(async () => accepted(await client.call('sceneInvoke', {
      operation: item.ref, bindingRevision: item.bindingRevision, inputsJson, key,
    })))}>
    <div className={s.stack}>
      <Description item={item} />
      <Inputs spec={fields} values={values} change={v => { if (!busy) { clear(); reset(newRequestId()); edit(v) } }} />
      {error && <Alert type="error" title={error} description="如连接中断，请先查调用记录。参数不变时重试会使用原请求标识。" />}
    </div>
  </EditorModal>
}

type Scope = { client: Client; instanceId: string; project: string; operations: SceneOperation[] }

function Trace({ client, id, instanceId, project, operations }: Scope & { id: string }) {
  const [list, show] = useState<SceneInvocation>()
  const [error, fail] = useState('')
  const [generation, reload] = useState(0)
  useEffect(() => {
    let active = true
    let timer: number | undefined
    async function read() {
      try {
        const v = await client.call('sceneGet',{ id })
        if (!active || client.signal.aborted) return
        const root = v.calls[0]
        if (v.id !== id || root?.operation.instanceId !== instanceId || root.projectId !== project) {
          show(undefined); fail('该调用与当前场景不匹配。'); return
        }
        show(v); fail('')
        if (v.state === 'running') timer = window.setTimeout(read, 1800)
      } catch (e) {
        if (active && !client.signal.aborted) { show(undefined); fail(reason(e)) }
      }
    }
    void read()
    return () => { active = false; window.clearTimeout(timer) }
  }, [client, id, generation, instanceId, project])
  return <div className={s.stack}>
    <div className={s.actions}>
      <Button onClick={() => reload(v => v + 1)}>查询调用进度</Button>
      {list && <Phase state={list.state} />}
      {list?.reason && <span>{label(list.reason)}</span>}
    </div>
    {error ? <Alert type="error" title={error} /> : !list ? <LoadState state="loading" /> : <>
      <div>调用 <CopyableID value={id} label="复制调用编号" /> · {sources[list.source]} · 主体 <CopyableID value={list.subject} label="复制主体编号" />
        {list.appId && <> · 应用 <CopyableID value={list.appId} label="复制应用编号" /></>}
        {list.eventId && <> · 事件 <CopyableID value={list.eventId} label="复制事件编号" /></>}
      </div>
      <div>受理 {time(list.acceptedAt)}{list.finishedAt > 0 && ' · 结束 ' + time(list.finishedAt)}</div>
      {list.calls.map(c => {
        const saved = operations.find(o => keyOf(o.ref) === keyOf(c.operation) && o.bindingRevision === c.bindingRevision)
        return <div className={s.note} key={c.id}>
        <div className={s.actions}><strong>{version(c.operation)}</strong><Phase state={c.state} />{label(c.reason)}</div>
        <div>实例 <CopyableID value={c.operation.instanceId} label="复制实例编号" /> · 修订 {c.bindingRevision}</div>
        {c.parent && <div>父调用 <CopyableID value={c.parent} label="复制父调用编号" /> → 子调用 <CopyableID value={c.id} label="复制子调用编号" /></div>}
        {saved?.kind === 'flow' && <div>固定流程 v{saved.graphVersion} · 入口 {saved.entry}</div>}
        {c.runId && <div>流程运行 <CopyableID value={c.runId} label="复制运行编号" />
          {saved?.graphId && <PageLink to="engine"
            params={{ graph: saved.graphId, version: String(saved.graphVersion), run: c.runId }} label="查看流程运行" />}</div>}
        {c.outputsJson && c.outputsJson !== '{}' && <div className={s.wrap}>输出 {c.outputsJson}</div>}
        {c.targets.map(t => <div key={t.id} className={s.row}>
          <div className={s.grow}>
            <div className={s.actions}><strong>{t.name}</strong>{t.role} #{t.ordinal} · {t.action}<Phase state={t.state} /></div>
            <div>{[label(t.reason), t.confirmation === 'pending' ? '状态待确认' : label(t.confirmation), label(t.finding)].filter(Boolean).join(' · ')}</div>
            {t.lateOutcome && <div>迟到回执 · {label(t.lateOutcome)}</div>}
            <div className={s.muted}>发送 {time(t.sentAt)} · 送达 {time(t.receivedAt)} · 结束 {time(t.finishedAt)}</div>
            <div>动作 <CopyableID value={t.id} label="复制动作编号" /></div>
          </div>
        </div>)}
      </div>})}
    </>}
  </div>
}

export function Calls({ selected, ...scope }: Scope & { selected: string }) {
  const { client, instanceId, project } = scope
  const { memory } = useNavigation()
  const [before, jump] = useState(memory.filters?.offset ?? 0)
  const page = useQuery(client, 'sceneHistory', { instanceId, before }, !selected)
  useListPosition(memory, !!selected || !!page.data || !!page.error, { keyword: '', offset: before })
  return <Panel title="调用追踪" extra={selected ?
    <PageLink to="scenes" params={{ project, scene: instanceId, view: 'history' }} label="全部调用" /> :
    <Button size="small" onClick={page.reload}>刷新记录</Button>}>
    {selected ? <Trace key={selected} {...scope} id={selected} /> :
      page.error ? <Alert type="error" title={page.error} /> : !page.data ? <LoadState state="loading" /> : <>
        {!page.data.items.length && <LoadState state="empty" />}
        {page.data.items.map(v => <div className={s.row} data-list-row={v.id} key={v.id}>
          <div className={s.grow}>
            {v.calls[0] && <strong>{version(v.calls[0].operation)} · 绑定修订 {v.calls[0].bindingRevision}</strong>}
            <div className={s.muted}>{time(v.acceptedAt)} · {sources[v.source]}</div>
          </div>
          <Phase state={v.state} />
          <PageLink to="scenes" params={{ project, scene: instanceId, invocation: v.id, view: 'history' }} label="调用详情" />
        </div>)}
        <Pager before={before} next={page.data.next} jump={jump} />
      </>}
  </Panel>
}
