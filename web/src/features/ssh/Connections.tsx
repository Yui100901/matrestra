import { useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import type { NodeDetail, SSHChange, SSHConfig, SSHDetail, SSHRef } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useRead } from '../../patterns/useRead'
import Sensitive from '../../patterns/Sensitive'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import Nodes from '../inventory/Nodes'
import s from '../../patterns/Fields.module.css'

const states: Record<string, string> = {
  unconfigured: '未配置', unverified: '等待观测', pending: '待核验', trusted: '已信任', changed: '主机指纹变化，已阻断',
  stale: '节点已变更，请重新配置', connected: '只读连通测试通过', unreachable: '连接超时或不可达', authentication_failed: '认证失败，请核对用户名和凭据版本',
}
const events: Record<string, string> = { configure: '配置接入', observe: '观测主机', trust: '核验通过' }
const empty: SSHConfig = { endpointId: '', user: '', method: 'key', credentialId: '', version: 0 }
type Props = Context & { node: NodeDetail }

function Connection({ account, client, node }: Props) {
  const [detail, show] = useState<SSHDetail>()
  const [config, edit] = useState(empty)
  const [plan, review] = useState<SSHChange>()
  const [notice, report] = useState('')
  const { run, busy, error } = useAction()
  const b = detail?.binding
  const can = (action: string) => !!detail?.actions.includes('ssh.' + action)
  const usable = has(account, 'vault.use')
  const refs = useRead(client, 'vaultReferences', can('manage') && usable)
  const endpoints = node.endpoints.filter(e => e.transport === 'ssh')
  const endpoint = endpoints.find(e => e.id === config.endpointId)
  const choices = refs.data?.filter(r => r.state === 'active' && r.kind === 'connection' &&
    r.purpose === 'connection' && r.target === config.endpointId)
  const selected = choices?.find(r => r.credentialId === config.credentialId && r.version === config.version)
  const ref: SSHRef = { nodeId: node.id, nodeRevision: node.revision, revision: b?.revision ?? 0 }
  async function load() {
    const data = await client.call('sshDetail', { id: node.id })
    const { endpointId, user, method, version, credentialId } = data.binding
    edit({ endpointId: endpointId || endpoints[0]?.id || '', user, method: method || 'key', version, credentialId })
    show(data)
  }
  function connect(operation: 'sshObserve' | 'sshProbe') {
    report('')
    void run(async () => {
      const result = await client.call(operation, ref)
      await load()
      report(result.status)
    })
  }
  if (node.kind !== 'server' || !has(account, 'ssh.read')) return null
  return <div className={s.stack}>
    <div className={s.actions}>
      <Button aria-label={detail ? '刷新 SSH 接入' : '查看 SSH 接入'} loading={busy} onClick={() => void run(async () => { report(''); await load(); await refs.reload() })}>{detail ? '刷新 SSH 接入' : '查看 SSH 接入'}</Button>
      {b && <Tag color={b.state === 'trusted' ? 'green' : 'orange'}>{states[b.state]}</Tag>}
    </div>
    {(error || refs.error) && <Alert showIcon type="error" title={error || refs.error} />}
    {notice && ['connected', 'unreachable', 'authentication_failed'].includes(notice) &&
      <Alert showIcon type={notice === 'connected' ? 'success' : 'error'} title={states[notice]} />}
    {detail && b && <>
      {b.address && <div className={s.note}>
        <strong>{b.user}@{b.address}</strong> · 凭据 v{b.version} · 节点修订 {b.nodeRevision}
        <div className={s.code}>当前观测　{b.observed.algorithm} {b.observed.fingerprint || '尚未观测'}</div>
        <div className={s.code}>已信任　{b.trusted.algorithm} {b.trusted.fingerprint || '尚未核验'}</div>
      </div>}
      {b.state === 'changed' && <Alert type="error" showIcon title="主机身份变化，已停止认证。请通过独立渠道核实换钥。" />}
      <div className={s.actions}>
        {can('observe') && b.address && b.state !== 'stale' && <Button disabled={busy} onClick={() => connect('sshObserve')}>观测主机指纹</Button>}
        {can('trust') && ['changed', 'pending'].includes(b.state) &&
          <Button disabled={busy} onClick={() => review({ ...ref, action: 'trust', identity: b.observed, config: empty })}>核验主机指纹</Button>}
        {can('probe') && usable && b.state === 'trusted' &&
          <Button disabled={busy} onClick={() => connect('sshProbe')}>只读连通测试</Button>}
      </div>
      {can('manage') && (!endpoints.length ? <Alert type="info" showIcon title="请先在编辑节点中添加 SSH 端点，填写地址和端口。" /> : <>
        <strong>SSH 接入配置</strong>
        <div className={s.fields}>
          <label className={s.field}>节点端点<Select aria-label="SSH 端点" value={endpoint?.id} placeholder="选择端点"
            options={endpoints.map(e => ({ value: e.id, label: e.label + ' · ' + e.host + ' · ' + e.port }))}
            onChange={endpointId => edit({ ...empty, endpointId })} /></label>
          <label className={s.field}>登录用户<Input aria-label="SSH 登录用户" maxLength={64} value={config.user} onChange={e => edit({ ...config, user: e.target.value })} /></label>
          <label className={s.field}>认证方式<Select aria-label="SSH 认证方式" options={[{ value: 'key', label: '私钥' }, { value: 'password', label: '密码' }]}
            value={config.method} onChange={method => edit({ ...config, method })} /></label>
          <label className={s.field}>我的凭据引用<Select aria-label="连接凭据" value={selected?.referenceId} placeholder="选择获准的版本"
            options={choices?.map(r => ({ value: r.referenceId, label: r.credentialId + ' · v' + r.version }))} onChange={id => {
              const r = choices?.find(r => r.referenceId === id)
              if (r) edit({ ...config, credentialId: r.credentialId, version: r.version })
            }} /></label>
        </div>
        {endpoint && !choices?.length && <div className={s.note}>请向凭据管理员申请此端点的连接引用，轮换后需重新选择版本。<div className={s.code}>{endpoint.id}</div></div>}
        <div><Button disabled={busy || !selected || !config.user || !endpoint} onClick={() => review({ ...ref, action: 'configure', config, identity: { algorithm: '', fingerprint: '' } })}>预览接入配置</Button></div>
      </>)}
      {!!detail.history.length && <details><summary>核验记录 · 最近 {detail.history.length} 条</summary>
        {detail.history.map(h => <div className={s.row} key={h.revision}>
          <div className={s.grow}>{events[h.event]} · {new Date(h.at).toLocaleString()} · {h.actor}
            <div className={s.code}>{h.prior.fingerprint || '无'} → {h.identity.fingerprint || '待观测'}</div>
          </div>
        </div>)}
      </details>}
    </>}
    {plan && <Sensitive client={client} title={plan.action === 'trust' ? '核验主机指纹' : '确认 SSH 接入配置'}
      danger={plan.action === 'trust' ? '请与服务器控制台或独立可信记录核对完整指纹。' : '保存后旧快照失效。更换端点或节点修订后需重新核验。'}
      verify={proof => client.call('sshReview', { proof, change: plan })}
      submit={async token => { await client.call('sshApply', { token, change: plan }); report(''); await load() }}
      close={() => review(undefined)}>
      <div className={s.note}>{node.name} · 修订 {node.revision}
        {plan.action === 'trust' ? <><div>{b?.address}</div><div className={s.code}>之前　{b?.trusted.fingerprint || '未信任'}</div>
          <div className={s.code}>待核验　{plan.identity.algorithm} {plan.identity.fingerprint}</div></> :
          <><div>{plan.config.user}@{endpoint?.host} · 端口 {endpoint?.port} · {plan.config.method === 'key' ? '私钥' : '密码'}</div>
            <div className={s.code}>{plan.config.credentialId} · v{plan.config.version}</div></>}
      </div>
    </Sensitive>}
  </div>
}

export default function Connections(context: Context) {
  return <div className={s.stack}>
    {location.pathname === '/console/ssh' && <Alert type="info" showIcon title="SSH 主机连接"
      description="打开服务器类型的节点详情，选择「查看 SSH 接入」核对连接与主机指纹。" />}
    <Nodes {...context} nodePanel={Connection} />
  </div>
}
