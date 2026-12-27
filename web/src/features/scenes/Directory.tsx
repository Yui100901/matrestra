import { useState } from 'react'
import { Button, Input, Pagination, Select } from 'antd'
import type { Account, SceneInstance, SceneTemplate } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useRead } from '../../patterns/useRead'
import { useListPosition } from '../../patterns/visits'
import NextStep from '../../patterns/NextStep'
import { Panel, Status } from '../../ui'
import { has } from '../inventory/labels'
import { current, templateFor, type Data } from './common'
import CopyableID from '../../patterns/CopyableID'
import css from './Editor.module.css'
import s from '../../patterns/Fields.module.css'

const size = 12

export function Requirements({ client, detail, account }: Data & { account: Account }) {
  const id = detail.project.id
  const grants = useRead(client, 'capabilities', !detail.environments.length && has(account, 'projects.manage'))
  const manage = grants.data?.objects.some(v => v.module === 'projects' && v.id === id && v.actions.includes('projects.manage'))
  if (detail.environments.length) return null
  return grants.error ? <NextStep kind="error" message={grants.error} retry={grants.reload} /> :
    manage ? <NextStep kind="required" message="绑定场景实例需要先为项目添加环境。"
      action={<PageLink to="projects" params={{ from: 'scenes', project: id }} label="前往设置环境" />} /> :
      <NextStep kind="required" message="绑定场景实例需要环境，请联系有项目管理权限的成员添加。" />
}

export function bindingNames(data: Data, v: SceneInstance) {
  return v.bindings?.map(b => data.detail.references.find(r => r.id === b.reference)?.resource.name ?? b.target) ?? []
}

function InstanceCard({ data, item: v }: { data: Data; item: SceneInstance }) {
  const t = templateFor(data.catalog.templates, v)
  const names = bindingNames(data, v)
  const operations = data.catalog.operations.filter(o => o.ref.instanceId === v.id && current(v, o))
  const flows = operations.filter(o => o.kind === 'flow')
  return <article aria-label={v.name} className={css.card} data-list-row={v.id}>
    <div className={s.actions}><h3 className={s.grow}>{v.name}</h3>
      <Status tone={v.disabled ? 'neutral' : 'success'}>{v.disabled ? '已停用' : '已绑定'}</Status></div>
    <div>{data.detail.environments.find(e => e.id === v.environment)?.name ?? '环境不可见'} · {t?.name ?? '模板不可见'} v{v.templateVersion}</div>
    <div>绑定修订 {v.revision} · {names.length ? names.slice(0, 3).join('、') +
      (names.length > 3 ? ' 等 ' + names.length + ' 台' : '') : '无设备绑定'}</div>
    <span className={s.muted}>生效操作 {operations.length} 项{flows.length > 0 &&
      ' · ' + flows.slice(0, 3).map(o => o.name + ' · 流程 v' + o.graphVersion).join('、')}</span>
    <CopyableID value={v.id} label="复制实例编号" />
    <div className={s.actions}>
      <PageLink to="scenes" params={{ project: v.projectId, scene: v.id }} label="场景详情" />
      <PageLink to="scenes" params={{ project: v.projectId, scene: v.id, view: 'history' }} label="调用记录" />
    </div>
  </article>
}

function TemplateCard({ item: t }: { item: SceneTemplate }) {
  return <article aria-label={t.name} className={css.card} data-list-row={t.id}>
    <h3>{t.name} · v{t.version}</h3>
    <div>{t.roles?.length ? t.roles.map(r => r.key + ' × ' + r.count + ' · v' + r.capability).join('、') : '纯流程'}</div>
    <span className={s.muted}>{t.inputs?.length ?? 0} 项输入 · {t.outputs?.length ?? 0} 项输出</span>
    <CopyableID value={t.id} label="复制模板编号" />
    <div><PageLink to="scenes" params={{ project: t.projectId, template: t.id, version: String(t.version) }}
      label="模板详情" /></div>
  </article>
}

export default function Directory({ data, account }: { data: Data; account: Account }) {
  const { memory, navigate, links } = useNavigation()
  const { catalog, detail } = data
  const project = detail.project.id
  const [templates, switchTab] = useState(memory.filters?.kind ? memory.filters.kind === 'template' :
    !catalog.instances.length && !!catalog.templates.length)
  const [keyword, find] = useState(memory.filters?.keyword ?? '')
  const [filter, choose] = useState(memory.filters?.filter ?? '')
  const [page, jump] = useState(memory.filters?.offset ?? 1)
  const q = keyword.trim().toLowerCase()
  const latest = [...new Map([...catalog.templates].reverse().map(t => [t.id, t])).values()].reverse()
  const list = templates ? latest.filter(t => (t.name + ' ' + t.id).toLowerCase().includes(q)) :
    catalog.instances.filter(v => (!filter || (filter === 'disabled') === v.disabled) &&
      [v.name, v.id, templateFor(catalog.templates, v)?.name, ...bindingNames(data, v)].join(' ').toLowerCase().includes(q))
  const currentPage = Math.min(page, Math.max(1, Math.ceil(list.length / size)))
  useListPosition(memory, true, { keyword, filter, offset: currentPage, kind: templates ? 'template' : 'scene' })
  function tab(next: boolean) {
    if (next === templates) return
    switchTab(next); find(''); choose(''); jump(1)
  }
  function create(kind: string) {
    navigate(links.find(l => l.id === 'scenes')!.href + '?' + new URLSearchParams({ project, create: kind }))
  }
  return <Panel title="项目场景" extra={<div className={s.actions}>
    {catalog.canDefine && <Button onClick={() => create('template')}>新建模板</Button>}
    {catalog.canBind && <Button type="primary" disabled={!catalog.templates.length || !detail.environments.length}
      onClick={() => create('instance')}>新建实例</Button>}
  </div>}>
    <div className={s.stack}>
      <div className={s.actions} role="group" aria-label="场景目录">
        <Button type={templates ? 'default' : 'primary'} aria-pressed={!templates} onClick={() => tab(false)}>
          场景实例 · {catalog.instances.length}</Button>
        <Button type={templates ? 'primary' : 'default'} aria-pressed={templates} onClick={() => tab(true)}>
          场景模板 · {latest.length}</Button>
      </div>
      <Requirements {...data} account={account} />
      {!catalog.templates.length ? <NextStep kind={catalog.canDefine ? 'required' : 'readonly'} message={catalog.canDefine ?
        '点击「新建模板」定义可复用的角色、输入和输出，再将模板绑定到实例。' : '请联系管理员添加模板，或申请本项目的模板定义权限。'} /> :
        <>
          <div className={s.actions}>
            <Input className={css.search} aria-label="搜索场景" value={keyword} allowClear
              placeholder={templates ? '模板名称或编号' : '场景、模板、设备或编号'} onChange={e => { find(e.target.value); jump(1) }} />
            {!templates && <Select aria-label="筛选场景状态" className={css.filter} value={filter}
              onChange={v => { choose(v); jump(1) }} options={[{ label: '全部状态', value: '' },
                { label: '已绑定', value: 'active' }, { label: '已停用', value: 'disabled' }]} />}
          </div>
          {!list.length && (keyword || filter ? <NextStep kind="filtered" clear={() => { find(''); choose(''); jump(1) }} /> :
            <span className={s.muted}>还没有可见实例。</span>)}
          <div className={css.directory}>
            {list.slice((currentPage - 1) * size, currentPage * size).map(item => 'templateId' in item ?
              <InstanceCard key={item.id} item={item} data={data} /> : <TemplateCard key={item.id} item={item} />)}
          </div>
          {list.length > size && <Pagination responsive showLessItems current={currentPage} pageSize={size}
            total={list.length} onChange={jump} showSizeChanger={false} />}
        </>}
    </div>
  </Panel>
}
