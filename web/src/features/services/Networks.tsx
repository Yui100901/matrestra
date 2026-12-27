import { useState } from 'react'
import { Alert, Button, Input, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { ServiceNetworks, ServiceDetail, ServiceAddress, ServiceNetworkImpact } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { issue, privateHost } from './networkPolicy'
import { Review } from '../../patterns/Review'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useRead } from '../../patterns/useRead'
import { LoadState, PageHeader, Panel } from '../../ui'
import s from '../../patterns/Fields.module.css'

const effects:Record<string,string> = {
  allow:'允许探测', deny:'将阻止探测', preset:'仍由宿主预置放行', resolve:'按下次 DNS 解析结果判断',
}

function Editor({ client, initial, reload, detail, location }: {
  client: Client; initial: ServiceNetworks; reload: () => void; detail?:ServiceDetail; location?:ServiceAddress
}) {
  const {navigate}=useNavigation()
  const host = location ? privateHost(location.target) : ''
  const [current, setCurrent] = useState(initial)
  const [raw, type] = useState(initial.networks.join('\n'))
  const [preview, show] = useState<ServiceNetworkImpact>()
  const [saved, notify] = useState(false)
  const { busy, run, error, clear } = useAction()
  const entries = raw.split(/[\s,，]+/).filter(Boolean).map(v => v.includes('/') ? v : v + '/32')
  const added = entries.filter(v => !current.networks.includes(v))
  const removed = current.networks.filter(v => !entries.includes(v))
  const dirty = added.length + removed.length > 0
  useDraft(dirty)
  const invalid = issue(entries)
  const append = (v:string) => { type([...entries,v].join('\n'));notify(false);clear() }
  const remove = (index:number) => { type(entries.filter((_,i)=>i!==index).join('\n'));notify(false);clear() }
  const retry = () => void run(async ()=>{
    if (!location || !detail?.canProbe) return
    const {id,revision} = detail.policy
    await client.call('serviceProbe',{id,revision,addressId:location.id})
    navigate('/console/services?service='+encodeURIComponent(id))
  })
  return <Panel title="内网放行" extra={<Tag>当前空间 · {current.networks.length} 项</Tag>}>
    <div className={s.stack}>
      <span>允许本空间的 HTTP 和 HTTPS 探测访问指定内网目标。优先填写单个 IP，只有同一网段的服务都需要探测时才填写 CIDR。</span>
      {location && detail && <div className={s.note}>
        <strong>{detail.policy.name} · {location.label}</strong>
        <div className={s.code}>{location.target}</div>
        <div className={s.actions}>
          {!host && <span>请先核对 DNS 解析或地址类型，回环地址和链路本地地址无法在这里放行。</span>}
          {host && !entries.includes(host+'/32') && <Button disabled={busy} onClick={()=>append(host+'/32')}>仅添加此地址</Button>}
          {saved && !dirty && detail.canProbe && <Button type="primary" loading={busy} onClick={retry}>重试此位置并返回</Button>}
          <PageLink to="services" params={{service:detail.policy.id}} label="返回原服务"/>
        </div>
      </div>}
      <label className={s.field}>内网地址或网段
        <Input.TextArea aria-label="内网地址或网段" rows={6} spellCheck={false} value={raw} disabled={busy}
          placeholder={'192.168.1.20\n10.10.0.0/24'} onChange={e => { type(e.target.value); notify(false); clear() }} />
      </label>
      <span className={s.muted}>一行一个，支持 10.0.0.0/8、172.16.0.0/12、192.168.0.0/16 内的地址。网段从网络地址开始，不能互相重叠。留空保存可撤销所有空间放行。</span>
      {entries.length>0 && !invalid && <div className={s.actions}>{entries.map((v,i)=>
        <Tag key={v} closable={!busy} onClose={e=>{e.preventDefault();remove(i)}}>{v}</Tag>)}</div>}
      {current.installed > 0 && <Alert type="info" title={'另有 ' + current.installed + ' 项宿主预设，修改本页不影响这些预设。'} />}
      {invalid && <Alert type="warning" title={invalid} />}
      {saved && <Alert type="success" title="已更新内网放行，下次探测直接生效。" />}
      {error && !preview && <Alert type="warning" title={error} action={<Button onClick={reload}>重新读取</Button>} />}
      <div className={s.actions}>
        <Button type="primary" disabled={busy || !dirty || !!invalid} onClick={() => void run(async()=>{
          show(await client.call('serviceNetworksPreview',{revision:current.revision,networks:entries}))
        })}>预览放行变更</Button>
        <Button disabled={busy} onClick={() => { type(current.networks.join('\n')); clear(); notify(false) }}>撤销编辑</Button>
      </div>
    </div>
    <Review open={!!preview} title="确认探测范围" action="确认保存" danger="变更将影响当前空间中已有的定时策略和手动探测。保存不会直接连接目标。"
      disabled={busy} error={error && error + '。请核对地址、网段边界和重叠情况。其他人已修改时请重新读取。'}
      close={() => { if (!busy) show(undefined) }} confirm={() => void run(async () => {
        if (!preview) return
        const next = await client.call('serviceNetworksApply', { revision:current.revision, networks:preview.networks, token:preview.token })
        setCurrent(next)
        type(next.networks.join('\n'))
        notify(true)
        show(undefined)
      })}>
      {preview && <div className={s.stack}>
        <strong>新增 {preview.added.length} 项，撤销 {preview.removed.length} 项</strong>
        {preview.added.map(v => <div key={v} className={s.code}>新增　{v}</div>)}
        {preview.removed.map(v => <div key={v} className={s.code}>撤销　{v}</div>)}
        {!!preview.overlaps.length && <Alert type="info" title="以下网段与宿主预置有重叠" description={preview.overlaps.join('、')}/>}
        <strong>当前可见的受影响位置</strong>
        <div className={s.muted}>仅列出本人可读的位置。预览不查询 DNS，域名在实际探测时核验全部解析地址。</div>
        {!preview.locations.length && <span>未找到可见的关联位置。</span>}
        {preview.locations.map(v=><div key={v.id+v.addressId} className={s.code}>
          {v.service} · {v.label} · {v.host}　{effects[v.effect]}
        </div>)}
      </div>}
    </Review>
  </Panel>
}

export default function Networks({ client, allowed }: { client: Client; allowed: boolean }) {
  const { params }=useNavigation()
  const service=params.get('service') ?? ''
  const id=params.get('location') ?? ''
  const source=useQuery(client,'serviceDetail',{id:service,revision:0},allowed && !!service && !!id)
  const location=source.data?.policy.addresses.find(x=>x.id===id && ['http','https'].includes(x.source))
  const { data, error, reload } = useRead(client, 'serviceNetworks', allowed)
  return <div className={s.stack}>
    <PageHeader title="服务监控" actions={<PageLink to="services" label="返回服务目录" />} />
    {!allowed ? <Alert type="warning" title="仅获准管理模块的管理员可维护本空间的内网放行。" /> :
      error ? <Alert type="error" title={error} action={<Button onClick={reload}>重试</Button>} /> :
      data ? <Editor location={location} detail={source.data} key={data.revision} client={client} initial={data} reload={() => void reload()} /> : <LoadState state="loading" />}
  </div>
}
