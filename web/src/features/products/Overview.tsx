import { useState } from 'react'
import type { Client } from '../../api/client'
import { NodeDialog } from '../inventory/NodeProfile'
import { Alert, Button } from 'antd'
import type { ProductChange, ProductDetail, Release } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { Details } from '../../patterns/Review'
import CopyableID from '../../patterns/CopyableID'
import { LoadState, Panel, Status } from '../../ui'
import { actions, available, date, feature, label, states } from './policy'
import s from '../../patterns/Fields.module.css'

const releaseActions: Record<string, string[]> = {
  draft: ['publish', 'schedule'], scheduled: ['publish', 'cancel'],
  published: ['disable', 'deprecate'], disabled: ['restore', 'deprecate'],
}

type Props = {
  data: ProductDetail
  version?: string
  installation?: string
  section?: string
  licenses: boolean
  rights: string[]
  deviceRead: boolean
  canReadType: boolean
  nodeClient?: Client
  busy: boolean
  start: (action: string, values?: Partial<ProductChange>) => void
}

export default function Overview({ data, version, installation, section, licenses, rights, deviceRead, canReadType, nodeClient, busy, start }: Props) {
  const { replaceQuery } = useNavigation()
  const [node, show] = useState('')
  const current = version ? 'releases' : installation ? 'installations' : section
  const visits = [['', '全部信息'], ['releases', '版本记录'], ['policy', '权益策略'], ['installations', '查看安装']] as const
  function select(next: string) {
    replaceQuery(q => {
      q.delete('version')
      q.delete('installation')
      if (next) q.set('section', next)
      else q.delete('section')
    })
  }
  const installations = installation ? data.installations.filter(i => i.id === installation) : data.installations
  const releases = version ? data.releases.filter(v => v.id === version) : data.releases
  const p = data.product
  const policy = rights.includes('products.policy')
  const publish = rights.includes('products.publish')
  const install = rights.includes('products.install') && deviceRead
  function releaseButton(v: Release, action: string) {
    const ready = p.state === 'active' || !['schedule', 'publish'].includes(action)
    return <Button key={action} disabled={busy || !ready} danger={['disable', 'deprecate'].includes(action)}
      onClick={() => start(action, { releaseId: v.id })}>{actions[action]}</Button>
  }
  return <>
    <Panel title={p.name} extra={<Status tone={p.state === 'active' ? 'success' : 'warning'}>{states[p.state]}</Status>}>
      <Details values={[['产品标识', <CopyableID value={p.id} label="复制产品编号" />], ['当前修订', String(p.revision)], ['最低版本', label(data, p.minimum)],
        ['本地宽限', p.grace ? '还需客户端开启' : '关闭']]} />
      {policy && <div className={s.row}>
        <Button disabled={busy} onClick={() => start('rename', { name: p.name })}>修改名称</Button>
        <Button disabled={busy} onClick={() => start('minimum', { releaseId: p.minimum })}>设置最低版本</Button>
        {p.state === 'active' ? <Button danger disabled={busy} onClick={() => start('pause')}>暂停产品</Button>
          : <Button disabled={busy} onClick={() => start('resume')}>恢复产品</Button>}
      </div>}
    </Panel>
    <nav className={s.actions} aria-label="产品分区">
      {visits.map(([key, name]) => <Button key={key} aria-pressed={(current ?? '') === key}
        type={(current ?? '') === key ? 'primary' : 'default'} onClick={() => select(key)}>{name}</Button>)}
      {licenses && <PageLink to="licenses" label="查看许可" params={{ product: p.id }} />}
    </nav>
    {(!current || current === 'releases') && <Panel title="版本发布" extra={publish && <Button type="primary" disabled={busy} onClick={() => start('draft')}>新建版本</Button>}>
      <div className={s.muted}>按实际发布时间判断最低版本。同一毫秒内按发布顺序排列。</div>
      {version && <div className={s.actions}>
        {releases.length ? <strong>指定版本</strong> : <Alert type="warning" title="当前版本不可用，请核对所属产品。" />}
        <Button onClick={() => select('')}>全部版本</Button>
      </div>}
      {!releases.length ? !version && <LoadState state="empty" /> : releases.map(v =>
        <div className={s.row} key={v.id}>
          <div className={s.grow}>
            <strong>{v.label}</strong>
            {!version && <PageLink to="products" label="版本详情" params={{ product: p.id, version: v.id }} />}
            <div><CopyableID value={v.id} label="复制版本编号" /></div>
            {v.publishedAt > 0 && <div className={s.muted}>第 {v.order} 次发布 · {date(v.publishedAt)}</div>}
            {v.scheduledAt > 0 && <div className={s.muted}>计划发布 · {date(v.scheduledAt)}</div>}
          </div>
          <Status tone={available(data, v) ? 'success' : 'neutral'}>{states[v.state]}</Status>
          {v.state === 'published' && <span>{available(data, v) ? '准入可用' : '当前不支持'}</span>}
          {publish && releaseActions[v.state]?.map(action => releaseButton(v, action))}
        </div>)}
    </Panel>}
    {(!current || current === 'policy') && <Panel title="功能权益" extra={policy && <Button disabled={busy}
      onClick={() => start('policy', { features: p.features, grace: p.grace })}>设置功能权益</Button>}>
      {!p.features.length ? <div className={s.note}>尚未声明功能，默认拒绝。</div> :
        p.features.map(f => <div key={f.key} className={s.row}>{feature(f)}</div>)}
    </Panel>}
    {(!current || current === 'installations') && <Panel title="安装实例" extra={install && <Button disabled={busy || p.state !== 'active'} onClick={() => start('install')}>登记安装</Button>}>
      {installation && <div className={s.actions}>
        {installations.length ? <strong>指定安装</strong> : <Alert type="warning" title="当前安装不可用，请核对所属产品。" />}
        <Button onClick={() => select('installations')}>全部安装</Button>
      </div>}
      {!installations.length ? !installation && <LoadState state="empty" /> : installations.map(i =>
        <div className={s.row} key={i.id} role="group" aria-label={'安装 ' + i.id}>
          <div className={s.grow}>
            <strong>版本 {label(data, i.releaseId)}</strong>
            <div>安装 <CopyableID value={i.id} label="复制安装编号" /></div>
            {i.nodeId && <div>节点 <CopyableID value={i.nodeId} label="复制节点编号" /></div>}
            {i.deviceId && <div>设备 <CopyableID value={i.deviceId} label="复制设备编号" /></div>}
          </div>
          <Status>{i.state === 'active' ? '已安装' : '已卸载'}</Status>
          {!installation && <PageLink to="products" label="安装详情" params={{ product: p.id, installation: i.id }} />}
          {nodeClient && i.nodeId && <Button disabled={busy} onClick={() => show(i.nodeId)}>节点详情</Button>}
          {install && (i.deviceId || i.state === 'disabled') && <>
            <Button disabled={busy || p.state !== 'active'} onClick={() => start('upgrade', { installationId: i.id })}>
              {i.state === 'active' ? '设置安装版本' : '重新安装'}</Button>
            {i.state === 'active' && <Button danger disabled={busy} onClick={() => start('uninstall', { installationId: i.id })}>卸载实例</Button>}
          </>}
        </div>)}
    </Panel>}
    {node && nodeClient && <NodeDialog key={node} canReadType={canReadType} client={nodeClient} id={node} close={() => show('')} />}
  </>
}
