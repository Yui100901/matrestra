import { useState } from 'react'
import { Alert, Button, Checkbox, InputNumber, Select } from 'antd'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'
import type { Account, ActionNode, ActionSpec, Batch, FrozenGroup, NodeGroup } from '../../api/generated'
import type { Client } from '../../api/client'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { requestLeave, useDraft } from '../../patterns/useDraft'
import Sensitive from '../../patterns/Sensitive'
import { Review } from '../../patterns/Review'
import { GroupMembers } from '../inventory/GroupChange'
import { LoadState, Panel } from '../../ui'
import { ErrorLine, time } from '../telemetry/common'
import Inputs, { encode, inputError, type Values } from '../../patterns/Inputs'
import Preflight from '../../patterns/Preflight'
import { actionName } from '../../patterns/deviceFields'
import Results from './Results'
import GatewaySettings from '../actions/GatewaySettings'
import s from '../../patterns/Fields.module.css'

type Editor = { client: Client; saved: (v: Batch) => void }

export function CheckBatch({ client, batch, saved, close }: Editor & { batch: Batch; close: () => void }) {
  const [partial, consent] = useState(false)
  const [checking, review] = useState(false)
  const exclude = batch.items.filter(v => v.state === 'skipped').map(v => v.nodeId)
  const choice = { previewId: batch.summary.id, exclude }
  const high = batch.items.some(v => v.state !== 'skipped' && v.risk !== 'normal')
  const blocked = !batch.summary.waves || exclude.length > 0 && !partial
  const message = exclude.length ? '仅下发通过预检的 ' + batch.summary.counts.waiting + ' 台。确认排除 ' + exclude.length + ' 台。'
    : '将按预检清单逐批下发，已发送的动作无法撤回。'
  if (checking) return <Sensitive client={client} title="复核群组控制" danger={message}
    {...(high ? { verify: proof => client.call('batchReview', { choice, proof }) } :
      { acknowledge: () => client.call('batchReview', { choice }) })}
    submit={async token => saved(await client.call('batchApply', { choice, token }))} close={() => review(false)}>
    {high && <strong>本次包含高风险设备动作，请核对冻结版本、实际目标和输入。</strong>}
    <Results item={batch} />
  </Sensitive>
  return <Panel title={batch.summary.retryOf ? '失败重试预检' : '群控预检'}>
    <div className={s.stack}>
      <Results item={batch} />
      {!batch.summary.waves ? <Alert type="warning" title="没有通过预检的设备，无法下发。" /> :
        exclude.length > 0 && <Checkbox checked={partial} onChange={e => consent(e.target.checked)}>
          我已核对并同意排除以下 {exclude.length} 台设备
          <span className={s.code}> {exclude.join('、')}</span>
        </Checkbox>}
      <div className={s.actions}>
        <Button onClick={close}>取消预检</Button>
        <Button type="primary" disabled={blocked} onClick={() => review(true)}>复核并下发</Button>
      </div>
    </div>
  </Panel>
}

type Plan = { nodes: ActionNode[]; snapshot: FrozenGroup; preview: (v: Batch) => void }
function Form({ client, nodes, spec, snapshot, preview }: Plan & { client: Client; spec: ActionSpec }) {
  const [values, change] = useState<Values>({})
  const [size, setSize] = useState(5)
  const [seconds, timeout] = useState(30)
  const [failures, threshold] = useState(1)
  const [pause, step] = useState(false)
  const [routes, route] = useState<Record<string, string>>({})
  const { busy, run, error } = useAction()
  const inputsJson = encode(spec.inputs, values)
  const gateways = nodes.map(v => ({ ...v, routes: v.routes.filter(r => r.actions.includes(spec.key)) })).filter(v => v.routes.length)
  const disabled = seconds < 1 || seconds > 3600 ? '单台超时应在 1 至 3600 秒之间' :
    size < 1 || size > 500 ? '每批台数应在 1 至 500 之间' :
      failures < 1 || failures > 500 ? '累计失败上限应在 1 至 500 之间' : inputError(spec.inputs, values)
  const highRisk = nodes.some(n => n.actions.some(a => a.key === spec.key && a.risk === 'high'))
  useDraft(Object.keys(values).length > 0 || size !== 5 || seconds !== 30 || failures !== 1 || pause || Object.values(routes).some(Boolean))
  function inspect() {
    if (!inputsJson) return
    void run(async () => preview(await client.call('batchPreview', {
      snapshotId: snapshot.id, action: spec.key, inputsJson, timeoutSeconds: seconds, batchSize: size, failureLimit: failures,
      pauseBetween: pause, routes: Object.entries(routes).filter(([, id]) => id).map(([nodeId, endpointId]) => ({ nodeId, endpointId })),
    })))
  }
  function number(label: string, value: number, set: (v: number) => void, max = 500) {
    return <label className={s.field}>{label}<InputNumber aria-label={label} min={1} max={max}
      value={value} precision={0} onChange={v => set(v ?? 0)} /></label>
  }
  return <div className={s.stack}>
    <Inputs spec={spec.inputs} values={values} change={change} />
    <Preflight label="预检群组动作" busy={busy} preview={inspect} reason={disabled} risk={highRisk}
      target={snapshot.group.name + ' · ' + snapshot.group.members.length + ' 台 · ' + actionName(spec.key)}
      settings={'分批设置 · 每批 ' + size + ' 台 · 失败上限 ' + failures + ' 台 · 超时 ' + seconds + ' 秒' + (pause ? ' · 批间暂停' : '')}>
      <div className={s.fields}>
        {number('每批台数', size, setSize)}
        {number('累计失败上限', failures, threshold)}
        {number('单台超时秒数', seconds, timeout, 3600)}
      </div>
      <Checkbox checked={pause} onChange={e => step(e.target.checked)}>每批结束后暂停，手动继续</Checkbox>
      {!!gateways.length && <div className={s.fields}>{gateways.map(v => <label className={s.field} key={v.node.id}>{v.node.name} · 路由
        <Select aria-label={v.node.name + ' 路由'} value={routes[v.node.id] ?? ''}
          onChange={id => route({ ...routes, [v.node.id]: id })} options={[{ value: '', label: '终端拉取' },
            ...v.routes.map(r => ({ value: r.id, label: r.label + ' · ' + r.id }))]} /></label>)}</div>}
    </Preflight>
    <span className={s.muted}>默认要求全部通过。每台设备独立校验参数、授权、连接及许可。</span>
    {error && <Alert type="error" title={error} />}
  </div>
}

function ChooseAction(props: Plan & { client: Client }) {
  const [chosen, select] = useState('')
  const specs = new Map<string, ActionSpec>()
  for (const v of props.nodes) for (const spec of v.actions) specs.set(spec.key, spec)
  const current = specs.get(chosen) ?? specs.values().next().value
  if (!current) return <Alert type="info" title="组内没有可见动作，请检查成员能力与单控权限。" />
  return <>
    <label className={s.field}>群组动作<Select aria-label="群组动作" value={current.key} onChange={select}
      options={[...specs.keys()].map(value => ({ value, label: actionName(value) }))} /></label>
    <Form key={current.key} {...props} spec={current} />
  </>
}

function Snapshots({ client, group, nodes, preview, fresh }: Omit<Plan, 'snapshot'> & { client: Client; group: NodeGroup; fresh: boolean }) {
  const snapshots = useQuery(client, 'nodeSnapshots', { id: group.id })
  const [id, pick] = useState('')
  const [review, confirm] = useState(false)
  const { busy, error, run, clear } = useAction()
  const versions = new Map(group.members.map(m => [m.id, m.revision]))
  const mine = snapshots.data?.filter(v => v.mine && group.revision === v.group.revision &&
    v.group.members.length === versions.size && v.group.members.every(m => versions.get(m.id) === m.revision)) ?? []
  const current = id ? mine.find(v => v.id === id) : fresh ? undefined : mine[0]
  function freeze() {
    void run(async () => {
      const frozen = await client.call('nodeFreeze', group)
      confirm(false)
      pick(frozen.id)
      snapshots.reload()
    })
  }
  return <>
    <div className={s.actions}>
      <Button loading={busy} onClick={() => fresh ? confirm(true) : freeze()}>冻结当前成员</Button>
      {(snapshots.error || current?.highRisk?.length) ? <Button onClick={snapshots.reload}>刷新审批状态</Button> : null}
      <span>修订 {group.revision} · {group.members.length} 台</span>
    </div>
    {review && <Review open title="核对冻结成员" action="确认冻结" disabled={busy} error={error}
      close={() => { if (!busy) { clear(); confirm(false) } }} confirm={freeze}>
      <strong>{group.name} · 修订 {group.revision} · {group.members.length} 台</strong>
      <div>仅保存本次成员快照，不会发送命令。</div>
      <GroupMembers group={group} nodes={new Map(nodes.map(v => [v.node.id, v.node]))} />
    </Review>}
    {((error && !review) || snapshots.error) && <Alert type="error" title={error || snapshots.error} />}
    {!snapshots.error && !snapshots.data ? <LoadState state="loading" /> : mine.length > 0 && (!fresh || id) ?
      <label className={s.field}>我的冻结快照<Select aria-label="我的冻结快照" value={current?.id} onChange={pick}
        options={mine.map(v => ({ value: v.id, label: time(v.createdAt) + ' · ' + v.id }))} /></label> :
      <NextStep kind="required" message={fresh ? '已预选「' + group.name + '」。请确认成员后手动冻结，再预检并按要求审批。' :
        '先冻结成员和修订。冻结不发送任何命令。需调整设备时请先在节点分组中修改，再冻结新快照。'}
        action={<PageLink to="node-groups" label="前往节点分组" />} />}
    {current && (current.highRisk?.length && !current.approvedAt ?
      <Alert type="warning" title="组内存在高风险能力，请由另一位审批人在节点分组页复核快照，再刷新审批状态。" /> :
      <ChooseAction key={current.id} client={client} nodes={nodes.filter(n => group.members.some(m => m.id === n.node.id))}
        snapshot={current} preview={preview} />)}
  </>
}

export default function Composer({ client, saved, account }: Editor & { account: Account }) {
  const { params, replaceQuery } = useNavigation()
  const [id, select] = useState('')
  const [plan, preview] = useState<Batch>()
  const groups = useRead(client, 'nodeGroups')
  const devices = useRead(client, 'actionNodes')
  const options = groups.data?.filter(v => !v.retired && v.members.length)
  const preset = params.has('group') || params.has('revision')
  const valid = params.getAll('group').length === 1 && params.getAll('revision').length === 1
  // A stale handoff must never silently select a different group or revision.
  const group = preset ? options?.find(v => valid && v.id === params.get('group') &&
    String(v.revision) === params.get('revision')) : options?.find(v => v.id === id)
  function clearPreset() {
    replaceQuery(q => { q.delete('group'); q.delete('revision'); q.set('view', 'compose') })
  }
  const error = groups.error || devices.error
  const reload = () => void Promise.all([groups.reload(), devices.reload()])
  useDraft(!!plan)
  return <div className={s.stack}>
    <Panel title="选择设备组" extra={<div className={s.actions}>
      {!plan && <GatewaySettings client={client} account={account} changed={devices.reload} />}
      <Button onClick={() => requestLeave(reload)} disabled={!!plan}>更新成员</Button>
    </div>}>
      <div className={s.stack}>
        {error ? <ErrorLine error={error} retry={reload} /> : !groups.data || !devices.data ? <LoadState state="loading" /> :
          !options?.length ? account.scoped.includes('nodes.manage') ?
            <NextStep kind="required" message="先建组，再冻结成员、选择动作并预检。建组不会下发命令。"
              action={<>
                <PageLink to="nodes" params={{ from: 'batches' }} label="从节点清单多选建组" />
                <PageLink to="node-groups" params={{ create: '1', from: 'batches' }} label="前往节点分组新建分组" />
              </>} /> :
            <NextStep kind="readonly" message="请联系管理员创建含设备的分组，或申请对应节点的管理权限。群控需要冻结成员快照。" /> : <>
            {preset && !group && <Alert type="warning" title="指定分组已变化、不可用或链接不明确，请重新选择。" />}
            <label className={s.field}>目标设备组<Select aria-label="目标设备组" disabled={!!plan} value={group?.id} placeholder="请选择目标设备组"
              onChange={next => requestLeave(() => { clearPreset(); select(next) })} options={options.map(v => ({ value: v.id, label: v.name + ' · ' + v.id }))} /></label>
            {group && <div hidden={!!plan} inert={!!plan}>
              <div className={s.stack}>
                <Snapshots key={JSON.stringify([group.id, group.revision, group.members])} client={client} nodes={devices.data}
                  group={group} fresh={preset} preview={preview} />
              </div>
            </div>}
          </>}
      </div>
    </Panel>
    {plan && <CheckBatch batch={plan} client={client} saved={saved} close={() => preview(undefined)} />}
  </div>
}
