import { ProjectLink } from './ProjectLink'
import NextStep from '../../patterns/NextStep'
import { DeliveryCheck, DeliveryLink, ServerSetup, useDeliveryScope } from './Prerequisites'
import { useEffect, useState } from 'react'
import { Alert, Button, Checkbox, Input, Select, Tag } from 'antd'
import type { Artifact, DeployConfig, DeployPlan, DeployTarget, DeploymentPage, Project, ProjectDetail, ProjectService, TargetImpact, TargetPage } from '../../api/generated'
import { Client, reason } from '../../api/client'
import { LoadState, Panel } from '../../ui'
import Sensitive from '../../patterns/Sensitive'
import { requestLeave, useDraft } from '../../patterns/useDraft'
import { useAction } from '../../patterns/useAction'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { newRequestId } from '../../api/requestId'
import DeploymentDetail, { Reconcile, validDeploymentId } from './DeploymentDetail'
import { machines, version } from './machines'
import { ArtifactPicker, PlanFacts, Progress, stageName } from './Plans'
import { VariableContext } from './VariableContext'
import s from '../../patterns/Fields.module.css'

type TargetProps = { client: Client, detail: ProjectDetail, data: TargetPage, reload: () => void, service?: ProjectService, cancel?: () => void, afterBind?: (id:string)=>void }

function TargetFacts({ target: v, title }: { target: DeployTarget, title: string }) {
  return <div className={s.note}>
    <strong>{title} · {v.name}</strong> · {stageName(v.stage)} · {v.probe ? '健康检查' : '完整性核验'}
    <div className={s.code}>节点 {v.machine.target} · 主机 {v.fingerprint}</div>
    <div className={s.code}>服务 {v.service} · 目录 {v.path} · 策略 {v.policyRevision} · 凭据 v{v.credentialVersion}</div>
  </div>
}

export function Targets({ client, detail, data, reload, service, cancel, afterBind }: TargetProps) {
  const [configureLogs, setConfigureLogs] = useState(false)
  const options = machines(detail)
  const first = options[0]
  const [draft, edit] = useState<DeployConfig | undefined>(() => service && first && data.canConfigure ?
    { projectId: detail.project.id, name: service.name, service: service.service, id: '', revision: 0, machine: first.use } : undefined)
  const [review, confirm] = useState<{ config: DeployConfig, impact: TargetImpact }>()
  const before = data.targets.find(v => v.id === review?.config.id)
  const { busy, run, error, clear } = useAction()
  const [requestId, renew] = useState(newRequestId)
  const save = async (config: DeployConfig, token?: string) => {
    const saved = await client.call('targetApply', { config, token, requestId: config.id ? undefined : requestId })
    if (configureLogs) afterBind?.(saved.id)
    edit(undefined)
    reload()
  }
  useDraft(!!draft)
  const selected = options.find(v => v.value === draft?.machine.reference)
  return <Panel title="部署目标" extra={!draft && data.canConfigure && first &&
    <Button onClick={() => {
      clear()
      renew(newRequestId())
      edit({ projectId: detail.project.id, name: '', service: '', id: '', revision: 0, machine: first.use })
    }}>新建部署目标</Button>}>
    {!draft && data.canConfigure && !first && <ServerSetup detail={detail} purpose="部署" />}
    {!draft && !data.targets.length && (!data.canConfigure || first) && <NextStep kind={data.canConfigure ? 'empty' : 'readonly'}
      message={data.canConfigure ? '请新建部署目标并核对目标主机的部署目录和环境策略。' : '请申请目标配置权限或联系管理员准备部署目标。'}
      action={<DeliveryCheck project={detail.project.id} check="deploy_hosts" />} />}
    {!draft && data.targets.map(v => <div key={v.id} className={s.row}>
      <div className={s.grow}>
        <Tag>{stageName(v.stage)}</Tag><strong>{v.name}</strong> · {v.probe ? '健康检查' : '完整性核验'}
        <div className={s.code}>{v.path} · {version(v)}</div>
        <div className={s.code}>主机 {v.fingerprint} · 策略 {v.policyRevision}</div>
      </div>
      {v.stage === 'test' && <ProjectLink project={detail.project.id} panel="chains" extra={{ targetId: v.id }} label="创建部署链" />}
      {data.canConfigure && <Button onClick={() => { clear(); edit({
        id: v.id, revision: v.revision, name: v.name, machine: v.machine, projectId: v.projectId, service: v.service,
      }) }}>编辑目标</Button>}
    </div>)}
    {draft && <div className={s.stack}>
      <div className={s.fields}>
        <label className={s.field}>目标名称<Input aria-label="目标名称" maxLength={100} value={draft.name} onChange={e => edit({ ...draft, name: e.target.value })} /></label>
        <div className={s.field}>环境与服务器<Select aria-label="部署服务器" value={selected?.value} options={options} onChange={id => {
          const option = options.find(v => v.value === id)
          if (option) edit({ ...draft, machine: option.use })
        }} /></div>
        <label className={s.field}>服务目录<Input aria-label="服务目录" maxLength={40} disabled={!!service} value={draft.service} placeholder="web_app" onChange={e => edit({ ...draft, service: e.target.value })} /></label>
      </div>
      {selected && <VariableContext client={client} machine={selected.use} deploy />}
      {import.meta.env.MODE === 'complete' && afterBind && !draft.id && <Checkbox checked={configureLogs} onChange={e=>setConfigureLogs(e.target.checked)}>
        保存后设置自动日志采集（Docker 容器名或 systemd 服务名）
      </Checkbox>}
      <div className={s.note}>保存只登记目标，不会连接服务器或切换版本。服务目录使用小写字母开头，可含数字与下划线。根路径、生产保护和健康检查由主机策略决定。</div>
      {error && <Alert type="error" title={error} />}
      <div className={s.actions}>
        <Button type="primary" loading={busy} disabled={!selected || !draft.name.trim() || !/^[a-z][a-z0-9_]{0,39}$/.test(draft.service)}
          onClick={() => selected && void run(async () => {
            const config = { ...draft, machine: selected.use }
            if (config.id) confirm({ config, impact: await client.call('targetPreview', config) })
            else await save(config)
          })}>{draft.id ? '预览目标变更' : '保存部署目标'}</Button>
        <Button disabled={busy} onClick={() => { edit(undefined); cancel?.() }}>取消</Button>
      </div>
    </div>}
    {review && before && <Sensitive client={client} title="确认部署目标变更" danger="旧计划无法转向新目标。未执行的计划与申请需重新预览，固定旧修订的执行图也需更新。"
      acknowledge={() => client.call('targetReview', { config: review.config })}
      unchanged={async () => JSON.stringify(await client.call('targetPreview', review.config)) === JSON.stringify(review.impact)}
      submit={token => save(review.config, token)} close={() => confirm(undefined)}>
      <strong>{detail.project.name} · 目标 {before.id} · 修订 {before.revision} → {before.revision + 1}</strong>
      <div>受影响的有效测试计划 {review.impact.plans} 个、生产申请和预览 {review.impact.releases} 个。</div>
      <TargetFacts target={before} title="变更前" />
      <TargetFacts target={review.impact.target} title="变更后" />
      <span className={s.code}>SSH 账号 {review.impact.user}</span>
    </Sensitive>}
  </Panel>
}

export default function Deployments({ client, project }: { client: Client, project: Project }) {
  const { params, replaceQuery } = useNavigation()
  const opened = !params.has('deployment') ? null :
    params.getAll('deployment').length === 1 && params.get('project') === project.id ? params.get('deployment') : ''
  const [number, editNumber] = useState('')
  const [invalid, warn] = useState(false)
  const [page, set] = useState<{ detail: ProjectDetail, targets: TargetPage, history: DeploymentPage }>()
  const [offset, move] = useState(0)
  const [revision, refresh] = useState(0)
  const [error, fail] = useState('')
  const [artifact, choose] = useState<Artifact>()
  const [targetId, target] = useState<string>()
  const suggested = params.get('project') === project.id ? params.get('targetId') : null
  const [plan, preview] = useState<DeployPlan>()
  const { run, busy, error: actionError } = useAction()
  const inspecting = invalid || opened !== null
  useDraft(!!artifact || !!targetId)
  const projectId = project.id
  const scope = useDeliveryScope(projectId)
  const address = (deployment: string) => ({ ...scope, panel: 'deploy', deployment })
  function lookup() {
    choose(undefined)
    target(undefined)
    const id = number.trim()
    if (!validDeploymentId(id)) { warn(true); return }
    // A first visit may have chosen the first authorized project without a URL parameter.
    // Bind this lookup explicitly to the displayed project, as a history row link does.
    replaceQuery(query => {
      const embedded = location.pathname === '/console/projects' && query.get('tab') === 'delivery'
      const from = query.get('from')
      for (const key of [...query.keys()]) query.delete(key)
      if (embedded) {
        query.set('tab', 'delivery')
        if (from === 'delivery' || from === 'scenes') query.set('from', from)
      }
      for (const [key, value] of Object.entries(address(id))) query.set(key, value)
    })
  }
  const reload = () => { refresh(v => v + 1); move(0) }
  useEffect(() => {
    // Resolve a bookmark in isolation. Even a valid target from the same
    // project could expose a fingerprint behind a rejected detail dialog.
    if (inspecting) { set(undefined); fail(''); return }
    let active = true
    const ref = { id: projectId }
    void Promise.all([client.call('projectDetail', ref), client.call('deployTargets', ref), client.call('deployHistory', { projectId, offset })])
      .then(([detail, targets, history]) => {
        if (active) { set({ detail, targets, history }); fail('') }
      }, err => { if (active) { set(undefined); fail(reason(err)) } })
    return () => { active = false }
  }, [client, projectId, offset, revision, inspecting])
  const { detail, targets, history } = page ?? {}
  const test = targets?.targets.filter(v => v.stage === 'test') ?? []
  const dst = test.find(v => v.id === (targetId ?? suggested))
  const toRef = (p: DeployPlan) => ({ projectId, id: p.id })
  if (inspecting) return <DeploymentDetail client={client} target={{ projectId, id: opened ?? '' }} close={() => {
    warn(false)
    replaceQuery(query => {
      query.delete('deployment')
      query.set('panel', 'deploy')
    })
  }} />
  return <div className={s.stack}>
    {detail && targets && <Targets client={client} detail={detail} data={targets} reload={reload} />}
    {targets?.canDeploy && <Panel title="部署历史版本">
      <div className={s.stack}>
        <ArtifactPicker client={client} projectId={projectId} selected={artifact} choose={choose} />
        <div className={s.field}>测试目标<Select aria-label="选择测试目标" value={dst?.id} placeholder="选择已登记的测试目标"
          options={test.map(v => ({ label: v.name + ' · ' + v.path, value: v.id }))} onChange={target} /></div>
        <span className={s.muted}>仅发送一个已核验的原件。不重新检出或构建。生产目标需独立申请。</span>
        {(!dst || !artifact) && <NextStep kind="required" message={[
          !artifact && '请选择已核验的构建产物。', !test.length ? '当前没有可见测试目标，请先登记测试环境的部署目标。' : !dst && '请选择测试目标。',
        ].filter(Boolean).join('')} action={!artifact && <DeliveryLink project={projectId} panel="artifacts" />} />}
        {actionError && <Alert type="error" title={actionError} />}
        <Button type="primary" disabled={busy || !dst || !artifact} onClick={() => dst && artifact && void run(async () => {
          await client.call('projectCheck', dst.machine)
          preview(await client.call('deployPreview', { projectId, targetId: dst.id, revision: dst.revision, artifactId: artifact.id }))
        })}>预览跨机计划</Button>
      </div>
    </Panel>}
    <Panel title="部署记录" extra={<Button onClick={reload}>刷新部署</Button>}>
      <form className={s.field} onSubmit={event => { event.preventDefault(); requestLeave(lookup) }}>
        <label htmlFor="deployment-number">按部署编号查询详情</label>
        <div className={s.actions}>
          <Input id="deployment-number" className={s.grow} autoComplete="off" allowClear placeholder="粘贴当前项目的部署编号"
            value={number} onChange={event => editNumber(event.target.value)} />
          <Button htmlType="submit" disabled={!number.trim()}>查询详情</Button>
        </div>
      </form>
      {!history && (error ? <Alert type="error" title={error} /> : <LoadState state="loading" />)}
      {history && !history.items.length && <span className={s.muted}>暂无部署记录</span>}
      {history?.items.map(v => <div key={v.id} className={s.row}>
        <Progress item={v} />
        <PageLink to="delivery" params={address(v.id)} label="查看详情" />
        {targets?.canReconcile && ['running', 'review'].includes(v.status) && <Reconcile client={client} item={v} reload={reload} />}
      </div>)}
      {history && (!!offset || history.more) && <div className={s.actions}>
        <Button disabled={!offset} onClick={() => move(offset - 50)}>上一页</Button>
        <Button disabled={!history.more} onClick={() => move(offset + 50)}>下一页</Button>
      </div>}
    </Panel>
    {plan && <Sensitive client={client} title="确认跨机部署" danger="将传输原件并切换这台测试机的生效版本。健康检查失败不会自动恢复。回执不明时请先核对目标。"
      acknowledge={() => client.call('deployReview', { ref: toRef(plan) })}
      submit={async token => { await client.call('deployApply', { ref: toRef(plan), token }); choose(undefined); target(undefined); reload() }} close={() => preview(undefined)}>
      <PlanFacts plan={plan} /><span>有效期至 {new Date(plan.expiresAt).toLocaleString()}</span>
    </Sensitive>}
  </div>
}
