import ProjectSetup from './ProjectSetup'
import NameEditor from '../../patterns/NameEditor'
import CopyableID from '../../patterns/CopyableID'
import { Suspense, useEffect, useState } from 'react'
import { features } from '@features'
import { Alert, Button, Input, Modal, Pagination, Select } from 'antd'
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons'
import type { Capabilities, Project, ProjectChange, ProjectDetail, ProjectEnvironment, ProjectImpact, ProjectLink, ProjectPage, Resource } from '../../api/generated'
import { reason } from '../../api/client'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import { useProjectAddress, useProjectTarget } from '../../patterns/projectTarget'
import NextStep from '../../patterns/NextStep'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import Sensitive from '../../patterns/Sensitive'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = {
  READ: '读取', LOG: '日志', SUBSCRIBE: '订阅', CONTROL: '控制', AUTOMATE: '自动化',
}
const titles: Record<string, string> = { link: '建立资源引用', unlink: '解除资源引用', delete: '删除项目' }
type Review = { change: ProjectChange; impact: ProjectImpact }
type Edit = { action: 'create' | 'rename' | 'environment'; title: string; name: string; env?: ProjectEnvironment }

export default function Projects(props: Context) {
  const { params } = useNavigation()
  if (params.getAll('create').length === 1 && params.get('create') === 'setup' &&
    props.account.permissions.includes('projects.create') && props.account.scoped.includes('projects.read')) {
    return <ProjectSetup {...props} />
  }
  return <ProjectWorkspace {...props} />
}

function ProjectWorkspace({ client, account }: Context) {
  const canRead = account.scoped.includes('projects.read')
  const has = (point: string) => account.permissions.includes(point)
  const { params, links, replaceQuery, memory } = useNavigation()
  const source = params.get('from')
  const back = links.find(v => (source === 'scenes' || source === 'delivery') && v.id === source)
  const starting = has('projects.create') && !!back && params.get('create') === '1'
  const [pinned, pin] = useProjectTarget()
  const [keyword, type] = useState(memory.filters?.keyword ?? '')
  const create: Edit = { action: 'create', title: '新建项目', name: '' }
  const grants = useRead(client, 'capabilities', canRead)
  const action = useAction()
  const [query, search] = useState({ keyword, offset: memory.filters?.offset ?? 0, limit: 12 })
  const [list, setList] = useState<ProjectPage>()
  useListPosition(memory, !!list, { keyword: query.keyword, offset: query.offset })
  const [selected, select] = useState(canRead ? pinned ?? '' : '')
  const [detail, show] = useState<ProjectDetail>()
  const [revision, update] = useState(0)
  const [error, fail] = useState('')
  const [edit, setEdit] = useState<Edit | undefined>(() => starting ? create : undefined)
  const [review, setReview] = useState<Review>()
  const [lookup, setLookup] = useState<Capabilities[]>()
  const [options, setOptions] = useState<Resource[]>([])
  const [target, setTarget] = useState('')
  const [env, setEnv] = useState('')
  const [entry, setEntry] = useState('panel')
  const [fields, setFields] = useState<string[]>(['summary'])
  const [notice, notify] = useState('')
  const current = detail?.project.id === selected ? detail.project : undefined
  useProjectAddress(pinned, current, !canRead || !!error)
  useEffect(() => {
    if (!starting) return
    // Back navigation after a successful save should not reopen a blank form.
    replaceQuery(query => query.delete('create'))
  }, [starting, replaceQuery])
  function refresh() { action.clear(); update(n => n + 1); void grants.reload() }
  function filter(keyword: string) {
    type(keyword)
    search({ ...query, keyword, offset: 0 })
  }
  const allowed = (point: string) => grants.data?.objects.some(v => v.module === 'projects' && v.id === current?.id && v.actions.includes(point))

  useEffect(() => {
    setEntry('panel')
    setFields(['summary'])
    setReview(undefined)
    setEdit(edit => edit?.action === 'create' ? edit : undefined)
  }, [selected])

  useEffect(() => {
    if (!canRead) return
    let active = true
    fail('')
    void client.call('projectSearch', query).then(result => {
      if (!active) return
      setList(result)
      select(id => pinned === undefined ? (result.items.some(p => p.id === id) ? id : result.items[0]?.id ?? '') : pinned ?? '')
    }).catch(err => { if (active) { setList(undefined); select(''); fail(reason(err)) } })
    return () => { active = false }
  }, [client, canRead, query, revision, pinned])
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
    if (p.retired) { select(''); pin(null) }
    else {
      if (edit?.action === 'create' && canRead) {
        type('')
        search({ keyword: '', offset: 0, limit: query.limit })
        pin(p.id)
      }
      select(canRead ? p.id : '')
    }
    notify(p.retired ? '已删除项目，共享资源已保留' : p.name + ' 已保存 · 修订 ' + p.revision)
    update(v => v + 1)
    void grants.reload()
  }
  function save() {
    if (!edit) return
    const creating = edit.action === 'create'
    const change: ProjectChange = {
      action: edit.action, name: edit.name.trim(), projectId: creating ? '' : selected,
      revision: creating ? 0 : current?.revision ?? 0,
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
    <PageHeader title="项目工作台" description="按项目维护环境和资源引用，每种使用权限单独授予。"
      actions={<>
        <Button icon={<ReloadOutlined />} onClick={refresh}>刷新</Button>
        {has('projects.create') && canRead && <PageLink to="projects" params={{ create: 'setup' }} label="初始化项目" />}
        {has('projects.create') && <Button aria-label="新建项目" type="primary" icon={<PlusOutlined />} onClick={() => setEdit(create)}>新建项目</Button>}
      </>} />
    {notice && <Alert type="success" title={notice} closable={{ onClose: () => notify('') }} />}
    {back && <div className={s.actions}>
      {current && <span className={s.wrap}>已选择「{current.name}」</span>}
      <PageLink to={back.id} params={current ? { project: current.id } : undefined}
        label={current ? '返回' + back.label + '并选中' : '返回' + back.label} />
    </div>}
    {canRead && (pinned === null || (pinned && error)) && <Alert type="warning" title="当前项目不可用或链接不明确，请重新选择项目。" />}
    {(error || grants.error) && <NextStep kind="error" message={error || grants.error} retry={refresh} />}
    {action.error && !edit && <Alert type="error" title={action.error} />}
    {!canRead && <NextStep kind="readonly" message="查看和管理已建项目需要项目读取权限。请联系管理员分配。" />}
    {canRead && <div className={s.columns}>
      <Panel title="可见项目">
        <Input.Search aria-label="搜索项目" placeholder="按名称搜索" allowClear value={keyword} onChange={e => type(e.target.value)} onSearch={filter} />
        {list?.items.map(p => <div className={s.row} key={p.id} data-list-row={p.id}>
          <Button type={selected === p.id ? 'primary' : 'text'} aria-pressed={selected === p.id} disabled={action.busy}
            style={{ whiteSpace: 'normal', height: 'auto', maxWidth: '100%' }}
            onClick={() => { pin(p.id); select(p.id); action.clear(); fail(''); setLookup(undefined); setReview(undefined) }}>{p.name}</Button>
          <span className={s.muted}>修订 {p.revision}</span>
        </div>)}
        {list && !list.items.length && (query.keyword || query.offset ?
          <NextStep kind="filtered" clear={() => filter('')} /> : has('projects.create') ?
            <NextStep kind="empty" message="创建项目后可添加环境和引用资源。"
              action={<Button onClick={() => setEdit(create)}>创建第一个项目</Button>} /> :
            <NextStep kind="readonly" message="请联系管理员分配可读项目，或申请创建项目权限。" />)}
        {list && <Pagination simple hideOnSinglePage total={list.total} current={query.offset / query.limit + 1}
          pageSize={query.limit} onChange={n => search({ ...query, offset: (n - 1) * query.limit })} />}
      </Panel>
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
    </div>}
    {edit && <NameEditor title={edit.title} label={edit.action === 'environment' ? '环境名称' : '项目名称'}
      value={edit.name} limit={100} change={name => { action.clear(); setEdit({ ...edit, name }) }}
      busy={action.busy} error={action.error} submit={save} close={() => { setEdit(undefined); action.clear() }} />}
    {lookup && <Modal open title="引用授权" footer={null} onCancel={() => setLookup(undefined)}>
      {!lookup.length && <LoadState state="empty" />}
      {lookup.map(m => <div className={s.row} key={m.memberId}><CopyableID value={m.memberId} label="复制成员编号" />
        {m.objects.flatMap(o => o.actions).join('、')}</div>)}
    </Modal>}
    {review && current && review.change.projectId === current.id && <Sensitive client={client} title={titles[review.change.action] ?? '核对项目变更'} danger="变更会影响项目内的关联，共享资源仍由原模块保管。"
      verify={proof => client.call('projectReview', { change: review.change, proof })}
      submit={async token => changed(await client.call('projectApply', { change: review.change, token }))}
      close={() => setReview(undefined)}>
      <p>{current?.name} · 下一修订 {review.impact.nextRevision}</p>
      {review.impact.resource && <p>{review.impact.resource.name} · 能力版本 {review.impact.capability} · {review.change.fields?.join('、')}</p>}
      <p>涉及 {review.impact.environments.length} 个环境、{review.impact.references.length} 条引用、{review.impact.grants} 条授权和 {review.impact.scenes.length} 个场景。</p>
      {review.impact.references.map(id => <div key={id}><CopyableID value={id} label="复制引用编号" /></div>)}
    </Sensitive>}
  </div>
}
