import { useEffect, useState } from 'react'
import { Alert, Button, Checkbox, Input, InputNumber, Modal, Select } from 'antd'
import { endpoints as routes } from '../../api/routes'
import type { Client } from '../../api/client'
import type { Node, NodeChange, NodeEndpoint, NodeImpact, Server, ServerProfile } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { Review, Details } from '../../patterns/Review'
import Sensitive from '../../patterns/Sensitive'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { References } from '../inventory/NodeRelations'
import { Addresses } from '../inventory/NodeProfile'
import EndpointFields from '../inventory/EndpointFields'
import s from '../../patterns/Fields.module.css'
import css from './Servers.module.css'

type Props = {
  client: Client
  seeSSH: boolean
  seeAgent: boolean
  server?: Server
  endpoint?: NodeEndpoint
  remove?: boolean
  close: () => void
  saved: (n: Node, more?: boolean, agent?: boolean) => void
}

function updateEndpoint(list: NodeEndpoint[], value?: NodeEndpoint) {
  if (!value) return list
  return value.id ? list.map(v => v.id === value.id ? value : v) : [...list, value]
}

export default function ServerEditor({ client, seeSSH, seeAgent, server, endpoint, remove, close, saved }: Props) {
  const [metrics, enableMetrics] = useState(false)
  const [agent, chooseAgent] = useState(false)
  const [requestId, request] = useState(newRequestId)
  const [name, rename] = useState(server?.name ?? '')
  const [endpoints, edit] = useState(() => updateEndpoint(server?.endpoints ?? [], endpoint))
  const [profile, describe] = useState<ServerProfile>(server?.profile ?? { tags: [], description: '', revision: 0 })
  const [port, changePort] = useState(endpoints[0]?.port ?? 22)
  const [extra, expand] = useState(endpoints.length > 1 || !!endpoints[0] && endpoints[0].transport !== 'ssh')
  const [review, ask] = useState<{ change: NodeChange; impact: NodeImpact }>()
  const [notice, notify] = useState('')
  const { run, busy, error, clear } = useAction()
  const address = endpoints[0]
  const connection = JSON.stringify(endpoints) !== JSON.stringify(server?.endpoints ?? [])
  const changeNode = metrics || connection || name.trim() !== (server?.name ?? '')
  const metadata = server ? JSON.stringify(server.profile) !== JSON.stringify(profile) : !!profile.tags.length || !!profile.description
  const disabled = !remove && (!name.trim() || !changeNode && !metadata || endpoints.some(e => !e.host.trim() || !e.port))
  useDraft(!remove && (changeNode || metadata) || busy)
  function setAddress(host: string) {
    const item = address ?? { id: '', label: 'SSH', transport: 'ssh', capabilities: [] }
    edit(host || address?.id ? [{ ...item, host, port }] : [])
  }
  async function submit(change: NodeChange, token = '', more = false) {
    const n = await client.call('serverSave', { requestId: server ? undefined : requestId, change, token, profile })
    if (more) {
      notify('已登记「' + n.name + '」，可继续登记下一台。')
      request(newRequestId())
      rename(''); edit([]); describe({ tags: profile.tags, description: '', revision: 0 })
    }
    saved(n, more, agent)
  }
  function save(more = false) {
    if (disabled || busy) return
    const change: NodeChange = {
      action: remove ? 'retire' : server ? changeNode ? 'update' : 'profile' : 'create',
      id: server?.id ?? '', revision: server?.revision ?? 0, name: remove ? '' : name.trim(),
      typeId: remove ? '' : server?.typeId ?? 'builtin.server', version: remove ? 0 : metrics ? 2 : server?.version ?? 1,
      endpoints: remove ? [] : endpoints.map(e => ({ ...e, host: e.host.trim() })),
    }
    void run(async () => {
      if (server && change.action !== 'profile') {
        const impact = await client.call('nodePreview', change)
        if (impact.requiresConfirmation) { ask({ change, impact }); return }
      }
      await submit(change, '', more)
    })
  }
  useEffect(() => {
    if (remove || endpoint) save()
  }, [remove, endpoint])
  if (review) {
    const { impact, change } = review
    if (remove && impact.referenced) return <Review title="服务器仍在使用" open action="知道了" close={close} confirm={close}>
      <strong>{name}</strong>
      <References impact={impact} retiring />
    </Review>
    return <Sensitive client={client} title={remove ? '移除服务器' : '确认服务器变更'}
      danger={remove ? '移除后不能再通过平台连接此服务器。不会删除远端文件。' : metrics ?
        '升级至服务器 v2 后不能降回 v1。请先停止旧代理并撤销身份，按新版本重新登记。核对原 SSH 绑定及依赖节点修订的任务。' : '修改连接信息会让原绑定失效，之后请重新核验 SSH 指纹。'}
      acknowledge={() => client.call('nodeReview', { change })}
      unchanged={async () => JSON.stringify(await client.call('nodePreview', change)) === JSON.stringify(impact)}
      close={() => remove || endpoint ? close() : ask(undefined)} submit={token => submit(change, token)}>
      <Details values={[[remove ? '服务器' : '原服务器', server?.name], ['当前地址', <Addresses endpoints={server?.endpoints ?? []} />]]} />
      {!remove && <><strong>更新为 {change.name}</strong><Addresses endpoints={change.endpoints} /></>}
      <References impact={impact} retiring={!!remove} />
    </Sensitive>
  }
  if (remove || endpoint) return error ? <Review open title="无法核对引用" action="重试" confirm={() => save()} close={close} error={error} disabled={busy}>
    {name}<Addresses endpoints={endpoints} />
  </Review> : <span role="status">正在核对引用…</span>
  return <Modal open title={server ? '编辑服务器' : '接入服务器'} width={650}
    onCancel={busy ? undefined : close} mask={{ closable: false }} footer={<div className={css.actions}>
      <Button onClick={close} disabled={busy}>取消</Button>
      <div className={css.aside}>
        {!server && <Button disabled={disabled || busy} onClick={() => save(true)}>保存并继续登记</Button>}
        <Button type="primary" disabled={disabled} loading={busy} onClick={() => save()}>{server ? '保存修改' : '保存服务器'}</Button>
      </div>
    </div>}>
    <div className={css.fields} inert={busy} onChange={clear}>
      {notice && <Alert type="success" title={notice} />}
      {error && <Alert type="error" title={error} />}
      <label className={s.field}>服务器名称<Input autoFocus maxLength={80} value={name} placeholder="例如 华东应用机 01"
        aria-label="服务器名称" onChange={e => rename(e.target.value)} /></label>
      {extra ? <EndpointFields endpoints={endpoints} ssh change={edit} /> : <div className={css.split}>
        <label className={s.field}>主机地址<Input aria-label="主机地址" maxLength={253} value={address?.host ?? ''}
          placeholder="域名或 IP，支持稍后补充" onChange={e => setAddress(e.target.value)} /></label>
        <label className={s.field}>SSH 端口<InputNumber aria-label="SSH 端口" min={1} max={65535} precision={0} value={port}
          onChange={v => { changePort(v ?? 0); if (address) edit([{ ...address, port: v ?? 0 }]) }} /></label>
      </div>}
      {!extra && <div><Button type="link" size="small" onClick={() => expand(true)}>配置多个连接地址</Button></div>}
      <div className={s.field}>标签<Select aria-label="服务器标签" mode="tags" maxCount={32} tokenSeparators={[',','，']}
        value={profile.tags} placeholder="输入后按回车，可使用逗号分隔" onChange={tags => describe({ ...profile, tags })} /></div>
      <label className={s.field}>说明<Input.TextArea aria-label="服务器说明" maxLength={500} rows={2} value={profile.description}
        onChange={e => describe({ ...profile, description: e.target.value })} placeholder="用途、位置或维护人，请勿填写密码" /></label>
      {!server && seeAgent && <Checkbox checked={agent} onChange={e => chooseAgent(e.target.checked)}>保存后接入节点代理（可留空 SSH 地址）</Checkbox>}
      {routes.telemetryRead && seeAgent && (!server || server.typeId === 'builtin.server' && server.version === 1) &&
        <Checkbox checked={metrics} onChange={e => enableMetrics(e.target.checked)}>使用服务器 v2，允许代理只读采集（需主动开启）</Checkbox>}
      {server && metrics && <Alert type="warning" title="升级前请停止旧代理并撤销设备身份，核对 SSH 绑定和已有任务。升级后须重新登记。" />}
      {!server && !seeAgent && <span className={s.muted}>节点代理可不填地址。请先启用设备接入与 HTTPS 模块并取得身份查看权限。</span>}
      {!server && seeSSH && <span className={s.muted}>保存后可在 SSH 接入中选择登录用户和凭据，核对指纹并测试连接。</span>}
    </div>
  </Modal>
}
