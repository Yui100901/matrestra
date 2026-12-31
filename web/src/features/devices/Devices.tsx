import { Suspense, useEffect, useState } from 'react'
import { features } from '@features'
import { ReloadOutlined } from '@ant-design/icons'
import { Alert, Button, Checkbox, Input, InputNumber, Modal, Select } from 'antd'
import { endpoints } from '../../api/routes'
import type { Device, DeviceChange, DeviceImpact, DeviceResult } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import CopyableID from '../../patterns/CopyableID'
import { useDraft } from '../../patterns/useDraft'
import DeviceSections from './DeviceSections'
import { useRead } from '../../patterns/useRead'
import { nodeHref, NodeLink, PageLink, useNavigation } from '../../patterns/Navigation'
import { Recovery } from '../../patterns/Recovery'
import { useListPosition } from '../../patterns/visits'
import { Details } from '../../patterns/Review'
import Sensitive from '../../patterns/Sensitive'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { options } from '../inventory/labels'
import { afterDenial, connected, health, states } from '../../patterns/deviceSession'
import Onboarding from '../inventory/Onboarding'
import s from '../../patterns/Fields.module.css'

const actions: Record<string, string> = {
  enroll: '签发注册码', approve: '批准准入', rotate: '轮换密钥', offline: '强制下线',
  revoke: '撤销身份', ban: '封禁设备', unban: '解除封禁',
}
const reasons: Record<string, string> = {
  ...actions, proof: '已验证私钥持有', connect: '设备认证', disconnect: '设备断开', restore: '备份恢复',
}
const denials: Record<string, string> = {
  invalid_message: '报文内容无效', authentication_denied: '身份或会话不符', unsupported_operation: '未提供该操作',
  business_denied: '业务校验未通过', request_conflict: '请求内容冲突', binding_quota: '绑定名额已满', seat_quota: '并发席位已满', unavailable: '服务暂不可用',
}
const milestones: Record<string, string> = {
  issued: '指令已发出 · 待设备确认', received: '设备已接收 · 等待结果', returned: '已收到结果回执',
}
const warnings: Record<string, string> = {
  enroll: '注册码与配对私钥可用于设备接入，请核对公钥并验证本人身份。新码仅显示一次，旧码立即失效。',
  approve: '批准后设备可使用此身份通信。请核对固定节点和公钥并验证本人身份。签发人不能自行批准。',
  rotate: '新密钥将接管设备身份，请核对公钥并验证本人身份。旧密钥和会话立即失效。',
  offline: '旧会话将失效。设备可使用当前密钥重新认证。',
  revoke: '终止当前连接，作废注册码并解除节点引用。重新接入需要新密钥和注册码。',
  ban: '关闭连接，作废注册码并阻止重新登记。即使旧设备持有密钥也不能重连。',
  unban: '解除节点引用，允许重新登记。身份保持撤销，旧密钥和会话不会恢复。',
}

type Draft = { device: Device; change: DeviceChange }
type Plan = { change: DeviceChange; impact: DeviceImpact; scope: string }
const date = (t: number) => t ? new Date(t).toLocaleString('zh-CN') : '—'
function possible(state: string) {
  if (state === 'banned') return ['unban']
  if (state === 'new' || state === 'revoked') return ['enroll']
  return [...(state === 'active' ? ['rotate', 'offline'] : ['enroll']),
    ...(state === 'pending' ? ['approve'] : []), 'revoke', 'ban']
}

function Receipt({ result, space, open, close }: { result: DeviceResult; space: string; open: boolean; close: () => void }) {
  const v = result.device
  useEffect(() => {
    const timer = window.setTimeout(close, Math.max(0, v.expiresAt - Date.now()))
    return () => window.clearTimeout(timer)
  }, [v.expiresAt, close])
  return <Modal open={open} destroyOnHidden title="一次性注册码" closable={false} keyboard={false} mask={{ closable: false }}
    footer={<Button type="primary" onClick={close}>已保存并关闭</Button>}>
    <div className={s.stack}>
      <Alert type="warning" showIcon title="仅本次显示。请通过安全渠道交付给持有对应私钥的设备。" />
      {v.node.kind === 'server' && <>
        <span>在对应主机运行，按提示输入下方注册码。勿将注册码拼入命令。请按实际目录替换 ./node-data。</span>
        <code className={s.code}>matrestra-node enroll --state ./node-data --space {space} --type {v.node.typeId} --capability {v.node.version} --key-version {v.keyVersion}</code>
      </>}
      <code className={s.note} aria-label="注册码内容">{result.code}</code>
      <Details values={[['空间标识', space], ['节点', v.node.name], ['类型标识', v.node.typeId], ['能力版本', String(v.node.version)],
        ['密钥版本', String(v.keyVersion)], ['准入', v.manual ? '设备证明后人工批准' : '证明后自动准入'], ['有效至', date(v.expiresAt)]]} />
    </div>
  </Modal>
}

export default function Devices(context: Context) {
  const { client, account, generation, reconnect = 0, interrupted } = context
  const { MqttSettings, DeviceTLSSettings } = features.find(entry => entry.id === 'devices') ?? {}
  const { GatewaySettings } = features.find(entry => entry.id === 'actions') ?? {}
  const scope = [generation, account.revision, reconnect].join(':')
  const list = useRead(client, 'deviceList', !interrupted, scope)
  const caps = useRead(client, 'capabilities', !interrupted, scope)
  const { node: detail, navigate, memory, hasReturn, params } = useNavigation()
  const [panel, show] = useState<'settings' | 'add'>()
  const [keyword, search] = useState(memory.filters?.keyword ?? '')
  const [filter, select] = useState(memory.filters?.filter ?? '')
  useListPosition(memory, !!list.data && !!caps.data, detail ? undefined : { keyword, filter })
  const [draft, edit] = useState<Draft>()
  const [plan, review] = useState<Plan>()
  const [receipt, reveal] = useState<DeviceResult & { scope: string }>()
  const [notice, announce] = useState<Pick<DeviceChange, 'nodeId' | 'action'>>()
  const [now, tick] = useState(Date.now)
  const [refreshing, wait] = useState(false)
  const [version, renewed] = useState(0)
  const { run, busy, error, clear } = useAction()
  useDraft(!!draft || !!receipt)
  useEffect(() => {
    const id = window.setInterval(() => tick(Date.now()), 1000)
    return () => window.clearInterval(id)
  }, [])
  const rights = new Map(caps.data?.objects.filter(o => o.module === 'identity').map(o => [o.id, o.actions]))
  const readable = new Set(caps.data?.objects.filter(o => o.module === 'nodes' && o.actions.includes('nodes.read')).map(o => o.id))
  const visible = list.data?.filter(v => detail ? detail === v.node.id : (!filter || v.state === filter) &&
    [v.node.name, v.node.id, v.id].join(' ').toLowerCase().includes(keyword.trim().toLowerCase()))
  async function refresh() {
    clear()
    wait(true)
    try {
      await Promise.all([list.reload(), caps.reload()])
      tick(Date.now())
      renewed(n => n + 1)
    } finally { wait(false) }
  }
  function preview(change: DeviceChange) {
    void run(async () => review({ change, scope, impact: await client.call('devicePreview', change) }))
  }
  function start(device: Device, action: string) {
    clear()
    announce(undefined)
    const change = { nodeId: device.node.id, nodeRevision: device.node.revision, revision: device.revision,
      action, publicKey: '', minutes: 0, manual: false }
    if (action === 'enroll' || action === 'rotate') edit({ device, change: { ...change, minutes: 10 } })
    else preview(change)
  }
  const create = account.permissions.includes('nodes.create')
  const importNodes = account.permissions.includes('nodes.import')
  const define = account.permissions.includes('nodes.define')
  const c = draft?.change
  const updated = notice && list.data?.find(v => v.node.id === notice.nodeId)
  const readError = list.error || caps.error
  const ready = !!list.data && !!caps.data
  const empty = ready && !list.data?.length
  const gateway = GatewaySettings && account.permissions.includes('actions.gateways')
  const listener = DeviceTLSSettings && endpoints.deviceTLSStatus && account.member.installationRoot && account.permissions.includes('identity.listener')
  const mqtt = MqttSettings && endpoints.mqttStatus && account.permissions.includes('mqtt.read')
  const grouped = [gateway, listener, mqtt].filter(Boolean).length > 1
  const linked = params.size === 1 && ((listener && params.get('setup') === 'listener') ||
    (mqtt && params.get('setup') === 'mqtt') || (gateway && params.get('setup') === 'gateway'))
  const expanded = !!linked || panel === 'settings'
  const settings = !interrupted && !detail && <Suspense fallback={null}>
    {GatewaySettings && gateway && <GatewaySettings {...context} />}
    {DeviceTLSSettings && listener && <DeviceTLSSettings {...context} />}
    {MqttSettings && mqtt && <MqttSettings {...context} />}
  </Suspense>
  const editable = c && rights.get(c.nodeId)?.includes('identity.' + c.action) &&
    list.data?.some(v => v.node.id === c.nodeId && v.node.revision === c.nodeRevision && v.revision === c.revision)
  const issued = receipt?.device
  const showReceipt = receipt?.scope === scope || !!(issued &&
    rights.get(issued.node.id)?.includes('identity.' + issued.reason) &&
    list.data?.some(v => v.id === issued.id && v.node.id === issued.node.id && v.revision === issued.revision))
  return <div className={s.stack}>
    <PageHeader title="设备接入" description="登记后仍需设备认证。设备连接和商业席位分别核对。"
      actions={!draft && !readError && <>
        {!detail && !interrupted && <>
          {ready && !empty && (define || create || importNodes) && <Button type="primary" aria-expanded={panel === 'add'}
            onClick={() => show(panel === 'add' ? undefined : 'add')}>添加新设备</Button>}
          {grouped ? <Button aria-expanded={expanded} onClick={() => show(expanded ? undefined : 'settings')}>
            接入设置</Button> : settings}
        </>}
        <Button aria-label="刷新状态" title="刷新状态" icon={<ReloadOutlined aria-hidden="true" />}
          loading={refreshing} disabled={busy} onClick={() => void refresh()} />
      </>} />
    {!detail && !draft && !interrupted && !readError && grouped && expanded &&
      <div role="group" aria-label="设备接入设置" className={s.actions}>{settings}</div>}
    {detail && !draft && !readError && visible?.[0] && caps.data &&
      <DeviceSections node={detail} name={visible[0].node.name} active="devices" caps={caps.data} />}
    {!detail && !draft && !readError && ready && (empty || panel === 'add') && <div className={s.note}><div className={s.stack}>
      {empty && <strong>添加新设备</strong>}
      <span>先发布设备类型，再登记或导入设备节点。回到这里打开「接入详情」，签发注册码，等待设备证明身份。</span>
      {(define || create || importNodes) && <div className={s.actions}>
        {define && <PageLink to="node-types" params={{ kind: 'device' }} label="创建设备类型" />}
        {create && <PageLink to="nodes" params={{ register: 'device' }} label="登记设备节点" />}
        {importNodes && <PageLink to="nodes" params={{ import: '1' }} label="导入设备节点" />}
      </div>}
      {!create && !importNodes && <span>请向管理员申请节点登记或导入权限，或请管理员代为登记。</span>}
      {!account.scoped.includes('identity.enroll') && <span>签发注册码需申请对应设备的接入登记权限。</span>}
    </div></div>}
    {notice && updated && <Alert type="success" title={'已执行' + actions[notice.action] + ' · ' + updated.node.name} showIcon />}
    {error && <Alert showIcon type="error" title={error} />}
    {readError && <Recovery title={navigator.onLine ? readError : '当前网络已断开'}
      retry={() => void refresh()} busy={refreshing || busy} />}
    {draft && !ready ? !readError && <LoadState state="loading" /> :
      draft && !editable ? <Alert type="warning" title="设备或权限已变化，未提交草稿。请重新核对接入状态。"
        action={<Button disabled={busy} onClick={() => edit(undefined)}>放弃草稿</Button>} /> :
      draft && c ? <Panel title={actions[c.action] + ' · ' + draft.device.node.name}>
      <div className={s.stack}>
        <Details values={[['固定节点', c.nodeId], ['类型', draft.device.node.typeId], ['版本', String(draft.device.node.version)]]} />
        <label className={s.field}>设备公钥<Input aria-label="设备公钥" value={c.publicKey} autoComplete="off"
          placeholder="Ed25519 公钥，base64url 编码" maxLength={43} onChange={e => edit({ ...draft, change: { ...c, publicKey: e.target.value.trim() } })} /></label>
        <div className={s.muted}>只填设备生成的 32 字节公钥，勿填写私钥。已使用的公钥不可复用。</div>
        <div className={s.fields}>
          <label className={s.field}>有效分钟<InputNumber aria-label="有效分钟" min={1} max={60} precision={0} value={c.minutes}
            onChange={n => edit({ ...draft, change: { ...c, minutes: n ?? 0 } })} /></label>
          <Checkbox checked={c.manual} onChange={e => edit({ ...draft, change: { ...c, manual: e.target.checked } })}>持有证明后由另一人批准</Checkbox>
        </div>
        <div className={s.actions}>
          <Button type="primary" disabled={!/^[A-Za-z0-9_-]{43}$/.test(c.publicKey) || c.minutes < 1} loading={busy}
            onClick={() => preview(c)}>预览接入影响</Button>
          <Button disabled={busy} onClick={() => { clear(); edit(undefined) }}>取消</Button>
        </div>
      </div>
    </Panel> : <Panel title="接入状态">
      {detail ? !hasReturn && <Button onClick={() => navigate('/console/devices', true)}>全部设备</Button> : <div className={s.fields}>
        <Input value={keyword} onChange={e => search(e.target.value)} allowClear aria-label="搜索设备" placeholder="节点名、节点或设备标识" />
        <Select aria-label="身份状态" value={filter} options={[{ label: '全部身份', value: '' }, ...options(states)]} onChange={select} />
      </div>}
      {!visible ? !list.error && <LoadState state="loading" /> : !visible.length ?
        detail ? <Alert type="warning" title="原节点不可用或无接入权限" /> : <LoadState state="empty" /> :
        visible.map(v => <div className={s.row} data-list-row={v.node.id} key={v.node.id}>
          <div className={s.grow}><strong>{v.node.name}</strong><div><CopyableID value={v.node.id} label="复制节点标识" /></div></div>
          <div className={s.actions}>
            <Status>{v.expiresAt && v.expiresAt <= now ? '登记已过期' : states[v.state]}</Status>
            {v.channel && <Status>{v.channel.toUpperCase()}</Status>}
            {v.channel && !v.channelReady ? <Status>已暂停</Status>
              : connected(v, now) ? <Status tone="success">在线</Status> : <Status>离线</Status>}
          </div>
          <div className={s.actions}>
            {readable.has(v.node.id) && <NodeLink to="nodes" node={v.node.id} label="节点详情" />}
            {!detail && <Button onClick={() => navigate(nodeHref('/console/devices', v.node.id))}>接入详情</Button>}
          </div>
          {detail === v.node.id && <div className={s.stack} style={{ flexBasis: '100%' }}>
            {refreshing ? <LoadState state="loading" /> :
              <Onboarding key={[v.node.id, version, scope].join(':')} client={client} account={account} node={v.node} device={v} caps={caps.data} />}
            <Details values={[['设备标识', v.id ? <CopyableID value={v.id} label="复制设备标识" /> : '未签发'], ['能力版本', String(v.node.version)], ['密钥版本', String(v.keyVersion)],
              ['公钥指纹前缀', v.keyHint || '—'], ['会话代次', String(v.generation)], ['通道健康', health(v, now)],
              ['最近通信', date(v.lastSeen)], ['断开时间', date(v.detachedAt)],
              ['本次会话投递', milestones[v.delivery] ?? '暂无投递记录'], ['投递状态时间', date(v.deliveryAt)],
              ['空闲截止', date(v.idleUntil)], ['登记截止', date(v.expiresAt)], ['最近变更', reasons[v.reason] ?? '—'],
              ['最近拒绝', denials[v.lastDenial] ?? '—'], ['拒绝时间', date(v.deniedAt)], ['拒绝后通信', afterDenial(v, now)]]} />
            {v.node.kind === 'server' && readable.has(v.node.id) && <div><PageLink to="servers" params={{ server: v.node.id, tab: 'agent' }} label="查看节点代理" /></div>}
            <div className={s.actions}>{possible(v.state).filter(op => rights.get(v.node.id)?.includes('identity.' + (op === 'unban' ? 'ban' : op))).map(op =>
              <Button key={op} danger={['ban', 'revoke', 'offline'].includes(op)} disabled={busy || op === 'approve' && now >= v.expiresAt}
                onClick={() => start(v, op)}>{actions[op]}</Button>)}</div>
          </div>}
        </div>)}
    </Panel>}
    {/* Dialogs render outside the hidden workspace. A preview, including one
        that arrives late, is valid only within the original connection. */}
    {!interrupted && plan && (plan.scope !== scope ?
      <Alert type="warning" showIcon title="连接或权限已变化，原预览已关闭。请先核对执行结果，再重新预览。"
        action={<Button onClick={() => review(undefined)}>知道了</Button>} /> :
      <Sensitive client={client} title={actions[plan.change.action]!} danger={warnings[plan.change.action]!}
      close={() => review(current => current === plan ? undefined : current)}
      {...(['offline', 'revoke', 'ban', 'unban'].includes(plan.change.action) ? {
        acknowledge: () => client.call('deviceReview', { change: plan.change }),
        unchanged: async () => {
          const fresh = await client.call('devicePreview', plan.change)
          return fresh.dropsSession === plan.impact.dropsSession && fresh.current.generation === plan.impact.current.generation &&
            fresh.current.detachedAt === plan.impact.current.detachedAt
        },
      } : { verify: proof => client.call('deviceReview', { change: plan.change, proof }) })}
      submit={async token => {
        const result = await client.call('deviceApply', { change: plan.change, token })
        edit(current => current?.change === plan.change ? undefined : current)
        if (result.code) reveal({ ...result, scope })
        announce({ nodeId: plan.change.nodeId, action: plan.change.action })
        await refresh()
      }}>
      <Details values={[['节点', plan.impact.current.node.name], ['固定标识', plan.change.nodeId],
        ['状态', states[plan.impact.current.state] + ' → ' + states[plan.impact.state]],
        ['公钥指纹前缀', plan.impact.keyHint], ['连接影响', plan.impact.dropsSession ? '当前会话失效' : '没有活动会话'],
        ['登记期限', plan.change.minutes ? plan.change.minutes + ' 分钟' : '不适用'],
        ['准入方式', plan.change.minutes ? (plan.change.manual ? '证明后由另一人批准' : '证明后自动准入') : '不适用']]} />
    </Sensitive>)}
    {receipt && <Receipt result={receipt} space={account.space.id} close={() => reveal(undefined)} open={!interrupted && showReceipt} />}
    {receipt && ready && !showReceipt && <Alert type="warning" title="设备或权限已变化，无法继续显示注册码。"
      action={<Button onClick={() => reveal(undefined)}>关闭</Button>} />}
  </div>
}
