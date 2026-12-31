import { Alert, Button, Tag } from 'antd'
import type { Device, Server } from '../../api/generated'
import { endpoints } from '../../api/routes'
import { connected, disconnected, states } from '../../patterns/deviceSession'
import { NodeLink, PageLink } from '../../patterns/Navigation'
import { Details } from '../../patterns/Review'
import { useRead } from '../../patterns/useRead'
import { Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import AgentMetrics from './AgentMetrics'
import Onboarding from '../inventory/Onboarding'
import s from '../../patterns/Fields.module.css'
import css from './Servers.module.css'

function label(v: Device, now: number) {
  if (v.expiresAt && v.expiresAt <= now) return '登记已过期'
  if (v.state !== 'active') return states[v.state] ?? '状态未知'
  if (disconnected(v)) return '已断开'
  if (!v.nodeAgent && connected(v, now)) return '其他终端在线'
  if (v.channel && !v.channelReady) return '通道已暂停'
  return connected(v, now) ? '在线' : '离线'
}

export function AgentStatus({ device, now }: { device: Device; now: number }) {
  const state = label(device, now)
  return <Tag className={css.tag} color={state === '在线' ? 'green' : undefined}>节点代理 · {state}</Tag>
}

export default function NodeAgent({ context, server, device, now, refresh, error }: {
  context: Context; server: Server; device?: Device; now: number; refresh: () => void; error: string
}) {
  const { account, client, generation, reconnect, interrupted } = context
  const scope = [generation, account.revision, reconnect].join(':')
  const modules = useRead(client, 'modules', !interrupted && has(account, 'platform.modules'), scope)
  const caps = useRead(client, 'capabilities', !interrupted && !!device, scope)
  const tls = useRead(client, 'deviceTLSStatus', !interrupted && !!endpoints.deviceTLSStatus &&
    account.member.installationRoot && account.permissions.includes('identity.listener'), scope)
  const rights = caps.data?.objects.find(o => o.id === server.id && o.module === 'identity')?.actions
  const metrics = server.typeId === 'builtin.server' && server.version === 2
  const observe = !!caps.data?.objects.some(o => o.id === server.id && o.module === 'telemetry' && o.actions.includes('telemetry.read'))
  const listener = tls.data
  const unavailable = modules.data?.filter(m => ['identity', 'https'].includes(m.id) && m.state !== 'enabled')
  const problem = !endpoints.deviceList ? '当前安装包未包含设备接入，请使用 resources、sensors 或 complete 组合。' :
    unavailable?.length ? '请在模块管理启用 ' + unavailable.map(m => m.id).join('、') :
    !has(account, 'identity.read') ? '请申请此服务器的设备接入查看权限。' :
    error || (!device ? '正在核对接入，若无结果请核对这台服务器的查看范围和修订。' : '')
  const date = (n?: number) => n ? new Date(n).toLocaleString('zh-CN') : '暂无记录'
  return <Panel title="节点代理接入">
    <div className={s.stack}>
      <div className={s.actions}>
        {device && <AgentStatus device={device} now={now} />}
        <Button onClick={() => { refresh(); void caps.reload(); void modules.reload(); void tls.reload() }}>刷新接入</Button>
        {device && rights?.includes('identity.read') && <NodeLink to="devices" node={server.id} label="核对身份与接入操作" />}
      </div>
      {problem && <Alert type="info" title={problem} />}
      {(caps.error || modules.error || tls.error) && <Alert type="warning" title={caps.error || modules.error || tls.error} />}
      {device && <Details values={[
        ['当前通道', connected(device, now) && device.channel ? device.channel.toUpperCase() + (device.nodeAgent ? ' · 节点代理' : ' · 其他终端') : '无活动会话'],
        ['只读诊断', !connected(device, now) || !device.nodeAgent ? '无在线代理' :
          device.agentDiagnostics ? '本机已开启，执行前仍需授权' : '未开启'],
        ['最近代理通信', date(device.agentLastSeen)], ['会话代次', String(device.generation || '—')],
        ['空闲截止', date(device.idleUntil)], ['能力版本', String(server.version)], ['密钥版本', String(device.keyVersion || '—')],
        ['公钥指纹前缀', device.keyHint || '未签发'], ['登记截止', date(device.expiresAt)],
      ]} />}
      {device && metrics && <AgentMetrics key={device.generation} client={client} device={device} allowed={observe} scope={scope} />}
      {!metrics && <span>当前类型版本不提供代理采集。内置服务器 v1 可在编辑服务器时选择升级至 v2。</span>}
      {device && !metrics && device.state !== 'new' && <Onboarding client={client} account={account} node={server}
        device={device} caps={caps.data} refresh={refresh} />}
      {device && rights && !rights.includes('identity.enroll') && <span>签发注册码需要这台服务器的接入登记权限。</span>}
      <strong>1 · 核对设备 HTTPS 入口</strong>
      <span>沿用这台服务器的资产编号和 SSH 配置。只需允许目标机主动访问独立设备端口。</span>
      {listener && (listener.state !== 'listening' || !listener.httpsPath ||
        !listener.current.notAfter || listener.current.notAfter <= now ?
        <Alert type="warning" title="设备 HTTPS 监听或证书未就绪，请检查端口、证书链、域名和有效期。" /> :
        <span>正在监听 {listener.current.listen} · 证书有效至 {date(listener.current.notAfter)}</span>)}
      {listener ? <div><PageLink to="devices" params={{ setup: 'listener' }} label="检查监听与证书" /></div> :
        <span>请向安装管理员确认 https 模块、设备域名、端口和受信任证书。</span>}
      <strong>2 · 在目标机生成专用密钥</strong>
      <code className={s.code}>matrestra-node init --state ./node-data --origin https://HOST:PORT</code>
      <span>替换 HOST 与 PORT。内网证书可追加 --ca 指定受信根。已初始化时用 public 查看公钥，轮换请使用新目录。</span>
      <strong>3 · 核对身份并连接</strong>
      <span>打开本机的接入操作，粘贴公钥，逐字核对指纹前缀后签发。在目标机按一次性窗口提示登记，人工准入需另一人批准。</span>
      <code className={s.code}>matrestra-node run --state ./node-data</code>
      {metrics && <span>要采集 CPU、物理内存和系统盘使用率，请在 run 命令后追加 --metrics。默认关闭。</span>}
      {endpoints.opsDiagnosticPreview && server.typeId === 'builtin.server' &&
        <span>允许本机响应只读诊断时，追加 --diagnostics。连接后在服务器管理勾选目标，选择「模拟终端」。</span>}
      <span>连接后刷新接入。需要中止时，从同一入口核对会话并强制下线、撤销或轮换。代理连接不代表 SSH 已通过测试。</span>
    </div>
  </Panel>
}
