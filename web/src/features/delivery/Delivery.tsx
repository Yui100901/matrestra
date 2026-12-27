import CopyableID from '../../patterns/CopyableID'
import { useEffect, useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import type { Project } from '../../api/generated'
import { requestLeave } from '../../patterns/useDraft'
import { useProjectAddress, useProjectTarget } from '../../patterns/projectTarget'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import NextStep from '../../patterns/NextStep'
import ProjectStart from '../projects/ProjectStart'
import { reason } from '../../api/client'
import { PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import DeliveryFlow, { deliveryPanel } from './DeliveryFlow'
import s from '../../patterns/Fields.module.css'

export default function Delivery(props: Context) {
  const { client, account } = props
  const { params, replaceQuery } = useNavigation()
  const canRead = account.scoped.includes('projects.read')
  const record = ['deployment', 'build', 'release', 'repository', 'artifact', 'chain', 'targetId', 'profileId'].some(key => params.has(key))
  const [target, setTarget] = useProjectTarget(record || params.has('environment'))
  const exact = useQuery(client, 'projectDetail', { id: target ?? '' }, canRead && !!target)
  const verified = exact.data?.project
  const environment = params.getAll('environment').length === 1 &&
    exact.data?.environments.find(e => e.id === params.get('environment'))
  const mismatch = !!verified && (verified.id !== target || verified.retired)
  useProjectAddress(target, verified, !canRead || !!exact.error || mismatch)
  const [projects, list] = useState<Project[]>([])
  const [selected, choose] = useState<Project>()
  const [loaded, setLoaded] = useState(false)
  const [revision, update] = useState(0)
  const project = target === undefined ? selected : mismatch ? undefined : verified
  const [filter, search] = useState('')
  const [error, fail] = useState('')
  useEffect(() => {
    if (!canRead) return
    let active = true
    setLoaded(false)
    fail('')
    const timer = window.setTimeout(async () => {
      try {
        const v = await client.call('projectSearch', { keyword: filter, offset: 0, limit: 100 })
        if (active) {
          list(v.items)
          setLoaded(true)
          if (!filter && target === undefined) choose(old => old || v.items[0])
        }
      } catch (err) { if (active) fail(reason(err)) }
    }, 200)
    return () => { active = false; window.clearTimeout(timer) }
  }, [client, canRead, filter, target, revision])
  return <div className={s.stack}>
    <PageHeader title="项目交付" description="选择项目后可登记服务、连接仓库、编排执行链和部署。"
      actions={project && <PageLink to="projects" params={{ project: project.id, from: 'delivery', ...(environment && { environment: environment.id }) }} label="项目概览" />} />
    <Panel title="项目范围">
      {canRead && <div className={s.fields}>
        <Input aria-label="查找项目" value={filter} placeholder="输入项目名称" allowClear onChange={e => search(e.target.value)} />
        <Select aria-label="选择项目" value={project?.id} placeholder="请选择已授权的项目"
          options={projects.map(v => ({ label: v.name, value: v.id }))} labelRender={v => v.label ?? project?.name}
          onChange={id => {
            requestLeave(() => {
              const panel = deliveryPanel(params)
              if (!panel || !params.has('panel') && record) {
                replaceQuery(q => q.set('panel', panel || 'repos'))
              }
              setTarget(id)
            })
          }} />
        {project && <div className={s.actions}><Tag>项目修订 {project.revision}</Tag>{environment && <Tag>来源环境 · {environment.name}</Tag>}<CopyableID value={project.id} label="复制项目编号" /></div>}
      </div>}
    </Panel>
    {params.has('deployment') && (!canRead || !account.scoped.includes('delivery.artifacts') || !params.has('project')) &&
      <Alert type="warning" title="请通过有权查看的项目和部署编号打开详情。" />}
    {canRead && (target === null || mismatch || exact.error) && <Alert type="warning" title="当前项目不可用或链接不明确，请重新选择项目。" />}
    {(error || exact.error) && <NextStep kind="error" message={error || exact.error || '项目不可用'}
      retry={() => { update(n => n + 1); exact.reload() }} />}
    {(!canRead || (loaded && !projects.length && !target && !filter)) && <ProjectStart account={account} from="delivery" />}
    {loaded && !projects.length && filter && <NextStep kind="filtered" clear={() => search('')} />}
    {project && (params.has('environment') && !environment ?
      <Alert type="warning" title="来源环境不可用或链接不明确，请核对项目后继续。"
        action={<Button onClick={() => replaceQuery(q => q.delete('environment'))}>只查看项目交付</Button>} /> :
      <DeliveryFlow key={project.id} {...props} project={project} />)}
  </div>
}
