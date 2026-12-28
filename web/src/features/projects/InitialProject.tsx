import { lazy, Suspense, type ReactNode } from 'react'
import { Alert, Button } from 'antd'
import { ApartmentOutlined, AppstoreOutlined, BranchesOutlined, DeploymentUnitOutlined, SettingOutlined } from '@ant-design/icons'
import { features } from '@features'
import type { ProjectDetail } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { LoadState, PageHeader } from '../../ui'
import { useNavigation } from '../../patterns/Navigation'
import { requestLeave } from '../../patterns/useDraft'
import type { InitialSection } from './initialSections'
import css from './InitialProject.module.css'
import s from '../../patterns/Fields.module.css'

const VariableSets = lazy(() => import('./VariableSets'))
const options = {
  repos: { icon: <BranchesOutlined />, title: '仓库', hint: '地址与默认分支' },
  products: { icon: <DeploymentUnitOutlined />, title: '产物', hint: '构建输出的文件或目录' },
  services: { icon: <AppstoreOutlined />, title: '服务', hint: '关联仓库与产物' },
  variables: { icon: <SettingOutlined />, title: '变量集合', hint: '按用途组织运行参数' },
}
type Props = Pick<Context,'client'|'account'> & {
  detail:ProjectDetail; sections: InitialSection[]; release:boolean; back:ReactNode
}

export default function InitialProject({client, account, detail, sections, release, back}:Props) {
  const {params, replaceQuery, navigate} = useNavigation()
  const project = detail.project.id
  const Delivery = features.find(v => v.id==='delivery')?.InitialResources
  const section = params.has('resource') ? sections.find(v => v===params.get('resource')) : sections[0]
  const invalid = !section || params.getAll('resource').length>1 ||
    [...params.keys()].some(key => !['project','tab','resource','variableSet'].includes(key)) ||
    params.has('variableSet') && (section!=='variables' || params.getAll('variableSet').length!==1)
  function choose(value:InitialSection) {
    if (section===value && !invalid) return
    requestLeave(()=>replaceQuery(q=>{
      for (const key of [...q.keys()]) if (key!=='project' && key!=='tab') q.delete(key)
      q.set('resource',value)
    }))
  }
  function finish(first:boolean) {
    const q = new URLSearchParams({project,tab:first?'delivery':'overview'})
    if (first) { q.set('panel','chains'); q.set('recipe','FIRST_RELEASE') }
    navigate('/console/projects?'+q,true)
  }
  return <div className={s.stack}>
    <div className={s.actions}>{back}</div>
    <PageHeader title={'初始资源 · '+detail.project.name}
      description="项目已保存。各项资源可单独保存或跳过，稍后可从项目配置继续。"
      actions={<>
        <Button onClick={()=>finish(false)}>项目配置</Button>
        {release && <Button type="primary" icon={<ApartmentOutlined/>} onClick={()=>finish(true)}>配置首次发布</Button>}
      </>}/>
    {!sections.length ? <Alert type="info" showIcon title="当前账号没有此项目的资源配置权限。可先进入项目配置核对信息。"/> :
      <div className={css.layout}>
        <nav aria-label="初始资源" className={css.sections}>
          {sections.map(value=><button key={value} type="button" aria-label={options[value].title}
            aria-current={!invalid && section===value?'page':undefined} onClick={()=>choose(value)}>
            {options[value].icon}
            <span><strong>{options[value].title}</strong><small>{options[value].hint}</small></span>
          </button>)}
        </nav>
        <div className={s.stack}>
          {invalid || !section ? <Alert type="warning" title="此处的资源不可用或链接不明确，请重新选择。"/> :
            <Suspense fallback={<LoadState state="loading"/>}>
              {section==='variables' ?
                <VariableSets client={client} account={account} projectId={project} initial/> :
                Delivery && <Delivery key={section} client={client} detail={detail} section={section}/>}
            </Suspense>}
        </div>
      </div>}
  </div>
}
