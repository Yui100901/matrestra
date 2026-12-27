import { useEffect, useState } from 'react'
import { Alert, Button } from 'antd'
import type { Capabilities, Device, Node } from '../../api/generated'
import { endpoints } from '../../api/routes'
import { connected, disconnected, health } from '../../patterns/deviceSession'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { NodeLink } from '../../patterns/Navigation'
import { Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { has } from './labels'
import s from '../../patterns/Fields.module.css'
import css from './Onboarding.module.css'

type Props = Pick<Context, 'account' | 'client'> & {
  node: Node
  caps?: Capabilities
  device?: Device
  properties?: number
  refresh?: () => void
}

function identityStep(v: Device, now: number, enroll: boolean) {
  if (v.state === 'active') return '已核验并准入'
  if (v.state === 'banned') return '已封禁，需先核对封禁原因'
  if (v.state === 'revoked') return '身份已撤销，须重新登记'
  if (v.state === 'paused') return '身份已暂停，请联系管理员'
  if (v.expiresAt && v.expiresAt <= now) return '登记已过期，须重新签发'
  if (v.state === 'invited') return '等待设备使用注册码证明身份'
  if (v.state === 'pending') return '持有证明已通过，等待另一人批准'
  return enroll ? '待签发注册码' : '待登记，请联系具备签发权限的成员'
}

function Step({ label, text, done }: { label: string; text: string; done?: boolean }) {
  return <li><Status tone={done ? 'success' : done === false ? 'warning' : 'neutral'}>{label}</Status>
    <div>{text}</div></li>
}

export default function Onboarding({ client, account, node, caps, device, properties, refresh }: Props) {
  const [now, tick] = useState(Date.now)
  useEffect(() => {
    const timer = window.setInterval(() => tick(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [])
  const rights = caps?.objects.filter(o => o.id === node.id).flatMap(o => o.actions)
  const identify = !!rights?.includes('identity.read') && !!endpoints.deviceList
  const observe = !!rights?.includes('telemetry.read') && !!endpoints.telemetryRead
  const modules = useRead(client, 'modules', has(account, 'platform.modules') && (!identify || !observe))
  const inventory = useRead(client, 'deviceList', identify && !device)
  const v = device ?? inventory.data?.find(d => d.node.id === node.id)
  const readings = useQuery(client, 'telemetryRead', { id: node.id }, observe && properties !== 0)
  const disabled = (id: string) => modules.data?.some(m => m.id === id && m.state !== 'enabled')
  const listed = node.kind !== 'device' && (!v || v.state === 'new') && !properties
  if (listed && (!identify || inventory.data || device)) {
    return <div className={s.note}>此类节点可作为静态资源使用，无需完成联网接入。</div>
  }

  const identity = !caps ? '正在检查授权' : !endpoints.deviceList ? '安装包未提供接入模块' :
    disabled('identity') ? '接入模块未启用' : !identify ? '无接入状态查看权限' :
      v ? identityStep(v, now, !!rights?.includes('identity.enroll')) : inventory.data || inventory.error ? '当前不可用' : '正在核对接入'
  const online = !!v && connected(v, now)
  const connection = !v ? '无法确认连接状态' : online ? '已联网 · ' + v.channel.toUpperCase() :
    v.state !== 'active' ? '准入后再连接' : v.channel && !v.channelReady ? '通道暂停，请检查通道状态' :
      disconnected(v) ? '已断开，请重新连接' :
        v.idleUntil && v.idleUntil <= now ? '会话过期，请重新认证' : '尚未联网'
  const fields = readings.data?.properties
  const actual = fields?.flatMap(p => p.actual ?? []) ?? []
  const lastReading = actual.reduce((latest, r) => Math.max(latest, r.receivedAt), 0)
  const fresh = actual.filter(r => r.quality === 'good' && r.disposition === 'current' &&
    r.typeId === node.typeId && r.capability === node.version && !r.stale && r.freshUntil > now)
  const latest = fresh.filter(r => online && r.generation === v.generation)
  const reading = properties === 0 ? '未定义属性，无需上报' : !endpoints.telemetryRead ? '安装包未提供属性观测' :
    !caps ? '正在检查授权' : disabled('telemetry') ? '观测模块未启用' : !observe ? '无属性读取权限' :
      readings.error ? '暂时无法核对读数' : !fields ? '正在读取属性' : !fields.length ? '未定义属性，无需上报' :
        !v ? '无法核对当前会话代次' : !online ? '等待有效连接和本次会话的首报' :
        latest.length ? '已有可信读数 · ' + latest.length + ' 项' :
          readings.data?.waitingForReport || fresh.length ? '仅有旧会话的读数，等待本次首报' :
          actual.length ? '读数已过期或质量不达标' : '尚未收到首条属性回报'
  return <section className={css.card} aria-label="接入进度">
    <div className={s.actions}>
      <strong className={s.grow}>接入进度</strong>
      {refresh && <Button onClick={() => {
        refresh()
        void inventory.reload()
        void modules.reload()
        readings.reload()
      }}>更新进度</Button>}
    </div>
    <ol className={css.steps}>
      <Step label="节点登记" done text={'已登记 · 版本 ' + node.version} />
      <Step label="身份核验" done={v && v.state === 'active'} text={identity} />
      <Step label="终端连接" done={v && online} text={connection} />
      <Step label="属性读数" done={fields?.length ? !!latest.length : undefined} text={reading} />
    </ol>
    {!device && (v || observe) && <div className={s.actions}>
      {v && <>
        <span>通道健康 · {health(v, now)}</span>
        {!!v.lastSeen && <span>最近通信 · {new Date(v.lastSeen).toLocaleString('zh-CN')}</span>}
      </>}
      {observe && properties !== 0 && fields && fields.length > 0 && <span>最新实际读数接收时间 · {
        lastReading ? new Date(lastReading).toLocaleString('zh-CN') : '暂无读数'}</span>}
    </div>}
    {(inventory.error || readings.error || modules.error) &&
      <Alert type="warning" title={inventory.error || readings.error || modules.error} />}
    <div className={s.actions}>
      {!device && identify && <NodeLink to="devices" node={node.id} label="核对接入" />}
      {observe && properties !== 0 && <NodeLink to="telemetry" node={node.id} label="查看读数" />}
    </div>
  </section>
}
