import CopyableID from '../../patterns/CopyableID'
import { useLayoutEffect, useState } from 'react'
import { Alert, Button } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import type { SceneChange, SceneTemplate } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import { requestLeave } from '../../patterns/useDraft'
import { LoadState, PageHeader, Panel } from '../../ui'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { targetParam } from '../../patterns/targetParam'
import { useProjectAddress, useProjectTarget } from '../../patterns/projectTarget'
import NextStep from '../../patterns/NextStep'
import { useQuery } from '../../patterns/useQuery'
import { empty, ProjectChoice, version, type Data } from './common'
import Editor, { Summary } from './Editor'
import { forgetFlow, resumeFlow, takeFlow } from './flowDraft'
import Directory, { Requirements } from './Directory'
import Instance from './Instance'
import s from '../../patterns/Fields.module.css'

const fields = ['scene', 'template', 'version', 'invocation', 'view', 'create']

function TemplateDetail({ data, account, item, edit }: {
  data: Data; account: Context['account']; item: SceneTemplate; edit: (change: SceneChange) => void
}) {
  const { catalog, detail } = data
  const { links, navigate } = useNavigation()
  const versions = catalog.templates.filter(t => t.id === item.id)
  const instances = catalog.instances.filter(v => v.templateId === item.id && v.templateVersion === item.version)
  const project = detail.project.id
  function bind() {
    const params = { project, template: item.id, version: String(item.version), create: 'instance' }
    navigate(links.find(p => p.id === 'scenes')!.href + '?' + new URLSearchParams(params))
  }
  return <>
    <Panel title="模板详情" extra={<div className={s.actions}>
      {catalog.canBind && <Button type="primary" disabled={!detail.environments.length} onClick={bind}>新建实例</Button>}
      {catalog.canDefine && versions[0]?.version === item.version &&
        <Button onClick={() => edit({ ...empty, action: 'template', template: item })}>编辑新版模板</Button>}
    </div>}>
      <div className={s.stack}>
        <Requirements {...data} account={account} />
        <Summary change={{ ...empty, action: 'template', template: item }} />
        <div>模板编号 <CopyableID value={item.id} label="复制模板编号" /></div>
        <div className={s.actions}>模板版本
          {versions.map(t => t.version === item.version ? <strong key={t.version}>当前 v{t.version}</strong> :
            <PageLink key={t.version} to="scenes" params={{ project, template: t.id, version: String(t.version) }}
              label={'查看 v' + t.version} />)}
        </div>
      </div>
    </Panel>
    <Panel title={'使用此版本的可见实例 · ' + instances.length}>
      {instances.map(v => <div className={s.row} key={v.id}>
        <strong className={s.grow}>{v.name} · 修订 {v.revision}{v.disabled && ' · 已停用'}</strong>
        <PageLink to="scenes" params={{ project, scene: v.id }} label="场景详情" />
      </div>)}
    </Panel>
  </>
}

function initial(data: Data, kind: string, template?: SceneTemplate): SceneChange | undefined {
  const { project, environments } = data.detail
  if (kind === 'template' && data.catalog.canDefine) return {
    ...empty, action: 'template', template: { id: '', projectId: project.id, name: '', version: 0, roles: [], inputs: [], outputs: [] },
  }
  if (kind === 'instance' && data.catalog.canBind && environments.length && data.catalog.templates.length) {
    const chosen = template ?? (data.catalog.templates.length === 1 ? data.catalog.templates[0] : undefined)
    return { ...empty, action: 'bind', instance: {
      id: '', name: '', projectId: project.id, environment: environments.length === 1 ? environments[0]!.id : '',
      templateId: chosen?.id ?? '', templateVersion: chosen?.version ?? 0, revision: 0, disabled: false, bindings: [],
    } }
  }
}

export default function Scenes({ client, account }: Context) {
  const { params, replaceQuery, links, hasReturn, returnPath, memory } = useNavigation()
  const scene = targetParam(params, 'scene')
  const templateId = targetParam(params, 'template')
  const revision = targetParam(params, 'version')
  const create = targetParam(params, 'create')
  const view = targetParam(params, 'view')
  const invocation = targetParam(params, 'invocation')
  const [target, choose] = useProjectTarget(fields.some(k => params.has(k)))
  const id = account.scoped.includes('projects.read') ? target ?? '' : ''
  const [message, notify] = useState('')
  const [draft, set] = useState<SceneChange>()
  const [pending, clearPending] = useState(() => takeFlow(memory))
  useLayoutEffect(() => { forgetFlow(memory) }, [memory])
  const content = useQuery(client, 'sceneCatalog', { id }, !!id)
  const info = useQuery(client, 'projectDetail', { id }, !!id)
  useProjectAddress(target, content.data ? info.data?.project : undefined, !id || !!info.error || !!content.error)
  const data = content.data && info.data ? { client, detail: info.data, catalog: content.data } : undefined
  const invalid = [scene, templateId, revision, create, invocation, view].includes(null) ||
    (scene && (templateId || create)) || (view && (view !== 'history' || !scene)) || (invocation && !scene) ||
    (revision && (!templateId || !/^[1-9]\d*$/.test(revision) || !Number.isSafeInteger(Number(revision)))) ||
    (create && (!['instance', 'template'].includes(create) || templateId && create === 'template'))
  const instance = data?.catalog.instances.find(v => v.id === scene)
  const template = data?.catalog.templates.find(t => t.id === templateId && (!revision || t.version === Number(revision)))
  const missing = scene && !instance || templateId && !template
  const resumed = pending && data && !invalid && !missing && !view && !invocation
    ? resumeFlow(pending, account, data, instance) : undefined
  const changes = draft ?? resumed ?? (data && create && !invalid && !missing ? initial(data, create, template) : undefined)
  function reset() {
    replaceQuery(q => { for (const k of fields) q.delete(k) })
    clearPending(undefined); set(undefined); notify('')
  }
  function refresh() { content.reload(); info.reload() }
  function edit(value: SceneChange) {
    memory.y = window.scrollY
    memory.row = document.activeElement?.closest<HTMLElement>('[data-list-row]')?.dataset.listRow
    clearPending(undefined); set(value); notify('')
  }
  function saved(value: SceneChange) {
    const t = value.template
    const next = value.instance?.id ?? value.operation?.ref.instanceId ?? value.ref?.instanceId
    replaceQuery(q => {
      q.delete('create')
      if (next) {
        q.delete('template'); q.delete('version')
        if (next !== scene) q.delete('invocation')
        q.set('scene', next)
      } else if (t) {
        q.set('template', t.id)
        q.set('version', String(t.version))
      }
    })
    clearPending(undefined)
    set(undefined)
    notify(t ? '已保存模板 v' + t.version : value.instance ? (value.instance.disabled ? '实例已停用' : '已保存绑定修订 ' + value.instance.revision) :
      value.operation ? '已发布 ' + version(value.operation.ref) : '操作已停用')
    memory.y = undefined; memory.row = undefined
    window.scrollTo(0, 0)
    refresh()
  }
  const stop = changes?.action === 'retire' || changes?.action === 'disable'
  const editor = data && changes && <Editor data={data} initial={changes} saved={saved} account={account} resumed={!!resumed}
    back={!!create && returnPath === links.find(l => l.id === 'scenes')?.href}
    close={() => { clearPending(undefined); set(undefined); replaceQuery(q => q.delete('create')) }}
    canReadTypes={data.catalog.devices && account.permissions.includes('nodes.types')} />
  if (editor && !stop) return editor
  const detail = !!(scene || templateId || create)
  return <div className={s.stack}>
    <PageHeader title="场景与操作" description={detail ? data?.detail.project.name : '按项目查看场景实例、模板和调用记录。'}
      actions={<>
        {detail && id && !hasReturn && <PageLink to="scenes" params={{ project: id }} label="返回场景目录" />}
        {id && <Button icon={<ReloadOutlined aria-hidden="true" />} onClick={refresh}>刷新场景</Button>}
      </>} />
    {(!id || data && !data.catalog.templates.length) && <Panel title="开始使用场景">
      <div className={s.stack}>
        <strong>项目与环境 → 场景模板 → 场景实例 → 发布操作</strong>
        <span>先选择项目并添加环境，再定义模板。创建实例时选择环境、绑定资源，最后发布可调用的操作。</span>
        {id && info.data?.project.id === id && (has(account, 'projects.manage') || has(account, 'projects.create')) && <div>
          <PageLink to="projects" label="前往项目管理" params={{ project: id, from: 'scenes' }} />
        </div>}
      </div>
    </Panel>}
    {(!detail || invalid || !id || info.error || content.error) && <Panel>
      <ProjectChoice account={account} name={info.data?.project.name} label="所属项目" client={client} value={id} choose={value => {
        requestLeave(() => { reset(); choose(value); memory.filters = undefined })
      }} />
      {info.data && <div>项目编号 <CopyableID value={info.data.project.id} label="复制项目编号" /></div>}
      {(target === null || info.error || content.error) && <Alert type="warning" title="当前项目不可用或链接不明确，请重新选择项目。" />}
    </Panel>}
    {message && <Alert type="success" title={message} showIcon />}
    {pending && data && !resumed && <Alert type="warning"
      title="实例、版本或权限已变化，无法恢复暂存操作。请重新核对后再编辑。"
      action={<Button onClick={() => clearPending(undefined)}>放弃暂存</Button>} />}
    {invalid ? <Alert type="warning" title="场景链接不明确，请重新选择实例。"
      action={<Button onClick={reset}>返回项目场景</Button>} /> : !id ? null :
      content.error || info.error ? <NextStep kind="error" message={content.error || info.error || '项目不可用'} retry={refresh} /> :
        !data ? <LoadState state="loading" /> : missing || create && !changes ?
          <Alert type="warning" title="当前场景不可用，请重新选择实例。" action={<Button onClick={reset}>返回项目场景</Button>} /> :
          template ? <TemplateDetail item={template} data={data} account={account} edit={edit} /> :
            instance ? <Instance key={instance.id} item={instance} data={data} edit={edit} history={view === 'history'} invocation={invocation ?? ''} /> :
              <Directory key={id} data={data} account={account} />}
    {editor}
  </div>
}
