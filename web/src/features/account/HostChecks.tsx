import { useState } from 'react'
import { Button, Input, Tag } from 'antd'
import type { Account, ModuleCheck, ModuleStatus } from '../../api/generated'
import { endpoints } from '../../api/routes'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { moduleName } from './moduleGuide'
import { deploymentChecklist, hostSetting, settingScope, status, type CheckTarget } from './hostSettings'
import type { CheckRead } from './useModuleChecks'
import styles from './Modules.module.css'
import s from '../../patterns/Fields.module.css'

function Summary({ id, check }: { id: string; check: ModuleCheck }) {
  const setting = hostSetting(id, check)
  if (!setting) return null
  return <span>{setting.name} <Tag color={check.ready ? 'green' : setting.optional ? undefined : 'orange'}>{status(check)}</Tag></span>
}

function CopyChecklist({ value }: { value: string }) {
  const [state, set] = useState<'copying' | 'copied' | 'manual'>()
  async function copy() {
    if (state === 'copying') return
    set('copying')
    try {
      await navigator.clipboard.writeText(value)
      set('copied')
    } catch { set('manual') }
  }
  return <>
    <Button data-action="copy" onClick={() => void copy()}>复制处理清单</Button>
    {state === 'copied' && <span role="status">已复制处理清单</span>}
    {state === 'manual' && <label className={styles.manual}>
      <span role="status">剪贴板不可用，请手动复制处理清单。</span>
      <Input.TextArea aria-label="处理清单" data-action="manual" readOnly autoSize value={value}
        onFocus={e => e.currentTarget.select()} />
    </label>}
  </>
}

type Props = { item: ModuleStatus; target?: CheckTarget; read: CheckRead; account: Account; identityEnabled: boolean }

function DeviceLink({ item, account, identityEnabled, code }: Pick<Props, 'item' | 'account' | 'identityEnabled'> & { code: string }) {
  const { links } = useNavigation()
  const listener = code === 'device_listener'
  const broker = code === 'broker_config'
  const setup = listener ? 'listener' : broker ? 'mqtt' : 'gateway'
  const label = listener ? '查看 HTTPS / WSS 接入' : broker ? '查看 MQTT 接入' :
    code === 'gateway_mtls' ? '核对网关证书' : '管理设备网关'
  const available = listener ? endpoints.deviceTLSStatus : broker ? endpoints.mqttStatus : endpoints.actionGateways
  const allowed = listener ? account.member.installationRoot && account.permissions.includes('identity.listener') :
    account.permissions.includes(broker ? 'mqtt.read' : 'actions.gateways')
  if (!available) return <div className={s.muted}>当前管理端未提供此设置入口。</div>
  if (!identityEnabled || (!listener && item.state !== 'enabled'))
    return <div className={s.muted}>启用相关模块后再进入设备接入核对。</div>
  if (!allowed || !links.some(v => v.id === 'devices'))
    return <div className={s.muted}>本人暂无此设置入口，请联系有权人员核对。</div>
  return <PageLink to="devices" params={{ setup }} label={label} />
}

export function HostChecks({ item, target, read, account, identityEnabled }: Props) {
  const { hasReturn, workspace } = useNavigation()
  const delivery = item.id === 'delivery'
  const channel = ['https', 'wss', 'mqtt'].includes(item.id)
  const managed = channel || ['containers', 'services', 'ops', 'actions'].includes(item.id)
  const ai = item.id === 'ai'
  const rows = item.checks?.filter(c => hostSetting(item.id, c))
  if (!rows?.length) return null
  return <section aria-label="宿主环境配置">
    {channel ? <>
      <strong>设备接入 · 整套安装</strong>
      <div className={s.muted}>控制台配置和主动停用优先于启动预置。下列变量用于启动预置，实际来源请到设备接入核对。自检不会试连或确认终端在线。</div>
    </> : delivery ? <>
      <strong>交付配置 · 当前空间</strong>
      <div className={s.muted}>包含控制台登记和适用的安装预置。在项目中添加仓库，到服务器管理中设置主机用途，保存后生效。计数不代表已连通。</div>
    </> : ai ? <>
      <strong>模型设置与运行组件</strong>
      <div className={s.muted}>模型可在 AI 助手中在线登记。Node.js、适配器程序和安装预置由部署人员维护。</div>
    </> : item.id === 'ops' ? <>
      <strong>服务器运维策略</strong>
      <div className={s.muted}>默认配置用于没有单独策略的服务器。请在服务器管理中选择服务器，从「运维设置」查看实际生效的命令、目录和启停开关。</div>
      <PageLink to="servers" label="选择服务器" />
    </> : managed ? <>
      <strong>在线配置 · 当前空间与系统预设</strong>
      <div className={s.muted}>可在控制台直接配置，保存后生效。这里只统计已登记的配置，不测试连接。</div>
    </> : <>
      <strong>宿主环境托管 · 只读</strong>
      <div className={s.muted}>由部署人员在进程环境配置并重启服务。此处只显示本机加载状态，不测试连接。</div>
    </>}
    {rows.map(c => {
      const setting = hostSetting(item.id, c)!
      const current = target?.check === c.code
      const pending = read.pending === c.code
      const compared = read.compared?.module === item.id && read.compared.code === c.code ? read.compared : undefined
      const checklist = deploymentChecklist(item.id, c)
      return <div key={c.code} role="group" aria-label={setting.name} aria-current={current || undefined}
        className={current ? s.row + ' ' + styles.current : s.row} tabIndex={current ? -1 : undefined}>
        <div className={s.grow}>
          <Summary id={item.id} check={c} />
          {item.id === 'ops' && <span className={s.muted}>{settingScope(c)}</span>}
          {setting.variables && <div className={s.code}>{setting.variables}</div>}
          {c.code === 'model_catalog' && <PageLink to="ai" params={{ section: 'models' }} label="管理模型目录" />}
          {(channel || item.id === 'actions') && <DeviceLink item={item} code={c.code} account={account} identityEnabled={identityEnabled} />}
          {c.code === 'extra_networks' && <PageLink to="services" params={{networks:'1'}} label="内网放行" />}
          {c.code === 'container_hosts' && <PageLink to="servers" label="管理 Docker 主机" />}
          {delivery && (c.code === 'git_sources' ? <PageLink to="delivery" params={{ panel:'repos',
            ...(workspace.project && { project: workspace.project }) }} label="配置 Git 仓库" /> :
            <PageLink to="servers" label={c.code === 'build_hosts' ? '设置构建主机' : '设置部署主机'} />)}
        </div>
        <div className={s.grow}>{c.ready ? setting.yes : setting.no}</div>
        {current && (delivery || managed || c.code === 'model_catalog') && <div className={styles.steps}>{target.instruction}。</div>}
        {current && !delivery && !managed && c.code !== 'model_catalog' && <div className={styles.steps}>
          <span>请由部署管理员在宿主进程环境中{target.instruction}。如有修改，重启服务后点击「重新检查」复核加载状态，再回到业务页核对可用性。</span>
        </div>}
        <div className={styles.result} role={current || pending || compared ? 'status' : undefined} aria-atomic="true">
          <span className={s.muted}>最近读取（本地时间）<time dateTime={new Date(read.time).toISOString()}>
            {new Date(read.time).toLocaleString('zh-CN', { hour12: false })}</time></span>
          {read.stale && <span className={s.problem}>上次检查失败，当前显示旧结果。</span>}
          {pending ? <span>正在重新检查…</span> : compared &&
            <span>{compared.changed ? '加载状态有变化' : '加载状态无变化'}</span>}
        </div>
        <div className={s.actions}>
          {current && hasReturn && <Button data-action="return" onClick={() => history.back()}>返回来源页</Button>}
          <Button type={current ? 'primary' : 'default'} data-action="recheck" onClick={() => read.recheck(item.id, c)}>重新检查</Button>
          {!read.pending && !read.stale && checklist && <CopyChecklist key={read.time} value={checklist} />}
        </div>
      </div>
    })}
  </section>
}

const reviewLabels: Record<string, string> = { review_jobs: '待核对作业', review_events: '待核对事件', drain_receipts: '排空中待收回执' }

export function HostOverview({ item, list, locate }: { item: ModuleStatus; list: ModuleStatus[]; locate: (id: string) => void }) {
  const modules = list.filter(m => m.checks?.some(c => hostSetting(m.id, c)))
  return <>
    {!!modules.length && <section aria-label="宿主配置概览">
      <strong>宿主配置概览</strong>
      <div className={s.muted}>仅列出当前安装包。点击模块查看配置来源和用途。配置数量与启停状态分开核对。</div>
      {modules.map(m => <div className={s.row} key={m.id}>
        <Button size="small" onClick={() => locate(m.id)}>{moduleName(m.id)}</Button>
        <div className={s.actions}>{m.checks?.map(c => <Summary key={c.code} id={m.id} check={c} />)}</div>
      </div>)}
    </section>}
    <section aria-label="当前空间待核对项目">
      <strong>当前空间待核对项目</strong>
      <div className={s.actions}>{item.checks?.map(c => reviewLabels[c.code] &&
        <span key={c.code}>{reviewLabels[c.code]} <Tag color={c.ready ? undefined : 'orange'}>{c.count}</Tag></span>)}</div>
      <div className={s.muted}>不含正常排队和执行中的任务。数量只用于排查，处理前请核实真实执行结果。</div>
    </section>
    <section aria-label="离线运维指引">
      <strong>离线运维指引</strong>
      <p>安装超级管理员可在「模块管理 → 实例备份」创建、校验和下载在线备份。其他本机副本与恢复操作由有宿主权限的人员在命令行处理。</p>
      <ul>
        <li>停服后用 <code>backup create</code> 创建一致性备份。用 <code>backup verify</code> 校验指定副本，恢复时用 <code>backup restore</code> 写入新目录。</li>
        <li>停服后用 <code>reconcile list</code> 查看全量待核对项，按业务回执对账。确认前避免重复执行。</li>
        <li>缩减安装包前先停用并排空，再对支持保留历史的模块（当前仅节点）停服执行 <code>archive-module</code> 保留历史。停用不清表。</li>
        <li>升级后需要追加委派上限时，停服后核实权限范围，再使用 <code>adopt-permission</code>。</li>
      </ul>
    </section>
  </>
}
