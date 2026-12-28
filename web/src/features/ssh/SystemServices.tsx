import { useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import type { Context } from '../account/Workspace'
import { Panel } from '../../ui'
import { useNavigation, PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { UnitControl, UnitStatus, unitStates as status } from './UnitControl'
import { states } from './Progress'
import s from '../../patterns/Fields.module.css'

export default function SystemServices({ client, account }: Context) {
  const { params, replaceQuery } = useNavigation()
  const nodes = useRead(client,'nodeList')
  const access = useRead(client,'sshStatuses')
  const [filter, search] = useState('')
  const [state, select] = useState('')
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
  const units = params.getAll('unit')
  const exact = units.length === 1 ? rows.filter(v=>v.unit===units[0]) : []
  const visible = units.length ? (exact.length===1 ? exact : []) :
    rows.filter(v=>(!state || v.active===state) && (v.unit+' '+v.description).toLowerCase().includes(filter.trim().toLowerCase()))
  const name = options?.find(v=>v.value===node)?.label
  return <Panel title="systemd 服务" extra={<Button icon={<ReloadOutlined />} disabled={!ready} loading={ready && !data && !error} onClick={reload}>刷新服务</Button>}>
    <div className={s.stack}>
      <div className={s.actions}>
        {!pinned && <Select className={s.grow} style={{minWidth:160}} aria-label="服务所在服务器" placeholder="选择已核验 SSH 的服务器" showSearch={{optionFilterProp:'label'}}
          options={options} value={name ? node : undefined} onChange={id=>{
            report(''); search(''); select('')
            replaceQuery(q=>{ q.set('node',id);q.set('view','systemd');q.delete('unit') })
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
        {units.length ? <div className={s.actions}>
          <Button onClick={()=>{select('');search('');replaceQuery(q=>q.delete('unit'))}}>全部服务</Button>
          {!visible.length && <span role="alert">指定系统服务不存在或未加载，请核对服务器和单元名。</span>}
        </div> : <div className={s.actions}>
          <Input className={s.grow} style={{minWidth:150}} placeholder="搜索单元名或描述" aria-label="搜索系统服务" allowClear value={filter} onChange={e=>search(e.target.value)}/>
          <Select aria-label="系统服务状态" value={state} onChange={select} options={['','active','failed','inactive'].map(value=>({
            value,label:(status[value] ?? '全部服务')+' '+(value ? rows.filter(v=>v.active===value).length : rows.length),
          }))} />
        </div>}
        {!units.length && !visible.length && <span className={s.muted}>暂无匹配的服务。</span>}
        {visible.map(v=><div key={v.unit} className={s.row}>
          <div className={s.grow}><strong className={s.wrap}>{v.unit}</strong><div className={s.muted}>{v.description}</div></div>
          <UnitStatus item={v} />
          <PageLink to="logs" params={{node,unit:v.unit}} label="查看日志" />
          {data.canControl && <UnitControl key={node} client={client} item={v} node={node} name={name}
            done={message=>{report(message);reload()}} />}
        </div>)}
      </>}
    </div>
  </Panel>
}
