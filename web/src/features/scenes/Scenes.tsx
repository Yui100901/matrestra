import CopyableID from '../../patterns/CopyableID'
import { useState } from 'react'
import { Alert, Button, Select } from 'antd'
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons'
import type { SceneChange, SceneInstance, SceneInvocation, SceneOperation } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import { requestLeave } from '../../patterns/useDraft'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { targetParam } from '../../patterns/targetParam'
import { useProjectAddress, useProjectTarget } from '../../patterns/projectTarget'
import NextStep from '../../patterns/NextStep'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { current, empty, keyOf, option, ProjectChoice, sources, templateFor, version, type Data } from './common'
import { Calls, Invoke } from './Calls'
import Editor, { Description } from './Editor'
import { fresh } from './Operation'
import s from '../../patterns/Fields.module.css'

type Area = Data & { account: Context['account']; selected: string; select: (id: string) => void; saved: (v: SceneChange) => void }
function Area({ client, detail, catalog, account, selected, select, saved }: Area) {
  const [draft, edit] = useState<SceneChange>()
  const [invoke, prepare] = useState<SceneOperation>()
  const [last, record] = useState<SceneInvocation>()
  const define = has(account,'scenes.define'), bind = has(account,'scenes.bind')
  const publish = has(account,'scenes.publish'), run = has(account,'scenes.run')
  const { templates, instances, operations } = catalog
  const projectId = detail.project.id
  const grants = useRead(client, 'capabilities', !detail.environments.length && has(account, 'projects.manage'))
  const manage = grants.data?.objects.some(v => v.module === 'projects' && v.id === projectId && v.actions.includes('projects.manage'))
  const v = selected ? instances.find(r => r.id === selected) : instances[0]
  if (selected && !v) return <Alert type="warning" title="当前场景不可用，请重新选择实例。"
    action={<Button onClick={() => select('')}>返回项目场景</Button>} />
  const t = v && templateFor(templates,v)
  const items = operations.filter(o => o.ref.instanceId === v?.id)
  const data = { client, detail, catalog }
  const begin = () => {
    const i: SceneInstance = { id: '', name: '', projectId, environment: detail.environments[0]?.id ?? '',
      templateId: templates[0]?.id ?? '', templateVersion: templates[0]?.version ?? 0, revision: 0, disabled: false, bindings: [] }
    edit({ ...empty, action: 'bind', instance: i })
  }
  return <>
    <Panel title="场景模板" extra={define && <Button icon={<PlusOutlined aria-hidden="true" />} onClick={() => edit({ ...empty, action: 'template', template: {
      id: '', projectId, name: '', version: 0, roles: [], inputs: [], outputs: [],
    } })}>新建模板</Button>}>
      {!templates.length && <NextStep kind={define ? 'required' : 'readonly'} message={define ?
        '点击「新建模板」定义可复用的角色、输入和输出，再将模板绑定到实例。' : '请联系管理员添加模板，或申请本项目的模板定义权限。'} />}
      {templates.map(t => <div key={t.id + t.version} className={s.row}>
        <div className={s.grow}><strong>{t.name} · v{t.version}</strong>
          <div className={s.muted}>{t.roles?.length ? t.roles.map(r => r.key + ' × ' + r.count + ' · v' + r.capability).join('、') : '纯流程'}
            {' · '}{t.inputs?.length ?? 0} 项输入 · {t.outputs?.length ?? 0} 项输出</div>
        </div>
        {define && !templates.some(x => x.id === t.id && x.version > t.version) &&
          <Button size="small" onClick={() => edit({ ...empty,action: 'template',template: t })}>编辑新版模板</Button>}
      </div>)}
    </Panel>
    <Panel title="场景实例" extra={bind && <Button disabled={!templates.length || !detail.environments.length} onClick={begin}>新建实例</Button>}>
      {!detail.environments.length && (grants.error ? <NextStep kind="error" message={grants.error} retry={grants.reload} /> :
        manage ? <NextStep kind="required" message="绑定场景实例需要先为项目添加环境。"
          action={<PageLink to="projects" params={{ from: 'scenes', project: projectId }} label="前往设置环境" />} /> :
          <NextStep kind="required" message="绑定场景实例需要环境，请联系有项目管理权限的成员添加。" />)}
      {v ? <div className={s.stack}>
        <Select aria-label="选择场景实例" value={v.id} options={instances.map(i => option(i.id, i.name + ' · 修订 ' + i.revision + (i.disabled ? ' · 已停用' : '')))}
          onChange={id => { select(id); record(undefined) }} />
        <div className={s.actions}>
          <strong>{v.name}</strong>
          <Status tone={v.disabled ? 'neutral' : 'success'}>{v.disabled ? '已停用' : '已绑定'}</Status>
          <span>{detail.environments.find(x => x.id === v.environment)?.name} · {t?.name} v{v.templateVersion}</span>
          {!v.disabled && bind && <>
            <Button size="small" onClick={() => edit({ ...empty,action: 'bind',instance: v })}>编辑绑定</Button>
            <Button size="small" danger onClick={() => edit({ ...empty,action: 'retire',instance: v })}>停用实例</Button>
          </>}
        </div>
        <div>实例编号 <CopyableID value={v.id} label="复制实例编号" /></div>
        {v.bindings?.map(b => <div className={s.row} key={b.reference}>
          <strong>{b.role}</strong><span>{detail.references.find(x => x.id === b.reference)?.resource.name ?? b.target}</span>
          <span className={s.muted}>修订 {b.targetRevision} · {b.entry}</span>
        </div>)}
      </div> : <p className={s.muted}>还没有可见实例。</p>}
    </Panel>
    {v && <>
      <Panel title="项目操作" extra={!v.disabled && publish && t && <Button type="primary"
        disabled={!catalog.flows && !t.roles?.some(r => r.count === 1 && r.fields.some(f => f.startsWith('action.')))}
        onClick={() => edit({ ...empty,action: 'publish', operation: fresh(v,t,catalog.devices) })}>新建操作</Button>}>
        {!items.length && <p className={s.muted}>可按调用来源发布独立的操作版本。</p>}
        {items.map(o => {
          const active = current(v,o)
          return <article key={keyOf(o.ref)} className={s.row} aria-label={version(o.ref)}>
            <div className={s.grow}>
              <strong>{o.name} · {version(o.ref)}</strong>
              <div>{sources[o.source]} · {o.kind === 'flow' ? '流程 v' + o.graphVersion : '单台动作'} · {o.entry} · 修订 {o.bindingRevision}</div>
              <details><summary>操作范围</summary><Description item={o} /></details>
            </div>
            <Status tone={active ? 'success' : 'neutral'}>{active ? '已发布' : o.disabled || v.disabled ? '已停用' : '绑定已变化'}</Status>
            {run && active && o.source === 'API' && <Button onClick={() => prepare(o)}>调用操作</Button>}
            {publish && !v.disabled && !items.some(x => x.ref.key === o.ref.key && x.ref.version > o.ref.version) &&
              <Button onClick={() => edit({ ...empty, action: 'publish', operation: { ...o, disabled: false, bindingRevision: v.revision, ref: { ...o.ref, version: o.ref.version + 1 } } })}>编辑新版操作</Button>}
            {publish && !o.disabled && <Button danger onClick={() => edit({ ...empty,action: 'disable',ref: o.ref })}>停用操作</Button>}
          </article>
        })}
      </Panel>
      <Calls key={v.id + (last?.id ?? '')} client={client} instanceId={v.id} accepted={last} />
      {invoke && <Invoke item={invoke} name={v.name} client={client} close={() => prepare(undefined)}
        accepted={v => { record(v); prepare(undefined) }} />}
    </>}
    {draft && <Editor data={data} initial={draft} saved={saved} close={() => edit(undefined)}
      canReadTypes={catalog.devices && account.permissions.includes('nodes.types')} />}
  </>
}

export default function Scenes({ client, account }: Context) {
  const { params, replaceQuery } = useNavigation()
  const linked = targetParam(params, 'scene')
  const [target, choose] = useProjectTarget(linked !== undefined)
  const id = account.scoped.includes('projects.read') ? target ?? '' : ''
  const selected = linked ?? ''
  function select(value: string) {
    replaceQuery(q => { if (value) q.set('scene', value); else q.delete('scene') })
  }
  const [message, notify] = useState('')
  const data = useQuery(client,'sceneCatalog',{ id }, !!id)
  const info = useQuery(client,'projectDetail',{ id }, !!id)
  useProjectAddress(target, data.data ? info.data?.project : undefined, !id || !!info.error || !!data.error)
  function refresh() { data.reload(); info.reload() }
  function changed(v: SceneChange) {
    const next = v.instance?.id ?? v.operation?.ref.instanceId ?? v.ref?.instanceId
    if (next) select(next)
    notify(v.template ? '已保存模板 v' + v.template.version : v.instance ? (v.instance.disabled ? '实例已停用' : '已保存绑定修订 ' + v.instance.revision) :
      v.operation ? '已发布 ' + version(v.operation.ref) : '操作已停用')
    refresh()
  }
  return <div className={s.stack}>
    <PageHeader title="场景与操作" description="按项目复用模板，核对实例绑定、发布范围和每次调用的结果。"
      actions={id && <Button icon={<ReloadOutlined aria-hidden="true" />} onClick={refresh}>刷新场景</Button>} />
    {(!id || !data.data?.templates.length) && <Panel title="开始使用场景">
      <div className={s.stack}>
        <strong>项目与环境 → 场景模板 → 场景实例 → 发布操作</strong>
        <span>先选择项目并添加环境，再定义模板。创建实例时选择环境、绑定资源，最后发布可调用的操作。</span>
        {id && info.data?.project.id === id && (has(account, 'projects.manage') || has(account, 'projects.create')) && <div>
          <PageLink to="projects" label="前往项目工作台" params={{ project: id, from: 'scenes' }} />
        </div>}
      </div>
    </Panel>}
    <Panel>
      <ProjectChoice account={account} name={info.data?.project.name} label="所属项目" client={client} value={id} choose={value => {
        requestLeave(() => { choose(value); notify('') })
      }} />
      {info.data && <div>项目编号 <CopyableID value={info.data.project.id} label="复制项目编号" /></div>}
      {(target === null || info.error || data.error) && <Alert type="warning" title="当前项目不可用或链接不明确，请重新选择项目。" />}
    </Panel>
    {message && <Alert type="success" title={message} showIcon />}
    {linked === null ? <Alert type="warning" title="场景链接不明确，请重新选择实例。"
      action={<Button onClick={() => select('')}>返回项目场景</Button>} /> : !id ? null :
      data.error || info.error ? <NextStep kind="error" message={data.error || info.error || '项目不可用'} retry={refresh} /> :
        !data.data || !info.data ? <LoadState state="loading" /> :
        <Area key={id} client={client} detail={info.data} catalog={data.data} account={account} selected={selected} select={select} saved={changed} />}
  </div>
}
