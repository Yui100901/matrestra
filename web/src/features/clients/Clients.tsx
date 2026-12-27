import { useCallback, useEffect, useState } from 'react'
import { Alert, Button, Input, Modal } from 'antd'
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons'
import type { ClientApp, ClientChange, ClientResult } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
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
  const [pages, page] = useState([''])
  const after = pages.at(-1)!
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
          {after && <>
            <Button onClick={() => page([''])}>授权首页</Button>
            <Button onClick={() => page(pages.slice(0, -1))}>上一页授权</Button>
          </>}
          {data.next && <Button onClick={() => page([...pages, data.next])}>更多授权</Button>}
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

type DirectoryProps = Pick<Context, 'client'> & { register?: () => void }

function Directory({ client, register }: DirectoryProps) {
  const { memory, navigate } = useNavigation()
  const [keyword, search] = useState(memory.filters?.keyword ?? '')
  const [input, type] = useState(keyword)
  const [pages, page] = useState(memory.filters?.clientCursors ?? [''])
  const after = pages.at(-1)!
  const { data, error, reload } = useQuery(client, 'clientList', { appId: '', after, keyword })
  useListPosition(memory, !!data, { keyword, clientCursors: pages })
  function submit(value: string) { type(value); search(value.trim()); page(['']) }
  return <>
    <PageHeader title="控制端应用" description={register ? '先登记应用，再为指定成员授予实例范围。' : '核对获准查看的控制端应用及其授权范围。'}
      actions={<>
        <Button icon={<ReloadOutlined aria-hidden="true" />} onClick={reload}>刷新列表</Button>
        {register && <Button type="primary" icon={<PlusOutlined aria-hidden="true" />} onClick={register}>登记控制端应用</Button>}
      </>} />
    <Panel title="应用列表">
      <form className={s.actions} onSubmit={e => { e.preventDefault(); submit(input) }}>
        <Input className={s.grow} aria-label="查找应用" placeholder="应用名称或编号" maxLength={128}
          value={input} onChange={e => type(e.target.value)} />
        <Button type="primary" htmlType="submit">查找</Button>
        {(input || keyword) && <Button onClick={() => submit('')}>清除筛选</Button>}
      </form>
      {error ? <NextStep kind="error" message={error} retry={reload} /> : !data ? <LoadState state="loading" /> : <>
        {!data.apps.length && (after || keyword ? <LoadState state="empty" /> : register ?
          <NextStep kind="empty" message="选择交互应用或机器应用，登记后再单独启用。"
            action={<Button onClick={register}>开始登记</Button>} /> :
          <NextStep kind="readonly" message="登记控制端应用需要应用登记权限，请联系管理员申请或分配可见范围。" />)}
        {data.apps.map(app => <article key={app.id} data-list-row={app.id} aria-label={app.registration.name} className={s.row}>
          <div className={s.grow}>
            <a href={'/console/clients?' + new URLSearchParams({ app: app.id })} onClick={e => {
              if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return
              e.preventDefault()
              navigate(e.currentTarget.pathname + e.currentTarget.search)
            }}><strong>{app.registration.name}</strong></a>
            <div className={s.code}>{app.id}</div>
            <div className={s.muted}>{app.registration.kind === 'machine' ? '服务端机器' : '手机或平板'} · 修订 {app.revision}</div>
          </div>
          <span>授权记录 {app.grantCount ?? 0} 条 · 未撤销 {app.unrevoked ?? 0} 条</span>
          <Status tone={app.enabled ? 'success' : 'neutral'}>{app.enabled ? '已启用' : '已停用'}</Status>
        </article>)}
        {(after || data.next) && <div className={s.actions}>
          <Button disabled={!after} onClick={() => page([''])}>应用首页</Button>
          <Button disabled={!after} onClick={() => page(pages.slice(0, -1))}>上一页应用</Button>
          <span>第 {pages.length} 页</span>
          <Button disabled={!data.next} onClick={() => page([...pages, data.next])}>更多应用</Button>
        </div>}
      </>}
    </Panel>
  </>
}

function GrantPage({ client, account, app, close, saved }: Pick<Context, 'client' | 'account'> & {
  app: ClientApp; close: () => void; saved: (out: ClientResult) => void
}) {
  const [initial] = useState(() => change('grant', app))
  return <Editor client={client} account={account} app={app} initial={initial} close={close} saved={saved} />
}

export default function Clients({ client, account }: Context) {
  const { params, replaceQuery, returnPath } = useNavigation()
  const selected = targetParam(params, 'app')
  const section = targetParam(params, 'section')
  const invalid = selected === null || section !== undefined && (!selected || section !== 'grant')
  const [draft, edit] = useState<ClientChange>()
  const [secret, show] = useState('')
  const clearSecret = useCallback(() => show(''), [])
  const [message, notify] = useState('')
  const exact = useQuery(client, 'clientList', { appId: selected ?? '', after: '' }, !!selected && !invalid)
  const app = exact.data?.apps.find(v => v.id === selected)
  const canGrant = app?.enabled && has(account, 'clients.grant') && has(account, 'scenes.share') && has(account, 'projects.read')
  const register = has(account, 'clients.create') ? () => edit(change('register')) : undefined
  function closeGrant() { replaceQuery(q => q.delete('section')) }
  function back() {
    if (returnPath === '/console/clients') history.back()
    else {
      notify('')
      replaceQuery(q => { q.delete('app'); q.delete('section') })
    }
  }
  function start(c: ClientChange) {
    notify('')
    if (c.action === 'grant') replaceQuery(q => q.set('section', 'grant'))
    else edit(c)
  }
  function save(out: ClientResult) {
    edit(undefined)
    replaceQuery(q => { q.set('app', out.application.id); q.delete('section') })
    notify(out.grant ? (out.grant.revokedAt ? '已撤销实例授权' : '已授予实例范围') :
      draft?.action === 'register' ? '已登记应用，当前处于停用状态' : out.secret ? '已轮换机器密钥' :
        out.application.enabled ? '已启用应用' : '已停用应用')
    show(out.secret)
    exact.reload()
  }
  const controls = { client, account, edit: start }
  const missing = invalid || !!selected && (exact.denied || !!exact.data && !app)
  return <div className={s.stack}>
    {missing ? <Alert type="warning" title="当前应用不可用或链接不明确，请重新选择应用。"
      action={<Button onClick={back}>返回应用列表</Button>} /> :
      !selected ? <Directory client={client} register={register} /> :
      exact.error ? <NextStep kind="error" message={exact.error} retry={exact.reload} /> :
      !app ? <LoadState state="loading" /> : section === 'grant' ?
        canGrant ? <GrantPage {...controls} app={app} close={closeGrant} saved={save} /> :
          <Alert type="warning" title="当前应用或权限不支持授予范围。" action={<Button onClick={closeGrant}>返回应用</Button>} /> : <>
        <PageHeader title="应用详情" actions={<>
          {returnPath !== '/console/clients' && <Button onClick={back}>返回应用列表</Button>}
          <Button icon={<ReloadOutlined aria-hidden="true" />} onClick={exact.reload}>刷新应用</Button>
        </>} />
        {message && <Alert type="success" showIcon title={message} />}
        <Application {...controls} app={app} />
        <Grants {...controls} key={app.id} app={app} />
      </>}
    {draft && <Editor {...controls} initial={draft} app={draft.appId ? app : undefined} close={() => edit(undefined)} saved={save} />}
    {secret && <Credentials value={secret} clear={clearSecret} />}
  </div>
}
