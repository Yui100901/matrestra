import CopyableID from '../../patterns/CopyableID'
import { useEffect, useState } from 'react'
import { Alert, Input, Select, Tabs, Tag } from 'antd'
import type { Project } from '../../api/generated'
import { requestLeave } from '../../patterns/useDraft'
import { useProjectAddress, useProjectTarget } from '../../patterns/projectTarget'
import { useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import NextStep from '../../patterns/NextStep'
import ProjectStart from '../projects/ProjectStart'
import { reason } from '../../api/client'
import { PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import Artifacts from './Artifacts'
import Deployments from './Deployments'
import Builds from './Builds'
import Releases from './Releases'
import Wizard from './Wizard'
import Hooks from './Hooks'
import Migrations from './Migrations'
import Repositories from './Repositories'
import s from '../../patterns/Fields.module.css'

export default function Delivery(props: Context) {
  const { client, account } = props
  const { params, replaceQuery } = useNavigation()
  const canRead = account.scoped.includes('projects.read')
  const [target, setTarget] = useProjectTarget()
  const exact = useQuery(client, 'projectDetail', { id: target ?? '' }, canRead && !!target)
  useProjectAddress(target, exact.data?.project, !canRead || !!exact.error)
  const [projects, list] = useState<Project[]>([])
  const [selected, choose] = useState<Project>()
  const [loaded, setLoaded] = useState(false)
  const [revision, update] = useState(0)
  const project = target === undefined ? selected : exact.data?.project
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
    <PageHeader title="项目交付" description="核对项目、代码来源和实际提交。锁定版本后，后续步骤使用同一份检出内容。" />
    <Panel title="项目范围">
      {canRead && <div className={s.fields}>
        <Input aria-label="查找项目" value={filter} placeholder="输入项目名称" allowClear onChange={e => search(e.target.value)} />
        <Select aria-label="选择项目" value={project?.id} placeholder="请选择已授权的项目"
          options={projects.map(v => ({ label: v.name, value: v.id }))} labelRender={v => v.label ?? project?.name}
          onChange={id => {
            requestLeave(() => setTarget(id))
          }} />
        {project && <div className={s.actions}><Tag>项目修订 {project.revision}</Tag><CopyableID value={project.id} label="复制项目编号" /></div>}
      </div>}
    </Panel>
    {params.has('deployment') && (!canRead || !account.scoped.includes('delivery.artifacts') || !params.has('project')) &&
      <Alert type="warning" title="请通过有权查看的项目和部署编号打开详情。" />}
    {canRead && (target === null || exact.error) && <Alert type="warning" title="当前项目不可用或链接不明确，请重新选择项目。" />}
    {(error || exact.error) && <NextStep kind="error" message={error || exact.error || '项目不可用'}
      retry={() => { update(n => n + 1); exact.reload() }} />}
    {(!canRead || (loaded && !projects.length && !target && !filter)) && <ProjectStart account={account} from="delivery" />}
    {loaded && !projects.length && filter && <NextStep kind="filtered" clear={() => search('')} />}
    {project && <Tabs destroyOnHidden key={project.id} defaultActiveKey={params.get('panel') || (params.has('deployment') ? 'deploy' : 'repos')}
      onChange={key => replaceQuery(query => {
        query.set('panel', key)
        if (key !== 'deploy') query.delete('deployment')
      })} items={[
      { key: 'repos', label: '项目仓库', children: <Repositories client={client} project={project} /> },
      { key: 'builds', label: '构建配置', children: <Builds client={client} project={project}
        task={project.id === params.get('project') && params.getAll('build').length === 1 ? params.get('build') ?? '' : ''} /> },
      { key: 'wizard', label: '项目向导', children: <Wizard {...props} project={project} /> },
      ...(props.account.scoped.includes('delivery.artifacts') ? [{ key: 'artifacts', label: '产物台账', children: <Artifacts client={client} project={project} /> }] : []),
      ...(props.account.scoped.includes('delivery.artifacts') ? [{ key: 'deploy', label: '跨机部署', children: <Deployments client={client} project={project} /> }] : []),
      ...(props.account.scoped.some(p => ['delivery.request', 'delivery.execute', 'delivery.approve'].includes(p)) ?
        [{ key: 'releases', label: '生产审批', children: <Releases client={client} project={project} /> }] : []),
      ...(props.account.scoped.includes('delivery.artifacts') ? [{ key: 'migrations', label: '作业迁移', children: <Migrations {...props} project={project} /> }] : []),
      { key: 'hooks', label: '变更触发', children: <Hooks client={client} project={project} /> },
    ]} />}
  </div>
}
