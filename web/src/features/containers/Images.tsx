import { useEffect, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import { ArrowLeftOutlined, HistoryOutlined, SettingOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerOperation, ContainerPage, Project } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'
import { useProjectAddress, useProjectTarget } from '../../patterns/projectTarget'
import { requestLeave } from '../../patterns/useDraft'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, PageHeader, Panel } from '../../ui'
import { stage, Summary } from './Common'
import CopyableID from '../../patterns/CopyableID'
import { DockerAccess } from './DockerAccess'
import ImageAction, { type ImagePlan } from './ImageAction'
import DockerFleet from './DockerFleet'
import { ArchiveDistribution } from './ImageTools'
import { BundleDownload } from './ArchiveBundle'
import ImageInventory from './ImageInventory'
import ImageTransfers from './ImageTransfers'
import RecordView from './Record'
import RegistrySettings, { ProjectRegistry, validTag } from './RegistrySettings'
import s from '../../patterns/Fields.module.css'
import css from './Images.module.css'

const imageKinds = new Set(['registry_copy', 'image_distribution', 'export', 'import', 'pull', 'push', 'tag', 'untag', 'remove', 'build', 'dockerfile', 'deploy', 'archive', 'create', 'protect_image','unprotect_image','protect_volume','unprotect_volume','remove_volume','recreate','recover'])
const canImport = (item: ContainerOperation) => item.kind === 'export' && item.state === 'success' && !!item.packageId
const views = ['local', 'registry', 'settings', 'records', 'project-registry', 'project-settings']
const identifier = /^[A-Za-z0-9_.:-]{1,128}$/

function Records({ page, offset, move, open, client, reload }: {
  page: ContainerPage; offset: number; move: (n: number) => void
  open: (id: string) => void; client: Client; reload: () => void
}) {
  const rows = page.items.filter(item => imageKinds.has(item.kind))
  return <Panel title="镜像操作记录" extra={<div className={s.actions}>
    <BundleDownload client={client} items={rows} /><Button onClick={reload}>刷新记录</Button>
  </div>}>
    <div className={s.stack}>
      {!rows.length && <span className={s.muted}>{offset || page.more ? '这一批项目记录中没有镜像操作。' : '此项目还没有镜像操作。'}</span>}
      <div>{rows.map(item => <div className={s.row} key={item.id}>
        <Summary item={item} />
        {page.canImage && canImport(item) &&
          <ArchiveDistribution client={client} item={item} hosts={page.targets} open={open} changed={reload}/>}
        <Button onClick={() => open(item.id)}>查看详情</Button>
      </div>)}</div>
      {(!!offset || page.more) && <div className={s.actions}>
        <Button disabled={!offset} onClick={() => move(offset - 50)}>上一批</Button>
        <Button disabled={!page.more} onClick={() => move(offset + 50)}>下一批</Button>
      </div>}
    </div>
  </Panel>
}

function Main({ client, project, picker, fleet }: { client: Client; project: Project; picker: React.ReactNode; fleet: React.ReactNode }) {
  const { params, replaceQuery } = useNavigation()
  const [offset, move] = useState(0)
  const [plan, prepare] = useState<ImagePlan>()
  const id = params.get('operation') ?? ''
  const targetId = params.get('target') ?? ''
  const image = params.get('image') ?? ''
  const tag = params.get('tag') ?? ''
  const view = params.get('view') ?? 'local'
  const records = view === 'records' || !!id
  const projectSource = view === 'project-settings' || view === 'project-registry'
  const invalid = ['operation', 'target', 'image', 'view', 'tag'].some(k => params.getAll(k).length > 1) ||
    !views.includes(view) || projectSource && (params.has('target') || params.has('image') || params.has('operation')) || params.has('operation') && !identifier.test(id) ||
    params.has('target') && !identifier.test(targetId) ||
    params.has('tag') && (!validTag.test(tag) || params.has('operation') ||
      (view !== 'project-registry' && (view !== 'registry' || !targetId))) ||
    params.has('image') && (!targetId || !/^sha256:[0-9a-f]{64}$/.test(image) || view !== 'local')
  const { data: page, error, reload } = useQuery(client, 'containerList', {
    projectId: project.id, id, offset: view === 'records' && !id ? offset : 0,
  }, !invalid)

  const hosts = page?.targets ?? []
  const host = targetId ? hosts.find(h => h.targetId === targetId) : hosts[0]
  const item = id ? page?.items[0] : undefined
  const canUseRegistry = host?.stage === 'test' && !host.disabledImages && page?.canImage
  const badHost = !records && page && (targetId && !host || (view === 'registry' || view === 'settings') &&
    (!targetId || !canUseRegistry || view === 'registry' && !host?.registry))
  const badRecord = id && page && (!item || item.id !== id || !imageKinds.has(item.kind))
  const access = <DockerAccess client={client} projectId={project.id} />

  function go(mode: string, server?: ContainerHost, selected = '', operation = '') {
    prepare(undefined)
    replaceQuery(q => {
      for (const k of ['operation', 'image', 'target', 'view', 'tag']) q.delete(k)
      q.set('project', project.id)
      if (mode !== 'local') q.set('view', mode)
      if (server) q.set('target', server.targetId)
      if (selected) q.set('image', selected)
      if (operation) q.set('operation', operation)
    })
  }
  function open(value: string) {
    go('records', host, '', value)
    if (id === value) reload()
  }
  function show(mode: string, next?: ContainerHost) {
    requestLeave(() => go(mode, next))
  }
  const registries = hosts.filter(h => !h.disabledImages && h.registry && h.stage === 'test' && page?.canImage)
  const sources = [
    { label: '服务器', options: hosts.map(h => ({
      value: 'local:' + h.targetId, label: '服务器 · ' + h.name + ' · ' + stage(h),
    })) },
    ...(registries.length ? [{ label: '镜像仓库', options: registries.map(h => ({
      value: 'registry:' + h.targetId, label: '仓库 · ' + h.registry + ' → ' + h.name,
    })) }] : []),
  ]

  return <>
    <PageHeader title="镜像管理" actions={<>
      {fleet}
      {page?.canImage && <ImageTransfers key={project.id} projectId={project.id} client={client} hosts={hosts} open={open} changed={reload} />}
      <PageLink to="containers" label="容器与应用迁移" params={{ project: project.id, ...(host ? { target: host.targetId } : {}) }} />
      {!records && !projectSource && page?.canImage && <Button onClick={() => show('project-registry')}>项目镜像仓库</Button>}
      {records || projectSource ? <Button icon={<ArrowLeftOutlined />} onClick={() => show('local', host)}>返回镜像管理</Button> :
        <Button icon={<HistoryOutlined />} onClick={() => { move(0); show('records', host) }}>操作记录</Button>}
    </>} />
    <Panel>
      <div className={css.sources}>
        {picker}
        {projectSource && page?.canImage && <div className={s.actions}>
          <Button type={view === 'project-registry' ? 'primary' : 'default'} onClick={() => show('project-registry')}>浏览镜像仓库</Button>
          <Button type={view === 'project-settings' ? 'primary' : 'default'} onClick={() => show('project-settings')}>项目仓库配置</Button>
        </div>}
        {!records && !projectSource && !!hosts.length && <>
          <div className={s.field}>镜像来源
            <Select aria-label="镜像来源" placeholder="选择服务器或镜像仓库" showSearch={{ optionFilterProp: 'label' }}
              options={sources} value={host && !badHost ? (view === 'registry' ? 'registry:' : 'local:') + host.targetId : undefined}
              onChange={(value: string) => {
                const server = hosts.find(h => h.targetId === value.slice(value.indexOf(':') + 1))
                if (server) show(value.startsWith('registry:') ? 'registry' : 'local', server)
              }} />
          </div>
          <div className={s.actions}>
            {access}
            {canUseRegistry && (view === 'settings'
              ? <Button onClick={() => show('local', host)}>返回服务器</Button>
              : <Button icon={<SettingOutlined />} onClick={() => show('settings', host)}>仓库配置</Button>)}
          </div>
        </>}
      </div>
    </Panel>
    {invalid || badHost || badRecord ?
      <Alert type="warning" title="镜像来源或记录不可用，请重新选择。"
        action={<Button onClick={() => go('local')}>重选来源</Button>} /> :
      error ? <NextStep kind="error" message={error} retry={reload} /> :
      !page ? <LoadState state="loading" /> :
      item ? <>
        <RecordView hosts={hosts} open={open} client={client} item={item} back={() => show('records', host)} reload={reload} quick={false} consumed={() => {}} />
        {page.canImage && canImport(item) &&
          <div><ArchiveDistribution key={item.id} client={client} open={open} hosts={hosts} item={item} changed={reload}/></div>}
      </> :
      records ? <Records page={page} offset={offset} move={move} open={open} client={client} reload={reload} /> :
      projectSource ? (page.canImage ?
        <ProjectRegistry key={JSON.stringify([project.id, view, tag])} initialTag={tag} client={client} projectId={project.id}
          mode={view === 'project-settings' ? 'settings' : 'list'}
          changed={() => { go('project-registry'); reload() }} /> :
        <NextStep kind="readonly" message="请先申请项目镜像管理权限。" />) :
      !host ? <Panel title="接入镜像来源">
        <div className={s.stack}>
          {page.canImage && <><strong>镜像仓库</strong>
            <div>先添加项目仓库，即可浏览标签、核验摘要。拉取或推送时再接入服务器。</div>
            <div><Button type="primary" onClick={() => show('project-settings')}>配置项目镜像仓库</Button></div>
          </>}
          <strong>服务器镜像</strong>
          <div>接入项目的 Docker 主机后，可以管理本机镜像、导入离线归档和分发镜像。</div>
          <div className={s.actions}>
            {access}
            <PageLink to="servers" label="服务器管理" />
          </div>
          <span className={s.muted}>在服务器的 Docker 接入设置中关联当前项目，无需先创建部署目标。</span>
        </div>
      </Panel> :
      view === 'settings' || view === 'registry' ?
        <RegistrySettings key={JSON.stringify([host, view, tag])} initialTag={tag} client={client} host={host} canImage={page.canImage}
          changed={() => { go('local', host); reload() }} mode={view === 'registry' ? 'list' : 'settings'}
          onPull={(tag, manifest) => prepare({ kind: 'pull', host, tag, manifest })} /> :
        <ImageInventory key={JSON.stringify(host)} client={client} page={page} host={host}
          open={open} changed={reload} current={image} select={next => go('local', host, next)}
          registry={settings => show(settings || !host.registry ? 'settings' : 'registry', host)} prepare={prepare} />}
    {page?.canImage && plan && <ImageAction client={client} plan={plan} close={() => prepare(undefined)} open={open} />}
  </>
}

export default function Images({ client, account, generation }: Context) {
  const { params, replaceQuery } = useNavigation()
  const canRead = account.scoped.includes('projects.read')
  const [target, selectProject] = useProjectTarget(['target', 'image', 'operation', 'view', 'tag'].some(k => params.has(k)))
  const detail = useQuery(client, 'projectDetail', { id: target ?? '' }, !!target && canRead)
  useProjectAddress(target, detail.data?.project, !canRead || !!detail.error)
  const [initial, choose] = useState<Project>()
  const [filter, search] = useState('')
  const [keyword, find] = useState('')
  const { data, error, reload } = useQuery(client, 'projectSearch', { keyword, offset: 0, limit: 100 }, canRead)
  useEffect(() => {
    const timer = window.setTimeout(() => find(filter.trim()), 200)
    return () => window.clearTimeout(timer)
  }, [filter])
  useEffect(() => {
    if (target === undefined && !keyword && data) choose(old => old ?? data.items[0])
  }, [target, keyword, data])
  const project = target === undefined ? initial : detail.data?.project
  const options = data?.items ?? []
  const fleet = <DockerFleet key={generation} client={client} account={account} />
  const picker = <div className={s.field}>所属项目
    <Select aria-label="选择项目" placeholder="查找已授权的项目" value={project?.id}
      loading={canRead && !data && !error} showSearch={{ filterOption: false, onSearch: search }}
      options={(project && !options.some(v => v.id === project.id) ? [project, ...options] : options)
        .map(v => ({ value: v.id, label: v.name }))}
      onChange={id => requestLeave(() => {
        replaceQuery(q => { q.delete('target'); q.delete('view'); q.delete('image'); q.delete('tag'); q.delete('operation') })
        selectProject(id)
      })} />
    {project && <span className={s.muted}>项目编号 <CopyableID value={project.id} label="复制项目编号" /></span>}
    {error && <NextStep kind="error" message={error} retry={reload} />}
  </div>
  return <div className={s.stack}>
    {project && !project.retired ? <Main key={project.id + ':' + generation} client={client} project={project} picker={picker} fleet={fleet} /> :
      <>
        <PageHeader title="镜像管理" actions={fleet} />
        <Panel>{picker}</Panel>
        {!canRead || target === null || detail.error || project?.retired ?
          <NextStep kind="readonly" message="项目不可用，请重新选择并核对项目与容器权限。" /> :
          !!target || !data && !error ? <LoadState state="loading" /> :
          <NextStep kind="required" message="选择项目管理镜像仓库，或直接进入服务器管理查看本机镜像。"
            action={<><PageLink to="servers" label="服务器管理" /><PageLink to="projects" label="前往项目管理" /></>} />}
      </>}
  </div>
}
