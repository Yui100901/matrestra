import { useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import { Failure } from '../../api/client'
import type { NodeDetail, SSHChange, SSHConfig, SSHRef } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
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
const empty: SSHConfig = { endpointId: '', user: '', method: '', credentialId: '', version: 0 }
const methodName = (method: string) => method === 'key' ? '远端私钥' : '远端密码'
type Props = Context & { node: NodeDetail }

function Connection({ account, client, node }: Props) {
  const [expanded, open] = useState(false)
  const [draft, edit] = useState<SSHConfig>()
  const [plan, review] = useState<SSHChange>()
  const [notice, report] = useState('')
  const { run, busy, error } = useAction()
  const query = useQuery(client, 'sshDetail', { id: node.id })
  const detail = query.data?.binding.nodeId === node.id ? query.data : undefined
  const b = detail?.binding
  const can = (action: string) => !!detail?.actions.includes('ssh.' + action)
  const usable = has(account, 'vault.use')
  const refs = useRead(client, 'vaultReferences', expanded && can('manage') && usable)
  const endpoints = node.endpoints.filter(e => e.transport === 'ssh')
  const config = draft ?? {
    endpointId: b?.endpointId || endpoints[0]?.id || '', user: b?.user ?? '', method: b?.method || 'key',
    version: b?.version ?? 0, credentialId: b?.credentialId ?? '',
  }
  const endpoint = endpoints.find(e => e.id === config.endpointId)
  const choices = refs.data?.filter(r => r.state === 'active' && r.kind === 'connection' &&
    r.purpose === 'connection' && r.target === config.endpointId)
  const selected = choices?.find(r => r.credentialId === config.credentialId && r.version === config.version)
  const ref: SSHRef = { nodeId: node.id, nodeRevision: node.revision, revision: b?.revision ?? 0 }
  const initial = b?.state === 'unconfigured'
  const changed = initial || b?.state === 'stale' || b?.endpointId !== config.endpointId || b.user !== config.user ||
    b.method !== config.method || b.credentialId !== config.credentialId || b.version !== config.version
  const validUser = /^[A-Za-z_][A-Za-z0-9_.-]{0,63}$/.test(config.user)
  function reload() {
    report('')
    edit(undefined)
    query.reload()
  }
  function connect(operation: 'sshObserve' | 'sshProbe') {
    report('')
    void run(async () => {
      const result = await client.call(operation, ref)
      reload()
      if (operation === 'sshObserve') report(result.status)
    })
  }
  function prepare(change: SSHChange) {
    report('')
    void run(async () => {
      if (change.action === 'configure' && initial) {
        await client.call('sshApply', { change, token: '' })
        reload()
        return
      }
      // Re-read the pin before prompting for identity. The server checks the
      // same revision, observation and authority at review and application.
      const fresh = await client.call('sshDetail', { id: change.nodeId })
      if (!fresh.actions.includes(change.action === 'trust' ? 'ssh.trust' : 'ssh.manage')) {
        throw new Failure(403, { code: 'permission_denied', requestId: '' })
      }
      if (JSON.stringify(fresh.binding) !== JSON.stringify(b)) {
        throw new Failure(409, { code: 'refresh_impact', requestId: '' })
      }
      review(change)
    })
  }
  if (query.error || query.data && !detail) return <Alert type="warning" title="SSH 接入状态暂不可用"
    action={<Button onClick={reload}>重试 SSH 接入</Button>} />
  if (!detail || !b) return <span>正在核对 SSH 接入状态…</span>
  return <section className={s.stack} aria-label="SSH 接入状态">
    <div className={s.actions}>
      <strong className={s.grow}>SSH 接入</strong>
      <Tag color={b.state === 'trusted' ? 'green' : 'orange'}>{states[b.state]}</Tag>
      <Button loading={busy} onClick={() => expanded ? reload() : open(true)}>{expanded ? '刷新 SSH 接入' : '查看 SSH 接入'}</Button>
    </div>
    <div className={s.note}>
      {b.address && b.state !== 'stale' ? <>
        <strong>{b.user}@{b.address}</strong> · 凭据 v{b.version} · 节点修订 {b.nodeRevision}
        <div className={s.code}>当前观测　{b.observed.algorithm} {b.observed.fingerprint || '尚未观测'}</div>
        <div className={s.code}>{b.state === 'trusted' ? '已信任' : '上次信任'}　{b.trusted.algorithm} {b.trusted.fingerprint || '尚未核验'}</div>
      </> : endpoints.length ? endpoints.map(e =>
        <div className={s.code} key={e.id}>{e.label} · {e.host} · 端口 {e.port}</div>) : <div>尚未登记 SSH 端点</div>}
      <div>最近连通测试 · {detail.probedAt && detail.probeStatus ?
        (states[detail.probeStatus] ?? detail.probeStatus) + ' · ' + new Date(detail.probedAt).toLocaleString('zh-CN') :
        '当前配置暂无测试记录'}</div>
    </div>
    {b.state === 'changed' && <Alert type="error" showIcon title="主机身份变化，已停止认证。请通过独立渠道核实换钥。" />}
    {(error || refs.error) && <Alert showIcon type="error" title={error || refs.error} />}
    {notice === 'unreachable' && <Alert showIcon type="error" title={states[notice]} />}
    {expanded && <>
      <div className={s.actions}>
        {can('observe') && b.address && b.state !== 'stale' && <Button disabled={busy} onClick={() => connect('sshObserve')}>观测主机指纹</Button>}
        {can('trust') && ['changed', 'pending'].includes(b.state) &&
          <Button disabled={busy} onClick={() => prepare({ ...ref, action: 'trust', identity: b.observed, config: empty })}>核验主机指纹</Button>}
        {can('probe') && usable && b.state === 'trusted' &&
          <Button disabled={busy} onClick={() => connect('sshProbe')}>只读连通测试</Button>}
      </div>
      {can('manage') && (!endpoints.length ? <Alert type="info" showIcon title="请先在编辑节点中添加 SSH 端点，填写地址和端口。" /> : <>
        <strong>SSH 接入配置</strong>
        <div className={s.fields}>
          <label className={s.field}>节点端点<Select aria-label="SSH 端点" value={endpoint?.id} placeholder="选择端点"
            options={endpoints.map(e => ({ value: e.id, label: e.label + ' · ' + e.host + ' · ' + e.port }))}
            onChange={endpointId => edit({ ...empty, endpointId, method: 'key' })} /></label>
          <label className={s.field}>登录用户<Input aria-label="SSH 登录用户" maxLength={64} value={config.user} onChange={e => edit({ ...config, user: e.target.value })} /></label>
          <label className={s.field}>认证方式<Select aria-label="SSH 认证方式" options={[{ value: 'key', label: '远端私钥' }, { value: 'password', label: '远端密码' }]}
            value={config.method} onChange={method => edit({ ...config, method })} /></label>
          <label className={s.field}>我的凭据引用<Select aria-label="连接凭据" value={selected?.referenceId} placeholder="选择获准的版本"
            options={choices?.map(r => ({ value: r.referenceId, label: r.credentialId + ' · v' + r.version }))} onChange={id => {
              const r = choices?.find(r => r.referenceId === id)
              if (r) edit({ ...config, credentialId: r.credentialId, version: r.version })
            }} /></label>
        </div>
        {endpoint && !choices?.length && <div className={s.note}>请向凭据管理员申请此端点的连接引用，轮换后需重新选择版本。<div className={s.code}>{endpoint.id}</div>
          <PageLink to="vault" label="为此端点分配引用" params={{ endpoint: endpoint.id, node: node.id }} /></div>}
        {config.user && !validUser && <Alert type="error" title="登录用户须以英文字母或下划线开头，后续可含字母、数字、点、下划线和连字符。" />}
        <div className={s.note}>使用凭据库中获准的远端密码或私钥。保存不会发起连接。</div>
        <div><Button disabled={busy || !selected || !validUser || !endpoint || !changed}
          onClick={() => prepare({ ...ref, action: 'configure', config, identity: { algorithm: '', fingerprint: '' } })}>
          {initial ? '保存接入配置' : '核对接入变更'}</Button></div>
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
      danger={plan.action === 'configure' ? '旧绑定和测试结果将失效。更换端点或节点修订后需重新观测并核验主机。' :
        b.state === 'changed' ? '换绑可能把远端认证信息发送给冒名主机。请通过独立可信渠道核对完整指纹，再验证本人身份。' :
          '请与服务器控制台或独立可信记录核对完整指纹。确认后允许使用获准的凭据连接此主机。'}
      {...(plan.action === 'trust' && b.state === 'changed' ? {
        verify: proof => client.call('sshReview', { proof, change: plan }),
      } : {
        acknowledge: () => client.call('sshReview', { change: plan }),
      })}
      submit={async token => { await client.call('sshApply', { token, change: plan }); reload() }}
      close={() => review(undefined)}>
      <div className={s.note}>{node.name} · 修订 {node.revision}
        <div className={s.code}>节点　{node.id}</div>
        {plan.action === 'trust' ? <><div>{b.address}</div><div className={s.code}>之前　{b.trusted.algorithm} {b.trusted.fingerprint || '未信任'}</div>
          <div className={s.code}>待核验　{plan.identity.algorithm} {plan.identity.fingerprint}</div></> :
          <><div className={s.code}>原配置　{b.user}@{b.address} · {methodName(b.method)}</div>
            <div className={s.code}>端点　{b.endpointId}</div>
            <div className={s.code}>凭据　{b.credentialId} · v{b.version}</div>
            <div className={s.code}>新配置　{plan.config.user}@{endpoint?.host} · 端口 {endpoint?.port} · {methodName(plan.config.method)}</div>
            <div className={s.code}>端点　{plan.config.endpointId}</div>
            <div className={s.code}>凭据　{plan.config.credentialId} · v{plan.config.version}</div></>}
      </div>
    </Sensitive>}
  </section>
}

export default function Connections(context: Context) {
  return <Nodes {...context} nodePanel={Connection} />
}
