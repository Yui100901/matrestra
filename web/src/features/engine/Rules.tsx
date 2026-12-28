import { portName } from '../../api/productPorts'
import { encodeMappings, mappings } from './artifactBuilds'
import CopyableID from '../../patterns/CopyableID'
import { useContext, useEffect, useState } from 'react'
import { ProjectScope } from './ProjectScope'
import { Alert, Button, Checkbox, Input, InputNumber, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import { newRequestId } from '../../api/requestId'
import type { GraphNode, GraphRecord, GraphRule, GraphRules, GraphValue, RuleOutcome, ProjectUse, RuleImpact, RuleChange, RuleSpec, RuleTrial } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import Sensitive from '../../patterns/Sensitive'
import { PageLink } from '../../patterns/Navigation'
import { Review } from '../../patterns/Review'
import { acceptable, channels, requestKey } from './model'
import { Parameters, PinnedInputs } from './Ports'
import PresetRuleImport from './PresetRuleImport'
import s from '../../patterns/Fields.module.css'

const emptyProject = (): ProjectUse => ({
  projectId: '', environment: '', reference: '', purpose: '', target: '', targetRevision: 0, capability: 0, entry: '', field: '',
})
const blank = (): RuleSpec => ({
  graphId: '', version: 0, entry: '', source: '', inputs: [], project: emptyProject(), issuer: '', event: '',
  artifact: undefined, artifacts: undefined, maxAgeSeconds: 0, cron: '', zone: '', cooldownSeconds: 0, upstream: { id: '', version: 0 },
})
const reasons: Record<string, string> = {
  allowed: '试算通过，未产生运行', invalid: '入口、参数或规则配置无效', denied: '授权未通过', stale: '版本已变更', unavailable: '提供模块不可用',
  missing_output: '上游未产生指定的产物', started: '已启动', source: '来源不匹配', disabled: '已停用', age: '事件超出有效期', quality: '质量不合格、保留或回放',
  duplicate: '重复投递', revision: '规则修订不符', missed: '错过定时时刻', cooldown: '冷却中', resource: '资源或事件不匹配',
  key_conflict: '请求标识冲突', input: '输入校验失败', cycle: '调用循环或过深', parent: '父运行无效',
}
const actions: Record<string, string> = { enable: '启用规则', disable: '停用规则', publish: '保存并停用规则' }
const time = (v: number) => v ? new Date(v).toLocaleString() : '—'
const fields: [keyof ProjectUse, string][] = [
  ['projectId', '项目标识'], ['environment', '环境标识'], ['reference', '引用标识'], ['target', '资源标识'],
  ['targetRevision', '资源修订'], ['capability', '能力版本'], ['field', '订阅字段'],
]
const formText = (name: string, value: string, change: (v: string) => void) =>
  <label className={s.field}>{name}<Input aria-label={name} value={value} maxLength={128} onChange={e => change(e.target.value)} /></label>
const formNumber = (name: string, value: number, change: (v: number) => void, min = 1, max = 2147483647) =>
  <label className={s.field}>{name}<InputNumber aria-label={name} value={value} min={min} max={max} precision={0} onChange={v => change(v ?? min)} /></label>

type RulesProps = {
  manual?: () => void
  editing: (dirty: boolean) => void; client: Client; base: GraphRecord; entries: GraphNode[]; data: GraphRules; reload: () => Promise<void>
}
const triggerNames: Record<string, string> = {
  CRON: '计划运行', WEBHOOK: 'Git 推送与轮询', UPSTREAM: '按上游结果运行', FLOW_CALL: '由父图调用', API: '认证 API',
}
const upstreamResults = [
  { label: '仅成功', value: '' },
  { label: '失败、部分失败或超时', value: 'failed' },
  { label: '任意结束（含主动取消）', value: 'finished' },
]
const resultName = (value: string) => upstreamResults.find(v => v.value === value)?.label ?? '未识别的结果条件'
const schedules = [
  { label: '每小时整点', value: '0 * * * *' }, { label: '每日 02:00', value: '0 2 * * *' },
  { label: '工作日 09:00', value: '0 9 * * 1-5' }, { label: '每周一 09:00', value: '0 9 * * 1' },
]

export default function Rules({ client, base, entries, data, reload, editing, manual }: RulesProps) {
  const project = useContext(ProjectScope)
  const parents = project?.graphs.filter(g => g.id !== base.id && g.latest)
  const [selected, selectRule] = useState(() => new URLSearchParams(location.search).get('rule'))
  const [draft, edit] = useState<RuleChange>()
  useEffect(() => { editing(!!draft) }, [draft, editing])
  const [requestId, newSave] = useState(newRequestId)
  const [pending, review] = useState<{ plan: RuleChange; impact: RuleImpact }>()
  const plan = pending?.plan
  const [trial, result] = useState<RuleTrial>()
  const { run, busy, error, clear } = useAction()
  const v = draft?.spec
  const upstream = useQuery(client, 'graphVersion', v?.upstream ?? { id: '', version: 0 }, !!project &&
    v?.source === 'UPSTREAM' && !!parents?.some(g => g.id === v.upstream.id && g.latest === v.upstream.version))
  const publishedOutputs = upstream.data?.plan.draft.nodes.filter(n => n.type === 'engine.end').flatMap(n =>
    (n.outputs ?? []).filter(p => p.kind === 'artifact').map(p => ({ end: n.id, output: p.name,
      product: portName(n.inputs?.find(i => i.name === p.name)?.port) ?? portName(p.name),
      label: (n.label || n.id) + ' → ' + (p.label || p.name), value: n.id + '.' + p.name }))) ?? []
  const chosen = entries.find(n => n.id === v?.entry)
  const artifacts = (chosen?.parameters ?? []).filter(p => p.kind === 'artifact' && (!p.overrides?.length || p.overrides.includes('UPSTREAM')))
  const needsSuccess = chosen?.parameters?.some(p => p.kind === 'artifact') ?? false
  const mapped = v ? mappings(v) : []
  const unbound = artifacts.filter(p => !mapped.some(m => m.parameter === p.name) && !v?.inputs.some(i => i.name === p.name) && p.default == null)
  const canInvoke = base.actions.includes('engine.invoke') && base.actions.includes('engine.run')
  const [invoke, open] = useState('')
  const manage = base.actions.includes('engine.rules')
  const allowed = entries.flatMap(n => (n.sources ?? []).filter(source => source !== 'MANUAL').map(source => ({
    label: n.id + ' · ' + channels[source], value: n.id + '.' + source, entry: n.id, source,
  })))
  function start(rule?: GraphRule, preset?: string) {
    newSave(newRequestId)
    result(undefined); clear()
    const choice = allowed.find(o => o.source === preset)
    edit({ id: rule?.id ?? '', revision: rule?.revision ?? 0, action: 'publish',
      spec: { ...(rule?.spec ?? (choice ? defaults(choice) : blank())), inputs: rule?.spec.inputs ?? [], graphId: base.id, version: base.latest } })
  }
  function patch(value: Partial<RuleSpec>) {
    if (!draft) return
    const resetOutputs = value.upstream && (value.upstream.id !== draft.spec.upstream.id || value.upstream.version !== draft.spec.upstream.version)
    result(undefined); clear(); edit({ ...draft, spec: { ...draft.spec, ...value, ...(resetOutputs ? encodeMappings([]) : {}) } })
  }
  function defaults({ entry, source }: { entry: string; source: string }) {
    const next = { ...blank(), graphId: base.id, version: base.latest, entry, source }
    if (source === 'CRON') { next.zone = Intl.DateTimeFormat().resolvedOptions().timeZone; next.cron = '0 9 * * 1-5' }
    if (['APP', 'RESOURCE_EVENT', 'WEBHOOK'].includes(source)) next.maxAgeSeconds = 60
    if (source === 'RESOURCE_EVENT') { next.event = 'event'; next.project = { ...emptyProject(), entry, purpose: 'AUTOMATE' } }
    return next
  }
  function select(channel: string) {
    const picked = allowed.find(v => v.value === channel)
    if (picked) patch(defaults(picked))
  }
  const prior = data.rules.find(r => r.id === plan?.id)
  const effective = plan?.action === 'publish' ? plan.spec : prior?.spec
  const replaces = data.rules.some(r => r.enabled && r.id === draft?.id)
  function prepare(change: RuleChange) {
    void run(async () => {
      if (change.action === 'publish' && !replaces) {
        await client.call('graphRuleApply', { change, requestId: change.id ? undefined : requestId })
        edit(undefined)
        await reload()
      } else {
        const impact = await client.call('graphRulePreview', change)
        review({ plan: change, impact })
      }
    })
  }
  return <div className={s.stack}>
    <div className={s.actions}>
      <strong className={s.grow}>触发规则 · {data.rules.length}</strong>
      {manage && !!allowed.length && !draft && <Button disabled={busy} onClick={() => start()}>新建规则</Button>}
    </div>
    {project && !draft && <div className={s.note}>
      <div className={s.actions}>
        {manual && <Button onClick={manual}>手动运行</Button>}
        {manage && Object.entries(triggerNames).filter(([key]) => allowed.some(v => v.source === key)).map(([key, label]) =>
          <Button key={key} disabled={busy} onClick={() => start(undefined, key)}>{label}</Button>)}
      </div>
      {!!allowed.length && <span>只显示已发布入口允许的触发方式。要增加来源，请修改开始节点并重新发布。</span>}
    </div>}
    {project && !draft && manage && base.actions.includes('engine.run') && allowed.some(v => v.source === 'UPSTREAM') &&
      <PresetRuleImport client={client} project={project} base={base} reload={reload} />}
    {!allowed.length && <span className={s.muted}>当前版本没有开放自动化来源。请在画布的开始节点选择定时、上游完成或执行图调用等来源，保存并发布。</span>}
    {error && <Alert type="error" showIcon title={error} />}
    {draft && v && <div className={s.note} inert={busy}><div className={s.stack}>
      <label className={s.field}>入口与来源<Select aria-label="入口与来源" options={allowed}
        value={v.source ? v.entry + '.' + v.source : undefined} onChange={select} placeholder="选择已发布入口允许的来源" /></label>
      {v.source && <>
        {project && v.source === 'WEBHOOK' && project.renderHook(v, chosen, patch)}
        {project && v.source === 'API' && <span>启用后可在当前页发起调用，或通过认证接口 POST /api/v1/engine/invoke 调用已启用的规则。</span>}
        {project && v.source === 'CRON' && <div className={s.field}>计划预设
          <Select aria-label="计划预设" value={schedules.find(item => item.value === v.cron)?.value}
            options={schedules} placeholder="自定义表达式" onChange={cron => patch({ cron })} />
          <span>按所选时区触发。使用固定仓库提交会重复构建同一版本，跟踪最新代码请配置 Git 变更轮询。</span>
        </div>}
        {v.source === 'UPSTREAM' && <div className={s.field}>
          <label>上游运行结果<Select aria-label="上游运行结果" value={v.event} options={upstreamResults}
            disabled={needsSuccess} onChange={event => patch({ event })} /></label>
          <span className={s.muted}>{needsSuccess
            ? '该入口接收产物，仅在上游成功时运行。处理失败请另选不接收产物的入口。'
            : '待核对、强制停用或授权失效不会触发。处理失败时不会传递上游产物。'}</span>
        </div>}
        {project && v.source === 'FLOW_CALL' && <span>在父图中添加“调用子流”步骤。启用时请核对父图版本和运行账号，同一入口只启用一条匹配规则。</span>}
        <div className={s.fields}>
          {formNumber('冷却时间（秒）', v.cooldownSeconds, cooldownSeconds => patch({ cooldownSeconds }), 0, 604800)}
          {v.source === 'CRON' && <>
            {formText('五段定时表达式', v.cron, cron => patch({ cron }))}
            {formText('时区', v.zone, zone => patch({ zone }))}
          </>}
          {['FLOW_CALL', 'UPSTREAM'].includes(v.source) && <>
            {parents && <div className={s.field}>选择项目父图
              <Select aria-label="选择项目父图" showSearch={{ optionFilterProp: 'label' }} placeholder="按名称选择并固定最新发布版"
                value={parents.find(g => g.id === v.upstream.id && g.latest === v.upstream.version)?.id}
                options={parents.map(g => ({ value: g.id, label: g.name + ' · v' + g.latest }))}
                onChange={id => {
                  const parent = parents.find(g => g.id === id)
                  if (parent) patch({ upstream: { id, version: parent.latest } })
                }} />
              {parents.some(g => g.id === v.upstream.id && g.latest !== v.upstream.version) && <span role="alert">父图版本已变化。选择最新版本后请重新保存和启用规则。</span>}
            </div>}
            {formText('父图标识', v.upstream.id, id => patch({ upstream: { ...v.upstream, id } }))}
            {formNumber('父图版本', v.upstream.version, version => patch({ upstream: { ...v.upstream, version } }))}
          </>}
          {['APP', 'WEBHOOK', 'RESOURCE_EVENT'].includes(v.source) && <>
            {formText('提供方标识', v.issuer, issuer => patch({ issuer }))}
            {formNumber('有效期（秒）', v.maxAgeSeconds, maxAgeSeconds => patch({ maxAgeSeconds }), 1, 3600)}
          </>}
          {v.source === 'RESOURCE_EVENT' && <label className={s.field}>事件类型<Select aria-label="事件类型" value={v.event}
            options={[{ label: '资源事件', value: 'event' }, { label: '持续超限', value: 'sustained' }, { label: '恢复', value: 'recovery' }]} onChange={event => patch({ event })} /></label>}
        </div>
        <Checkbox checked={!!v.project.purpose} disabled={v.source === 'RESOURCE_EVENT'} onChange={e => patch({ project: e.target.checked ?
          { ...emptyProject(), purpose: 'AUTOMATE', entry: v.entry } : emptyProject() })}>绑定项目引用与自动化授权</Checkbox>
        {v.project.purpose && <div className={s.fields}>{fields.map(([key, label]) => {
          const change = (field: number | string) => patch({ project: { ...v.project, [key]: field } })
          const value = v.project[key]
          return <div key={key}>{typeof value === 'number' ? formNumber(label, value, change) : formText(label, value, change)}</div>
        })}</div>}
        {v.source === 'UPSTREAM' && !!artifacts.length && <div className={s.stack}>
          <strong>按结束节点输出传递产物</strong>
          <span>固定输入保持不变。任一输出缺失或与项目产物不匹配，整次触发停止。</span>
          {mapped.map((binding, index) => {
            const suffix = index ? ' ' + (index + 1) : ''
            const update = (fields: Partial<typeof binding>) => patch(encodeMappings(
              mapped.map((m, i) => i === index ? { ...m, ...fields } : m)))
            return <div key={binding.parameter} className={s.fields}>
              <div className={s.field}>接收上游产物<Select aria-label={'接收上游产物' + suffix} value={binding.parameter}
                options={[{ value: '', label: '不传递' }, ...artifacts.filter(p => p.name === binding.parameter || unbound.includes(p))
                  .map(p => ({ value: p.name, label: p.label || p.name }))]}
                onChange={parameter => parameter ? update({ parameter }) : patch(encodeMappings(mapped.filter(m => m !== binding)))} /></div>
              {project && <div className={s.field}>选择上游产物
                <Select aria-label={'选择上游产物' + suffix} options={publishedOutputs} value={publishedOutputs.find(o =>
                  o.end === binding.end && o.output === binding.output)?.value} placeholder="选择结束节点的命名产物"
                  onChange={value => {
                    const item = publishedOutputs.find(o => o.value === value)
                    if (item) update({ end: item.end, output: item.output })
                  }} />
              </div>}
              {formText('上游结束节点' + suffix, binding.end, end => update({ end }))}
              {formText('上游产物输出名' + suffix, binding.output, output => update({ output }))}
            </div>
          })}
          {!!unbound.length && <div className={s.field}>{mapped.length ? '再传一个产物' : '接收上游产物'}
            <Select aria-label={mapped.length ? '再传一个产物' : '接收上游产物'} value="" options={[
              { value: '', label: '不传递' }, ...unbound.map(p => ({ value: p.name, label: p.label || p.name }))]}
              onChange={parameter => {
                if (!parameter) return
                const product = artifacts.find(p => p.name === parameter)?.product?.name
                const option = product ? publishedOutputs.find(o => o.product === product) :
                  publishedOutputs.find(o => !mapped.some(m => m.end === o.end && m.output === o.output))
                patch(encodeMappings([...mapped, { parameter, end: option?.end ?? (project ? '' : 'end'), output: option?.output ?? (project ? '' : 'artifact') }]))
              }} />
          </div>}
          {upstream.error && <span role="alert">{upstream.error}</span>}
          {upstream.data && !publishedOutputs.length && <span>上游尚未声明产物输出。请在上游结束节点绑定构建产物后重新发布。</span>}
        </div>}
        {chosen && <PinnedInputs client={client} nodes={[chosen]} />}
        <Parameters ports={(chosen?.parameters ?? []).filter(p => !mapped.some(m => m.parameter === p.name))} source={v.source} inputs={v.inputs}
          renderResource={(p, value, change) => project?.renderResource(p, value, change, busy)} set={inputs => patch({ inputs })} />
        <span className={s.muted}>规则中填写的是固定输入。试算校验完整输入，不创建运行。保存后的规则处于停用状态，需单独启用。</span>
      </>}
      {trial && <Alert showIcon type={trial.allowed ? 'success' : 'warning'} title={(reasons[trial.reason] ?? trial.reason) + (trial.nextAt ? ' · 下次 ' + time(trial.nextAt) : '')} />}
      <div className={s.actions}>
        <Button disabled={!v.source || busy} onClick={() => void run(async () => result(await client.call('graphTrial', v)))}>无副作用试算</Button>
        <Button disabled={!v.source || busy} onClick={() => prepare(draft)}>{replaces ? '保存并停用' : '保存规则'}</Button>
        <Button onClick={() => { edit(undefined); clear() }}>取消编辑</Button>
      </div>
    </div></div>}
    {selected && <div className={s.actions}>
      <strong>{data.rules.some(v => v.id === selected) ? '周历中的规则' : '指定规则当前不可见'}</strong>
      <Button onClick={() => selectRule(null)}>显示全部规则</Button>
    </div>}
    {data.rules.filter(r => !selected || r.id === selected).map(r => <div key={r.id} className={s.stack}>
      <div className={s.row}>
      <div className={s.grow}>
        <strong>{r.spec.entry} · {channels[r.spec.source]} · v{r.spec.version}</strong>
        <Tag color={r.enabled && r.spec.version === base.latest ? 'green' : 'default'}>{r.spec.version !== base.latest ? '版本过期' : r.enabled ? '启用中' : '已停用'}</Tag>
        {r.spec.source === 'UPSTREAM' && <div>上游运行结果 · {resultName(r.spec.event)}</div>}
        {mappings(r.spec).map(b => <div key={b.parameter}>上游产物 {b.end}.{b.output} → {b.parameter}</div>)}
        <div>规则 <CopyableID value={r.id} label="复制规则编号" /> · 修订 {r.revision}</div>
        <div>最近触发 {time(r.lastAt)}{r.nextAt ? ' · 下次 ' + time(r.nextAt) : ''}</div>
      </div>
      {canInvoke && r.enabled && r.spec.source === 'API' && r.spec.version === base.latest && !draft &&
        <Button onClick={() => open(invoke === r.id ? '' : r.id)}>{invoke === r.id ? '收起调用' : '发起调用'}</Button>}
      {manage && !draft && <>
        <Button disabled={busy} onClick={() => start(r)}>编辑规则</Button>
        <Button disabled={busy || (!r.enabled && r.spec.version !== base.latest)} onClick={() => prepare({ id: r.id, revision: r.revision, action: r.enabled ? 'disable' : 'enable', spec: blank() })}>
          {r.enabled ? '停用规则' : '启用规则'}
        </Button>
      </>}
      </div>
      {project && !draft && manage && r.spec.source === 'WEBHOOK' && project.renderHook(r.spec, entries.find(n => n.id === r.spec.entry))}
      {invoke === r.id && canInvoke && !draft && r.enabled && r.spec.source === 'API' && r.spec.version === base.latest &&
        <Invoke key={r.revision} client={client} rule={r} entry={entries.find(n => n.id === r.spec.entry)} manage={manage} reload={reload} />}
    </div>)}
    <details><summary>触发历史与拒绝原因 · {data.history.length}</summary>
      {data.history.map((v, i) => <div key={i} className={s.row}>
        <div className={s.grow}>{time(v.at)} · {v.entry} · {channels[v.source]} · {reasons[v.reason] ?? v.reason}
          <div>触发人 <CopyableID value={v.actor} label="复制触发人编号" /> {v.ruleId && '· 修订 ' + v.revision}
            {v.runId && <> · 运行 <CopyableID value={v.runId} label="复制运行编号" /></>}
          </div>
        </div>
      </div>)}
    </details>
    {pending && plan && effective && <Sensitive client={client} title={actions[plan.action] ?? '复核规则'}
      danger={plan.action === 'enable' ? '启用后按当前成员授权接收真实投递。' : '旧修订和排队中的旧投递将失效。'}
      unchanged={async () => JSON.stringify(await client.call('graphRulePreview', plan)) === JSON.stringify(pending.impact)}
      {...(pending.impact.verification ? { verify: proof => client.call('graphRuleReview', { change: plan, proof }) } :
        { acknowledge: () => client.call('graphRuleReview', { change: plan }) })}
      submit={async token => { await client.call('graphRuleApply', { change: plan, token }); edit(undefined); await reload() }}
      close={() => review(undefined)}>
      <div>执行图 · {base.name} <CopyableID value={effective.graphId} label="复制执行图编号" /></div>
      <div>规则修订 {plan.revision} → {plan.revision + 1} <CopyableID value={plan.id} label="复制规则编号" /></div>
      {plan.action === 'publish' && prior && <div>将停用 {prior.spec.entry} · {channels[prior.spec.source]} · v{prior.spec.version}，新修订需另行启用。</div>}
      {plan.action === 'enable' && <div>启用人 <CopyableID value={pending.impact.member} label="复制启用人编号" /></div>}
      {pending.impact.verification && <div>自动投递可能调用其他执行图或触发外部操作，请核对授权范围。</div>}
      <strong>{effective.entry} · {channels[effective.source]} · v{effective.version}</strong>
      {mappings(effective).map(b => <div key={b.parameter} className={s.note}>上游产物 {b.end}.{b.output} → {b.parameter}</div>)}
      <div className={s.note}>{effective.cron} {effective.zone} {effective.issuer} {effective.source === 'UPSTREAM' ? resultName(effective.event) : effective.event} {effective.upstream.id && effective.upstream.id + ' v' + effective.upstream.version} · 冷却 {effective.cooldownSeconds} 秒
        {effective.project.reference && <div>资源引用　{effective.project.reference} · {effective.project.field}</div>}
        {effective.inputs?.map(v => <div key={v.name}>{v.name} = {JSON.stringify(v.value)}</div>)}
      </div>
    </Sensitive>}
  </div>
}

function Invoke({ client, rule, entry, manage, reload }: {
  client: Client; rule: GraphRule; entry?: GraphNode; manage: boolean; reload: () => Promise<void>
}) {
  const project = useContext(ProjectScope)
  const [key, reset] = useState(requestKey)
  const [inputs, set] = useState<GraphValue[]>([])
  const [review, confirm] = useState(false)
  const [outcome, show] = useState<RuleOutcome>()
  const { run, busy, error, clear } = useAction()
  const fixed = rule.spec.inputs ?? []
  const ports = (entry?.parameters ?? []).filter(p => !fixed.some(v => v.name === p.name))
  const validKey = /^[A-Za-z0-9_.:-]{1,128}$/.test(key)
  // Non-managers do not receive fixed input values. Validate supplied values
  // locally and let the server check the combined request.
  const valid = entry && validKey && acceptable(manage ? ports : ports.filter(p => inputs.some(v => v.name === p.name)), inputs, 'API')
  const accepted = outcome?.reason === 'started' || outcome?.reason === 'duplicate'
  const update = () => { clear(); show(undefined) }
  function call() {
    if (!valid) return
    confirm(false)
    void run(async () => {
      show(undefined)
      const result = await client.call('graphInvoke', { id: rule.id, revision: rule.revision, inputs, key })
      show(result)
      await reload()
    })
  }
  return <div className={s.note}><div className={s.stack}>
    <strong>调用 API 规则 · {rule.spec.entry} · 修订 {rule.revision}</strong>
    <label className={s.field}>幂等键<Input aria-label="幂等键" maxLength={128} value={key} disabled={busy}
      onChange={e => { update(); reset(e.target.value) }} /></label>
    <span>相同请求重试时保留幂等键。需要另一次运行时，请生成新键。仅限字母、数字、点、冒号、下划线和短横线。</span>
    <div><Button disabled={busy} onClick={() => { update(); reset(requestKey()) }}>生成新键</Button></div>
    {fixed.length > 0 && <span>规则已固定 {fixed.map(p => p.name).join('、')}，调用时不可覆盖。</span>}
    {!manage && <span>规则可能包含固定输入，最终以服务端校验为准。</span>}
    <Parameters ports={ports} inputs={inputs} source="API" renderResource={(p, value, change) => project?.renderResource(p, value, change, busy)}
      set={v => { if (!busy) { update(); set(v) } }} />
    {error && <Alert type="error" title={error} />}
    {outcome && <Alert type={accepted ? 'success' : 'warning'} showIcon
      title={outcome.reason === 'duplicate' ? '重复请求，已返回原运行' : outcome.reason === 'key_conflict' ? '幂等键对应的输入或版本不同，未启动' :
        reasons[outcome.reason] ?? outcome.reason}
      description={outcome.runId && <div className={s.stack}>
        <span className={s.code}>{outcome.runId}</span>
        <PageLink to="engine" label="查看本次运行" params={{ graph: rule.spec.graphId, run: outcome.runId }} />
      </div>} />}
    <div><Button type="primary" loading={busy} disabled={!valid} onClick={() => confirm(true)}>核对调用</Button></div>
    <Review open={review} title="确认调用 API 规则" action="确认调用" danger="将按当前账号权限启动真实运行，可能产生外部操作。"
      disabled={busy || !valid} close={() => confirm(false)} confirm={call}>
      <strong>{rule.spec.entry} · v{rule.spec.version} · 规则修订 {rule.revision}</strong>
      <span className={s.code}>幂等键 {key}</span>
      {inputs.map(v => <span key={v.name} className={s.code}>{v.name} = {JSON.stringify(v.value)}</span>)}
      {!inputs.length && <span>不追加参数，沿用规则固定值和入口默认值。</span>}
    </Review>
  </div></div>
}
