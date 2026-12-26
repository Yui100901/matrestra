import NextStep from '../../patterns/NextStep'
import { DeliveryLink } from './Prerequisites'
import { PageLink } from '../../patterns/Navigation'
import { useEffect, useState } from 'react'
import { Alert, Button, Input, InputNumber, Select, Tag } from 'antd'
import type { GraphRule, Project, RepoHooks, RepoTrigger } from '../../api/generated'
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
  projectId, id: '', revision: 0, rule: { id: '', revision: 0 }, alias, enabled: true, input: '', credentialId: '', version: 1, method: 'hook', seconds: 0,
})

export default function Hooks({ client, project }: { client: Client, project: Project }) {
  const [data, set] = useState<RepoHooks>()
  const [needle, search] = useState('')
  const [aliases, options] = useState<string[]>([])
  const [draft, edit] = useState<RepoTrigger>()
  const [review, confirm] = useState<RepoTrigger>()
  useDraft(!!draft)
  const [rules, list] = useState<GraphRule[]>([])
  const [notice, report] = useState('')
  const { busy, run, error } = useAction()
  const graphs = useRead(client, 'graphList', !!draft)
  async function reload(delivery = needle) {
    const hooks = await client.call('repoHooks', { projectId: project.id, delivery })
    const page = await client.call('repositories', { id: project.id })
    options(page.set.items.filter(v => v.kind !== 'sha').map(v => v.alias))
    set(hooks)
  }
  useEffect(() => { void run(() => reload('')) }, [project.id, client])
  const issuer = 'git.' + project.id + '.' + (draft?.alias || '')
  function update(change: Partial<RepoTrigger>) {
    if (draft) edit({ ...draft, ...change })
  }
  return <div className={s.stack}>
    {error && <Alert type="error" title={error} />}
    {notice && <Alert type="info" title={notice} />}
    <Panel title="变更入口" extra={data?.canManage && !draft && <Button disabled={!aliases.length} onClick={() => { list([]); edit(blank(project.id, aliases[0] || '')) }}>新建绑定</Button>}>
      {data?.canManage && !draft && !aliases.length && <NextStep kind="required"
        message="新建绑定需要先在「项目仓库」登记跟踪分支或标签的仓库。固定提交不会触发变更。"
        action={<DeliveryLink project={project.id} panel="repos" />} />}
      {draft ? <div className={s.stack}>
        <div className={s.fields}>
          <div className={s.field}>仓库别名<Select aria-label="仓库别名" disabled={!!draft.id} value={draft.alias} options={aliases.map(value => ({ value, label: value }))}
            onChange={alias => update({ alias, rule: { id: '', revision: 0 } })} /></div>
          <div className={s.field}>方式<Select aria-label="触发方式" disabled={!!draft.id} value={draft.method} options={[{ value: 'hook', label: 'Gitea Hook' }, { value: 'poll', label: '变更轮询' }]}
            onChange={method => update({ method, version: method === 'hook' ? 1 : 0, seconds: method === 'hook' ? 0 : 60, credentialId: '' })} /></div>
        </div>
        <div className={s.note}>
          先在执行图中发布并启用 WEBHOOK 规则，设置来源标识
          <div className={s.code}>{issuer}</div>
          {draft.method === 'hook' && <div className={s.code}>签名凭据　integration · job · hook.{project.id}.{draft.alias}</div>}
        </div>
        <div className={s.fields}>
          <div className={s.field}>执行图<Select aria-label="目标执行图" options={graphs.data?.filter(v => v.latest).map(v => ({ value: v.id, label: v.name }))}
            onChange={id => void run(async () => {
              list((await client.call('graphRules', { id, version: 0 })).rules)
              update({ rule: { id: '', revision: 0 } })
            })} /></div>
          <div className={s.field}>匹配规则<Select aria-label="匹配规则" value={draft.rule.id || undefined}
            options={rules.filter(r => r.enabled && r.spec.source === 'WEBHOOK' && r.spec.issuer === issuer).map(r => ({ label: r.spec.entry + ' · v' + r.spec.version + ' · ' + r.id, value: r.id }))}
            onChange={id => update({ rule: { id, revision: rules.find(r => r.id === id)?.revision || 0 } })} /></div>
          <label className={s.field}>接收锁定版本的入口参数<Input placeholder="可选" value={draft.input} onChange={e => update({ input: e.target.value })} /></label>
          {draft.method === 'hook' ? <>
            <label className={s.field}>签名凭据标识<Input value={draft.credentialId} onChange={e => update({ credentialId: e.target.value })} /></label>
            <div className={s.field}>凭据版本<InputNumber aria-label="凭据版本" min={1} precision={0} value={draft.version} onChange={v => update({ version: v || 1 })} /></div>
          </> : <div className={s.field}>轮询间隔（秒）<InputNumber aria-label="轮询间隔" min={30} max={86400} precision={0} value={draft.seconds} onChange={v => update({ seconds: v || 60 })} /></div>}
        </div>
        <div className={s.actions}>
          <Button type="primary" disabled={!draft.rule.id || draft.method === 'hook' && !draft.credentialId} onClick={() => confirm({ ...draft, enabled: true })}>复核启用</Button>
          <Button onClick={() => edit(undefined)}>取消</Button>
        </div>
      </div> : data?.triggers.length ? data.triggers.map(v => <div key={v.id} className={s.row}>
        <div className={s.grow}>
          <strong>{v.alias}</strong> · {v.method === 'hook' ? 'Gitea Hook' : '每 ' + v.seconds + ' 秒轮询'} <Tag>{v.enabled ? '已启用' : '已暂停'}</Tag>
          {v.method === 'hook' && data.canManage && <div className={s.code}>/hooks/gitea/{v.id}</div>}
          <div>规则 <CopyableID value={v.rule.id} label="复制规则编号" /> · 修订 {v.rule.revision}</div>
        </div>
        {data.canManage && <>
          {v.method === 'poll' && v.enabled && <Button loading={busy} onClick={() => void run(async () => {
            const row = await client.call('repoPoll', { id: v.id, revision: v.revision }).catch(checkoutFailure)
            report(states[row.decision] || row.decision)
            await reload()
          })}>立即轮询</Button>}
          {v.enabled && <Button aria-label="暂停" onClick={() => confirm({ ...v, enabled: false })}>暂停</Button>}
          <Button onClick={() => { list([]); edit(v) }}>修改绑定</Button>
        </>}
      </div>) : data && (!data.canManage || !!aliases.length) && <NextStep kind={data.canManage ? 'required' : 'readonly'}
        message={data.canManage ? '为该仓库准备已启用的 Webhook 执行图规则，再新建绑定。' : '请向项目管理员申请变更入口管理权限。'}
        action={data.canManage && <PageLink to="engine" label="前往执行图" />} />}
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
          {v.commit && <div>提交 <CopyableID value={v.commit} label="复制提交编号" /> · 锁定版本 <CopyableID value={v.lockId} label="复制仓库锁定编号" /></div>}
          {v.runId && <div>运行 <CopyableID value={v.runId} label="复制运行编号" /></div>}
        </div>
      </div>)}
    </Panel>
    {review && <Sensitive client={client} title="复核变更入口" danger={review.enabled ? '匹配的事件将按当前身份触发已发布版本。' : '停用后未开始的投递将被阻断。'}
      verify={proof => client.call('repoHookReview', { trigger: review, proof })}
      submit={async token => {
        await client.call('repoHookApply', { trigger: review, token })
        edit(undefined)
        await reload()
      }} close={() => confirm(undefined)}>
      <div className={s.note}>{review.alias} · {review.method} · 规则 {review.rule.id} · 修订 {review.rule.revision}</div>
    </Sensitive>}
  </div>
}
