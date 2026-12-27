import { useState } from 'react'
import { Alert, App, Button, Input, Select, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { ContainerHost, RegistryConfig } from '../../api/generated'
import { LoadState, Panel } from '../../ui'
import { PageLink } from '../../patterns/Navigation'
import Sensitive from '../../patterns/Sensitive'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { useDraft } from '../../patterns/useDraft'
import { Code, target } from './Common'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client
  host: ContainerHost
  changed: () => void
  canImage: boolean
  onPull: (tag: string, manifest: string) => void
  mode: 'list' | 'settings'
}

const validTag = /^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$/
const validRepo = /^[a-z0-9]+(?:[._/-][a-z0-9]+)*$/

function RegistryCheck({ client, config }: { client: Client; config: RegistryConfig }) {
  const [requested, check] = useState(false)
  const probe = useQuery(client, 'registryTags', { target: config.target, policyRevision: config.policyRevision, after: '' }, requested)
  return <div className={s.actions}>
    <Button loading={requested && !probe.error && !probe.data} onClick={() => requested ? probe.reload() : check(true)}>测试仓库连接</Button>
    {probe.data && <Tag color="success">连接成功，已核验标签读取权限</Tag>}
    {probe.error && <Alert type="warning" title="未能读取标签" description="请检查仓库权限、镜像路径、网络和证书。仅授予指定标签读取权限时，可在仓库列表中直接核验标签。" />}
  </div>
}

function RegistryEditor({ client, host, initial, changed }: Pick<Props, 'client' | 'host' | 'changed'> & { initial: RegistryConfig }) {
  const { message } = App.useApp()
  const [draft, edit] = useState(initial)
  const [auth, authenticate] = useState(!!initial.username)
  const [review, confirm] = useState<RegistryConfig>()
  const dirty = auth !== !!initial.username || JSON.stringify(initial) !== JSON.stringify(draft)
  useDraft(dirty)
  const destination = draft.host.trim().toLowerCase().replace(/^https:\/\//, '').replace(/\/$/, '')
  const config = { ...draft, host: destination, repository: draft.repository.trim(), username: draft.username.trim(), privateIp: draft.privateIp.trim() }
  const valid = /^[a-z0-9.-]+(?::[0-9]{1,5})?$/.test(destination) && validRepo.test(config.repository) && (!auth || !!config.username)
  const recipient = useQuery(client, 'registryTarget', { ...config, credential: '', version: 0 }, valid && !initial.readOnly)
  const refs = useRead(client, 'vaultReferences', auth && !initial.readOnly)
  const options = refs.data?.filter(v => v.kind === 'connection' && v.purpose === 'delivery' && v.state === 'active' && v.target === recipient.data?.target)
  const selected = options?.find(v => v.credentialId === draft.credential && v.version === draft.version)
  function update(patch: Partial<RegistryConfig>) {
    edit(v => ({ ...v, ...patch, credential: '', version: 0 }))
  }
  if (initial.readOnly) return <div className={s.stack}>
    <Alert type="info" title="此仓库由安装配置管理" description={host.registry + ' · v' + host.registryVersion} />
    <RegistryCheck client={client} config={initial} />
  </div>
  return <div className={s.stack}>
    <div className={s.note}>将 HTTPS 仓库关联到 {host.name} 所在的 Docker 引擎。同一项目使用该引擎的测试目标共享配置。</div>
    <div className={s.fields}>
      <label className={s.field}>仓库地址
        <Input value={draft.host} autoComplete="off" maxLength={267} placeholder="registry.example.com:5443"
          onChange={e => update({ host: e.target.value })} />
      </label>
      <label className={s.field}>镜像路径
        <Input value={draft.repository} autoComplete="off" maxLength={255} placeholder="team/orders-api"
          onChange={e => update({ repository: e.target.value })} />
      </label>
      <label className={s.field}>认证方式
        <Select aria-label="认证方式" value={auth ? 'basic' : 'anonymous'}
          options={[{ value: 'anonymous', label: '匿名只读' }, { value: 'basic', label: '用户名和凭据' }]}
          onChange={v => { authenticate(v === 'basic'); update({ username: '' }) }} />
      </label>
      {auth && <label className={s.field}>仓库用户名
        <Input value={draft.username} autoComplete="off" maxLength={256} placeholder="镜像仓库登录名"
          onChange={e => update({ username: e.target.value })} />
      </label>}
    </div>
    <details open={!!initial.privateIp}>
      <summary>内网仓库</summary>
      <label className={s.field}>放行单个内网 IPv4 地址
        <Input value={draft.privateIp} placeholder="192.168.1.30" autoComplete="off" maxLength={15}
          onChange={e => update({ privateIp: e.target.value })} />
      </label>
      <div className={s.muted}>仅系统设置管理员可放行。仓库须使用受信任的 HTTPS 证书，主机名应与证书一致。</div>
    </details>
    {!valid && !!draft.host && !!draft.repository && <Alert type="info" title="请分开填写主机地址和小写镜像路径，不含标签、账号或密码。使用凭据时还需填写用户名。" />}
    {recipient.error && <Alert type="warning" title="仓库地址或授权不可用" description="请核对地址、端口、路径和内网放行范围，必要时刷新主机配置。" />}
    {auth && recipient.data && <>
      <Code label="凭据目标" value={recipient.data.target} />
      <div className={s.actions}>
        <label className={s.field + ' ' + s.grow}>已授权的交付凭据
          <Select aria-label="已授权的交付凭据" placeholder="选择连接引用" value={selected?.referenceId}
            options={options?.map(v => ({ value: v.referenceId, label: v.credentialId.slice(-8) + ' · v' + v.version }))}
            onChange={id => {
              const v = options?.find(v => v.referenceId === id)
              if (v) edit({ ...draft, credential: v.credentialId, version: v.version })
            }} />
        </label>
        <Button onClick={refs.reload}>刷新引用</Button>
        <PageLink to="vault" newTab label="分配凭据" />
      </div>
      {refs.error && <Alert type="error" title={refs.error} />}
      {!selected && <div className={s.note}>复制上方凭据目标。在凭据管理中选择用途为「交付」的凭据，分配「连接」引用给本人，粘贴完整目标标识，再回来刷新。仓库地址、路径或账号变化后需重新授权。</div>}
    </>}
    <div className={s.actions}>
      <Button type="primary" disabled={!dirty || !valid || !recipient.data || (auth && !selected)}
        onClick={() => confirm(config)}>保存仓库</Button>
      {dirty && <Button onClick={() => { authenticate(!!initial.username); edit(initial) }}>撤销修改</Button>}
      {initial.host && <Button danger onClick={() => confirm({ ...initial, host: '', repository: '', privateIp: '', username: '', credential: '', version: 0 })}>解除关联</Button>}
    </div>
    {!!initial.host && !dirty && <RegistryCheck client={client} config={initial} />}
    {review && <Sensitive client={client} title={review.host ? '确认仓库配置' : '解除仓库关联'}
      danger="变更将使当前引擎的旧操作预览失效。现有仓库、镜像和凭据均会保留。"
      close={() => confirm(undefined)} acknowledge={() => client.call('registryReview', review)}
      submit={async token => {
        await client.call('registryApply', { config: review, token })
        message.success(review.host ? '仓库已保存' : '已解除关联')
        changed()
      }}>
      <div className={s.wrap}>{host.name} · {host.engine}</div>
      {host.registry && <Code label="当前仓库" value={host.registry}/>}
      {review.host && <>
        <Code label="新仓库" value={review.host + '/' + review.repository} />
        <div className={s.wrap}>{review.username ? review.username + ' · 凭据版本 ' + review.version : '匿名只读'}</div>
        {review.privateIp && <div>放行内网地址 {review.privateIp}</div>}
      </>}
    </Sensitive>}
  </div>
}

function RegistryBrowser({ client, host, onPull }: Pick<Props, 'client' | 'host' | 'onPull'>) {
  const [pages, page] = useState([''])
  const [search, filter] = useState('')
  const [tag, inspect] = useState('')
  const list = useQuery(client, 'registryTags', { target: target(host), policyRevision: host.policyRevision, after: pages.at(-1) ?? '' })
  const pin = useQuery(client, 'containerResolve', { target: target(host), tag }, !!tag)
  const matching = list.data?.tags.filter(v => v.toLowerCase().includes(search.trim().toLowerCase()))
  function reset() { inspect(''); filter('') }
  function check(name: string) { inspect(name); pin.reload() }
  return <Panel title="仓库标签" extra={<Button onClick={() => { reset(); page(['']); list.reload() }}>刷新标签</Button>}>
    <div className={s.stack}>
      <div className={s.actions}>
        <strong className={s.wrap}>{host.registry}</strong><Tag>{host.registryVersion ? '凭据 v' + host.registryVersion : '匿名只读'}</Tag>
      </div>
      <div className={s.actions}>
        <Input className={s.grow} value={search} allowClear aria-label="查找仓库标签" placeholder="筛选本页，或输入完整标签直接核验"
          maxLength={128} onChange={e => { filter(e.target.value); inspect('') }} />
        <Button disabled={!validTag.test(search.trim())} onClick={() => check(search.trim())}>核验指定标签</Button>
      </div>
      {!!tag && <div className={s.note} aria-live="polite">
        <strong className={s.wrap}>{tag}</strong> · {host.platform}
        {pin.error ? <Alert type="error" title="无法核验此标签" description="请检查标签、凭据、平台及镜像格式。" /> :
          pin.data ? <>
            <Code label="清单摘要" value={pin.data.digest} />
            <Button type="primary" onClick={() => onPull(tag, pin.data!.digest)}>拉取镜像</Button>
          </> : <div>正在从仓库核验镜像内容…</div>}
      </div>}
      {list.error ? <Alert type="warning" title="无法列出标签，可输入已知标签直接核验"
        description="请检查凭据、仓库列表权限、内网地址和 HTTPS 证书。"/> :
        !list.data ? <LoadState state="loading" /> : !matching?.length ? <div>当前页没有匹配的标签。</div> :
        <div>{matching.map(name => <div key={name} className={s.row}>
          <span className={s.grow + ' ' + s.wrap}>{name}</span>
          <Button size="small" onClick={() => check(name)}>核验摘要</Button>
        </div>)}</div>}
      {(pages.length > 1 || !!list.data?.next) && <div className={s.actions}>
        <Button disabled={pages.length < 2} onClick={() => { reset(); page(pages.slice(0, -1)) }}>上一页</Button>
        <span>第 {pages.length} 页</span>
        <Button disabled={!list.data?.next || pages.includes(list.data.next)} onClick={() => {
          if (list.data?.next) { reset(); page([...pages, list.data.next]) }
        }}>下一页</Button>
      </div>}
    </div>
  </Panel>
}

export default function RegistrySettings(props: Props) {
  const { client, host, mode, changed, canImage } = props
  const config = useQuery(client, 'registryConfig', target(host), mode === 'settings' && canImage && host.stage === 'test')
  if (host.stage !== 'test') return <Alert type="info" title="请选择测试主机管理仓库。生产部署须走审批流程。" />
  if (!canImage) return <Alert type="info" title="需要项目镜像操作权限才能访问仓库。" />
  if (mode === 'list') return host.registry ? <RegistryBrowser key={JSON.stringify(host)} {...props} /> :
    <Alert type="info" title="请先在仓库配置中关联此主机的镜像仓库。" />
  return <Panel title="仓库配置">
    {config.error ? <Alert type="warning" title="无法读取仓库配置"
      description="请核对 Docker 接入、项目镜像操作和 SSH 权限。" action={<Button onClick={config.reload}>重试</Button>} /> :
      config.data ? <RegistryEditor key={JSON.stringify(config.data)} client={client} host={host}
        initial={config.data} changed={() => { config.reload(); changed() }} /> : <LoadState state="loading" />}
  </Panel>
}
