import CopyableID from '../../patterns/CopyableID'
import { useEffect, useState } from 'react'
import EditorModal from '../../patterns/EditorModal'
import { Alert, Button, Select, Tabs, Tag } from 'antd'
import type { GraphRecord, GraphRules, GraphRun, GraphValue, PublishedGraph, RunDetail } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { useAction } from '../../patterns/useAction'
import { Review } from '../../patterns/Review'
import { acceptable, channels, requestKey } from './model'
import { Parameters, PinnedInputs } from './Ports'
import Rules from './Rules'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = { running: '执行中', waiting: '等待中', success: '成功', failed: '失败', review: '待核对', cancelled: '已取消', skipped: '已跳过', pending: '等待调度', partial: '部分完成', timeout: '超时' }
const signalReasons: Record<string, string> = { window_incomplete: '日志窗口过大，请缩短回看时间', event_unavailable: '未找到对应修订的事件，未发送通知' }

export default function Runs({ context: { client }, base, close }: { context: Context; base: GraphRecord; close: () => void }) {
  const { run, busy, error } = useAction()
  const [version, publish] = useState<PublishedGraph>()
  const [data, rules] = useState<GraphRules>()
  const [history, list] = useState<GraphRun[]>([])
  const [detail, show] = useState<RunDetail>()
  const [invalid, mismatch] = useState(false)
  const [entry, select] = useState('')
  const [inputs, change] = useState<GraphValue[]>([])
  const [key, reset] = useState(requestKey)
  const [cancel, stop] = useState('')
  const graph = { id: base.id, version: base.latest }
  const canRun = base.actions.includes('engine.run')
  const entries = version?.plan.draft.nodes.filter(n => n.type === 'engine.start') ?? []
  const manual = entries.filter(n => n.sources?.includes('MANUAL'))
  const current = manual.find(n => n.id === entry) ?? manual[0]
  async function reload() {
    const [config, runs] = await Promise.all([client.call('graphRules', graph), client.call('graphHistory', { ...graph, version: 0 })])
    rules(config); list(runs)
  }
  useEffect(() => {
    void run(async () => {
      const id = new URLSearchParams(location.search).get('run')
      if (id) await progress(id)
      publish(await client.call('graphVersion', graph))
      await reload()
    })
  }, [base.id, base.latest])
  async function progress(id: string) {
    show(undefined)
    const result = await client.call('graphProgress', { id })
    if (result.run.graphId !== base.id) { mismatch(true); return }
    mismatch(false)
    show(result)
  }
  function start() {
    if (!current) return
    void run(async () => {
      const result = await client.call('graphStart', { ...graph, key, entry: current.id, inputs })
      reset(requestKey())
      await Promise.all([reload(), progress(result.id)])
    })
  }
  const summary = <div className={s.stack}>
    {invalid && <Alert type="warning" title="指定的运行不属于当前执行图。" />}
    {canRun && current && version?.available ? <>
      <label className={s.field}>手动入口<Select aria-label="手动入口" options={manual.map(n => ({ value: n.id, label: n.label || n.id }))}
        value={current.id} onChange={id => { select(id); change([]); reset(requestKey()) }} /></label>
      <PinnedInputs client={client} nodes={[current]} />
      <Parameters source="MANUAL" ports={current.parameters ?? []} inputs={inputs} set={v => { change(v); reset(requestKey()) }} />
      <div><Button type="primary" disabled={busy || !acceptable(current.parameters ?? [], inputs, 'MANUAL')} onClick={start}>手动启动</Button></div>
    </> : version && <Alert showIcon type="info" title={version.available ? '当前没有获准的手动入口。' : '发布版所需步骤不可用，请恢复对应模块或发布修复版本。'} />}
    {detail && <div className={s.note}>
      <strong>运行结果 · {labels[detail.run.status] ?? detail.run.status}</strong>
      <div>运行编号 <CopyableID value={detail.run.id} label="复制运行编号" /></div>
      <div>业务关联号 <CopyableID value={detail.run.cause} label="复制业务关联号" />
        <span className={s.muted}> 在空间审计中查找同一业务过程的操作。</span>
      </div>
      {detail.run.parent && <div>上级运行 <CopyableID value={detail.run.parent} label="复制上级运行编号" /></div>}
      {detail.steps.map(v => <div key={v.node} className={s.row}>
        <strong>{v.node}</strong><span>{labels[v.status] ?? v.status} {v.reason === 'retry_exit_75' ? '退出码 75，等待第 ' + v.iteration + ' 次构建' : v.reason && (signalReasons[v.reason] ?? v.reason)}</span>
        {v.dueAt > 0 && <span>{new Date(v.dueAt).toLocaleString()}</span>}
        {v.outputs?.map(o => <span className={s.code} key={o.name}>{o.name} = {JSON.stringify(o.value)}</span>)}
      </div>)}
      <details><summary>执行尝试 · {detail.attempts.length}</summary>
        {detail.attempts.map(v => <div key={v.operation + v.generation} className={s.code}>{v.node} · 第 {v.iteration} 次 · 第 {v.generation} 代 · {v.status} · <CopyableID value={v.operation} label="复制操作编号" /></div>)}
      </details>
      {canRun && detail.run.status === 'running' && <Button danger onClick={() => stop(detail.run.id)}>取消运行</Button>}
    </div>}
    <div className={s.actions}><strong className={s.grow}>运行历史 · {history.length}</strong>
      <Button disabled={busy} onClick={() => void run(async () => { await reload(); if (detail) await progress(detail.run.id) })}>刷新运行</Button></div>
    {history.map(v => <div className={s.row} key={v.id}>
      <div className={s.grow}>
        <Tag color={v.status === 'success' ? 'green' : 'default'}>{labels[v.status] ?? v.status}</Tag>
        v{v.version} · {v.entry} · {channels[v.source]} · {new Date(v.startedAt).toLocaleString()}
        <div><CopyableID value={v.id} label="复制运行编号" /></div>
      </div>
      <Button disabled={busy} onClick={() => void run(() => progress(v.id))}>运行详情</Button>
    </div>)}
  </div>
  return <EditorModal title={base.name + ' · 发布版 v' + base.latest} width={760} onCancel={close}
    footer={<Button disabled={busy} onClick={close}>关闭面板</Button>}>
    {error && <Alert type="error" title={error} showIcon />}
    <Tabs defaultActiveKey={new URLSearchParams(location.search).get('rule') ? 'rules' : 'runs'} items={[
      { key: 'runs', label: '运行记录', children: summary },
      { key: 'rules', label: '触发规则', children: data && <Rules client={client} base={base} entries={entries} data={data} reload={reload} /> },
      { key: 'versions', label: '发布历史', children: base.versions.map(v => <div className={s.row} key={v.version}>
        <div className={s.grow}><strong>v{v.version} · {v.name}</strong> · 草稿修订 {v.revision} · {new Date(v.publishedAt).toLocaleString()}
          <div>版本摘要 <CopyableID value={v.digest} label="复制版本摘要" /></div>
        </div>
      </div>) },
    ]} />
    <Review open={!!cancel} title="取消运行" action="确认取消" close={() => stop('')} danger="已发生的外部操作不会自动撤回。" disabled={busy}
      confirm={() => void run(async () => { await client.call('graphCancel', { id: cancel }); await progress(cancel); stop(''); await reload() })}>
      <CopyableID value={cancel} label="复制运行编号" />
    </Review>
  </EditorModal>
}
