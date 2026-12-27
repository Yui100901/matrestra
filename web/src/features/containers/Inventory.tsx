import NextStep from '../../patterns/NextStep'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useState } from 'react'
import { Alert, Button, Input, Tabs } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { ContainerHost, ContainerItem, ContainerPage } from '../../api/generated'
import { LoadState, Panel } from '../../ui'
import { useQuery } from '../../patterns/useQuery'
import { Code, Hosts, HostFacts, reference, status, target } from './Common'
import s from '../../patterns/Fields.module.css'
import RuntimeList from './RuntimeList'
import Resources from './Resources'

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

type Capture = (host: ContainerHost, item: ContainerItem) => void

function Live({ client, host, hosts, capture, registry, control, review, direct, select, current }: Scope & {
  hosts:ContainerHost[]; capture?: Capture; registry: boolean; control: boolean; review: (id: string) => void
  direct: boolean; current: string; select: (id: string) => void
}) {
  const [read, enable] = useState(direct)
  const info = useQuery(client, 'containerInventory', target(host), read)
  const v = info.data
  const changed = v && (v.host.engine !== host.engine || reference(v.host) !== reference(host) ||
    v.host.policyRevision !== host.policyRevision || v.host.credentialVersion !== host.credentialVersion ||
    v.host.platform !== host.platform || v.host.stage !== host.stage || v.host.projectId !== host.projectId)
  return <div className={s.stack}>
    <details><summary>连接与引擎详情 · {host.platform}</summary><HostFacts host={host} /></details>
    {registry && host.registry && <Registry client={client} host={host} />}
    <div className={s.actions}>
      <Button aria-label="刷新清单" type="primary" icon={<ReloadOutlined />} loading={read && !v && !info.error}
        onClick={() => { enable(true); info.reload() }}>刷新清单</Button>
      <Resources client={client} host={host} open={review} images={registry} control={control}/>
      <span className={s.muted}>通过 SSH 查询 Docker。刷新可查看服务器上所有已创建的容器。</span>
    </div>
    {info.error && <Alert type="error" title="清单查询失败，已清空上次结果" description={info.error} />}
    {changed && <Alert type="warning" title="目标配置已变化，请重新加载项目记录。" />}
    {v && !changed && <Tabs items={[
      { key: 'containers', label: '容器 ' + v.containers.length, children: v.containers.length
        ? <RuntimeList canImage={registry} hosts={hosts} client={client} inventory={v} control={control} review={review} current={current} select={select}
            capture={capture && (item => capture(host, item))} />
        : <LoadState state="empty" /> },
      { key: 'images', label: '镜像 ' + v.images.length, children: v.images.length
        ? v.images.map(x => <div className={s.row} key={x.id}><div className={s.grow}>
          <strong>{x.tags.join('、') || '无标签'}</strong> · {x.platform}
          <PageLink to="images" params={{project: host.projectId, target:host.targetId, image:x.id}} label="查看镜像详情" />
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

export default function Inventory({ client, page, capture, project, review }: {
  client: Client, page: ContainerPage, capture: Capture, project: string, review: (id: string) => void
}) {
  const { params, replaceQuery } = useNavigation()
  const targetId = params.get('target')
  const current = params.get('container') ?? ''
  const invalid = params.getAll('target').length > 1 || params.getAll('container').length > 1 ||
    (params.has('container') && (!targetId || !/^[a-f0-9]{64}$/.test(current))) ||
    (targetId !== null && (params.get('project') !== project || !page.targets.some(v => v.targetId === targetId)))
  const host = invalid ? undefined : targetId ? page.targets.find(v => v.targetId === targetId) : page.targets[0]
  function choose(id: string, container = '') {
    replaceQuery(q => {
      q.set('project', project)
      if (id) q.set('target', id)
      else q.delete('target')
      if (container) q.set('container', container)
      else q.delete('container')
    })
  }
  if (invalid) return <Alert type="warning" title="链接中的容器主机不可用或目标不明确，请重新选择。"
    action={<Button onClick={() => choose('')}>返回主机清单</Button>} />
  if (!host) return <NextStep kind="required"
    message="当前项目没有可用的容器主机。请选择服务器，在 Docker 接入设置中关联此项目。"
    action={<PageLink to="servers" label="前往服务器管理" />} />
  return <Panel title="主机清单">
    <div className={s.stack}>
      <Hosts label="清单主机" hosts={page.targets} host={host} choose={id => choose(id)} />
      <PageLink to="images" params={{ project, target: host.targetId }} label="管理本机镜像与镜像仓库" />
      <Live hosts={page.targets} key={JSON.stringify(host)} client={client} host={host} capture={page.canCapture && !host.disabledTransfer ? capture : undefined} registry={page.canImage && !host.disabledImages}
        control={page.canControl && !host.disabledControl} current={current} review={review} direct={!!targetId} select={id => choose(host.targetId, id)} />
    </div>
  </Panel>
}
