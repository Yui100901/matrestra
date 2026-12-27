import { useState } from 'react'
import EditorModal from '../../patterns/EditorModal'
import { PageHeader, Panel } from '../../ui'
import { Alert, Button, ConfigProvider, Input, Radio, Select, Spin } from 'antd'
import type { ClientApp, ClientChange, ClientImpact, ClientResult } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import Sensitive from '../../patterns/Sensitive'
import { option } from '../scenes/common'
import { Grant, newGrant } from './Grant'
import { Scope } from './Scope'
import s from '../../patterns/Fields.module.css'

const actions: Record<string, [string, string]> = {
  register: ['登记控制端应用', '新应用默认停用，尚无实例授权。应用类型、回调地址和机器成员在登记后固定。'],
  grant: ['授予实例范围', '应用将能以指定主体的身份访问所选实例。请核对操作版本、字段和有效期，验证身份后再授权。'],
  revoke: ['撤销实例授权', '该授权下的访问令牌、待确认请求和授权码将立即失效。已发出的命令需按回执对账。'],
  enable: ['启用应用', '仅在明确授权后才能访问实例。已撤销的授权不会恢复。'],
  disable: ['停用应用', '将撤销全部未撤销的授权，清除机器密钥并终止会话。重新启用前需重新配置。'],
  rotate: ['轮换机器密钥', '旧密钥与访问令牌将立即失效。新密钥仅在本次轮换成功后显示，请及时保存到服务端密钥库。'],
}

export function change(action: string, app?: ClientApp, grantId = ''): ClientChange {
  return { action, appId: app?.id ?? '', revision: app?.revision ?? 0, grantId,
    registration: action === 'register' ? { name:'', kind:'public', redirectUri:'', machineId:'' } : null,
    scope: action === 'grant' ? newGrant(app?.registration.machineId ?? '') : null }
}

type Props = Pick<Context, 'client'|'account'> & {
  app?: ClientApp; initial: ClientChange; close: () => void; saved: (v: ClientResult) => void
}

export default function Editor({ client, account, app, initial, close, saved }: Props) {
  const [draft, update] = useState(initial)
  const [plan, preview] = useState<ClientImpact>()
  const { busy, error, run, clear } = useAction()
  const [title, danger] = actions[draft.action] ?? ['应用变更', '请核对应用范围。']
  const { registration: p, scope } = draft
  const machine = (p ?? app?.registration)?.kind === 'machine'
  const needsMember = p ? machine : !!scope && !machine
  const members = useRead(client, 'members', needsMember && account.permissions.includes('iam.members'))
  const automatic = !p && !scope
  const live = useQuery(client, 'clientPreview', draft, automatic)
  const impact = automatic ? live.data : plan
  const discard = useDraft(initial !== draft || !!plan)

  function picker(label: string, value: string, onChange: (id: string) => void) {
    return <div className={s.field}>{label}
      {members.data ? <Select aria-label={label} showSearch={{ optionFilterProp:'label' }} value={value || undefined}
        options={members.data.filter(v => v.enabled && v.kind === (machine ? 'application' : 'person'))
          .map(v => option(v.id, v.displayName + ' · ' + v.handle))} onChange={onChange} /> :
        <Input aria-label={label} placeholder="输入所在空间的成员 ID" value={value} onChange={e => onChange(e.target.value.trim())} />}
      {members.error && <Alert type="warning" title={members.error} />}
    </div>
  }
  const incomplete = (p && (!p.name.trim() || !(machine ? p.machineId : p.redirectUri))) ||
    (scope && (!scope.memberId || !scope.instanceId || !scope.expiresAt ||
      scope.operations.length + scope.properties.length + scope.events.length === 0))
  function cancel() {
    if (busy) return
    if (initial === draft) close()
    else discard(close)
  }
  const submit = () => void run(async () => {
    if (p) {
      const change = { ...draft, registration: { ...p, name: p.name.trim() } }
      saved(await client.call('clientApply', { change, token: '' }))
    } else preview(await client.call('clientPreview', draft))
  })
  if (automatic && !impact) return <EditorModal title={title} onCancel={close} footer={<Button onClick={close}>取消</Button>}>
    {live.error ? <Alert type="error" title={live.error} description="请刷新列表，核对应用状态和当前权限。" /> : <Spin />}
  </EditorModal>
  if (!impact) {
    const form = <ConfigProvider componentDisabled={busy}><div className={s.stack}>
        {app && <strong>{app.registration.name} · {app.id}</strong>}
        {p && <>
          <label className={s.field}>应用名称<Input aria-label="应用名称" value={p.name} maxLength={80}
            onChange={e => update({ ...draft, registration: { ...p, name:e.target.value } })} /></label>
          <Radio.Group aria-label="应用类型" value={p.kind}
            options={[option('public','手机或平板'), option('machine','服务端机器')]}
            onChange={e => update({ ...draft, registration: { ...p,kind:e.target.value,redirectUri:'',machineId:'' } })} />
          {machine ? <>
            {picker('机器成员', p.machineId, machineId => update({ ...draft, registration:{...p,machineId} }))}
            <div className={s.muted}>只接受独立的应用成员。登记后先轮换密钥，再启用并授予实例范围。</div>
          </> : <>
            <label className={s.field}>固定回调地址<Input aria-label="固定回调地址" value={p.redirectUri}
              placeholder="com.example.tablet:/callback" autoComplete="off"
              onChange={e => update({ ...draft,registration:{ ...p,redirectUri:e.target.value.trim() } })} /></label>
            <div className={s.muted}>使用系统浏览器和 S256 PKCE。回调必须逐字匹配登记地址，公共客户端不分发共享密钥。</div>
          </>}
        </>}
        {scope && <>
          {machine ? <div className={s.code}>机器成员 {scope.memberId}</div> :
            picker('委托成员',scope.memberId,memberId => update({ ...draft,scope:{ ...scope,memberId } }))}
          <Grant client={client} value={scope} set={scope => update({ ...draft,scope })} />
        </>}
        {p && <Alert type="info" title={danger} />}
        {error && <Alert type="error" title={error} description={scope ? '请检查绑定修订、有效期、字段与双方当前权限。同一主体和实例已有授权时请先撤销。' :
          machine ? '请检查机器成员是否有效，且尚未登记到其他应用。' : '请检查回调地址，确认同名应用尚未使用这个回调地址。'} />}
      </div></ConfigProvider>
    if (scope) return <div className={s.stack}>
      <PageHeader title={title} description={danger} />
      <Panel title="成员与实例权限">
        {form}
        <div className={s.actions}>
          <Button type="primary" disabled={busy || !!incomplete} loading={busy} onClick={submit}>预览影响</Button>
          <Button disabled={busy} onClick={cancel}>取消</Button>
        </div>
      </Panel>
    </div>
    return <EditorModal title={title} width={560} onCancel={cancel}
      okText="保存" cancelText="取消" confirmLoading={busy} okButtonProps={{ disabled: busy || !!incomplete }}
      onOk={submit}>{form}</EditorModal>
  }

  const next = impact.application
  return <Sensitive client={client} title={title} danger={danger}
    unchanged={async () => JSON.stringify(await client.call('clientPreview', draft)) === JSON.stringify(impact)}
    {...(draft.action === 'grant' || draft.action === 'rotate'
      ? { verify: proof => client.call('clientReview', { change:draft, proof }) }
      : { acknowledge: () => client.call('clientReview', { change:draft }) })}
    submit={async token => saved(await client.call('clientApply',{ change:draft,token }))}
    close={automatic ? close : () => { preview(undefined); clear() }}>
    <div className={s.note}>
      <strong>{next.registration.name} · {next.enabled ? '启用' : '停用'} · 修订 {next.revision}</strong>
      {next.id && <div>应用 ID {next.id}</div>}
      <div>{machine ? '机器成员 ' + next.registration.machineId : '固定回调 ' + next.registration.redirectUri}</div>
      {machine && <div>{next.hasKey ? '密钥版本 ' + next.keyVersion : '无有效密钥'}</div>}
    </div>
    {impact.grant && <>
      <div className={s.code}>主体 {impact.grant.scope.memberId}</div>
      <Scope value={impact.grant.scope} />
    </>}
    {!!impact.affectedGrantIds?.length && <div className={s.code}>撤销授权 {impact.affectedGrantIds.join('、')}</div>}
    {impact.sessionRevision && <>
      <strong>预计撤销 {impact.affectedGrants} 项授权 · 终止 {impact.affectedSessions} 个有效会话</strong>
      <div>同时作废 {impact.affectedConsents} 个待确认请求和 {impact.affectedCodes} 个授权码</div>
    </>}
  </Sensitive>
}
