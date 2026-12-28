import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Modal, Select, Tabs, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { ServerDocker as Connection, ServerDockerConfig, ServerDockerReview } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { LoadState, Panel } from '../../ui'
import { Code, kind, Summary } from './Common'
import { ImageTools } from './ImageTools'
import { BundleDownload } from './ArchiveBundle'
import ImageHistory from './ImageHistory'
import { heldBy } from './assetReferences'
import ImageAction, { type ImagePlan } from './ImageAction'
import RuntimeList from './RuntimeList'
import DockerReport, {Retention} from './Resources'
import RecordView from './Record'
import DockerFleet from './DockerFleet'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client, server: string }
type Scope = { client: Client, connection: Connection }

function rights(v: ServerDockerConfig) {
  return ['读取容器、镜像和卷', v.control && '容器启停', v.images && '镜像管理', v.transfer && '应用迁移'].filter(Boolean).join(' · ')
}

function Settings({client, connection: v, saved}: Scope & {saved: () => void}) {
  const {params} = useNavigation()
  const requested = params.getAll('project')
  const [draft, edit] = useState(() => v.config.revision === 0 && requested.length === 1 && /^[A-Z2-7]{26}$/.test(requested[0]!)
    ? {...v.config, projectId:requested[0]!} : v.config)
  const [change, confirm] = useState<ServerDockerReview>()
  const [keyword, search] = useState('')
  const projects = useQuery(client, 'projectSearch', {keyword, limit: 100, offset: 0})
  const {busy, run, error, clear} = useAction()
  const review = (config:ServerDockerConfig) => void run(async () => confirm(await client.call('serverDockerReview', config)))
  const projectName = projects.data?.items.find(p => p.id === draft.projectId)?.name
  const admin = v.user === 'root' || /^(root|0)(:|$)/.test(draft.runtimeUser)
  const valid = /^\/(var\/)?run\/(user\/[0-9]+\/)?docker\.sock$/.test(draft.socket) &&
    (!draft.runtimeUser || /^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,31}(:[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,31})?$/.test(draft.runtimeUser))
  return <div className={s.stack}>
    <label className={s.field}>Docker 套接字
      <Input value={draft.socket} onChange={e => edit({...draft, socket:e.target.value.trim()})} />
      <small>使用服务器本地套接字，例如 /var/run/docker.sock 或 /run/user/1000/docker.sock。</small>
    </label>
    <label className={s.field}>新建容器运行用户
      <Input value={draft.runtimeUser} placeholder="留空沿用镜像设置，例如 1000:1000 或 app" maxLength={65}
        onChange={e => edit({...draft, runtimeUser:e.target.value.trim()})} />
      <small>仅影响从镜像新建的容器，已有容器和应用恢复沿用原配置。</small>
    </label>
    <div className={s.field}>允许使用此引擎的项目（可选）
      <Select aria-label="允许使用此引擎的项目" placeholder="仅在服务器内使用" allowClear
        value={draft.projectId || undefined} showSearch={{filterOption:false, onSearch:search}}
        options={projects.data?.items.map(p => ({label:p.name, value:p.id}))}
        onChange={id => edit({...draft, projectId:id || '', transfer:!!id && draft.transfer})} />
      <small>关联后可在项目中选择这台服务器，使用项目镜像仓库。项目成员仍须有相应操作权限与 SSH 授权。</small>
      {projects.error && <Alert type="warning" title="无法获取项目列表，仍可独立接入服务器。" />}
    </div>
    <div className={s.actions}>
      <Checkbox checked disabled>读取清单</Checkbox>
      <Checkbox checked={draft.control} onChange={e => edit({...draft,control:e.target.checked})}>容器启停</Checkbox>
      <Checkbox checked={draft.images} onChange={e => edit({...draft,images:e.target.checked})}>镜像管理与部署</Checkbox>
      <Checkbox checked={draft.transfer} disabled={!draft.projectId} onChange={e => edit({...draft,transfer:e.target.checked})}>项目应用打包与恢复</Checkbox>
    </div>
    {admin && <Alert type="warning" title="使用 root 权限" description="请确认确实需要管理员身份。可在 SSH 接入中选择低权限用户，并为新建容器指定非 root 用户。" />}
    {!valid && <Alert type="warning" title="请核对套接字路径和运行用户格式。" />}
    {error && !change && <Alert type="error" title={error} description="请检查 SSH 隧道转发、套接字权限及引擎是否已在其他服务器接入。" />}
    <div className={s.actions}>
      <Button type="primary" loading={busy} disabled={!valid || !v.user} onClick={() => review({...draft, enabled:true})}>检测并确认配置</Button>
      {v.config.enabled && <Button danger disabled={busy} onClick={() => review({...v.config, enabled:false})}>停用接入</Button>}
    </div>
    {change && <Modal open title={change.config.enabled?'确认 Docker 接入':'停用 Docker 接入'}
      okText={change.config.enabled?'保存配置':'确认停用'} okButtonProps={{danger:!change.config.enabled}}
      confirmLoading={busy} onCancel={() => { if (!busy) { clear(); confirm(undefined) } }}
      onOk={() => void run(async () => { await client.call('serverDockerApply', change); saved() })}>
      <div className={s.stack}>
        <Code label="引擎" value={change.engine} />
        <Code label="SSH 指纹" value={change.fingerprint} />
        <div>{change.platform} · {change.user} · {change.config.socket}</div>
        {change.config.enabled ? <>
          <div>新容器用户　{change.config.runtimeUser || '跟随镜像'}</div>
          <div>项目　{projectName || change.config.projectId || '未关联'}</div>
          <div>{rights(change.config)}</div>
          <Alert type="warning" title="Docker 套接字允许管理整台服务器的容器，请核对操作范围。" />
        </> : <Alert type="warning" title="将停止通过控制台管理该引擎，服务器上的容器保持原状。" />}
        {error && <Alert type="error" title={error} />}
      </div>
    </Modal>}
  </div>
}

function Resources({client, connection:v, open}:Scope & {open:(id:string)=>void}) {
  const {params, replaceQuery} = useNavigation()
  const requested = params.getAll('container')
  const revisions = params.getAll('containerRevision')
  const stale = !!(requested.length || revisions.length) && (requested.length !== 1 || !/^[a-f0-9]{64}$/.test(requested[0] ?? '') ||
    revisions.length !== 1 || revisions[0] !== String(v.config.revision) || params.get('server') !== v.config.serverId)
  const [local, choose] = useState('')
  const current = requested[0] ?? local
  function select(id: string) {
    choose(id)
    if (requested.length || revisions.length) replaceQuery(q => { q.delete('container'); q.delete('containerRevision') })
  }
  const [plan, prepare] = useState<ImagePlan>()
  const {data, error, reload} = useQuery(client, 'containerInventory', v.target, !stale)
  if (stale) return <Alert type="warning" title="容器标识不完整或服务器接入已变化，请重新选择。"
    action={<Button onClick={() => select('')}>查看当前容器</Button>} />
  if (error) return <Alert type="error" title="读取 Docker 清单失败" description={error} action={<Button onClick={reload}>重试</Button>} />
  if (!data) return <LoadState state="loading" />
  if (data.host.engine !== v.engine || data.host.revision !== v.config.revision) return <Alert type="warning" title="服务器设置已变化，请刷新页面。" />
  return <>
    <div className={s.actions}><DockerReport client={client} host={data.host} open={open} images={v.canImage} control={v.canControl} /></div>
    <Tabs tabBarExtraContent={<Button onClick={reload}>刷新清单</Button>} items={[
      { key:'containers', label:'容器 ' + data.containers.length, children: current || data.containers.length ?
        <RuntimeList canImage={v.canImage} client={client} inventory={data} control={v.canControl} current={current} select={select} review={open} /> :
        <LoadState state="empty" /> },
      { key:'images', label:'镜像 ' + data.images.length, children:<div className={s.stack}>
        {v.canImage && <div className={s.actions}><ImageTools client={client} host={data.host} hosts={[data.host]} inventory={data}
          open={open} changed={reload} /></div>}
        {data.images.length ? data.images.map(image =>
        <div className={s.row} key={image.id}>
          <div className={s.grow}>
            <strong>{image.tags.join('、') || '无标签'}</strong> · {image.platform}
            {heldBy(image) && <Tag color="warning">{heldBy(image)}</Tag>}
            <Code label="镜像 ID" value={image.id} />
            {image.digests.map(d => <Code label="仓库摘要" key={d} value={d} />)}
          </div>
          <ImageHistory client={client} host={data.host} image={image} />
          {v.canImage && <div className={s.actions}>
            <Retention client={client} host={data.host} open={open} item={image}/>
            <Button type="primary" onClick={() => prepare({kind:'create',image,host:data.host,canControl:v.canControl})}>创建容器</Button>
            {(['deploy','tag','untag','export','remove'] as const).map(action =>
            (action === 'untag' ? image.tags.length > 1 : action !== 'remove' || image.tags.length <= 1) &&
            <Button key={action} disabled={action==='remove' && (!!image.protected || !!heldBy(image) || data.containers.some(c=>c.image===image.id))} danger={action==='remove' || action==='untag'}
              onClick={() => prepare({kind:action, image, host:data.host})}>{kind[action]}</Button>)}</div>}
        </div>) : <LoadState state="empty" />}</div> },
      { key:'volumes', label:'卷 ' + data.volumes.length, children:data.volumes.length ? data.volumes.map(m =>
        <div key={m.name} className={s.row}><div className={s.code}>{m.name} · {m.driver}</div></div>) : <LoadState state="empty" /> },
    ]} />
    {plan && <ImageAction client={client} plan={plan} close={() => prepare(undefined)} open={open} />}
  </>
}

function Connected({client, connection:v, saved}:Scope & {saved:()=>void}) {
  const server = v.config.serverId
  const [editing, edit] = useState(!v.ready)
  const [id, select] = useState('')
  const [quick, confirm] = useState(false)
  const [offset, move] = useState(0)
  const records = useQuery(client, 'serverDockerRecords', {serverId:server, id, offset:id ? 0 : offset}, !!v.config.revision)
  const item=records.data?.items[0]
  if (id && item?.id === id) return <RecordView open={select} hosts={[{...item.host, ...v.target, canWriteArchive:v.canWriteArchive}]} client={client} item={item} quick={quick} consumed={() => confirm(false)}
    back={() => select('')} reload={records.reload} />
  if (id) return records.error || records.data ? <Alert type="error" title={records.error || '无法读取此操作记录。'}
    action={<Button onClick={() => select('')}>返回</Button>} /> : <LoadState state="loading" />
  return <div className={s.stack}>
    <Panel title="Docker 接入" extra={<Tag color={v.ready?'success':'default'}>{v.ready?'已配置':v.config.enabled?'需重新检测':'未启用'}</Tag>}>
      <div className={s.stack}>
        <div className={s.actions}><DockerFleet client={client} server={server} /></div>
        {!v.user ? <Alert type="warning" title="请先完成 SSH 接入，核对主机指纹和凭据授权。"
          action={<PageLink to="servers" params={{server, tab:'ssh'}} label="设置 SSH" />} /> :
          <div className={s.actions}>SSH · {v.user}{v.user==='root' && <Tag color="warning">管理员权限</Tag>}
            {v.ready && <span>{v.platform} · {rights(v.config)}</span>}
          </div>}
        {v.preset && <Alert type="info" title="此引擎已由安装配置接管，请在对应项目查看。" />}
        {v.ready && <div className={s.actions}>
          {v.canBind && <Button onClick={() => edit(!editing)}>{editing?'收起设置':'修改接入设置'}</Button>}
          {v.config.projectId && <PageLink to="images" params={{project:v.config.projectId}} label="项目镜像与仓库" />}
        </div>}
        {v.canBind && editing && (v.user || v.config.enabled) && <Settings client={client} connection={v} saved={saved} />}
        {!v.canBind && !v.ready && !v.preset && !!v.user && <Alert type="info" title="请联系有服务器 Docker 接入权限的成员进行设置。" />}
      </div>
    </Panel>
    {v.ready && <Resources client={client} connection={v} open={id => {confirm(true);select(id)}} />}
    {!!v.config.revision && <Panel title="服务器操作记录" extra={<Button onClick={records.reload}>刷新记录</Button>}>
      {records.error && <Alert type="error" title={records.error} />}
      {v.canArchive && records.data && <BundleDownload client={client} items={records.data.items} />}
      {records.data?.items.map(op => <div className={s.row} key={op.id}><Summary item={op} /><Button onClick={() => select(op.id)}>查看详情</Button></div>)}
      {records.data && !records.data.items.length && <span className={s.muted}>暂无独立服务器操作记录。</span>}
      {(!!offset || records.data?.more) && <div className={s.actions}>
        <Button disabled={!offset} onClick={() => move(offset - 50)}>上一批</Button>
        <Button disabled={!records.data?.more} onClick={() => move(offset + 50)}>下一批</Button>
      </div>}
    </Panel>}
  </div>
}

export default function ServerDocker({client, server}:Props) {
  const {data,error,reload} = useQuery(client,'serverDocker',{id:server})
  if (error) return <Alert type="error" title="无法读取 Docker 接入信息" description={error} action={<Button onClick={reload}>重试</Button>} />
  if (!data) return <LoadState state="loading" />
  return <Connected key={server + ':' + data.config.revision} client={client} connection={data} saved={reload} />
}
