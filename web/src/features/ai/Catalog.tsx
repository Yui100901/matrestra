import { useState } from 'react'
import { Alert, Button, Input, InputNumber, Select, Tag, Typography } from 'antd'
import type { AssistantCatalogChange, AssistantCatalogItem, AssistantEndpoint, AssistantModelProbe, AssistantModels } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { LoadState, Panel } from '../../ui'
import { PageLink } from '../../patterns/Navigation'
import Sensitive from '../../patterns/Sensitive'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import s from '../../patterns/Fields.module.css'

const empty: AssistantEndpoint = {id:'',model:'',endpoint:'',adapter:'',timeoutMs:0}
const labels:Record<string,string> = {add:'添加模型',edit:'修改模型',remove:'移除模型'}
const probes:Record<string,string> = {
  ok:'连接正常', denied:'凭据、证书或目标地址未通过校验', unavailable:'模型暂时不可用', interrupted:'检查已中断',
  stopped:'检查已停止，请核对凭据引用和授权', quota:'服务限流或额度不足', timeout:'请求超时', invalid:'服务响应不符合协议',
}

function valid(item:AssistantEndpoint) {
  if (!/^[a-z][a-z0-9_-]{0,47}$/.test(item.id) || !/^[A-Za-z0-9][A-Za-z0-9_./:-]{0,127}$/.test(item.model) ||
    !item.adapter || item.timeoutMs<100 || item.timeoutMs>30000) return false
  try {
    const u=new URL(item.endpoint)
    return u.protocol==='https:' && !!u.hostname && !u.search && !u.hash && !u.username && !u.password && u.pathname!=='/'
  } catch { return false }
}

export default function Catalog({client,account, models, changed}:Context & {models:AssistantModels;changed:()=>void}) {
  const list=useRead(client,'assistantCatalog')
  const [draft,edit]=useState<AssistantEndpoint>()
  const [editing,existing]=useState(false)
  const [review,confirm]=useState<AssistantCatalogChange>()
  const [result,show]=useState<{id:string;probe:AssistantModelProbe}>()
  const [feedback,notify]=useState('')
  const {busy,run,error,clear}=useAction()
  useDraft(!!draft)
  const data=list.data
  if (!data) return list.error ? <LoadState state="error" retry={list.reload}/> : <LoadState state="loading"/>
  const active=models.state==='configured' ? models.order.ids : []
  const stale=data.catalog!==models.catalog
  const reset=()=>{clear();notify('');show(undefined)}
  function refresh() { reset();edit(undefined);list.reload();changed() }
  function begin(v?:AssistantCatalogItem){
    reset()
    existing(!!v)
    edit(v ? {id:v.id,model:v.model,adapter:v.adapter,endpoint:v.endpoint,timeoutMs:v.timeoutMs} :
      {...empty,adapter:data?.adapters[0] ?? '',timeoutMs:10000})
  }
  function test(v:AssistantCatalogItem){
    reset()
    void run(async()=>{
      const probe=await client.call('assistantModelTest',{catalog:models.catalog,id:v.id})
      show({id:v.id,probe})
    })
  }
  return <Panel title="空间模型目录" extra={<div className={s.actions}>
    <Button disabled={busy || !!draft} onClick={refresh}>刷新绑定</Button>
    <Button type="primary" disabled={busy || !!draft || stale} onClick={()=>begin()}>添加模型</Button>
  </div>}>
    <div className={s.stack}>
      <div className={s.muted}>先登记模型，再给使用者分配凭据引用。测试连接会向单个模型发送固定的 ping 请求，可能产生少量费用。不会发送会话记录或调用工具。</div>
      {data.invalidPreset && <Alert type="warning" title="安装时预置的模型未能加载，请检查服务配置。"/>}
      {stale && <Alert type="warning" title="目录或优先级有变化，请先刷新绑定。"/>}
      {feedback && <Alert type="success" title={feedback}/>}
      {error && <Alert type="error" title={error} description="请刷新绑定，并核对端点、权限和当前凭据版本。"/>}
      {draft && <div className={s.note}>
        <div className={s.stack}>
          <label className={s.field}>模型别名
            <Input placeholder="orders" maxLength={48} disabled={editing} value={draft.id} onChange={e=>edit({...draft,id:e.target.value})}/>
            <small>以小写字母开头，可含小写字母、数字、下划线和短横线。</small>
          </label>
          <label className={s.field}>服务端模型名
            <Input placeholder="服务商提供的模型标识" maxLength={128} value={draft.model} onChange={e=>edit({...draft,model:e.target.value})}/>
          </label>
          <label className={s.field}>接口适配器
            <Select aria-label="接口适配器" value={draft.adapter} onChange={v=>edit({...draft,adapter:v})}
              options={data.adapters.map(value=>({value,label:value==='chat-completions'?'Chat Completions 兼容 · 文本':value}))}/>
          </label>
          <label className={s.field}>完整 HTTPS 端点
            <Input placeholder="https://models.example.com/v1/chat/completions" value={draft.endpoint} maxLength={2048} onChange={e=>edit({...draft,endpoint:e.target.value.trim()})}/>
            <small>只允许公网服务，不能含账号、密钥或查询参数。私有服务由安装管理员预置。</small>
          </label>
          <label className={s.field}>单次超时（毫秒）
            <InputNumber min={100} max={30000} precision={0} value={draft.timeoutMs} onChange={v=>edit({...draft,timeoutMs:v??0})}/>
          </label>
          <div className={s.actions}>
            <Button disabled={!valid(draft) || stale} type="primary" onClick={()=>confirm({catalog:data.catalog,action:editing?'edit':'add',item:draft})}>核对并保存</Button>
            <Button onClick={()=>edit(undefined)}>取消</Button>
          </div>
        </div>
      </div>}
      {data.models.map(v=>{
        const used=active.includes(v.id)
        const locked=busy || stale || !!draft
        return <div key={v.id} className={s.row}>
          <div className={s.grow}>
            <strong>{v.id}</strong> · {v.model} <Tag>{v.installed?'安装预置':'空间配置'}</Tag>
            <div className={s.code}>{v.endpoint}</div>
            <div className={s.muted}>{v.timeoutMs} 毫秒 · {v.version?'本人凭据 v'+v.version:'本人无可用连接引用'}</div>
            <details><summary>凭据绑定目标</summary><Typography.Text className={s.code} copyable>{v.target}</Typography.Text></details>
            {result?.id===v.id && <Alert showIcon type={result.probe.state==='ok'?'success':'warning'}
              title={(probes[result.probe.state] ?? '连接异常')+' · '+result.probe.durationMs+' 毫秒 · v'+result.probe.version}/>}
            {used && !v.installed && <small>修改或移除前，请先在下方停用此模型。</small>}
          </div>
          <div className={s.actions}>
            {account.permissions.includes('vault.manage') && <PageLink newTab to="vault" params={{model:v.id}} label="分配凭据"/>}
            <Button disabled={locked || !v.version} aria-label={'测试连接 '+v.id} onClick={()=>test(v)}>测试连接</Button>
            {!v.installed && !used && <>
              <Button disabled={locked} aria-label={'编辑模型 '+v.id} onClick={()=>begin(v)}>编辑</Button>
              <Button danger disabled={locked} aria-label={'移除模型 '+v.id} onClick={()=>confirm({catalog:data.catalog,action:'remove',item:{...empty,id:v.id}})}>移除</Button>
            </>}
          </div>
        </div>
      })}
    </div>
    {review && <Sensitive client={client} title={labels[review.action]!} close={()=>confirm(undefined)}
      danger={review.action==='remove'?'移除未启用的模型配置。原有凭据及授权不会一并删除。':'仅登记模型，不会自动启用。变更端点或模型名后需重新绑定凭据。'}
      acknowledge={()=>client.call('assistantCatalogReview',review)}
      submit={async token=>{
        await client.call('assistantCatalogApply',{change:review,token})
        confirm(undefined);refresh();notify(review.action==='remove'?'模型已移除。':'模型已保存。请核对凭据，在下方设置主用和备用模型。')
      }}>
      <strong>{account.space.name} · {review.item.id}</strong>
      {review.action!=='remove' && <>
        <div className={s.code}>{review.item.endpoint}</div>
        <div>{review.item.model} · {review.item.adapter} · {review.item.timeoutMs} 毫秒</div>
      </>}
    </Sensitive>}
  </Panel>
}
