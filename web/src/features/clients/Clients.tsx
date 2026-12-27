import { useCallback, useEffect, useState } from 'react'
import { Alert, Button, Input, Modal, Select } from 'antd'
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons'
import type { ClientApp, ClientChange, ClientResult } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import { targetParam } from '../../patterns/targetParam'
import { useQuery } from '../../patterns/useQuery'
import NextStep from '../../patterns/NextStep'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { has } from '../inventory/labels'
import Editor, { change } from './Editor'
import { Scope, when } from './Scope'
import s from '../../patterns/Fields.module.css'

const states: Record<string,string> = { active:'有效', revoked:'已撤销', expired:'已过期', scheduled:'待生效', blocked:'权限或绑定已失效' }
type Info = Pick<Context,'account'|'client'> & { app: ClientApp; edit: (c: ClientChange) => void }

function Credentials({ value, clear }: { value: string; clear: () => void }) {
  useEffect(() => {
    const timer = window.setTimeout(clear, 90000)
    window.addEventListener('pagehide', clear)
    return () => { clearTimeout(timer); window.removeEventListener('pagehide', clear) }
  }, [clear])
  return <Modal open title="保存机器密钥" mask={{closable:false}} onCancel={clear}
    footer={<Button type="primary" onClick={clear}>已保存并关闭</Button>}>
    <div className={s.stack}>
      <Alert type="warning" title="此密钥仅显示一次，90 秒后自动清除。请保存到服务端密钥库，切勿写入手机或平板。" />
      <Input.Password readOnly autoComplete="off" aria-label="新机器密钥" value={value} onFocus={e => e.target.select()} />
    </div>
  </Modal>
}

function Grants({ client, account, app, edit }: Info) {
  const [after, page] = useState('')
  const { data, error, reload } = useQuery(client, 'clientGrants', { appId:app.id, after })
  const grant = has(account, 'clients.grant')
  const share = grant && has(account, 'scenes.share') && has(account, 'projects.read')
  return <Panel title="实例授权" extra={app.enabled && share &&
    <Button type="primary" onClick={() => edit(change('grant', app))}>授予实例范围</Button>}>
    {error ? <Alert type="error" title={error} action={<Button onClick={reload}>重试</Button>} /> : !data ? <LoadState state="loading" /> :
      <div className={s.stack}>
        {!data.items.length && <div className={s.muted}>{app.enabled ? '尚未授予实例、操作或字段。' : '启用应用后再授予实例范围。'}</div>}
        {data.items.map(g => <article className={s.stack} key={g.id}>
          <div className={s.row}>
            <div className={s.grow}>
              <strong>授权 {g.id}</strong>
              <div className={s.code}>主体 {g.scope.memberId}</div>
              <div className={s.code}>授权人 {g.issuer} · {when(g.createdAt)}</div>
            </div>
            <Status tone={g.state === 'active' ? 'success' : g.state === 'blocked' ? 'warning' : 'neutral'}>{states[g.state] ?? g.state}</Status>
            <span>已用 {g.used} / {g.scope.quota}</span>
            {grant && !g.revokedAt && <Button danger onClick={() => edit(change('revoke', app, g.id))}>撤销实例授权</Button>}
          </div>
          <Scope value={g.scope} />
          {!!g.revokedAt && <div className={s.muted}>撤销时间 {when(g.revokedAt)}</div>}
        </article>)}
        <div className={s.actions}>
          {after && <Button onClick={() => page('')}>授权首页</Button>}
          {data.next && <Button onClick={() => page(data.next)}>更多授权</Button>}
        </div>
      </div>}
  </Panel>
}

function Application({ app: v, account, edit }: Info) {
  const p = v.registration
  const machine = p.kind === 'machine'
  return <Panel title={p.name} extra={<Status tone={v.enabled ? 'success' : 'neutral'}>{v.enabled ? '已启用' : '已停用'}</Status>}>
    <div className={s.stack}>
      <div className={s.code}>应用 ID {v.id} · 修订 {v.revision}</div>
      <div>{machine ? '服务端机器 · 独立应用成员' : '手机或平板 · 系统浏览器与 PKCE'}</div>
      <div className={s.note}>{machine ? '机器成员 ' + p.machineId : '固定回调 ' + p.redirectUri}</div>
      {machine && <div>{v.hasKey ? '当前密钥版本 ' + v.keyVersion : '启用前请先轮换机器密钥。'}</div>}
      <div className={s.actions}>
        {machine && has(account,'clients.keys') && <Button onClick={() => edit(change('rotate',v))}>轮换机器密钥</Button>}
        {has(account,'clients.manage') && <Button danger={v.enabled} disabled={!v.enabled && machine && !v.hasKey}
          onClick={() => edit(change(v.enabled ? 'disable' : 'enable',v))}>{v.enabled ? '停用应用' : '启用应用'}</Button>}
      </div>
    </div>
  </Panel>
}

export default function Clients({ client, account }: Context) {
  const [after, page] = useState('')
  const { params, replaceQuery } = useNavigation()
  const selected = targetParam(params, 'app')
  function choose(value: string) {
    replaceQuery(q => { if (value) q.set('app', value); else q.delete('app') })
  }
  const [draft, edit] = useState<ClientChange>()
  const [secret, show] = useState('')
  const clearSecret = useCallback(() => show(''), [])
  const [message, notify] = useState('')
  const [refresh, update] = useState(0)
  const list = useQuery(client, 'clientList', { appId:'', after })
  const local = list.data?.apps.find(v => v.id === selected)
  const exact = useQuery(client, 'clientList', { appId:selected ?? '', after:'' }, !!selected && !!list.data && !local)
  const app = selected === undefined ? list.data?.apps[0] : local ?? exact.data?.apps.find(v => v.id === selected)
  const canCreate = has(account, 'clients.create')
  const register = () => edit(change('register'))
  const controls = { client, account, edit }
  const error = list.error || exact.error
  function reload() { list.reload(); exact.reload(); update(n => n + 1) }
  function save(out: ClientResult) {
    edit(undefined)
    choose(out.application.id)
    notify(out.grant ? (out.grant.revokedAt ? '已撤销实例授权' : '已授予实例范围') :
      draft?.action === 'register' ? '已登记应用，当前处于停用状态' : out.secret ? '已轮换机器密钥' :
        out.application.enabled ? '已启用应用' : '已停用应用')
    show(out.secret)
    reload()
  }
  return <div className={s.stack}>
    <PageHeader title="控制端应用" description={canCreate ? '先登记应用，再为指定主体授予实例范围。可用操作由项目在场景与操作中发布。' :
      '核对获准查看的控制端应用及其授权范围。'}
      actions={<>
        <Button icon={<ReloadOutlined aria-hidden="true" />} onClick={reload}>刷新列表</Button>
        {canCreate && <Button type="primary" icon={<PlusOutlined aria-hidden="true" />}
          onClick={register}>登记控制端应用</Button>}
      </>} />
    {message && <Alert type="success" showIcon title={message} />}
    {selected === null || !!selected && (exact.error || exact.data && !app) ?
      <Alert type="warning" title="当前应用不可用或链接不明确，请重新选择应用。"
        action={<Button onClick={() => choose('')}>返回应用列表</Button>} /> :
      error ? <NextStep kind="error" message={error} retry={reload} /> : !list.data ? <LoadState state="loading" /> :
      !list.data.apps.length && !after && !selected ? (canCreate ?
        <NextStep kind="empty" message="选择交互应用或机器应用，登记后再单独启用。"
          action={<Button onClick={register}>开始登记</Button>} /> :
        <NextStep kind="readonly" message="登记控制端应用需要应用登记权限，请联系管理员申请或分配可见范围。" />) :
      <div className={s.columns}>
        <div className={s.stack}>
          <Panel>
            <div className={s.field}>应用
              <Select aria-label="选择应用" value={app?.id} showSearch={{optionFilterProp:'label'}}
                options={[...list.data.apps,...(app && selected && !local ? [app] : [])].map(v =>
                  ({ value:v.id,label:v.registration.name + ' · ' + v.id.slice(0,8) }))}
                onChange={id => { choose(id); notify('') }} />
            </div>
            <div className={s.actions}>
              {after && <Button onClick={() => { page(''); choose('') }}>应用首页</Button>}
              {list.data.next && <Button onClick={() => { page(list.data!.next); choose('') }}>更多应用</Button>}
            </div>
          </Panel>
          {app && <Application {...controls} app={app} />}
        </div>
        {app && <Grants {...controls} key={app.id + refresh} app={app} />}
      </div>}
    {draft && <Editor {...controls} initial={draft} app={draft.appId ? app : undefined} close={() => edit(undefined)} saved={save} />}
    {secret && <Credentials value={secret} clear={clearSecret} />}
  </div>
}
