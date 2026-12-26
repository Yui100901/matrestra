import NextStep from '../../patterns/NextStep'
import { PageLink } from '../../patterns/Navigation'
import { useState } from 'react'
import { Alert, Button, Input, Tabs, Tag } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerItem, ContainerPage } from '../../api/generated'
import { LoadState, Panel } from '../../ui'
import { useQuery } from '../../patterns/useQuery'
import { Code, Hosts, HostFacts, Mounts, reference, target } from './Common'
import s from '../../patterns/Fields.module.css'

const status: Record<string, string> = {
  running: '运行中', created: '已创建', exited: '已退出', paused: '已暂停', restarting: '重启中',
  healthy: '健康', unhealthy: '异常', starting: '启动中', dead: '已终止',
}
type Scope = { client: Client, host: ContainerHost }

function Registry({ client, host }: Scope) {
  const [tag, set] = useState('')
  const [lookup, query] = useState('')
  const pin = useQuery(client, 'containerResolve', { target: target(host), tag: lookup }, !!lookup)
  const busy = !!lookup && !pin.data && !pin.error
  return <details>
    <summary>私库标签核验 · 凭据版本 {host.registryVersion}</summary>
    <div className={s.stack}>
      <div className={s.code}>{host.registry}</div>
      <div className={s.actions}>
        <Input className={s.grow} aria-label="私库标签" placeholder="输入标签，例如 stable" maxLength={128} value={tag}
          onChange={e => { set(e.target.value); query('') }} />
        <Button loading={busy} disabled={!/^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$/.test(tag)}
          onClick={() => { query(tag); pin.reload() }}>核验摘要</Button>
      </div>
      {pin.error && <Alert type="error" title={pin.error} description="请核对凭据授权、私库证书、平台和单平台清单。" />}
      {pin.data && <div className={s.note}>
        标签 {lookup} 已核验 · {pin.data.platform}。请把下列摘要填入执行图的拉取步骤。
        <Code label="清单摘要" value={pin.data.digest} />
      </div>}
    </div>
  </details>
}

function Container({ item: v, plan }: { item: ContainerItem, plan?: () => void }) {
  return <div className={s.row}>
    <div className={s.grow}>
      <div className={s.actions}><strong>{v.name}</strong><Tag>{status[v.state] ?? v.state}</Tag>
        {v.health && <Tag color={v.health === 'healthy' ? 'success' : 'warning'}>{status[v.health] ?? v.health}</Tag>}
      </div>
      <Code label="容器" value={v.id} />
      <Code label="镜像" value={v.image} />
      <details>
        <summary>配置与挂载 · {v.mounts.length}</summary>
        <div>用户 {v.user || '默认'} · 工作目录 {v.workingDir || '/'} · 网络 {v.network || '默认'}</div>
        <div>{v.readOnly ? '只读根目录' : '可写根目录'} · {v.privileged ? '特权容器' : '非特权'} · 重启策略 {v.restart || 'no'}</div>
        <div className={s.muted}>启动参数 {v.arguments} 项 · 环境变量 {v.environment} 项，隐藏具体值</div>
        <Mounts items={v.mounts} />
      </details>
    </div>
    {plan && <Button onClick={plan}>预览打包</Button>}
  </div>
}

type Capture = (host: ContainerHost, item: ContainerItem) => void

function Live({ client, host, capture, registry }: Scope & { capture?: Capture, registry: boolean }) {
  const [read, enable] = useState(false)
  const info = useQuery(client, 'containerInventory', target(host), read)
  const v = info.data
  const changed = v && (v.host.engine !== host.engine || reference(v.host) !== reference(host) ||
    v.host.policyRevision !== host.policyRevision || v.host.credentialVersion !== host.credentialVersion ||
    v.host.platform !== host.platform || v.host.stage !== host.stage || v.host.projectId !== host.projectId)
  return <div className={s.stack}>
    <HostFacts host={host} />
    {registry && host.registry && <Registry client={client} host={host} />}
    <div className={s.actions}>
      <Button aria-label="刷新清单" type="primary" icon={<ReloadOutlined />} loading={read && !v && !info.error}
        onClick={() => { enable(true); info.reload() }}>刷新清单</Button>
      <span className={s.muted}>每次刷新均通过 SSH 重新查询。退出或停写后请再次刷新。</span>
    </div>
    {info.error && <Alert type="error" title="清单查询失败，已清空上次结果" description={info.error} />}
    {changed && <Alert type="warning" title="目标配置已变化，请重新加载项目记录。" />}
    {v && !changed && <Tabs items={[
      { key: 'containers', label: '容器 ' + v.containers.length, children: v.containers.length
        ? v.containers.map(x => <Container key={x.id} item={x} plan={capture && (() => capture(host, x))} />)
        : <LoadState state="empty" /> },
      { key: 'images', label: '镜像 ' + v.images.length, children: v.images.length
        ? v.images.map(x => <div className={s.row} key={x.id}><div className={s.grow}>
          <strong>{x.tags.join('、') || '无标签'}</strong> · {x.platform}
          <Code label="本机摘要" value={x.id} />
          {x.digests.map(d => <Code key={d} label="仓库摘要" value={d} />)}
        </div></div>) : <LoadState state="empty" /> },
      { key: 'volumes', label: '命名卷 ' + v.volumes.length, children: v.volumes.length
        ? v.volumes.map(x => <div key={x.name} className={s.row}><div className={s.grow}>
          <strong>{x.name}</strong> · {x.driver} · {x.local ? '本地卷' : '不支持打包'}
          {v.containers.filter(c => c.mounts.some(m => m.type === 'volume' && m.name === x.name)).map(c =>
            <div className={s.code} key={c.id}>{c.name} · {status[c.state] ?? c.state} · {c.mounts.filter(m => m.name === x.name).map(m => m.access).join('、')}</div>)}
        </div></div>) : <LoadState state="empty" /> },
    ]} />}
  </div>
}

export default function Inventory({ client, page, capture, project }: { client: Client, page: ContainerPage, capture: Capture, project: string }) {
  const [selected, choose] = useState('')
  const host = page.targets.find(v => v.targetId === selected) ?? page.targets[0]
  if (!host) return <NextStep kind="required"
    message="当前项目没有可用的容器主机。请核对容器模块已启用、宿主已配置容器主机，再关联项目环境的服务器、核验 SSH 指纹并登记部署目标。返回后刷新主机清单。"
    action={<>
      <PageLink to="modules" label="查看模块自检" />
      <PageLink to="projects" params={{ project }} label="前往项目工作台" />
      <PageLink to="ssh" label="核对 SSH 接入" />
      <PageLink to="delivery" params={{ project, panel: 'deploy' }} label="查看部署目标" />
    </>} />
  return <Panel title="主机清单">
    <div className={s.stack}>
      <Hosts label="清单主机" hosts={page.targets} host={host} choose={choose} />
      <Live key={JSON.stringify(host)} client={client} host={host} capture={page.canCapture ? capture : undefined} registry={page.canImage} />
    </div>
  </Panel>
}
