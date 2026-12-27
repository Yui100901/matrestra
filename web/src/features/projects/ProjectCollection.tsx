import { flushSync } from 'react-dom'
import { useDraft } from '../../patterns/useDraft'
import { useEffect, useLayoutEffect, useState } from 'react'
import { Alert, Button, Input, Pagination, Segmented, Select } from 'antd'
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons'
import type { Project, ProjectChange } from '../../api/generated'
import { LoadState, PageHeader } from '../../ui'
import NameEditor from '../../patterns/NameEditor'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { useListPosition } from '../../patterns/visits'
import type { Context } from '../account/Workspace'
import ProjectCard, { type ProjectAction } from './ProjectCard'
import ProjectReview, { type Review } from './ProjectReview'
import { projectPanels, requestedSection } from './projectSections'
import { useCreateProject } from './useCreateProject'
import s from '../../patterns/Fields.module.css'
import c from './Collection.module.css'

const preference = 'matrestra.projects.view.v1'
function preferred() {
  try { return localStorage.getItem(preference) === 'list' ? 'list' : 'cards' }
  catch { return 'cards' }
}

type Edit = { title: string; name: string; action: 'rename' | 'edit' | 'create'; project?: Project; description?: string }
const create: Edit = { title: '新建项目', name: '', action: 'create' }
const limit = 12

export default function ProjectCollection({ client, account, deleted = false }: Context & { deleted?: boolean }) {
  const { params, links, memory, workspace, replaceQuery, navigate } = useNavigation()
  const source = params.getAll('from').length === 1 && params.get('from')
  const back = links.find(v => source === 'scenes' && v.id === source)
  const canRead = account.scoped.includes('projects.read')
  const canCreate = account.permissions.includes('projects.create')
  const starting = canCreate && !!back && params.getAll('create').length === 1 && params.get('create') === '1'
  const section = requestedSection(params)
  const invalid = !deleted && (params.has('project') || section === '')
  const [layout, display] = useState(preferred)
  const [edit, setEdit] = useState<Edit | undefined>(() => starting ? create : undefined)
  useDraft(!!edit && (edit.name !== (edit.project?.name ?? '') ||
    edit.action !== 'rename' && (edit.description ?? '') !== (edit.project?.description ?? '')))
  const [review, setReview] = useState<(Review & { project: Project })>()
  const [notice, announce] = useState(deleted ? '已删除项目，共享资源已保留' : '')
  const [query, search] = useState(() => ({
    keyword: memory.filters?.keyword ?? '', filter: memory.filters?.filter ?? '',
    order: memory.filters?.order ?? 'updated', offset: memory.filters?.offset ?? 0,
  }))
  const [keyword, type] = useState(query.keyword)
  const list = useQuery(client, 'projectSearch', { ...query, limit, cards: true }, canRead)
  const graphs = useRead(client, 'graphList', canRead && account.scoped.includes('engine.read') &&
    !!list.data?.items.some(v => v.card?.delivery))
  const grants = useRead(client, 'capabilities', canRead && account.scoped.includes('projects.manage'))
  const manageable = new Set(grants.data?.objects.filter(o =>
    o.module === 'projects' && o.actions.includes('projects.manage')).map(o => o.id))
  const action = useAction()
  const creation = useCreateProject(client, canRead)
  const total = list.data?.total
  const outOfRange = total !== undefined && query.offset > 0 && query.offset >= total
  useListPosition(memory, !!list.data && !outOfRange, query)
  useLayoutEffect(() => {
    if (params.has('project')) workspace.project = null
    if (starting) replaceQuery(q => q.delete('create'))
  }, [params, starting, replaceQuery, workspace])
  useEffect(() => {
    if (outOfRange && total !== undefined) {
      search(q => ({ ...q, offset: Math.max(0, Math.floor((total - 1) / limit) * limit) }))
    }
  }, [outOfRange, total])

  function refresh() { action.clear(); list.reload(); void grants.reload() }
  function filter(next: Partial<typeof query>) { search(q => ({ ...q, offset: 0, ...next })) }
  function open(p: Project) {
    const q = new URLSearchParams({ project: p.id })
    if (section) { q.set('tab', 'delivery'); q.set('panel', section) }
    if (back) q.set('from', back.id)
    navigate('/console/projects?' + q)
  }
  function editing(next?: Edit) {
    action.clear()
    if (next) creation.clear()
    else creation.reset()
    setEdit(next)
  }
  function saved(p: Project) {
    // Release the modal's leave guard before opening the newly saved project.
    flushSync(() => setEdit(undefined))
    setReview(undefined)
    if (p.retired && workspace.project === p.id) workspace.project = null
    if (edit?.action === 'create' && canRead) { open(p); return }
    announce(p.retired ? '已删除项目，共享资源已保留' : p.name + ' 已保存 · 修订 ' + p.revision)
    refresh()
  }
  function save() {
    if (!edit) return
    const name = edit.name.trim()
    const p = edit.project
    if (!p || edit.action === 'create') {
      void action.run(() => creation.create(name, saved, edit.description?.trim()))
      return
    }
    const change: ProjectChange = { action: edit.action, projectId: p.id, revision: p.revision, name,
      description: edit.action === 'edit' ? edit.description?.trim() : undefined }
    void action.run(async () => saved(await client.call('projectApply', { change, token: '' })))
  }
  function operate(project: Project, key: ProjectAction) {
    if (key !== 'delete') {
      editing({ action: key, project, name: project.name, description: project.description,
        title: key === 'rename' ? '修改项目名称' : '编辑项目信息' })
      return
    }
    const change = { action: key, projectId: project.id, revision: project.revision }
    void action.run(async () => setReview({ project, change, impact: await client.call('projectPreview', change) }))
  }

  return <div className={s.stack}>
    <PageHeader title="项目管理" description={section ? '选择一个项目，继续查看「' + projectPanels[section] + '」。' : undefined}
      actions={<>
        {canCreate && <Button aria-label="新建项目" type="primary" icon={<PlusOutlined />} onClick={() => editing(create)}>新建项目</Button>}
      </>} />
    {back && <div className={s.actions}><PageLink to={back.id} label={'返回' + back.label} /></div>}
    {notice && <Alert type="success" title={notice} closable={{ onClose: () => announce('') }} />}
    {canRead && invalid && <Alert type="warning" showIcon title="当前项目不可用或链接不明确，请重新选择项目。" />}
    {action.error && !edit && <Alert type="error" showIcon title={action.error} />}
    {!canRead ? <NextStep kind="readonly" message="查看和管理已建项目需要项目读取权限。请联系管理员分配。" /> : <>
      <div className={c.toolbar}>
        <Input.Search aria-label="搜索项目" placeholder="搜索项目名称或编号" allowClear value={keyword}
          onChange={e => type(e.target.value)} onSearch={value => filter({ keyword: value.trim() })} />
        <Select aria-label="筛选项目" value={query.filter} onChange={value => filter({ filter: value })}
          options={[{ value: '', label: '全部项目' }, { value: 'configured', label: '已有环境' }, { value: 'empty', label: '暂无环境' }]} />
        <Select aria-label="项目排序" value={query.order} onChange={order => filter({ order })}
          options={[{ value: 'updated', label: '最近更新' }, { value: 'name', label: '名称升序' }, { value: 'name_desc', label: '名称降序' }]} />
        <Button aria-label="刷新" title="刷新" icon={<ReloadOutlined />} onClick={refresh} />
        <Segmented aria-label="项目显示方式" value={layout} onChange={value => {
          display(value)
          try { localStorage.setItem(preference, value) } catch { /* Current view still works. */ }
        }} options={[{ label: '卡片', value: 'cards' }, { label: '列表', value: 'list' }]} />
      </div>
      <div className={c.view}>
        <span className={s.muted} role="status">{list.data && '可见项目 ' + list.data.total + ' 个'}</span>
        {graphs.error && <Button type="link" size="small" onClick={graphs.reload}>重新加载执行链</Button>}
      </div>
      {(list.error || grants.error) && <NextStep kind="error" message={list.error || grants.error} retry={refresh} />}
      {(!list.data || outOfRange) && !list.error && <LoadState state="loading" />}
      {list.data && !outOfRange && (list.data.items.length ? <>
        <div className={layout === 'list' ? c.list : c.cards}>
          {list.data.items.map(p => <ProjectCard key={p.id} project={p} manage={manageable.has(p.id)}
            chains={p.card?.delivery ? graphs.data?.filter(v => v.projectId === p.id) : undefined}
            busy={action.busy} open={() => open(p)} action={key => operate(p, key)} />)}
        </div>
        <Pagination simple hideOnSinglePage total={list.data.total} current={query.offset / limit + 1}
          pageSize={limit} showSizeChanger={false} onChange={n => filter({ offset: (n - 1) * limit })} />
      </> : query.keyword || query.filter ?
        <NextStep kind="filtered" clear={() => { type(''); filter({ keyword: '', filter: '' }) }} /> :
        canCreate ? <NextStep kind="empty" message="新建项目后即可登记仓库、配置环境变量和关联资源。"
          action={<Button onClick={() => editing(create)}>创建第一个项目</Button>} /> :
          <NextStep kind="readonly" message="请联系管理员分配可读项目，或申请创建项目权限。" />)}
    </>}
    {edit && <NameEditor title={edit.title} label="项目名称" value={edit.name} limit={100}
      change={name => editing({ ...edit, name })} busy={action.busy} error={action.error}
      action={creation.duplicate ? '仍然创建同名项目' : '保存'} submit={save} close={() => editing()}>
      {creation.duplicate && <Alert type="warning" showIcon title="已有同名项目。可以换个名称，或保留同名并通过编号区分。" />}
      {edit.action !== 'rename' && <label className={s.field}>项目说明
        <Input aria-label="项目说明" maxLength={500} value={edit.description ?? ''} disabled={action.busy}
          onChange={e => editing({ ...edit, description: e.target.value })} />
      </label>}
    </NameEditor>}
    {review && <ProjectReview client={client} project={review.project} review={review}
      close={() => setReview(undefined)} saved={saved} />}
  </div>
}
