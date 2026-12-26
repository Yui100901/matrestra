import ProjectCollection from './ProjectCollection'
import ProjectReview, { type Review } from './ProjectReview'
import ProjectSetup from './ProjectSetup'
import NameEditor from '../../patterns/NameEditor'
import CopyableID from '../../patterns/CopyableID'
import { Suspense, useEffect, useState } from 'react'
import { features } from '@features'
import { Alert, Button, Input, Modal, Select } from 'antd'
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons'
import type { Capabilities, Project, ProjectChange, ProjectDetail, ProjectEnvironment, ProjectLink, Resource } from '../../api/generated'
import { reason } from '../../api/client'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useProjectAddress, useProjectTarget } from '../../patterns/projectTarget'
import NextStep from '../../patterns/NextStep'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = {
  READ: '读取', LOG: '日志', SUBSCRIBE: '订阅', CONTROL: '控制', AUTOMATE: '自动化',
}
type Edit = { action: 'rename' | 'environment'; title: string; name: string; env?: ProjectEnvironment }

export default function Projects(props: Context) {
  const { params, replaceQuery, workspace } = useNavigation()
  const [deleted, removed] = useState(false)
  if (params.getAll('create').length === 1 && params.get('create') === 'setup' &&
    props.account.permissions.includes('projects.create') && props.account.scoped.includes('projects.read')) {
    return <ProjectSetup {...props} />
  }
  const values = params.getAll('project')
  if (values.length !== 1 || !values[0]?.trim() || values[0] !== values[0].trim() ||
    !props.account.scoped.includes('projects.read')) return <ProjectCollection {...props} deleted={deleted} />
  return <ProjectWorkspace key={values[0]} {...props} onDelete={() => {
    workspace.project = null
    removed(true)
    replaceQuery(q => { q.set('project', ''); q.delete('environment'); q.delete('tab') })
  }} />
}

function ProjectWorkspace(props: Context & { onDelete: () => void }) {
  const { client, account } = props
  const has = (point: string) => account.permissions.includes(point)
  const { params, links, navigate, returnPath, localReturn } = useNavigation()
  const source = params.getAll('from').length === 1 && params.get('from')
  const back = links.find(v => (source === 'scenes' || source === 'delivery') && v.id === source)
  const fromList = returnPath === '/console/projects' && !back
  useEffect(() => {
    if (fromList) localReturn(true)
    return () => localReturn(false)
  }, [fromList, localReturn])
  const [pinned] = useProjectTarget()
  const selected = pinned ?? ''
  const grants = useRead(client, 'capabilities')
  const action = useAction()
  const [detail, show] = useState<ProjectDetail>()
  const [revision, update] = useState(0)
  const [error, fail] = useState('')
  const [edit, setEdit] = useState<Edit>()
  const [review, setReview] = useState<Review>()
  const [lookup, setLookup] = useState<Capabilities[]>()
  const [options, setOptions] = useState<Resource[]>([])
  const [target, setTarget] = useState('')
  const [env, setEnv] = useState('')
  const [entry, setEntry] = useState('panel')
  const [fields, setFields] = useState<string[]>(['summary'])
  const [notice, notify] = useState('')
  const current = detail?.project.id === selected ? detail.project : undefined
  useProjectAddress(pinned, current, !!error)
  function refresh() { action.clear(); fail(''); update(n => n + 1); void grants.reload() }
  const allowed = (point: string) => grants.data?.objects.some(v => v.module === 'projects' && v.id === current?.id && v.actions.includes(point))

  useEffect(() => {
    let active = true
    show(undefined)
    setOptions([])
    setTarget('')
    setLookup(undefined)
    if (selected) void client.call('projectDetail', { id: selected }).then(v => {
      if (!active) return
      show(v)
      setEnv(v.environments[0]?.id ?? '')
    }).catch(err => { if (active) fail(reason(err)) })
    return () => { active = false }
  }, [client, selected, revision])

  function changed(p: Project) {
    setEdit(undefined)
    setReview(undefined)
    if (p.retired) { props.onDelete(); return }
    notify(p.name + ' 已保存 · 修订 ' + p.revision)
    update(v => v + 1)
    void grants.reload()
  }
  function save() {
    if (!edit) return
    const change: ProjectChange = {
      action: edit.action, name: edit.name.trim(), projectId: selected,
      revision: current?.revision ?? 0,
      environment: edit.env?.id, environmentRevision: edit.env?.revision,
    }
    void action.run(async () => changed(await client.call('projectApply', { change, token: '' })))
  }
  function preview(actionName: string, patch: Partial<ProjectChange>) {
    if (!current) return
    const change: ProjectChange = { action: actionName, projectId: current.id, revision: current.revision, ...patch }
    void action.run(async () => setReview({ change, impact: await client.call('projectPreview', change) }))
  }
  function lookupReference(r: ProjectLink) {
    void action.run(async () => setLookup(await client.call('effectivePermissions', { memberId: '', target: { module: 'projects', id: r.id } })))
  }
  const resource = options.find(r => r.id === target)
  const canLink = allowed('projects.link')
  const DeliverySummary = features.find(v => v.id === 'delivery')?.ProjectSummary
  const canSeeDelivery = DeliverySummary && links.some(v => v.id === 'delivery') &&
    grants.data?.objects.some(v => v.module === 'delivery' && v.id === current?.id && v.actions.includes('delivery.read'))
  return <div className={s.stack}>
    <PageHeader title="项目工作台" description={current?.description || '按项目维护环境和资源引用，每种使用权限单独授予。'}
      actions={<>
        <Button onClick={() => fromList ? history.back() : navigate('/console/projects')}>返回项目列表</Button>
        <Button icon={<ReloadOutlined />} onClick={refresh}>刷新</Button>
      </>} />
    {notice && <Alert type="success" title={notice} closable={{ onClose: () => notify('') }} />}
    {back && <div className={s.actions}>
      {current && <span className={s.wrap}>已选择「{current.name}」</span>}
      <PageLink to={back.id} params={current ? { project: current.id } : undefined}
        label={current ? '返回' + back.label + '并选中' : '返回' + back.label} />
    </div>}
    {error && <Alert type="warning" title="当前项目不可用或链接不明确，请重新选择项目。" />}
    {(error || grants.error) && <NextStep kind="error" message={error || grants.error} retry={refresh} />}
    {action.error && !edit && <Alert type="error" title={action.error} />}
    {!current && !error && <LoadState state="loading" />}
    <div>
      {current && detail && <div key={current.id} className={s.stack}>
        <Panel title={current.name} extra={allowed('projects.manage') && <div className={s.actions}>
          <Button onClick={() => setEdit({ action: 'rename', title: '修改项目名称', name: current.name })}>重命名</Button>
          <Button danger onClick={() => preview('delete', {})}>预览删除</Button>
        </div>}>
          <div>项目编号 <CopyableID value={current.id} label="复制项目编号" /></div>
          {allowed('projects.settings') && <PageLink to="settings" params={{ project: current.id }} label="查看配置" />}
          <div className={s.muted}>环境 {detail.environments.length} 个 · 可见资源引用 {detail.references.length} 条</div>
          {detail.environments.map(e => <div className={s.row} key={e.id}>
            <div className={s.grow}><strong>{e.name}</strong><div className={s.muted}>环境修订 {e.revision}</div></div>
            {allowed('projects.manage') && <Button onClick={() => setEdit({ action: 'environment', title: '编辑环境', name: e.name, env: e })}>编辑环境</Button>}
          </div>)}
          {allowed('projects.manage') && <Button aria-label="新增环境" icon={<PlusOutlined />} onClick={() => setEdit({ action: 'environment', title: '新增环境', name: '' })}>新增环境</Button>}
        </Panel>
        {canSeeDelivery && <Suspense fallback={<LoadState state="loading" />}>
          <DeliverySummary client={client} projectId={current.id} />
        </Suspense>}
        <Panel title="资源引用">
          {!detail.references.length && <p className={s.muted}>暂无可见的资源引用</p>}
          {detail.references.map(r => <div className={s.row} key={r.id}>
            <div className={s.grow}><strong>{r.resource.name}</strong>
              <p>{detail.environments.find(e => e.id === r.environment)?.name} · {r.entry} · 能力版本 {r.capability}</p>
              <p className={s.code}>{r.fields.join(' · ')}</p>
              <Status>{r.resource.historical ? '提供方已离线' : r.purposes.map(p => labels[p]).join('、') || '仅引用'}</Status>
            </div>
            {has('iam.members') && has('iam.bindings') && <Button onClick={() => lookupReference(r)}>反查授权</Button>}
            {canLink && <Button danger onClick={() => preview('unlink', { reference: r.id })}>预览解绑</Button>}
          </div>)}
          {canLink && account.scoped.includes('catalog.read') && detail.environments.length > 0 && <div className={s.stack}>
            <label className={s.field}>引用环境<Select aria-label="引用环境" value={env} onChange={setEnv} options={detail.environments.map(e => ({ value: e.id, label: e.name }))} /></label>
            <Input.Search aria-label="查找资源" placeholder="输入目标名称或标识" enterButton="查找资源" onSearch={keyword => void action.run(async () => {
              const results = await client.call('catalogSuggest', { keyword, kind: '', limit: 50, offset: 0, includeRetired: false })
              setOptions(results.items); setTarget(results.items[0]?.id ?? '')
              if (!results.total) notify('没有匹配的可用资源')
            })} />
            {options.length > 0 && <>
              <label className={s.field}>目录资源<Select aria-label="目录资源" value={target} onChange={setTarget}
                options={options.map(o => ({ value: o.id, label: o.name + ' · ' + o.kind }))} /></label>
              <label className={s.field}>入口标识<Input value={entry} maxLength={80} onChange={e => setEntry(e.target.value)} /></label>
              <label className={s.field}>引用字段<Select aria-label="引用字段" mode="tags" value={fields} onChange={setFields}
                options={[{ label: '目录摘要', value: 'summary' }]} /></label>
              <span className={s.muted}>可输入已发布的属性、事件或动作键，如 property.temperature。</span>
              <Button disabled={!resource || !entry || !fields.length} onClick={() => preview('link', { target,
                targetRevision: resource?.revision, environment: env, entry, fields,
                environmentRevision: detail.environments.find(e => e.id === env)?.revision })}>预览引用</Button>
            </>}
          </div>}
        </Panel>
      </div>}
    </div>
    {edit && <NameEditor title={edit.title} label={edit.action === 'environment' ? '环境名称' : '项目名称'}
      value={edit.name} limit={100} change={name => { action.clear(); setEdit({ ...edit, name }) }}
      busy={action.busy} error={action.error} submit={save} close={() => { setEdit(undefined); action.clear() }} />}
    {lookup && <Modal open title="引用授权" footer={null} onCancel={() => setLookup(undefined)}>
      {!lookup.length && <LoadState state="empty" />}
      {lookup.map(m => <div className={s.row} key={m.memberId}><CopyableID value={m.memberId} label="复制成员编号" />
        {m.objects.flatMap(o => o.actions).join('、')}</div>)}
    </Modal>}
    {review && current && <ProjectReview client={client} project={current} review={review}
      close={() => setReview(undefined)} saved={changed} />}
  </div>
}
