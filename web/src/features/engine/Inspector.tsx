import { useContext, useState } from 'react'
import { Alert, Button, Checkbox, Input, InputNumber, Select } from 'antd'
import type { GraphDraft, GraphNode, StepSpec } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { profilePin } from './products'
import { pin, ProjectScope, targetLabel } from './ProjectScope'
import { entryResource } from './resourceBinding'
import DockerArguments from './DockerArgumentFields'
import { Bindings, identifier, PinnedInputs, Ports } from './Ports'
import { channels, named, remove, replace, specFor, title } from './model'
import { duplicateNode } from './fragments'
import EnvironmentSources from './EnvironmentSources'
import { displayNode } from './environmentPlan'
import CallBinding from './CallBinding'
import s from '../../patterns/Fields.module.css'
import c from './Editor.module.css'

export default function Inspector({ context, draft, node: n, catalog, edit, choose, readOnly }: {
  context: Context
  draft: GraphDraft; node: GraphNode; catalog: StepSpec[]; edit: (next: GraphDraft) => void; choose: (id: string) => void; readOnly: boolean
}) {
  const [name, rename] = useState(n.id)
  const [to, target] = useState<string>()
  const [when, condition] = useState('')
  const project = useContext(ProjectScope)
  const resource = project && entryResource(draft, n)
  const targetDefault = resource?.key === 'target' && project?.targets.find(v => pin(v) === resource.port.default)
  const entries = draft.nodes.filter(v => v.type === 'engine.start')
  const entry = entries.length === 1 ? entries[0] : undefined
  const params = entry?.parameters ?? []
  const repo = params.find(p => p.kind === 'repository' && p.required)
  const spec = specFor(n, catalog)
  const outputs = spec?.outputs.filter(p => !profilePin(n) || p.kind !== 'artifact') ?? []
  const start = n.type === 'engine.start', end = n.type === 'engine.end'
  const branch = n.type === 'engine.branch', multi = n.type === 'engine.switch'
  const signal = n.type === 'logs.window' || n.type === 'telemetry.quality'
  const canRepeat = !signal && !start && !end && !branch && !multi && !['engine.join', 'engine.parallel'].includes(n.type)
  const change = (fields: Partial<GraphNode>) => edit(replace(draft, n.id, { ...n, ...fields }))
  const options = draft.nodes.filter(v => v.id !== n.id && v.type !== 'engine.start').map(v => ({ value: v.id, label: title(v, catalog) + ' · ' + v.id }))
  const destination = draft.nodes.find(v => v.id === to)
  const incoming = destination?.type === 'engine.end' ? destination.outputs : destination && specFor(destination, catalog)?.inputs
  const outgoing = start ? n.parameters : outputs
  const products = project?.profiles.find(p => p.id + '@' + p.revision === profilePin(n))?.products
  const validId = identifier.test(name) && !draft.nodes.some(v => v.id === name)
  const canLink = to && options.some(o => o.value === to) && (!(branch || multi) || when) &&
    !draft.edges.some(e => e.from === n.id && e.to === to && (e.when ?? '') === when)
  const bindings = spec && !start && <Bindings client={context.client} n={n} nodes={signal ? [] : draft.nodes}
    catalog={catalog} ports={end ? n.outputs ?? [] : spec.inputs} update={inputs => change({ inputs })} />
  return <div className={c.inspector}>
    <strong>节点属性 · {title(n, catalog)}</strong><span className={s.code}>{n.type} · v{n.version} · {n.id}</span>
    {start && <PinnedInputs client={context.client} nodes={[n]} />}
    {!spec && <Alert type="warning" showIcon title="此步骤版本不可用"
      description="原配置已保留。请恢复提供模块和对应版本，或添加替代步骤、重新连接后再删除旧节点。" />}
    {(!spec || readOnly) && <pre className={c.code}>{displayNode(n)}</pre>}
    {!readOnly && <>
      {spec && <>
        <label className={s.field}>显示名<Input aria-label="节点显示名" maxLength={120} value={n.label} placeholder={spec.title} onChange={e => change({ label: e.target.value })} /></label>
        <label className={s.field}>节点标识<Input aria-label="节点标识" maxLength={64} value={name} onChange={e => rename(e.target.value)} /></label>
        {name !== n.id && <Button disabled={!validId} onClick={() => { change({ id: name }); choose(name) }}>同步更新标识与引用</Button>}
        {start && <>
          <label className={s.field}>允许的入口来源<Select aria-label="入口来源" mode="multiple" showSearch={{ optionFilterProp: 'label' }} options={named(channels).filter(v => !n.environment?.length || v.value === 'MANUAL')} value={n.sources ?? []}
            placeholder="空选即暂停" onChange={sources => change({ sources })} /></label>
          {!Array.isArray(n.sources) && <Button onClick={() => change({ sources: [] })}>明确暂停此入口</Button>}
          {project && <EnvironmentSources context={context} projectId={project.id} node={n} apply={environment => change({ environment: environment.length ? environment : undefined })} />}
          {project?.renderVariables(n.parameters ?? [], { bind: parameters => change({ parameters }) })}
          <Ports label="入口参数" ports={n.parameters ?? []} set={parameters => change({ parameters })} entry={context} />
        </>}
        {project && n.type === 'containers.dockerfile' && <DockerArguments client={context.client} project={project.id}
          value={n.buildArgs} change={buildArgs => change({ buildArgs: buildArgs.length ? buildArgs : undefined })} />}
        {end && <Ports label="命名输出" ports={n.outputs ?? []} set={outputs => change({ outputs })} />}
        {signal && <div className={s.note}>{n.type === 'logs.window'
          ? '从统一日志复制设备日志源及修订。仅匹配脱敏文本和公开事件码。none 只统计，self 发给运行人，collector 仅发给已同意接收通知的采集人。'
          : '固定设备节点和修订。使用 quality 接入多路选择，区分缺失、异常、过期和正常。不会返回原始属性值。'}</div>}
        {project && entry && n.type === 'delivery.shell' && !n.inputs?.some(i => i.name === 'repository' || i.name === 'workspace') &&
          (repo || params.length < 32 && !params.some(p => p.name === 'repository')) &&
          <Button onClick={() => {
            const port = repo ?? { name: 'repository', label: '仓库提交', kind: 'repository', required: true }
            const next = repo ? draft : replace(draft, entry.id, { ...entry, parameters: [...params, port] })
            edit(replace(next, n.id, { ...n, inputs: [...(n.inputs ?? []), { name: 'repository', from: entry.id, port: port.name }] }))
          }}>绑定运行时仓库提交</Button>}
        {project && resource && (resource.key === 'target' ? project.addService : project.addRepository) && <div className={s.note}>
          <div>入口默认值 · {resource.entry}.{resource.port.name}</div>
          <div className={s.code}>{targetDefault ? targetLabel(targetDefault, project) : resource.port.default || '未设置'}</div>
          {resource.consumers > 1 && <div>修改将影响共用参数的 {resource.consumers} 个节点。</div>}
          {resource.key === 'target' ? <Button size="small" onClick={() => project.addService?.(v => edit(resource.apply(pin(v))))}>添加项目服务并设为默认</Button>
            : <Button size="small" onClick={() => project.addRepository?.(value => edit(resource.apply(value)))}>添加项目仓库并设置默认提交</Button>}
        </div>}
        {project && n.type === 'engine.call'
          ? <CallBinding client={context.client} project={project} inputs={n.inputs ?? []} update={inputs => change({ inputs })}>{bindings}</CallBinding>
          : bindings}
        {canRepeat && <>
          {n.type === 'delivery.shell' && n.version === 1 && <>
            <Checkbox checked={!!n.retryExit75} disabled={!n.retryExit75 && (!!n.continue || (n.repeat ?? 1) > 1)}
              onChange={e => change({ retryExit75: e.target.checked })}>退出码 75 时重试</Checkbox>
            <div className={s.muted}>固定绑定允许安全重试的构建配置，不传凭据。仅执行一次且失败即停止时可选。依次等待 1、2、4 秒，超时或结果未知时停步。</div>
          </>}
          <label className={s.field}>执行次数<InputNumber disabled={!!n.retryExit75} aria-label="执行次数" value={n.repeat || 1} precision={0} min={1} max={100}
            onChange={v => change({ repeat: v ?? 1 })} /></label>
          <Checkbox disabled={!!n.retryExit75} checked={!!n.continue} onChange={e => change({ continue: e.target.checked })}>失败后继续</Checkbox>
        </>}
        {!!outputs.length && <div className={s.note}>输出　{outputs.map(p => p.name + ' (' + p.kind + ')').join('、')}</div>}
        {!!spec.permissions.length && <div className={s.code}>需要　{spec.permissions.join('、')}</div>}
      </>}
      {!end && <>
        <strong>出线</strong>
        {draft.edges.map((e, i) => e.from === n.id && <div key={i} className={s.row}>
          <span className={s.grow}>{e.when || '默认'} → {e.to}</span>
          <Button size="small" onClick={() => edit({ ...draft, edges: draft.edges.filter((_, j) => i !== j) })}>断开</Button>
        </div>)}
        <Select aria-label="连接目标" placeholder="选择后续节点" options={options} value={to} onChange={target} />
        {destination && <div className={s.note}>
          <div>可用输出 · {[...(outgoing ?? []).map(p => p.name + ' (' + p.kind + ')'), ...(products ?? []).map(p => p.name + ' (artifact)')].join('、') || '无'}</div>
          <div>目标输入 · {incoming?.map(p => p.name + ' (' + p.kind + ')' + (p.required ? ' 必填' : '')).join('、') || '无'}</div>
          <span>连线决定先后顺序。数据请在目标节点选择相同类型的上游输出。</span>
        </div>}
        {multi ? <Input aria-label="分支值" value={when} onChange={e => condition(e.target.value)} placeholder="分支值或 default" /> :
          <Select aria-label="连线条件" placeholder="选择条件" value={branch && !when ? undefined : when} onChange={condition}
            options={branch ? [{ value: 'true', label: '成立' }, { value: 'false', label: '不成立' }] :
              [{ value: '', label: '正常' }, { value: 'partial', label: '部分完成' }]} />}
        <Button disabled={!canLink} onClick={() => {
          if (to) edit({ ...draft, edges: [...draft.edges, { from: n.id, to, when: when || undefined }] })
          target(undefined); condition('')
        }}>添加连线</Button>
      </>}
      <Button disabled={draft.nodes.length >= 256} onClick={() => {
        const copy = duplicateNode(draft, n)
        edit(copy.draft); choose(copy.id)
      }}>复制节点</Button>
      <Button danger onClick={() => { edit(remove(draft, n.id)); choose('') }}>删除节点及其连线</Button>
    </>}
  </div>
}
