import { lazy, useState } from 'react'
import { Alert, Button, Tag } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { ProjectDetail, ProjectService } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel } from '../../ui'
import s from '../../patterns/Fields.module.css'

const Repositories = lazy(()=>import('./Repositories'))
const ProductDefinitions = lazy(()=>import('./ProductDefinitions'))
const ServiceEditor = lazy(()=>import('./ServiceEditor'))

type Props = { client:Client; detail:ProjectDetail }

function Services({client, detail}:Props) {
  const projectId = detail.project.id
  const {data, error, reload} = useQuery(client,'deployTargets',{id:projectId})
  const [draft, edit] = useState<ProjectService>()
  const [saved, report] = useState(false)
  if (error) return <Alert type="error" title={error} action={<Button onClick={reload}>重试</Button>}/>
  if (!data) return <LoadState state="loading"/>
  if (!data.canConfigure) return <Alert type="warning" title="当前项目的服务配置权限已变更，请刷新项目。"/>
  if (draft) return <ServiceEditor client={client} initial={draft} detail={detail} registrationOnly
    close={()=>edit(undefined)} saved={()=>{edit(undefined);report(true);reload()}}/>
  return <Panel title="项目服务" extra={<Button type="primary" icon={<PlusOutlined/>}
    onClick={()=>edit({projectId,service:'',name:'',revision:0})}>登记服务</Button>}>
    <div className={s.stack}>
      {saved && <Alert type="success" title="服务已保存" closable={{onClose:()=>report(false)}}/>}
      {!data.services.length && <span className={s.muted}>可先登记服务及访问地址，部署实例和日志来源稍后在项目的「服务」中绑定。</span>}
      {data.services.map(service=><div key={service.service} className={s.row}>
        <div className={s.grow}>
          <div className={s.actions}><strong>{service.name}</strong><Tag>{service.service}</Tag></div>
          {!!service.repositories?.length && <div>关联仓库　{service.repositories.map(v=>v.alias).join('、')}</div>}
          {!!service.products?.length && <div>关联产物　{service.products.join('、')}</div>}
        </div>
        <Button aria-label={'编辑服务 '+service.name} onClick={()=>edit(service)}>编辑</Button>
      </div>)}
    </div>
  </Panel>
}

export default function InitialResources({client,detail,section}:Props & {section:'repos'|'products'|'services'}) {
  if (section==='repos') return <Repositories client={client} project={detail.project} alias="" initial/>
  if (section==='products') return <ProductDefinitions client={client} projectId={detail.project.id}/>
  return <Services client={client} detail={detail}/>
}
