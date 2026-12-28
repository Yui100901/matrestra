import { lazy, Suspense, useState } from 'react'
import { Alert, Button, Input, Modal, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { DeployTarget, LogSource, LogSources, LogSummary } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { serviceLocation } from './runtimeBinding'
import LogRetention from '../../patterns/LogRetention'
import Sensitive from '../../patterns/Sensitive'
import s from '../../patterns/Fields.module.css'

const Runtime = import.meta.env.MODE==='complete' ? lazy(()=>import('./ServiceRuntime')) : undefined

const states: Record<string,string> = {ok:'采集正常',failed:'采集失败',offline:'主机离线',pending:'等待首次采集',denied:'需重新授权',disabled:'已停用',unavailable:'来源不可用'}

type Props = {client:Client;target:DeployTarget;logs:LogSources;changed:()=>void;start:boolean;close:()=>void;canCreate:boolean}
export default function RuntimeLogs({client,target:t,logs,changed,start,close,canCreate}: Props) {
  const [kind, select] = useState(logs.kinds.includes('journal') ? 'journal' : 'container')
  const [value, type] = useState(t.service)
  const [edit, show] = useState(false)
  const [days, retain] = useState<number>()
  const [confirmed, review] = useState<LogSource>()
  const [opened, open] = useState('')
  const { links: pages } = useNavigation()
  const links = logs.items.filter(v=>v.deploymentId===t.id && v.projectId===t.projectId)
  const active = kind === 'container'
  const name = value.trim()
  const valid = active ? /^[A-Za-z0-9][A-Za-z0-9_.-]{1,119}$/.test(name) :
    /^[A-Za-z0-9][A-Za-z0-9_.@-]{0,100}$/.test(name.replace(/\.service$/,''))
  const selector = active ? 'name:'+name : name.replace(/\.service$/,'')+'.service'
  const target = active ? t.id : t.machine.target
  const previous = logs.items.find(v=>v.target===target && v.selector===selector && v.kind===kind)
  const conflict = previous && (!previous.canManage || !!previous.deploymentId && previous.deploymentId!==t.id)
  function source(v?:LogSummary,enabled=true):LogSource {
    return {
      id:v?.id || '',revision:v?.revision || 0, name:v?.name || Array.from(t.name+' · '+selector.replace(/^name:/,'')).slice(0,80).join(''),
      kind:v?.kind ?? kind, target:v?.target ?? target, selector:v?.selector ?? selector,enabled,follow:enabled,
      retentionDays:enabled ? (edit || start ? days ?? v?.retentionDays : v?.retentionDays) || undefined : undefined,
      projectId:t.projectId,deploymentId:t.id,deploymentRevision:enabled?t.revision:v?.deploymentRevision,
    }
  }
  function finish() { review(undefined);show(false);retain(undefined);close() }
  const kinds=[{value:'journal',label:'systemd 服务'},{value:'container',label:'Docker 容器'}].filter(v=>logs.kinds.includes(v.value))
  return <>
    {links.map(v=>{
      const location = serviceLocation(t,v)
      const key = [v.id,v.revision,t.revision].join('/')
      const available = Runtime && location && pages.some(p=>p.id===(v.kind==='container'?'containers':'servers'))
      return <div key={v.id} className={s.actions}>
      <Tag>{v.kind==='journal'?'systemd':'Docker'}</Tag>
      <code className={s.wrap}>{v.selector.replace(/^name:/,'')}</code>
      <span className={s.muted}>{v.enabled && v.follow ? states[v.collectionState] || '自动采集' : '未自动采集'}</span>
      {v.available && <PageLink to="logs" params={{source:v.id,open:'1'}} label="查看日志"/>}
      {v.available && !!v.retentionDays && <PageLink to="logs" params={{source:v.id,open:'history'}} label="历史日志"/>}
      {available && <Button size="small" onClick={()=>open(key)}>状态与操作</Button>}
      {available && Runtime && location && opened===key && <Suspense fallback={<span>正在加载操作…</span>}>
        <Runtime key={key} client={client} target={t} location={location} kind={v.kind} close={()=>open('')} />
      </Suspense>}
      {v.canManage && (v.follow && v.enabled ? <Button size="small" onClick={()=>review(source(v,false))}>停用采集</Button> :
        <Button size="small" onClick={()=>review(source(v))}>开启自动采集</Button>)}
      {v.canManage && v.enabled && !v.available && <Button size="small" onClick={()=>review(source(v))}>重新授权</Button>}
    </div>})}
    {canCreate && !!kinds.length && <Button type="link" size="small" onClick={()=>show(true)}>{links.length?'添加日志位置':'设置自动日志'}</Button>}
    {(edit || start) && !confirmed && canCreate && kinds.length>0 && <Modal open title={'自动采集日志 · '+t.name}
      okText="预览采集设置" cancelText="取消" onCancel={finish} okButtonProps={{disabled:!valid || !!conflict}}
      onOk={()=>review(source(previous))}>
      <div className={s.stack}>
        <div className={s.note}>绑定一次后，后台每 10 秒按名称读取此服务器的日志。部署前也可设置，程序启动后即可采集。</div>
        <label className={s.field}>运行方式<Select aria-label="运行方式" options={kinds} value={kind} onChange={select}/></label>
        <label className={s.field}>{active?'容器名':'systemd 单元名'}
          <Input aria-label="日志匹配名称" value={value} onChange={e=>type(e.target.value)} placeholder={active?'orders-api':'orders-api.service'} />
        </label>
        {valid ? <span className={s.wrap}>匹配 {active?name:selector}。{active?'同名容器重建后自动跟随。请先在容器管理中接入此主机。':'服务重启后继续跟随 journal。'}</span> :
          <Alert type="warning" title="请填写具体运行名称，不支持通配符或路径。" />}
        {active ? <PageLink to="containers" params={{project:t.projectId,target:t.id}} label="查看容器管理" newTab/> :
          <PageLink to="services" params={{view:'systemd',node:t.machine.target}} label="查看服务器服务" newTab/>}
        <LogRetention value={days ?? previous?.retentionDays} change={retain} />
        {previous && <Alert type="info" title={conflict?'此来源已有其他绑定或无管理权限。':'将更新现有来源的授权并开启后台采集。'} />}
      </div>
    </Modal>}
    {confirmed && <Sensitive client={client} title={confirmed.enabled?'开启自动采集':'停用日志采集'}
      danger={confirmed.enabled?'使用当前账号的采集权限。获准读取此项目、资源和来源的成员可查看脱敏日志。':'后台读取与当前订阅将停止。'}
      acknowledge={()=>client.call('logReview',{source:confirmed})} close={()=>review(undefined)}
      submit={async token=>{await client.call('logApply',{source:confirmed,token});finish();changed()}}>
      <div className={s.wrap}>{t.name} · {confirmed.kind==='journal'?'systemd':'Docker'} · {confirmed.selector.replace(/^name:/,'')}</div>
      {!!confirmed.retentionDays && <span>加密留存脱敏日志 {confirmed.retentionDays} 天</span>}
      {logs.items.some(v=>v.id===confirmed.id && !!v.retentionDays) &&
        <Alert type="warning" title="确认后将清除这一来源旧修订的历史日志和读取位置。" />}
      <div className={s.code}>服务器 {t.machine.target} · {t.fingerprint}</div>
    </Sensitive>}
  </>
}
