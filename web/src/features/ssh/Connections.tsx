import { Suspense, useState } from 'react'
import { features } from '@features'
import { Alert, Button, Input, Select, Tag } from 'antd'
import { Failure } from '../../api/client'
import type { NodeEndpoint, SSHChange, SSHConfig, SSHRef, VaultReference } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { shortID } from '../../patterns/identifier'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import Sensitive from '../../patterns/Sensitive'
import type { Entry } from '../packages/core'
import { has } from '../inventory/labels'
import type { ComponentProps } from 'react'
import s from '../../patterns/Fields.module.css'
import EndpointForm from './EndpointForm'
import Progress, { states } from './Progress'
import ServerInfo from './ServerInfo'
import type { ListMemory } from '../../patterns/visits'

const events: Record<string, string> = { configure: '配置接入', observe: '观测主机', trust: '核验通过' }
const empty: SSHConfig = { endpointId: '', user: '', method: 'key', credentialId: '', version: 0 }
// This visit can resume a return from Vault. Never keep credential data
// or any editor state in the URL, history entries or browser storage.
const visits = new WeakMap<ListMemory, { node: string; revision: number; actor: number; endpointId: string; user: string; method: string }>()
const refName = (r: VaultReference) => (r.credentialName || '获准引用') + ' · v' + r.version + ' · ' + shortID(r.referenceId)
const methodName = (method: string) => method === 'key' ? '远端私钥' : '远端密码'

export default function Connection({ account, client, node, checking, editEndpoint, preferred, section, changed: refresh }: ComponentProps<NonNullable<Entry['ServerAccess']>>) {
  const { params, replaceQuery, memory, links } = useNavigation()
  const HostCommands = features.find(v => v.id === 'ops')?.HostCommands
  const expanded = section === 'ssh'
  const [draft, edit] = useState<SSHConfig | undefined>(() => {
    const prior = visits.get(memory)
    if (!prior || prior.node !== node.id || prior.revision !== node.revision || prior.actor !== account.revision) return
    return { ...empty, endpointId: prior.endpointId, user: prior.user, method: prior.method }
  })
  const [editing, change] = useState<{ initial?: NodeEndpoint }>()
  const [plan, review] = useState<SSHChange>()
  const [notice, report] = useState('')
  const [collecting, sample] = useState(false)
  const { run, busy: pending, error, clear } = useAction()
  const busy = checking || pending
  const query = useQuery(client, 'sshDetail', { id: node.id })
  const detail = query.data?.binding.nodeId === node.id ? query.data : undefined
  const b = detail?.binding
  const can = (action: string) => !!detail?.actions.includes('ssh.' + action)
  const usable = has(account, 'vault.use')
  const refs = useRead(client, 'vaultReferences', expanded && can('manage') && usable)
  const endpoints = node.endpoints.filter(e => e.transport === 'ssh')
  const incoming = params.getAll('endpoint').length === 1 && params.get('endpoint')
  const hint = (b?.state === 'stale' || !b?.revision ? preferred : undefined) ?? incoming
  const hinted = endpoints.find(v => v.id === hint)
  const saved = endpoints.find(v => v.id === b?.endpointId)
  const chosen = hinted ?? saved ?? endpoints[0]
  const config = draft ?? (chosen?.id === b?.endpointId && b ? {
    endpointId: b.endpointId, user: b.user, method: b.method, version: b.version, credentialId: b.credentialId,
  } : { ...empty, endpointId: chosen?.id ?? '' })
  const endpoint = endpoints.find(e => e.id === config.endpointId)
  const choices = refs.data?.filter(r => r.state === 'active' && r.kind === 'connection' &&
    r.purpose === 'connection' && r.target === config.endpointId)
  const selected = choices?.find(r => r.credentialId === config.credentialId && r.version === config.version)
  const ref: SSHRef = { nodeId: node.id, nodeRevision: node.revision, revision: b?.revision ?? 0 }
  function resume() {
    visits.set(memory, { node: node.id, revision: node.revision, actor: account.revision,
      endpointId: config.endpointId, user: config.user, method: config.method })
  }
  const initial = b?.state === 'unconfigured'
  const changed = initial || b?.state === 'stale' || b?.endpointId !== config.endpointId || b.user !== config.user ||
    b.method !== config.method || b.credentialId !== config.credentialId || b.version !== config.version
  const validUser = /^[A-Za-z_][A-Za-z0-9_.-]{0,63}$/.test(config.user)
  function reload() {
    visits.delete(memory)
    report('')
    clear()
    change(undefined)
    edit(undefined)
    query.reload()
    refresh()
    void refs.reload()
  }
  function collect() {
    void run(async () => {
      sample(true)
      try {
        await client.call('sshCollect', ref)
      } finally {
        sample(false)
        refresh()
        query.reload()
      }
    })
  }
  function connect(operation: 'sshObserve' | 'sshProbe') {
    report('')
    void run(async () => {
      try {
        const result = await client.call(operation, ref)
        reload()
        if (operation === 'sshObserve') report(result.status)
      } catch (err) {
        query.reload()
        void refs.reload()
        throw err
      }
    })
  }
  function prepare(change: SSHChange) {
    report('')
    void run(async () => {
      if (change.action === 'configure' && initial) {
        await client.call('sshApply', { change, token: '' })
        replaceQuery(q => q.delete('endpoint'))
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
  if (section === 'ops') return HostCommands && links.some(v => v.id === 'ops') ?
    <Suspense fallback={<span>正在核对运维权限…</span>}>
      <HostCommands client={client} node={node} detail={detail} disabled={busy} />
    </Suspense> : null
  if (section === 'overview') return <div className={s.stack}>
    {error && <Alert type="error" title={error} />}
    {can('collect') ? <ServerInfo detail={detail} busy={busy} collecting={collecting} collect={collect} reload={query.reload} /> :
      <Alert type="info" title="服务器信息采集需要授权，请联系管理员。" />}
  </div>
  return <section className={s.stack} aria-label="SSH 接入状态">
    <div className={s.actions}>
      <strong className={s.grow}>SSH 接入</strong>
      <Tag color={b.state === 'trusted' ? 'green' : 'orange'}>{states[b.state]}</Tag>
      <Button loading={busy} onClick={reload}>刷新 SSH 接入</Button>
    </div>
    {expanded && <Progress detail={detail} endpoints={endpoints.length} />}
    <div className={s.note}>
      {b.address && b.state !== 'stale' ? <>
        <strong>{b.user}@{b.address}</strong> · 凭据 v{b.version} · 服务器修订 {b.nodeRevision}
        <div className={s.code}>当前观测　{b.observed.algorithm} {b.observed.fingerprint || '尚未观测'}</div>
        <div className={s.code}>{b.state === 'trusted' ? '已信任' : '上次信任'}　{b.trusted.algorithm} {b.trusted.fingerprint || '尚未核验'}</div>
      </> : endpoints.length ? endpoints.map(e =>
        <div className={s.code} key={e.id}>{e.label} · {e.host} · 端口 {e.port}</div>) : <div>尚未登记 SSH 端点</div>}
      <div>最近连通测试 · {detail.probedAt && detail.probeStatus ?
        (states[detail.probeStatus] ?? detail.probeStatus) + ' · ' + new Date(detail.probedAt).toLocaleString('zh-CN') :
        '当前配置暂无测试记录'}</div>
    </div>
    {b.state === 'changed' && <Alert type="error" showIcon title="主机身份变化，已停止认证。请通过独立渠道核实换钥。" />}
    {detail.staleCredential && <Alert type="warning" title="凭据版本不可用，上次测试结果已失效。请分配并选择有效版本。" />}
    {b.state === 'stale' && <Alert type="warning" title="当前端点或服务器修订已变化，请重新绑定并核对指纹。" />}
    {(error || refs.error) && <Alert showIcon type="error" title={error || refs.error} />}
    {notice === 'unreachable' && <Alert showIcon type="error" title={states[notice]} />}
    {expanded && <>
      <div className={s.actions}>
        {can('observe') && b.address && b.state !== 'stale' && <Button disabled={busy || !!editing}
          onClick={() => connect('sshObserve')}>观测主机指纹</Button>}
        {can('trust') && ['changed', 'pending'].includes(b.state) &&
          <Button disabled={busy || !!editing} onClick={() => prepare({ ...ref, action: 'trust', identity: b.observed, config: { ...empty, method: '' } })}>核验主机指纹</Button>}
        {can('probe') && usable && detail.referenceReady && b.state === 'trusted' &&
          <Button type="primary" disabled={busy || !!editing} onClick={() => connect('sshProbe')}>只读连通测试</Button>}
      </div>
      {b.state === 'trusted' && can('probe') && !detail.referenceReady &&
        <Alert type="warning" title="测试需要当前账号对绑定端点和凭据版本的使用授权。" />}
      {can('manage') && !usable && <Alert type="info" title="当前账号没有凭据使用权限，请联系管理员授权并为所选端点分配引用。" />}
      {can('manage') && !editEndpoint && !endpoints.length &&
        <Alert type="info" title="还没有 SSH 端点，请联系有权编辑该服务器的成员补充地址和端口。" />}
      {can('manage') && editEndpoint && (editing ?
        <EndpointForm existing={endpoints} initial={editing.initial} busy={busy} save={editEndpoint}
          close={() => change(undefined)} /> : <div className={s.actions}>
          {node.endpoints.length < 32 && <Button disabled={busy} onClick={() => change({})}>新增 SSH 端点</Button>}
          {endpoint && <Button disabled={busy} onClick={() => change({ initial: endpoint })}>修改当前端点</Button>}
        </div>)}
      {can('manage') && !!endpoints.length && !editing && <>
        <strong>SSH 接入配置</strong>
        <div className={s.fields} inert={busy}>
          <label className={s.field}>连接端点<Select aria-label="SSH 端点" value={endpoint?.id} placeholder="选择端点"
            options={endpoints.map(e => ({ value: e.id, label: e.label + ' · ' + e.host + ' · ' + e.port }))}
            onChange={endpointId => edit({ ...empty, endpointId, method: 'key' })} /></label>
          <label className={s.field}>登录用户<Input aria-label="SSH 登录用户" maxLength={64} value={config.user} onChange={e => edit({ ...config, user: e.target.value })} /></label>
          <label className={s.field}>认证方式<Select aria-label="SSH 认证方式" options={[{ value: 'key', label: '远端私钥' }, { value: 'password', label: '远端密码' }]}
            value={config.method} onChange={method => edit({ ...config, method })} /></label>
          <label className={s.field}>我的凭据引用<Select aria-label="连接凭据" value={selected?.referenceId} placeholder="选择获准的版本"
            showSearch={{ optionFilterProp: 'label' }}
            options={choices?.map(r => ({ value: r.referenceId, label: refName(r) }))} onChange={id => {
              const r = choices?.find(r => r.referenceId === id)
              if (r) edit({ ...config, credentialId: r.credentialId, version: r.version })
            }} /></label>
        </div>
        {endpoint && usable && refs.data && <div className={s.note}>
          {!choices?.length ? <>尚缺「{endpoint.label}」的连接引用。请凭据管理员为你的账号分配该端点的有效版本。</> :
            <>{visits.has(memory) && '已返回 SSH 接入。'}请核对「{endpoint.label}」的远端用户、认证方式和引用版本。刷新不会替换已有绑定。</>}
          {config.credentialId && !selected && <div role="status">原引用已不可用，请重新选择获准的版本。</div>}
          <div className={s.actions}>
            <PageLink to="vault" label="为此端点分配引用" params={{ endpoint: endpoint.id, node: node.id, from: 'ssh' }} onVisit={resume} />
            <Button onClick={() => void refs.reload()} disabled={busy}>刷新我的引用</Button>
          </div>
        </div>}
        {config.user && !validUser && <Alert type="error" title="登录用户须以英文字母或下划线开头，后续可含字母、数字、点、下划线和连字符。" />}
        <div className={s.note}>使用凭据库中获准的远端密码或私钥。保存不会发起连接。</div>
        <div><Button disabled={busy || !selected || !validUser || !endpoint || !changed}
          onClick={() => prepare({ ...ref, action: 'configure', config, identity: { algorithm: '', fingerprint: '' } })}>
          {initial ? '保存接入配置' : '核对接入变更'}</Button></div>
      </>}
      {!!detail.probes.length && <details><summary>连接测试记录 · 最近 {detail.probes.length} 次</summary>
        <p className={s.muted}>只保留当前接入配置最近 20 次主动测试。历史结果不代表当前在线。</p>
        {detail.probes.map((test, index) => <div className={s.row} key={index}>
          <span>{new Date(test.at).toLocaleString('zh-CN')}</span>
          <Tag color={test.status === 'connected' ? 'green' : 'orange'}>{states[test.status] ?? '需检查接入'}</Tag>
        </div>)}
      </details>}
      {!!detail.history.length && <details><summary>核验记录 · 最近 {detail.history.length} 条</summary>
        {detail.history.map(h => <div className={s.row} key={h.revision}>
          <div className={s.grow}>{events[h.event]} · {new Date(h.at).toLocaleString()} · {h.actor}
            <div className={s.code}>{h.prior.fingerprint || '无'} → {h.identity.fingerprint || '待观测'}</div>
          </div>
        </div>)}
      </details>}
    </>}
    {plan && <Sensitive client={client} title={plan.action === 'trust' ? '核验主机指纹' : '确认 SSH 接入配置'}
      danger={plan.action === 'configure' ? '旧绑定和测试结果将失效。更换端点或服务器修订后需重新观测并核验主机。' :
        b.state === 'changed' ? '换绑可能把远端认证信息发送给冒名主机。请通过独立可信渠道核对完整指纹，再验证本人身份。' :
          '请与服务器控制台或独立可信记录核对完整指纹。确认后允许使用获准的凭据连接此主机。'}
      {...(plan.action === 'trust' && b.state === 'changed' ? {
        verify: proof => client.call('sshReview', { proof, change: plan }),
      } : {
        acknowledge: () => client.call('sshReview', { change: plan }),
      })}
      submit={async token => {
        await client.call('sshApply', { token, change: plan })
        if (plan.action === 'configure') replaceQuery(q => q.delete('endpoint'))
        reload()
      }}
      close={() => review(undefined)}>
      <div className={s.note}>{node.name} · 修订 {node.revision}
        <div className={s.code}>服务器　{node.id}</div>
        {plan.action === 'trust' ? <><div>{b.address}</div><div className={s.code}>之前　{b.trusted.algorithm} {b.trusted.fingerprint || '未信任'}</div>
          <div className={s.code}>待核验　{plan.identity.algorithm} {plan.identity.fingerprint}</div></> :
          <><div className={s.code}>原配置　{b.user}@{b.address} · {methodName(b.method)}</div>
            <div className={s.code}>端点　{b.endpointId}</div>
            <div className={s.code}>凭据　{b.credentialId} · v{b.version}</div>
            <div className={s.code}>新配置　{plan.config.user}@{endpoint?.host} · 端口 {endpoint?.port} · {methodName(plan.config.method)}</div>
            <div className={s.code}>端点　{plan.config.endpointId}</div>
            <div className={s.code}>凭据　{selected && selected.credentialId === plan.config.credentialId && selected.version === plan.config.version ? refName(selected) : shortID(plan.config.credentialId) + ' · v' + plan.config.version}</div></>}
      </div>
    </Sensitive>}
  </section>
}
