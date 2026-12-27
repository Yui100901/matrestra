import { useEffect, useState } from 'react'
import { Alert, Button, InputNumber, Select } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import type { ActionNode, ActionPreview, ActionSpec, DeviceAction } from '../../api/generated'
import { Failure, type Client } from '../../api/client'
import { useAction } from '../../patterns/useAction'
import CopyableID from '../../patterns/CopyableID'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { useListPosition } from '../../patterns/visits'
import { useDraft } from '../../patterns/useDraft'
import { NodeLink, PageLink, useNavigation } from '../../patterns/Navigation'
import { Details, Review } from '../../patterns/Review'
import Sensitive from '../../patterns/Sensitive'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { ErrorLine, Pager, stamp } from '../telemetry/common'
import Inputs, { encode, inputError, type Values } from '../../patterns/Inputs'
import Preflight from '../../patterns/Preflight'
import { actionName, describeInputs, fieldName } from '../../patterns/deviceFields'
import Timeline, { time } from './Timeline'
import s from '../../patterns/Fields.module.css'

function Summary({ plan: p, spec }: { plan: ActionPreview; spec: ActionSpec }) {
  const v = p.intent
  return <Details values={[
    ['目标节点', p.nodeName + ' · ' + v.nodeId], ['固定版本', '节点修订 ' + v.nodeRevision + ' · 能力 v' + v.capability],
    ['动作', actionName(v.action)], ['输入', describeInputs(v.inputsJson, spec.inputs)], ['原始输入', v.inputsJson],
    ['会话', p.channel.toUpperCase() + ' · 代次 ' + p.generation],
    ['路由', v.endpointId ? p.route + ' · ' + v.endpointId : '终端拉取'],
    ['许可与席位', p.licensed ? '当前校验通过，发出前复核' : '无需商业许可'],
    ['状态确认', fieldName(p.confirm) || '以业务回执为准'], ['超时', v.timeoutSeconds + ' 秒'], ['预览有效至', time(p.expiresAt)],
  ]} />
}

type Target = { client: Client; item: ActionNode; rights: string[] }
type Gate = { blocked: boolean; refresh: () => void }
function Form({ client, item, spec, saved, blocked, refresh }: Target & Gate & { spec: ActionSpec; saved: (v: DeviceAction) => void }) {
  const [values, change] = useState<Values>({})
  const [route, target] = useState('')
  const [seconds, timeout] = useState(30)
  const [plan, review] = useState<ActionPreview>()
  const { busy, run, error, clear } = useAction()
  const { node } = item
  const inputsJson = encode(spec.inputs, values)
  const routes = item.routes.filter(v => v.actions.includes(spec.key))
  const disabled = blocked ? '请先核对原操作，再预检新动作。' : !item.online ? '设备当前离线，请先刷新连接状态。' :
    seconds < 1 || seconds > 3600 ? '超时应在 1 至 3600 秒之间' : inputError(spec.inputs, values)
  useDraft(!!plan || !!route || seconds !== 30 || Object.keys(values).length > 0)
  function rejected(err: unknown): never {
    if (err instanceof Failure && err.code === 'action_pending_check') {
      review(undefined)
      refresh()
    }
    throw err
  }
  function preview() {
    if (!inputsJson) return
    void run(async () => review(await client.call('actionPreview', {
      nodeId: node.id, nodeRevision: node.revision, capability: node.version,
      action: spec.key, inputsJson, endpointId: route, timeoutSeconds: seconds,
    }).catch(rejected)))
  }
  function close() { review(undefined); clear() }
  async function submit(v: ActionPreview, token: string) {
    const out = await client.call('actionApply', { previewId: v.id, token }).catch(rejected)
    change({}); target(''); timeout(30)
    saved(out)
  }
  return <div className={s.stack}>
    <Inputs spec={spec.inputs} values={values} change={change} />
    <Preflight label="预检单台动作" preview={preview} busy={busy && !plan} reason={disabled} risk={spec.risk === 'high'}
      target={node.name + ' · ' + actionName(spec.key)}
      settings={'投递设置 · ' + (route ? '网关 ' + routes.find(v => v.id === route)?.label : '终端拉取') + ' · 超时 ' + seconds + ' 秒'}>
      <div className={s.fields}>
        <label className={s.field}>投递方式<Select aria-label="投递方式" value={route} onChange={target} options={[
          { label: item.channel.toUpperCase() + ' · 终端拉取', value: '' },
          ...routes.map(v => ({ label: '网关 · ' + v.label, value: v.id })),
        ]} /></label>
        <label className={s.field}>超时秒数<InputNumber aria-label="超时秒数" min={1} max={3600} precision={0}
          value={seconds} onChange={v => timeout(v ?? 0)} /></label>
      </div>
    </Preflight>
    {error && !plan && <Alert type="error" title={error} />}
    {plan && (plan.risk === 'high' ?
      <Sensitive client={client} title="高风险动作确认" danger="请核对目标与输入。设备可能立即执行，收到送达确认后仍需核对结果。"
        verify={proof => client.call('actionReview', { previewId: plan.id, proof }).catch(rejected)}
        submit={token => submit(plan, token)} close={close}><Summary plan={plan} spec={spec} /></Sensitive> :
      <Review open title="确认设备动作" action="确认下发" disabled={busy} error={error}
        close={close} confirm={() => void run(async () => { await submit(plan, ''); close() })}>
        <Summary plan={plan} spec={spec} />
      </Review>)}
  </div>
}

function Reconcile({ client, item, saved }: { client: Client; item: DeviceAction; saved: () => void }) {
  const [finding, set] = useState('')
  const [review, open] = useState<{ item: DeviceAction; finding: string }>()
  const label = review?.finding === 'executed' ? '已执行' : '未执行'
  return <div className={s.actions}>
    <Select aria-label="现场核对结论" placeholder="现场核对结论" value={finding || undefined} onChange={set}
      options={[{ value: 'executed', label: '已执行' }, { value: 'not_executed', label: '未执行' }]} />
    <Button disabled={!finding} onClick={() => open({ item, finding })}>记录核对结果</Button>
    {review && <Sensitive client={client} title="人工核对" danger="只在有现场证据时登记。结论将保留在审计中，不能覆盖设备结果，也不会重发。"
      close={() => open(undefined)}
      acknowledge={() => client.call('actionReviewCheck', { id: review.item.id, finding: review.finding })}
      unchanged={async () => {
        const fresh = await client.call('actionGet', { id: review.item.id })
        return fresh.state === 'unknown' && !fresh.finding && fresh.lateAt === review.item.lateAt && fresh.lateOutcome === review.item.lateOutcome
      }}
      submit={async token => { await client.call('actionCheck', { id: review.item.id, finding: review.finding, token }); saved() }}>
      <Details values={[[ '原操作号', review.item.id ], ['设备', review.item.preview.nodeName], ['动作', actionName(review.item.preview.intent.action)],
        ['迟到回执', review.item.lateOutcome || '无'], ['核对结论', label]]} />
    </Sensitive>}
  </div>
}

function ReadingEvidence({ client, item }: { client: Client; item: DeviceAction }) {
  const { intent, confirm, generation } = item.preview
  const { data, error, reload } = useQuery(client, 'telemetryRead', { id: intent.nodeId })
  const [now, tick] = useState(Date.now)
  useEffect(() => {
    const timer = window.setInterval(() => tick(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [])
  const value = data?.properties.find(p => p.field.key === confirm)
  const sample = value?.actual
  const warning = !sample ? '暂无可核对的读数' :
    sample.generation !== generation || sample.capability !== intent.capability ? '代次或能力版本不同' :
    sample.stale || sample.freshUntil <= now ? '已过期' : sample.sampledAt < item.sentAt ? '采样早于发送' : ''
  return <div className={s.wrap}>
    {error ? <ErrorLine error={error} retry={reload} /> : !data ? '正在读取设备状态…' :
      sample ? <>最新读数 · {fieldName(confirm)} · {sample.valueJson}{value?.field.unit} · {warning || '可信回报'}
        <div>采样于 {stamp(sample.sampledAt)} · 收到于 {stamp(sample.receivedAt)} · 代次 {sample.generation}</div></> : warning}
    <div>即使读数与目标一致，也需结合现场证据判断。</div>
  </div>
}

type Viewer = Target & { readValues: boolean }
function RecordRow({ client, item, rights, readValues, value: v, reload }: Viewer & { value: DeviceAction; reload: () => void }) {
  const pending = v.state === 'unknown' && !v.finding
  const fields = item.node.version === v.preview.intent.capability ? item.actions.find(a => a.key === v.preview.intent.action)?.inputs : undefined
  return <article aria-label={v.id} id={'operation-' + v.id} data-list-row={v.id} tabIndex={-1} className={s.stack}>
    <div className={s.actions}><strong>{actionName(v.preview.intent.action)}</strong><span>操作号 <CopyableID value={v.id} label="复制操作号" /></span></div>
    <div className={s.wrap}>目标 · {v.preview.nodeName} · {describeInputs(v.preview.intent.inputsJson, fields)}</div>
    <Timeline item={v} />
    <div><PageLink to="audit" params={{ cause: v.id }} label="查看相关审计" /></div>
    {pending && readValues && v.preview.confirm && <ReadingEvidence client={client} item={v} />}
    {pending && (rights.includes('actions.reconcile') ? <Reconcile client={client} item={v} saved={reload} /> :
      <Alert type="info" title="当前账号不能登记结论，请将原操作号交给有设备动作核对权限的成员。" />)}
  </article>
}

function Original(props: Viewer & { operation: string; batch: string | null }) {
  const { data, error, reload } = useQuery(props.client, 'actionGet', { id: props.operation })
  useListPosition(useNavigation().memory, !!data || !!error, { keyword: props.operation })
  const sameOrigin = props.batch === null ? data?.source === 'manual'
    : !!props.batch && data?.source === 'group' && data.parent === props.batch
  return <Panel title="原操作核对" extra={<Button onClick={reload}>查询进度</Button>}>
    {error || data && (data.preview.intent.nodeId !== props.item.node.id || !sameOrigin || data.id !== props.operation)
      ? <Alert type="warning" title="原操作不可用、与当前节点不符或已无权查看" />
      : !data ? <LoadState state="loading" /> : <RecordRow {...props} value={data} reload={reload} />}
  </Panel>
}

function ConsoleView(props: Viewer) {
  const { client, item, rights } = props
  const { memory } = useNavigation()
  const [before, jump] = useState(memory.filters?.kind === item.node.id ? memory.filters.offset ?? 0 : 0)
  const [selected, select] = useState('')
  const [accepted, show] = useState('')
  const history = useQuery(client, 'actionList', { nodeId: item.node.id, before })
  useListPosition(memory, !!history.data || !!history.error, { keyword: '', kind: item.node.id, offset: before })
  const latest = useQuery(client, 'actionList', { nodeId: item.node.id, before: 0 }, before > 0)
  const pending = (before ? latest : history).data?.items.find(v => v.state === 'unknown' && !v.finding)
  function refresh() { jump(0); count(0); history.reload() }
  const actions = item.actions.filter(v => v.risk !== 'high' || rights.includes('actions.high'))
  const spec = actions.find(v => v.key === selected) ?? actions[0]
  const outstanding = !before && !history.data?.items.some(v => v.state === 'unknown' && !v.finding) && history.data?.items.some(v =>
    ['queued', 'sent', 'received'].includes(v.state) || v.state === 'succeeded' && v.confirmation === 'pending')
  // Poll status only. A stale or missing response never submits a command.
  const [polls, count] = useState(0)
  useEffect(() => {
    if (!outstanding || polls >= 12) return
    const id = window.setTimeout(() => { count(n => n + 1); history.reload() }, 5000)
    return () => window.clearTimeout(id)
  }, [outstanding, polls, history.data])
  function saved(v: DeviceAction) {
    jump(0); show(v.id); count(0); history.reload()
  }
  return <>
    {pending && <Alert showIcon type="warning" title="此设备有待核对的原操作"
      description={<CopyableID value={pending.id} label="复制待核对操作号" />}
      action={<Button onClick={() => {
        if (before) { refresh(); return }
        const record = document.getElementById('operation-' + pending.id)
        record?.focus()
        record?.scrollIntoView({ block: 'start' })
      }}>{before ? '返回最新记录' : '查看核对证据'}</Button>} />}
    {rights.includes('actions.run') && spec && <Panel title="单设备下发" extra={<Status tone={item.online ? 'success' : 'warning'}>
      {item.online ? '在线' : '离线'} · 代次 {item.generation}</Status>}>
      <div className={s.stack}>
        <label className={s.field}>动作能力<Select aria-label="动作能力" value={spec.key} onChange={select}
          options={actions.map(v => ({ value: v.key, label: actionName(v.key) + (v.risk === 'high' ? ' · 高风险' : ' · 普通') +
            (v.access === 'licensed' ? ' · 需许可' : '') }))} /></label>
        <Form key={spec.key} client={client} item={item} rights={rights} spec={spec} saved={saved} blocked={!!pending} refresh={refresh} />
      </div>
    </Panel>}
    {accepted && <Alert showIcon type="info" title="已受理，请跟踪执行结果" description={<span className={s.code}>{accepted}</span>} />}
    <Panel title="操作记录" extra={<Button onClick={() => { count(0); history.reload() }}>查询进度</Button>}>
      {history.error ? <ErrorLine error={history.error} retry={history.reload} /> :
        !history.data ? <LoadState state="loading" /> : <div className={s.stack}>
          {!history.data.items.length && <LoadState state="empty" />}
          {history.data.items.map(v => <RecordRow key={v.id} {...props} value={v} reload={history.reload} />)}
          <Pager before={before} next={history.data.next} jump={jump} />
        </div>}
    </Panel>
  </>
}

export default function Actions({ client }: Context) {
  const caps = useRead(client, 'capabilities')
  const list = useRead(client, 'actionNodes')
  const { node: id, selectNode, params } = useNavigation()
  const operation = params.get('operation')
  const error = list.error || caps.error
  const item = list.data?.find(v => v.node.id === id)
  const canObserve = item && caps.data?.objects.some(v => v.id === id && (v.module === 'telemetry' || v.module === 'notices'))
  const readValues = !!caps.data?.objects.some(v => v.id === id && v.module === 'telemetry' && v.actions.includes('telemetry.read'))
  const rights = caps.data?.objects.find(v => v.module === 'actions' && v.id === item?.node.id)?.actions
  const reload = () => void Promise.all([caps.reload(), list.reload()])
  if (operation !== null) return <div className={s.stack}>
    <PageHeader title="设备动作" description="核对任务指向的单条操作。" />
    {error ? <ErrorLine error={error} retry={reload} /> : !list.data || !caps.data ? <LoadState state="loading" /> :
      !item || !rights || !operation || operation.length > 128 ? <Alert type="warning" title="原节点或操作不可用，请返回任务列表刷新" /> :
        <Original operation={operation} batch={params.get('batch')} readValues={readValues} client={client} item={item} rights={rights} />}
  </div>
  return <div className={s.stack}>
    <PageHeader title="设备动作" description={item ? undefined : '预检固定版本的单台动作，按操作号跟踪送达、回执与状态确认。'}
      actions={<Button icon={<ReloadOutlined />} onClick={reload}>刷新连接状态</Button>} />
    {error ? <ErrorLine error={error} retry={reload} /> : !caps.data || !list.data ? <LoadState state="loading" /> :
      !list.data.length && !id ? <LoadState state="empty" /> : <>
        <Panel>
          <div className={s.stack}>
            <label className={s.field}>控制节点<Select aria-label="控制节点" showSearch={{ optionFilterProp: 'label' }}
              value={item?.node.id} placeholder="请选择要控制的节点" onChange={selectNode}
              options={list.data.map(v => ({ value: v.node.id,
                label: v.node.name + ' · v' + v.node.version + ' · ' + v.node.id }))} /></label>
            {id && (!item || !rights) && <Alert type="warning" showIcon title="原节点不可用或无操作记录查看权限，请重新选择" />}
            {item && caps.data?.objects.some(o => o.id === id && o.module === 'nodes' && o.actions.includes('nodes.read')) &&
              <NodeLink to="nodes" node={id} label="节点详情" />}
            {canObserve && <div className={s.actions}><NodeLink to="telemetry" node={id} label="查看此设备的状态" /></div>}
          </div>
        </Panel>
        {item && rights && <ConsoleView readValues={readValues} key={item.node.id + ':' + item.node.revision} client={client} item={item} rights={rights} />}
      </>}
  </div>
}
