import { useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import type { Context } from '../account/Workspace'
import type { UnitCommand } from '../../api/generated'
import { Panel } from '../../ui'
import { useNavigation, PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import Sensitive from '../../patterns/Sensitive'
import { states } from './Progress'
import s from '../../patterns/Fields.module.css'

const actions: Record<string,string> = { start:'启动', stop:'停止', restart:'重启' }
const status: Record<string,string> = { active:'运行中', failed:'失败', inactive:'已停止', activating:'启动中', deactivating:'停止中' }

export default function SystemServices({ client, account }: Context) {
  const { params, replaceQuery } = useNavigation()
  const nodes = useRead(client,'nodeList')
  const access = useRead(client,'sshStatuses')
  const [filter, search] = useState('')
  const [state, select] = useState('')
  const [operation, review] = useState<UnitCommand>()
  const [result, report] = useState('')
  const servers = new Map(access.data?.map(v => [v.nodeId,v]))
  const options = nodes.data?.filter(n => n.kind==='server' && servers.has(n.id)).map(n=>({value:n.id,label:n.name}))
  const pinned = params.get('server')
  const node = pinned ?? params.get('node') ?? ''
  const current = servers.get(node)
  const can = ['ssh.collect','ssh.use'].every(v=>account.scoped.includes(v)) && account.permissions.includes('vault.use')
  const ready = !!current && current.state==='trusted' && can
  const { data, error, reload } = useQuery(client,'sshServiceList',{ id:node },ready)
  const rows = data?.items ?? []
  const visible = rows.filter(v=>(!state || v.active===state) && (v.unit+' '+v.description).toLowerCase().includes(filter.trim().toLowerCase()))
  const name = options?.find(v=>v.value===node)?.label
  return <Panel title="systemd 服务" extra={<Button icon={<ReloadOutlined />} disabled={!ready} loading={ready && !data && !error} onClick={reload}>刷新服务</Button>}>
    <div className={s.stack}>
      <div className={s.actions}>
        {!pinned && <Select className={s.grow} style={{minWidth:160}} aria-label="服务所在服务器" placeholder="选择已核验 SSH 的服务器" showSearch={{optionFilterProp:'label'}}
          options={options} value={name ? node : undefined} onChange={id=>{
            report(''); search(''); select(''); review(undefined)
            replaceQuery(q=>{ q.set('node',id);q.set('view','systemd') })
          }}/>}
        <PageLink to="servers" params={node ? { server: node, tab: 'ssh' } : {}} label="管理 SSH 接入" />
        {name && account.permissions.includes('services.create') && <PageLink to="services" params={{node,register:'1'}} label="登记主机连通监控" />}
      </div>
      {nodes.error || access.error ? <Alert type="error" title={nodes.error || access.error}/> :
       !node ? <div className={s.note}>选择服务器后读取当前加载的系统服务，查看单元状态和日志。服务启停使用 SSH 账号本身的权限。</div> :
       !current || current.state!=='trusted' ? <Alert type="warning" title={current ? states[current.state] ?? '请核对主机信息' : '请选择可访问的服务器'}/> :
       !can ? <Alert type="warning" title="请申请服务器信息采集、SSH 连接和凭据使用权限。" /> :
       error ? <Alert type="error" title="未能读取系统服务" description={error+'。请核对 SSH 接入、账号权限和服务器是否运行 systemd。'}/> : null}
      {result && <Alert type="success" title={result} closable={{onClose:()=>report('')}} />}
      {ready && data && <>
        <div className={s.actions}>
          <Input className={s.grow} style={{minWidth:150}} placeholder="搜索单元名或描述" aria-label="搜索系统服务" allowClear value={filter} onChange={e=>search(e.target.value)}/>
          <Select aria-label="系统服务状态" value={state} onChange={select} options={['','active','failed','inactive'].map(value=>({
            value,label:(status[value] ?? '全部服务')+' '+(value ? rows.filter(v=>v.active===value).length : rows.length),
          }))} />
        </div>
        {!visible.length && <span className={s.muted}>暂无匹配的服务。</span>}
        {visible.map(v=><div key={v.unit} className={s.row}>
          <div className={s.grow}><strong className={s.wrap}>{v.unit}</strong><div className={s.muted}>{v.description}</div></div>
          <Tag color={v.active==='active'?'green':v.active==='failed'?'red':undefined}>{status[v.active] || v.active} · {v.sub}</Tag>
          <PageLink to="logs" params={{node,unit:v.unit}} label="查看日志" />
          {data.canControl && (v.active==='active' ? ['restart','stop'] : ['start']).map(action=><Button key={action} danger={action==='stop'}
            onClick={()=>{report('');review({nodeId:node,unit:v.unit,action})}}>{actions[action]}</Button>)}
        </div>)}
      </>}
    </div>
    {operation && operation.nodeId===node && <Sensitive client={client} title={actions[operation.action]+'系统服务'}
      danger="操作可能中断服务，执行结果不明确时请先刷新核对。" close={()=>review(undefined)}
      acknowledge={()=>client.call('sshServiceReview',operation)}
      submit={async token=>{
        await client.call('sshServiceControl',{command:operation,token})
        report(operation.unit+' 已执行'+actions[operation.action]); review(undefined); reload()
      }}>
      <div className={s.wrap}>{name} · {operation.unit} · {actions[operation.action]}</div>
    </Sensitive>}
  </Panel>
}
