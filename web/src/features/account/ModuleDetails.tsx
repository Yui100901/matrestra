import type { ReactNode } from 'react'
import { features } from '@features'
import type { Client } from '../../api/client'
import type { Account, ModuleCheck, ModuleStatus } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useRead } from '../../patterns/useRead'
import { LoadState } from '../../ui'
import { describe, moduleName } from './moduleGuide'
import s from '../../patterns/Fields.module.css'
import { checksByModule } from './readiness'
import InstanceMetrics from './InstanceMetrics'
import FeatureReadiness from './FeatureReadiness'
import { HostChecks, HostOverview } from './HostChecks'
import { settings, type CheckTarget } from './hostSettings'
import type { CheckRead } from './useModuleChecks'
import styles from './Modules.module.css'
import { Button } from 'antd'

const descriptions: Record<string, [string, string]> = {
  direct_http: ['已装配 HTTP 与 HTTPS 采集器。', '直接采集器不可用。'],
}
const channels = ['https', 'wss', 'mqtt']
function explain(check: ModuleCheck) {
  return descriptions[check.code]?.[check.ready ? 0 : 1] ?? '此检查项请联系部署人员核对。'
}
function Targets({ client }: { client: Client }) {
  const { data, error, reload } = useRead(client, 'serviceList')
  if (error) return <div>暂时无法读取可见服务。<Button size="small" onClick={reload}>重新读取</Button></div>
  if (!data) return <LoadState state="loading" />
  return <div>{!data.items.length ? '当前没有可见服务，请确认已登记目标并获授权。' :
    '可见服务 ' + data.items.length + ' 个，已启用策略 ' + data.items.filter(v => v.enabled).length + ' 个，有采样记录 ' + data.items.filter(v => v.lastAt).length + ' 个。'}</div>
}

type Props = {
  client: Client; account: Account; item: ModuleStatus; list: ModuleStatus[]; locate: (id: string) => void
  target?: CheckTarget; read: CheckRead; change: ReactNode
}

export default function ModuleDetails({ client, account, item, list, locate, target, read, change }: Props) {
  const { links } = useNavigation()
  const guide = describe(item.id)
  const checks = checksByModule.get(item.id)
  const enabled = item.state === 'enabled'
  const ExecutionSettings = enabled && item.id === 'delivery' && account.permissions.includes('platform.modules') ?
    features.find(v => v.id === item.id)?.ExecutionSettings : undefined
  const required = item.id === 'platform' || item.id === 'iam'
  const active = (id: string) => list.some(m => m.id === id && m.state === 'enabled')
  const has = (point: string) => account.permissions.includes(point) || account.scoped.includes(point)
  const visible = (id: string) => links.some(v => v.id === id)
  const channel = channels.includes(item.id)
  const allowed = channel ? has('identity.read') && active('identity') :
    [...account.permissions, ...account.scoped].some(v => v.startsWith(item.id + '.'))
  const entries = allowed && enabled ? guide.entries.filter(visible) : []
  const ModuleSettings = enabled && account.permissions.includes('platform.modules') && features.find(v => v.id === item.id)?.ModuleSettings
  const reverse = list.filter(m => m.requires.includes(item.id) && m.state !== 'disabled')
  const link = (id: string) => <Button size="small" key={id} onClick={() => locate(id)}>
    {describe(id).title} · {active(id) ? '已启用' : '未启用'}
  </Button>
  return <section aria-label="模块详情" className={styles.detail}>
    <div className={s.stack}>
      <div className={s.actions}>
        <strong>模块详情 · {moduleName(item.id)}</strong>
        <span className={s.muted}>已安装 · 修订 {item.revision}</span>
      </div>
      <div className={s.actions}>
        <strong>直接依赖</strong>
        {item.requires.length ? item.requires.map(link) : '无'}
      </div>
      {!!reverse.length && <div className={s.actions}><strong>依赖本模块的在用模块</strong>{reverse.map(v => link(v.id))}</div>}
      <div>
        <div className={s.actions}>
          <strong>{required ? '所有空间必装' : '启停影响所有空间'}</strong>
          {change}
        </div>
        {!required && <div>{item.state === 'draining' ? '等待在途工作完成后自动停用。排空期间无法再次启停。' :
          enabled ? '停用后，其他会话也会失去相关业务入口。停止接收新任务，等待在途操作完成，保留已有数据。' :
            '启用后，已有授权可能恢复可用。各空间成员仍需获得相应的业务权限。'}</div>}
      </div>
      <div>
        <strong>运行条件</strong>
        {!enabled && <div>{item.state === 'draining' ? '正在等待已有任务结束，当前不接收新操作。' : '尚未启用。配置齐备后仍需单独预检并确认启用。'}</div>}
        {item.id !== 'platform' && item.checks?.filter(c => !Object.hasOwn(settings, c.code)).map(check => <div key={check.code}>{explain(check)}</div>)}
        {item.id === 'identity' && <div className={s.actions}><span>可选接入通道</span>
          {channels.map(id => list.some(v => v.id === id) ? link(id) : <span key={id}>{id.toUpperCase()} 未安装</span>)}
        </div>}
        {item.id === 'services' && enabled && (has('services.read') ?
          <Targets client={client} /> : <div>查看目标还需服务读取权限。</div>)}
        {!item.checks?.length && item.id !== 'identity' && <div>此模块仅核对安装、启停和依赖，未验证外部资源。</div>}
      </div>
      {item.id === 'platform' && !read.stale && account.member.installationRoot && account.permissions.includes('platform.modules') &&
        <InstanceMetrics client={client} />}
      {ExecutionSettings && <ExecutionSettings client={client} />}
      {item.id === 'platform' ? <HostOverview item={item} list={list} locate={locate} /> :
        <HostChecks item={item} target={target} read={read} account={account} identityEnabled={active('identity')} />}
      {ModuleSettings && <div className={s.actions}><ModuleSettings client={client} /></div>}
      {checks && <FeatureReadiness client={client} account={account} list={list} item={item} checks={checks} />}
      <div>
        <strong>本人可用范围</strong>
        <div>{!enabled ? '模块启用后再核对可用入口。' : !entries.length ? '当前没有可直接打开的业务入口，请核对本人权限。' :
          '已获授权的入口如下，具体对象及操作以当前授权为准。'}</div>
        <div className={s.actions}>
          {entries.map(id => <PageLink key={id} to={id} />)}
          <PageLink to="capabilities" label="核对本人权限" />
          {item.id === 'ai' && active('engine') && <PageLink to="engine" label="手动编辑执行图" />}
          {channel && !enabled && active('identity') && <PageLink to="devices" label="查看已有设备" />}
        </div>
      </div>
      <span className={s.muted}>{moduleName(item.id)} · 自检只读取状态，不发起连通测试或外部调用。</span>
    </div>
  </section>
}
