import NextStep from '../../patterns/NextStep'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import CopyableID from '../../patterns/CopyableID'
import { useEffect, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import type { ContainerOperation, Project } from '../../api/generated'
import type { Client } from '../../api/client'
import { requestLeave } from '../../patterns/useDraft'
import { LoadState, PageHeader, Panel } from '../../ui'
import { useProjectAddress, useProjectTarget } from '../../patterns/projectTarget'
import { useQuery } from '../../patterns/useQuery'
import type { Context } from '../account/Workspace'
import { Summary } from './Common'
import Inventory from './Inventory'
import DockerFleet from './DockerFleet'
import { DockerAccess } from './DockerAccess'
import RecordView from './Record'
import Transfer, { type Plan } from './Transfer'
import s from '../../patterns/Fields.module.css'

export function ProjectView({ client, project }: { client: Client, project: Project }) {
  const [offset, move] = useState(0)
  const { params, replaceQuery } = useNavigation()
  const id = params.get('operation') ?? ''
  const invalid = params.has('operation') && (params.get('project') !== project.id ||
    params.getAll('operation').length !== 1 || !/^[A-Za-z0-9_.:-]{1,128}$/.test(id))
  const [plan, prepare] = useState<Plan>()
  const [control, confirm] = useState('')
  const { data, error, reload } = useQuery(client, 'containerList', { projectId: project.id, offset: id ? 0 : offset, id }, !invalid)
  function open(next: string) {
    prepare(undefined)
    replaceQuery(q => {
      q.set('project', project.id)
      if (next) q.set('operation', next)
      else q.delete('operation')
    })
    if (next === id) reload()
  }
  const back = () => open('')
  if (invalid || error || (id && data && data.items[0]?.id !== id)) return <div className={s.stack}>
    <Alert type="error" title={error || '当前记录不可用，请刷新项目记录。'} />
    <Button onClick={back}>重新加载项目记录</Button>
  </div>
  if (!data) return <LoadState state="loading" />
  function restore(v: ContainerOperation) {
    if (data?.canRestore && v.kind === 'capture' && v.state === 'success' && v.packageId) {
      return () => prepare({ kind: 'restore', item: v, source: v.host })
    }
  }
  const item = data.items[0]
  if (plan) return <Transfer client={client} plan={plan} hosts={data.targets} back={() => prepare(undefined)} open={open} />
  if (id && item) return <RecordView hosts={data.targets} open={open} client={client} item={item} quick={control === item.id} consumed={() => confirm('')} back={back} reload={reload} restore={restore(item)} />
  return <>
    <DockerAccess client={client} projectId={project.id} />
    <Inventory client={client} project={project.id} page={data} review={id => { confirm(id); open(id) }} capture={(source, item) => prepare({ kind: 'capture', source, item })} />
    <Panel title="项目记录" extra={<Button onClick={reload}>刷新项目记录</Button>}>
      {!data.items.length && <span className={s.muted}>暂无容器操作、迁移或镜像记录</span>}
      {data.items.map(v => {
        const usePackage = restore(v)
        return <div key={v.id} className={s.row}>
          <Summary item={v} />
          <Button onClick={() => open(v.id)}>查看详情</Button>
          {usePackage && <Button onClick={usePackage}>恢复到新主机</Button>}
        </div>
      })}
      {(!!offset || data.more) && <div className={s.actions}>
        <Button disabled={!offset} onClick={() => move(offset - 50)}>上一批</Button>
        <Button disabled={!data.more} onClick={() => move(offset + 50)}>下一批</Button>
      </div>}
    </Panel>
  </>
}

export default function Containers({ client, generation, account }: Context) {
  const canRead = account.scoped.includes('projects.read')
  const { params, replaceQuery } = useNavigation()
  const [target, selectProject] = useProjectTarget(['operation', 'container', 'target'].some(k => params.has(k)))
  const detail = useQuery(client, 'projectDetail', { id: target ?? '' }, !!target && canRead)
  useProjectAddress(target, detail.data?.project, !canRead || !!detail.error)
  const [initial, choose] = useState<Project>()
  const project = target === undefined ? initial : detail.data?.project
  const [filter, search] = useState('')
  const [keyword, find] = useState('')
  const { data, error, reload } = useQuery(client, 'projectSearch', { keyword, offset: 0, limit: 100 }, canRead)
  useEffect(() => {
    const timer = window.setTimeout(() => find(filter.trim()), 200)
    return () => window.clearTimeout(timer)
  }, [filter])
  useEffect(() => {
    if (!keyword && data && target === undefined) choose(old => old ?? data.items[0])
  }, [keyword, data, target])
  const options = data?.items ?? []
  return <div className={s.stack}>
    <PageHeader title="容器管理" actions={<>
      <DockerFleet key={generation} client={client} account={account} />
      <PageLink to="servers" label="服务器管理" />
      <PageLink to="images" params={project ? { project:project.id } : {}} label="镜像管理" />
    </>} description="按项目和服务器查看 Docker 容器、镜像与卷，管理启停和应用迁移。" />
    <Panel title="项目范围">
      <div className={s.stack}>
        <Select aria-label="选择项目" showSearch={{ filterOption: false, onSearch: search }}
          loading={!data && !error} placeholder="查找已授权的项目" value={project?.id}
          options={(project && !options.some(v => v.id === project.id) ? [project, ...options] : options)
            .map(v => ({ label: v.name, value: v.id }))}
          onChange={id => {
            requestLeave(() => {
              replaceQuery(q => { q.delete('target'); q.delete('container') })
              selectProject(id)
            })
          }} />
        {error && <Alert type="error" title={error} action={<Button onClick={reload}>重试</Button>} />}
        {(!canRead || target === null || detail.error) && <Alert type="warning" title="当前项目不可用或链接不明确，请重新选择项目。" />}
        {project && <div>项目编号 <CopyableID value={project.id} label="复制项目编号" /></div>}
      </div>
    </Panel>
    {!project && (data || !canRead) && (!canRead || !account.permissions.includes('projects.create') ?
      <NextStep kind="readonly" message="请先申请可读项目、容器主机及项目服务器的访问权限。" /> :
      <NextStep kind="required" message="可直接在服务器管理中接入 Docker，也可以先选择项目查看关联主机。"
        action={<><PageLink to="projects" label="前往项目管理" /><PageLink to="servers" label="服务器管理" /></>} />)}
    {project && <ProjectView key={project.id + ':' + generation} client={client} project={project} />}
  </div>
}
