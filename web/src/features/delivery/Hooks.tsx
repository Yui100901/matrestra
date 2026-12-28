import NextStep from '../../patterns/NextStep'
import { DeliveryLink } from './Prerequisites'
import { ProjectLink } from './ProjectLink'
import GitCredential from './GitCredential'
import TriggerSelection, { invalidPattern, triggerSelection } from './TriggerSelection'
import { useQuery } from '../../patterns/useQuery'
import { useEffect, useState } from 'react'
import { Alert, Button, Input, InputNumber, Select, Tag } from 'antd'
import type { GraphRule, Project, Proof, RepoHookCommand, RepoHookImpact, RepoHooks, RepoTrigger } from '../../api/generated'
import { Client } from '../../api/client'
import { LoadState, Panel } from '../../ui'
import { useAction } from '../../patterns/useAction'
import CopyableID from '../../patterns/CopyableID'
import { useDraft } from '../../patterns/useDraft'
import { useRead } from '../../patterns/useRead'
import Sensitive from '../../patterns/Sensitive'
import { checkoutFailure } from './Capacity'
import s from '../../patterns/Fields.module.css'

const states: Record<string, string> = {
  accepted: '受理成功', ignored: '分支不匹配或已删除', queued: '已入队', failed: '运行失败', success: '运行成功',
  inactive: '资格或修订变化', paused: '已暂停', signature: '签名不符', event: '事件不支持', payload: '正文格式错误',
  repository: '仓库不匹配', queue: '入队失败', checkout: '检出失败', conflict: '投递冲突', restricted: '运行不可见',
  unchanged: '提交无变化', baseline: '已记录基线', age: '事件过期', cooldown: '处于冷却期', running: '运行中',
}
const blank = (projectId: string, alias: string): RepoTrigger => ({
  projectId, id: '', revision: 0, rule: { id: '', revision: 0 }, alias, enabled: false, input: '', credentialId: '', version: 1, method: 'hook', seconds: 0,
})

export default function Hooks({ client, project }: { client: Client, project: Project }) {
  const [data, set] = useState<RepoHooks>()
  const [needle, search] = useState('')
  const [canSelect, allowSelection] = useState(false)
  const [aliases, options] = useState<string[]>([])
  const [draft, edit] = useState<RepoTrigger>()
  const [review, confirm] = useState<{ command: RepoHookCommand, impact: RepoHookImpact }>()
  const trigger = review?.command.trigger
  const poll = review?.command.action === 'poll'
  const enabling = trigger?.enabled && !poll
  useDraft(!!draft)
  const [rules, list] = useState<GraphRule[]>([])
  const [notice, report] = useState('')
  const { busy, run, error, clear } = useAction()
  const graphs = useRead(client, 'graphList', !!draft)
  const rule = rules.find(r => r.id === draft?.rule.id)
  const version = useQuery(client, 'graphVersion', { id: rule?.spec.graphId ?? '', version: rule?.spec.version ?? 0 }, !!draft && !!rule)
  const inputs = version.data?.plan.draft.nodes.find(n => n.id === rule?.spec.entry)?.parameters?.filter(p =>
    p.kind === 'repository' && (!p.overrides?.length || p.overrides.includes('WEBHOOK')) && !rule?.spec.inputs?.some(v => v.name === p.name)) ?? []
  async function reload(delivery = needle) {
    const hooks = await client.call('repoHooks', { projectId: project.id, delivery })
    const page = await client.call('repositories', { id: project.id })
    allowSelection(page.canManage)
    options(page.set.items.filter(v => v.kind !== 'sha').map(v => v.alias))
    set(hooks)
  }
  useEffect(() => { void run(() => reload('')) }, [project.id, client])
  const prepare = (command: RepoHookCommand) => run(async () => {
    report('')
    confirm({ command, impact: await client.call('repoHookPreview', command) })
  })
  const save = async (value: RepoTrigger, token?: string) => {
    const updated = await client.call('repoHookApply', { trigger: value, token })
    edit(undefined)
    report(updated.enabled ? '变更入口已启用。' : '已保存停用配置，不会受理新投递或定时轮询。')
    await reload()
  }
  const issuer = 'git.' + project.id + '.' + (draft?.alias || '')
  function update(change: Partial<RepoTrigger>) {
    if (draft) edit({ ...draft, ...change })
  }
  return <div className={s.stack}>
    {error && <Alert type="error" title={error} />}
    {notice && <Alert type="info" title={notice} />}
    <Panel title="变更入口" extra={data?.canManage && !draft && <Button disabled={!aliases.length} onClick={() => { clear(); report(''); list([]); edit(blank(project.id, aliases[0] || '')) }}>新建绑定</Button>}>
      {data?.canManage && !draft && !aliases.length && <NextStep kind="required"
        message="新建绑定需要先在「项目仓库」登记跟踪分支或标签的仓库。固定提交不会触发变更。"
        action={<DeliveryLink project={project.id} panel="repos" />} />}
      {draft ? <div className={s.stack}>
        <div className={s.fields}>
          <div className={s.field}>仓库别名<Select aria-label="仓库别名" disabled={!!draft.id} value={draft.alias} options={aliases.map(value => ({ value, label: value }))}
            onChange={alias => update({ alias, rule: { id: '', revision: 0 } })} /></div>
          <div className={s.field}>方式<Select aria-label="触发方式" disabled={!!draft.id} value={draft.method} options={[{ value: 'hook', label: 'Gitea Hook' }, { value: 'poll', label: '变更轮询' }]}
            onChange={method => update({ method, tagPattern: undefined, buildOnFirstObservation: undefined, version: method === 'hook' ? 1 : 0, seconds: method === 'hook' ? 0 : 60, credentialId: '' })} /></div>
        </div>
        <TriggerSelection value={draft} canSelect={canSelect} disabled={busy} change={update} />
        <div className={s.note}>
          {draft.enabled ? '当前绑定仍在运行。只想保存草稿时，请先取消编辑并暂停绑定。' : '可先保存停用草稿，稍后补充规则和签名凭据。保存不会运行或授权。'}
          <div>启用前请在执行图中发布并启用 WEBHOOK 规则，设置来源标识</div>
          <div className={s.code}>{issuer}</div>
          {draft.method === 'hook' && <div className={s.code}>签名凭据　integration · job · hook.{project.id}.{draft.alias}</div>}
        </div>
        <div className={s.fields}>
          <div className={s.field}>执行图<Select aria-label="目标执行图" showSearch={{ optionFilterProp: 'label' }} disabled={busy}
            options={graphs.data?.filter(v => v.latest && (!v.projectId || v.projectId === project.id)).map(v => ({ value: v.id, label: v.name }))}
            onChange={id => {
              list([])
              update({ rule: { id: '', revision: 0 }, input: '' })
              void run(async () => {
                const latest = graphs.data?.find(g => g.id === id)?.latest
                list((await client.call('graphRules', { id, version: 0 })).rules.filter(r => r.spec.version === latest))
              })
            }} /></div>
          <div className={s.field}>匹配规则<Select aria-label="匹配规则" allowClear value={draft.rule.id || undefined}
            options={rules.filter(r => r.enabled && r.spec.source === 'WEBHOOK' && r.spec.issuer === issuer).map(r => ({ label: r.spec.entry + ' · v' + r.spec.version + ' · ' + r.id, value: r.id }))}
            onChange={id => update({ rule: { id: id || '', revision: rules.find(r => r.id === id)?.revision || 0 }, input: '' })} /></div>
          {!!inputs.length && <div className={s.field}>选择锁定版本参数
            <Select aria-label="选择锁定版本参数" allowClear options={inputs.map(p => ({ value: p.name, label: (p.label || p.name) + ' · ' + p.name }))}
              value={inputs.find(p => p.name === draft.input)?.name} onChange={input => update({ input: input || '' })} />
          </div>}
          <label className={s.field}>接收锁定版本的入口参数<Input placeholder="可选" value={draft.input} onChange={e => update({ input: e.target.value })} /></label>
          {draft.method === 'hook' ? <>
            <GitCredential client={client} purpose="integration" target={'hook.' + project.id + '.' + draft.alias}
              credentialId={draft.credentialId} version={draft.version} change={update} />
            <label className={s.field}>签名凭据标识<Input value={draft.credentialId} onChange={e => update({ credentialId: e.target.value })} /></label>
            <div className={s.field}>凭据版本<InputNumber aria-label="凭据版本" min={1} precision={0} value={draft.version || 1} onChange={v => update({ version: v || 1 })} /></div>
          </> : <div className={s.field}>轮询间隔（秒）<InputNumber aria-label="轮询间隔" min={30} max={86400} precision={0} value={draft.seconds} onChange={v => update({ seconds: v || 60 })} /></div>}
        </div>
        <div className={s.actions}>
          {!draft.enabled && <Button type="primary" loading={busy} disabled={invalidPattern(draft.tagPattern) || !draft.alias || !!draft.input && !draft.rule.id}
            onClick={() => void run(() => save({ ...draft, version: draft.credentialId ? draft.version || 1 : 0 }))}>保存停用草稿</Button>}
          <Button danger disabled={busy || invalidPattern(draft.tagPattern) || !draft.rule.id || draft.method === 'hook' && !draft.credentialId}
            onClick={() => void prepare({ trigger: { ...draft, version: draft.credentialId ? draft.version || 1 : 0, enabled: true } })}>
            {draft.enabled ? '更新并启用' : '保存并启用'}
          </Button>
          <Button disabled={busy} onClick={() => { clear(); edit(undefined) }}>取消</Button>
        </div>
      </div> : data?.triggers.length ? data.triggers.map(v => <div key={v.id} className={s.row}>
        <div className={s.grow}>
          <strong>{v.alias}</strong> · {v.method === 'hook' ? 'Gitea Hook' : '每 ' + v.seconds + ' 秒轮询'} <Tag>{v.enabled ? '已启用' : '已暂停'}</Tag>
          <div>{triggerSelection(v)}</div>
          {v.method === 'hook' && v.enabled && data.canManage && <div className={s.code}>/hooks/gitea/{v.id}</div>}
          {v.rule.id ? <div>规则 <CopyableID value={v.rule.id} label="复制规则编号" /> · 修订 {v.rule.revision}</div> : <span>尚未绑定规则</span>}
        </div>
        {data.canManage && <>
          {v.method === 'poll' && v.enabled && <Button disabled={busy} onClick={() => void prepare({ trigger: v, action: 'poll' })}>立即轮询</Button>}
          {v.enabled && <Button disabled={busy} aria-label="暂停" onClick={() => void prepare({ trigger: { ...v, enabled: false } })}>暂停</Button>}
          <Button disabled={busy} onClick={() => { clear(); report(''); list([]); edit(v) }}>修改绑定</Button>
        </>}
      </div>) : data && (!data.canManage || !!aliases.length) && <NextStep kind={data.canManage ? 'required' : 'readonly'}
        message={data.canManage ? '可先保存停用草稿。启用前需准备匹配的 Webhook 执行图规则。' : '请向项目管理员申请变更入口管理权限。'}
        action={data.canManage && <ProjectLink project={project.id} panel="chains" label="前往执行图" />} />}
    </Panel>
    <Panel title="投递与运行">
      <div className={s.actions}>
        <Input allowClear aria-label="投递号或跟踪号" placeholder="输入完整投递号或跟踪号" className={s.grow} value={needle} onChange={e => search(e.target.value)} onPressEnter={() => void run(() => reload())} />
        <Button aria-label="查询投递" loading={busy} onClick={() => void run(() => reload())}>查询投递</Button>
      </div>
      {data?.receipts.length === 0 && <LoadState state="empty" />}
      {data?.receipts.map((v, i) => <div className={s.row} key={i}>
        <div className={s.grow}>
          <strong>{v.alias}</strong> · {new Date(v.at).toLocaleString()}
          <div>受理　{states[v.decision] || v.decision}　运行　{states[v.result] || v.result || '—'}</div>
          <div className={s.code}>投递 {v.delivery} · 跟踪 {v.tracking}</div>
          {v.tag && <div>发布标签 <Tag>{v.tag}</Tag></div>}
          {v.commit && <div>提交 <CopyableID value={v.commit} label="复制提交编号" /> · 锁定版本 <CopyableID value={v.lockId} label="复制仓库锁定编号" /></div>}
          {v.runId && <div>运行 <CopyableID value={v.runId} label="复制运行编号" /></div>}
        </div>
      </div>)}
    </Panel>
    {review && trigger && <Sensitive client={client} title={poll ? '确认立即轮询' : enabling ? '启用自动执行' : '暂停变更入口'}
      danger={poll ? '现在拉取代码。' + triggerSelection(trigger) + '，可能启动真实流程。'
        : enabling ? '匹配的推送或定时轮询将以当前成员身份触发已发布的执行图，可能派发远端作业。请核对变更范围与首次执行行为。'
          : '停止受理新投递和定时轮询。已受理但尚未开始的投递将被阻止，已运行的作业不受影响。'}
      {...(enabling
        ? { verify: (proof: Proof) => client.call('repoHookReview', { ...review.command, proof }) }
        : { acknowledge: () => client.call('repoHookReview', review.command) })}
      unchanged={async () => JSON.stringify(await client.call('repoHookPreview', review.command)) === JSON.stringify(review.impact)}
      submit={async token => {
        if (!poll) return save(trigger, token)
        const row = await client.call('repoPoll', { id: trigger.id, revision: trigger.revision, token }).catch(checkoutFailure)
        report(states[row.decision] || row.decision)
        await reload()
      }} close={() => confirm(undefined)}>
      <div className={s.note}>
        <strong>{project.name} · {trigger.alias} · {trigger.method === 'hook' ? 'Gitea Hook' : '每 ' + trigger.seconds + ' 秒轮询'}</strong>
        <div>接收范围 · {triggerSelection(trigger)}</div>
        <div>仓库修订 {review.impact.sourceRevision} · {review.impact.origin} · {review.impact.kind} {review.impact.ref}</div>
        {trigger.id && <div>绑定 {trigger.id} · 修订 {trigger.revision}</div>}
        <div>执行成员 {review.impact.member}</div>
        {review.impact.previousMember && review.impact.member !== review.impact.previousMember && <div>原绑定成员 {review.impact.previousMember}</div>}
        <div>规则 {trigger.rule.id} · 修订 {trigger.rule.revision}</div>
        {trigger.input && <div>锁定版本入口参数 {trigger.input}</div>}
        {trigger.credentialId && <div>签名凭据 {trigger.credentialId} · 版本 {trigger.version}</div>}
        {poll && <div>当前基线 {review.impact.last || '尚未建立'}</div>}
      </div>
    </Sensitive>}
  </div>
}
