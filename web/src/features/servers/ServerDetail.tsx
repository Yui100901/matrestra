import NodeAgent, { AgentStatus } from './NodeAgent'
import { Suspense } from 'react'
import { Alert, Button, Tag } from 'antd'
import { ArrowLeftOutlined } from '@ant-design/icons'
import { features } from '@features'
import type { Device, NodeEndpoint, NodeGroup, Server, SSHStatus } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { requestLeave } from '../../patterns/useDraft'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import { addresses, Access } from './ServerCard'
import s from '../../patterns/Fields.module.css'
import css from './Servers.module.css'

export default function ServerDetail({ context, server, groups, status, manage, edit, refresh, agent, now, agentError }: {
  agent?: Device; now: number; agentError: string
  context: Context; server: Server; groups: NodeGroup[]; status?: SSHStatus; manage: boolean
  edit: (remove?: boolean, endpoint?: NodeEndpoint) => void; refresh: () => void
}) {
  const { client, account } = context
  const { params, replaceQuery, links, navigate, hasReturn, returnPath } = useNavigation()
  const id = server.id
  const hosts = features.find(f => f.id === 'servers')
  const SSH = status && hosts?.ServerAccess
  const Monitoring = SSH && has(account,'ssh.collect') && hosts?.ServerMonitoring
  const System = SSH && hosts?.ServiceRuntime
  const Delivery = has(account, 'platform.modules') && features.find(f => f.id === 'delivery')?.ServerPanel
  const Docker = has(account, 'containers.read') && features.find(f => f.id === 'containers')?.ServerPanel
  const canOperate = !!SSH && links.some(l => l.id === 'ops')
  const ConfigFiles = canOperate && (has(account, 'ops.file_read') || has(account, 'ops.file_write')) && features.find(v => v.id === 'ops')?.ServerConfigFiles
  const tabs: [string, string][] = [['overview', '概览']]
  if (Monitoring) tabs.push(['metrics', '资源监控'])
  if (SSH) tabs.push(['ssh', 'SSH 接入'])
  tabs.push(['agent', '节点代理'])
  if (Delivery) tabs.push(['delivery', '构建与部署'])
  if (canOperate) tabs.push(['ops', '运维命令'])
  if (ConfigFiles) tabs.push(['files', '配置文件'])
  if (System) tabs.push(['systemd', '系统服务'])
  if (Docker) tabs.push(['containers', '容器'])
  const tab = params.getAll('tab').length > 1 ? '' : params.get('tab') ?? 'overview'
  const detail = useQuery(client, 'nodeDetail', { id }, !!SSH && ['ssh','overview','ops'].includes(tab), String(server.revision))
  const selected = detail.data?.id === id && detail.data.kind === 'server' && detail.data.revision === server.revision ? detail.data : undefined
  const switchTo = (next: string) => requestLeave(() => replaceQuery(q => {
    for (const key of [...q.keys()]) if (key !== 'server') q.delete(key)
    if (next !== 'overview') q.set('tab', next)
  }))
  return <div className={s.stack}>
    <PageHeader title={server.name} actions={<>
      <Button icon={<ArrowLeftOutlined />} type="text" onClick={() => hasReturn && returnPath === '/console/servers' ?
        history.back() : navigate('/console/servers')}>全部服务器</Button>
      {manage && <>
        <Button onClick={() => edit()}>编辑服务器</Button>
        <Button danger onClick={() => edit(true)}>移除服务器</Button>
      </>}
    </>} />
    <div className={css.actions}><div className={css.endpoint}>{addresses(server) || '尚未登记地址'}</div>
      {tab !== 'ssh' && <Access status={status} />}
      {agent && tab !== 'agent' && <AgentStatus device={agent} now={now} />}
      {groups.map(v => <Tag className={css.tag} key={v.id} color="cyan">{v.name}</Tag>)}
      {server.profile.tags.map(v => <Tag className={css.tag} key={v}>{v}</Tag>)}
    </div>
    <nav className={css.nav} aria-label="服务器管理">
      {tabs.map(([key, label]) => <Button key={key} type={tab === key ? 'primary' : 'default'}
        aria-current={tab === key ? 'page' : undefined} onClick={() => switchTo(key)}>{label}</Button>)}
    </nav>
    <Suspense fallback={<LoadState state="loading" />}>
      {tab === 'agent' && <NodeAgent context={context} server={server} device={agent} now={now} refresh={refresh} error={agentError} />}
      {tab === 'overview' && <div className={s.stack}>
        {server.profile.description && <div className={css.info}>{server.profile.description}</div>}
        <div className={css.actions}>
          {SSH && <Button onClick={() => switchTo('ssh')}>{status?.state === 'trusted' ? '检查连接' : '配置 SSH'}</Button>}
          {canOperate && <PageLink to="ops" params={{ nodes:id, kind:'command' }} label="新建运维任务" />}
          <PageLink to="services" params={{ node:id, register:'1' }} label="登记监控" />
          <Button onClick={() => { refresh(); detail.reload() }}>刷新</Button>
        </div>
        {!SSH && <Alert type="info" title="服务器已登记" description="启用 SSH 模块并取得这台服务器的连接查看权限后，可继续配置接入。" />}
      </div>}
      {tab === 'ops' && canOperate && <div className={css.actions}>
        {has(account, 'ops.configure') && <PageLink to="ops" params={{ settings: id }} label="运维设置" />}
        <PageLink to="ops" params={{ nodes: id, kind: 'read' }} label="读取配置文件" />
        <PageLink to="ops" params={{ nodes: id, kind: 'write' }} label="下发文件" />
        <PageLink to="ops" params={{ nodes: id, kind: 'command' }} label="执行运维命令" />
      </div>}
      {SSH && (tab === 'ssh' || tab === 'overview' || tab === 'ops' && canOperate) &&
        (detail.error || detail.data && !selected ? <Alert type="warning" title={detail.error || '服务器已更新，请刷新后重新核对。'}
          action={<Button onClick={refresh}>刷新服务器</Button>} /> : selected ?
          <Panel title={tab === 'overview' ? '资源信息' : tab === 'ops' ? '命令与记录' : '连接配置'}>
            <SSH key={tab + server.revision} {...context} node={selected} checking={false} section={tab} changed={refresh}
              editEndpoint={manage ? endpoint => edit(false, endpoint) : undefined} />
          </Panel> : <LoadState state="loading" />)}
      {tab === 'metrics' && Monitoring && <Monitoring client={client} servers={[server]} initial={[id]}
        ops={canOperate && has(account, 'ops.configure')} delivery={!!Delivery} docker={!!Docker} />}
      {tab === 'files' && ConfigFiles && <ConfigFiles key={id} client={client} server={server} />}
      {tab === 'systemd' && System && <System {...context} />}
      {tab === 'delivery' && Delivery && <Delivery client={client} server={id} />}
      {tab === 'containers' && Docker && <Docker client={client} server={id} />}
      {!tabs.some(([key]) => key === tab) && <Alert type="warning" title="该功能尚未启用或当前账号没有权限。"
        action={<Button onClick={() => switchTo('overview')}>查看概览</Button>} />}
    </Suspense>
  </div>
}
