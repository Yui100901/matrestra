import { useEffect, useRef, useState, type ClipboardEvent } from 'react'
import { flushSync } from 'react-dom'
import { Alert, App, Button, Input, Select } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import type { Credential, VaultChange, VaultImpact } from '../../api/generated'
import { Failure, reason } from '../../api/client'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { useNavigation } from '../../patterns/Navigation'
import { targetParam } from '../../patterns/targetParam'
import { useDraft } from '../../patterns/useDraft'
import { Details } from '../../patterns/Review'
import EditorModal from '../../patterns/EditorModal'
import Sensitive from '../../patterns/Sensitive'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { CredentialDetail, CredentialList, vaultPath } from './Credentials'
import Targets, { ConnectionReturn } from './Targets'
import CredentialFile, { maxBytes } from './CredentialFile'
import { kinds, options, purposes, states } from './labels'
import CredentialUsage from './CredentialUsage'
import s from '../../patterns/Fields.module.css'

function initialKind(purpose?: string) {
  return purpose === 'delivery' || purpose === 'integration' ? 'job' : 'connection'
}

function command(action: string, v?: Credential): VaultChange {
  return { action, id: v?.id ?? '', revision: v?.revision ?? 0, name: '', purpose: action === 'create' ? 'connection' : '',
    kind: action === 'attach' ? initialKind(v?.purpose) : '', target: '', memberId: '', referenceId: '' }
}
const labels: Record<string, string> = { create: '新建凭据', rotate: '轮换凭据', pause: '暂停凭据', attach: '分配引用', withdraw: '撤回引用' }
const warnings: Record<string, string> = {
  rotate: '轮换将更换连接使用的业务凭据，旧版本的引用全部失效。请验证本人身份。新版本需重新授权，计划需重新审批。',
  pause: '将立即阻止使用，依赖此凭据的连接、计划或任务可能失败。恢复前需要轮换并重新分配引用。',
  attach: '此成员将能使用凭据访问指定目标。请核对使用人、目标和版本并验证本人身份。',
  withdraw: '这条引用将立即失效，依赖它的连接、计划或任务可能失败。其余引用保持原状。',
}

const secretAutocomplete = 'new-password'
const secretHint = '新凭据内容用于业务连接，例如远端密码、私钥或访问密钥。请勿填写 Matrestra 登录密码。多行内容请选择本地文件。保存后无法查看原文。'

export default function Vault({ client, account, interrupted = false }: Context) {
  const { params, returnPath, navigate, replaceQuery } = useNavigation()
  const { message } = App.useApp()
  const [assigned, finishAssignment] = useState(false)
  const id = targetParam(params, 'credential')
  const section = targetParam(params, 'section')
  const assigning = section === 'assign'
  const invalid = id === null || section !== undefined && (!assigning || !id)
  const [generation, refresh] = useState(0)
  const list = useRead(client, 'vaultList', !invalid, String(generation))
  const selected = list.data?.find(v => v.id === id)
  const users = useRead(client, 'vaultUsers', !!selected)
  const info = useQuery(client, 'vaultPreview', command('inspect', selected), !!selected && !assigning)
  const [input, edit] = useState<VaultChange>()
  const [value, setValue] = useState('')
  const [fromFile, chooseFile] = useState(false)
  const saving = useRef(false)
  const connection = useRef(0)
  const oversized = new TextEncoder().encode(value).length > maxBytes
  const [plan, review] = useState<{ change: VaultChange; impact: VaultImpact; fileValue?: string; expiresAt?: number }>()
  const [notice, report] = useState('')
  const [problem, fail] = useState('')
  const [busy, wait] = useState(false)
  useEffect(() => {
    if (interrupted) {
      connection.current++
      review(undefined)
      setValue('')
      chooseFile(false)
      edit(current => current?.action === 'rotate' ? undefined : current)
    }
  }, [interrupted])
  useEffect(() => {
    if (!plan?.expiresAt) return
    const timer = window.setTimeout(() => {
      // An apply already in flight must resolve before offering a retry.
      if (saving.current) return
      review(undefined)
      fail('复核已失效，请重新选择凭据文件并核对影响。')
    }, Math.max(0, plan.expiresAt - Date.now()))
    return () => window.clearTimeout(timer)
  }, [plan?.expiresAt])
  const draft = input ?? (assigning && selected?.state === 'active' ? command('attach', selected) : undefined)
  const changed = !!draft && (!!value || (draft.action === 'create' ? !!draft.name || draft.purpose !== 'connection' :
    draft.action === 'attach' && (!!draft.target || !!draft.memberId || draft.kind !== initialKind(selected?.purpose))))
  const incomplete = !draft || !value || oversized || draft.action === 'create' && !draft.name.trim()
  const discard = useDraft(changed || !!plan)
  useEffect(() => {
    // The original list or detail visit will read the new revision. Wait until the
    // review dialog and its leave guard are gone before traversing history.
    if (assigned && !plan) history.back()
  }, [assigned, plan])
  function closeAssignment() {
    replaceQuery(q => { q.delete('section'); q.delete('from') })
  }
  function cancel() {
    if (busy) return
    const close = () => {
      flushSync(() => { fail(''); setValue(''); chooseFile(false); edit(undefined) })
      if (!assigning) return
      if (returnPath === '/console/vault') history.back()
      else closeAssignment()
    }
    if (changed) discard(close, '关闭后将丢失本次填写的内容。', '放弃编辑')
    else close()
  }
  function reload() {
    void list.reload()
    if (selected) {
      void users.reload()
      info.reload()
    }
  }
  function start(c: VaultChange) {
    fail('')
    report('')
    setValue('')
    chooseFile(c.action === 'rotate')
    edit(c)
  }
  async function save(change: VaultChange, token: string, secret: string) {
    const result = await client.call('vaultApply', { change, token, value: secret })
    const notice = labels[change.action] + '成功 · ' + result.name + ' · v' + result.version
    edit(undefined)
    const source = targetParam(params, 'from')
    if (change.action === 'attach' && returnPath === '/console/vault' && (source === 'detail' || source === 'ssh')) {
      void message.success(notice)
      finishAssignment(true)
      return
    }
    report(notice)
    if (change.action === 'attach') closeAssignment()
    // Never inspect using the pre-mutation revision while the list refreshes.
    refresh(n => n + 1)
  }
  async function create(change: VaultChange) {
    if (saving.current || !change.name || !value || oversized) return
    saving.current = true
    wait(true)
    fail('')
    setValue('')
    chooseFile(false)
    try {
      await save(change, '', value)
    } catch (err) {
      fail(reason(err) + '。请先核对凭据列表，确认未保存后再输入新凭据内容。')
      reload()
    } finally {
      saving.current = false
      wait(false)
    }
  }
  async function preview(change: VaultChange, fileValue?: string) {
    if (saving.current || fileValue !== undefined && (change.action !== 'rotate' || !fileValue || oversized)) return
    saving.current = true
    const scope = connection.current
    if (fileValue) {
      setValue('')
      chooseFile(false)
      edit(undefined)
    }
    wait(true)
    fail('')
    report('')
    try {
      const impact = await client.call('vaultPreview', change)
      if (scope !== connection.current) return
      review({ change, impact, fileValue })
    } catch (err) { fail(reason(err)); reload() } finally { saving.current = false; wait(false) }
  }
  function fileError(err: unknown) {
    review(active => active === plan ? undefined : active)
    const message = err instanceof Failure && err.status === 403 ?
      '验证或授权未通过，请检查当前登录密码、动态码和操作权限' : reason(err)
    fail(message + '。请先核对当前版本，再重新选择凭据文件。')
    reload()
  }
  const owner = (id: string) => users.data?.find(u => u.id === id)?.displayName ?? id
  const error = problem || list.error || users.error || info.error
  const current = plan?.impact.credential
  const c = plan?.change
  const blocked = !!draft || busy || !!plan || interrupted
  const stale = draft?.action === 'attach' && selected?.revision !== draft.revision
  const missing = invalid || !!id && !!list.data && !selected
  // Password inputs silently strip line breaks. Handle both the editor and
  // the manual rotation dialog before that happens, leaving login fields alone.
  function guardPaste(event: ClipboardEvent) {
    const target = event.target
    if (!(target instanceof HTMLInputElement) || target.autocomplete !== secretAutocomplete ||
      !/[\r\n]/.test(event.clipboardData.getData('text/plain'))) return
    event.preventDefault()
    if (draft?.action === 'create') {
      setValue('')
      chooseFile(true)
    } else if (c?.action === 'rotate') {
      review(undefined)
      start(c)
    }
    fail('单行输入会丢失换行，已阻止粘贴。请选择本地文件。')
  }
  return <div className={s.stack} onPasteCapture={guardPaste}>
    <PageHeader title={assigning ? '分配引用' : id ? '凭据详情' : '凭据管理'}
      description="凭据按用途和版本隔离。轮换前请逐项核对连接、计划与任务。"
      actions={<div className={s.actions}>
        {(invalid || id) && returnPath !== '/console/vault' &&
          <Button onClick={() => navigate(vaultPath(params))}>返回凭据管理</Button>}
        {!invalid && !assigning && <Button disabled={blocked} onClick={() => { fail(''); report(''); reload() }}>刷新</Button>}
        {!invalid && !id && <Button type="primary" disabled={blocked} icon={<PlusOutlined aria-hidden="true" />}
          onClick={() => start(command('create'))}>新建凭据</Button>}
      </div>} />
    {!draft && <ConnectionReturn account={account} client={client} />}
    {(!draft || assigning) && error && <Alert type="error" showIcon title={error}
      action={<Button disabled={busy} onClick={() => { fail(''); reload() }}>重新加载</Button>} />}
    {notice && <Alert type="success" showIcon title={notice} />}
    {!interrupted && draft && draft.action !== 'attach' && !plan && <EditorModal title={draft.action === 'rotate' ?
      '从文件轮换 · ' + (list.data?.find(v => v.id === draft.id)?.name ?? draft.id) : labels[draft.action]} onCancel={cancel} confirmLoading={busy}
      okText={draft.action === 'create' ? '保存凭据' : '核对影响'} cancelText="取消编辑"
      okButtonProps={{ disabled: busy || incomplete }}
      onOk={() => draft.action === 'create' ? void create({ ...draft, name: draft.name.trim() }) : void preview(draft, draft.action === 'rotate' ? value : undefined)}>
      <div className={s.stack}>
        <Alert type="info" showIcon title={secretHint} />
        {oversized && <Alert type="error" title="新凭据内容不能超过 16384 个 UTF-8 字节。" />}
        {error && <Alert type="error" showIcon title={error} />}
        <div className={s.fields}>
          {draft.action === 'create' && <>
            <label className={s.field}>凭据名称
              <Input aria-label="凭据名称" value={draft.name} disabled={busy} maxLength={64} placeholder="便于识别的名称，不填秘密" onChange={e => edit({ ...draft, name: e.target.value })} />
            </label>
            <label className={s.field}>用途
              <Select aria-label="用途" disabled={busy} options={options(purposes)} value={draft.purpose} onChange={purpose => edit({ ...draft, purpose })} />
            </label>
            {!fromFile && <label className={s.field}>新凭据内容
              <Input type="password" autoComplete={secretAutocomplete} aria-label="新凭据内容"
                value={value} disabled={busy} onChange={e => setValue(e.target.value)} />
            </label>}
          </>}
        </div>
        {draft.action === 'create' && <div><Button disabled={busy}
          onClick={() => { setValue(''); chooseFile(!fromFile); fail('') }}>
          {fromFile ? '改为手动输入' : '从本地文件读取'}</Button></div>}
        {fromFile && <CredentialFile disabled={busy} onValue={next => { setValue(next); if (next) fail('') }} />}
      </div>
    </EditorModal>}
    {missing ? <Alert type="warning" title="凭据不可用或链接不明确，请重新选择。" /> :
      !id ? <CredentialList data={list.data} error={list.error} retry={reload} /> :
      !selected ? !list.error && <LoadState state="loading" /> :
      assigning ? draft?.action === 'attach' ? <Panel title={selected.name + ' · v' + selected.version}>
        <div className={s.stack}>
          <div>{purposes[selected.purpose]} · <span className={s.code}>{selected.id}</span></div>
          {stale && <Alert type="warning" title="凭据已变化，请取消编辑后重新核对版本。" />}
          <div className={s.fields}>
            <label className={s.field}>使用人
              <Select aria-label="使用人" placeholder="选择有引用权的成员" value={draft.memberId || undefined}
                options={users.data?.map(u => ({ value: u.id, label: u.displayName + ' · ' + u.id }))}
                showSearch={{ optionFilterProp: 'label' }} onChange={memberId => edit({ ...draft, memberId })} />
            </label>
            <label className={s.field}>使用方
              <Select aria-label="使用方" options={options(kinds)} value={draft.kind} onChange={kind => edit({ ...draft, kind, target: '' })} />
            </label>
            <label className={s.field}>目标标识
              <Input aria-label="目标标识" placeholder="稳定标识，如 node-A" value={draft.target} maxLength={128}
                onChange={e => edit({ ...draft, target: e.target.value })} />
            </label>
          </div>
          <Targets key={draft.id + draft.kind} client={client} account={account}
            purpose={selected.purpose} kind={draft.kind} target={draft.target} pick={target => edit({ ...draft, target })} />
          {users.data && !users.data.length && <Alert type="info" showIcon title="请先给使用人分配引用权限" />}
          <div className={s.actions}>
            <Button type="primary" loading={busy} disabled={stale || !users.data?.some(u => u.id === draft.memberId) ||
              !/^[a-zA-Z0-9_.:-]{1,128}$/.test(draft.target)} onClick={() => void preview(draft)}>核对影响</Button>
            <Button onClick={cancel} disabled={busy}>取消编辑</Button>
          </div>
        </div>
      </Panel> : <Alert type="warning" title="已暂停的凭据不能分配引用。" /> :
      info.data ? <CredentialDetail client={client} detail={info.data} owner={owner} blocked={blocked}
        reloadCredential={() => { fail(''); report(''); refresh(n => n + 1) }}
        rotateFile={() => start(command('rotate', info.data!.credential))}
        act={(action, referenceId = '') => void preview({ ...command(action, info.data!.credential), referenceId })} /> :
      !info.error && <LoadState state="loading" />}
    {!interrupted && plan && current && c && <Sensitive client={client} title={labels[c.action] + ' · 核对影响'} danger={warnings[c.action]!}
      {...(c.action === 'pause' || c.action === 'withdraw' ? {
        acknowledge: () => client.call('vaultReview', { change: c, value: '' }),
        unchanged: async () => JSON.stringify(await client.call('vaultPreview', c)) === JSON.stringify(plan.impact),
      } : {
        secretLabel: c.action === 'rotate' && !plan.fileValue ? '新凭据内容' : undefined,
        verify: async (proof, value) => {
          try {
            const ticket = await client.call('vaultReview', { change: c, proof, value: plan.fileValue ?? value })
            if (plan.fileValue) review(active => active === plan ? { ...plan, expiresAt: ticket.expiresAt } : active)
            return ticket
          } catch (err) {
            if (plan.fileValue) fileError(err)
            throw err
          }
        },
      })}
      submit={async (token, secret) => {
        if (!plan.fileValue) return save(c, token, secret)
        saving.current = true
        try { await save(c, token, plan.fileValue) } catch (err) {
          fileError(err)
          throw err
        } finally { saving.current = false }
      }} close={() => review(undefined)}>
      {c.action === 'rotate' && <div className={s.note}>{plan.fileValue ?
        '已固定本地文件内容。若需更换文件，请取消后重新选择。' : secretHint}</div>}
      <Details values={[
        ['凭据', current.name], ['用途', purposes[current.purpose]!],
        ['版本', 'v' + current.version + (c.action === 'rotate' ? ' → v' + (current.version + 1) : '')],
        ...(c.action === 'attach' ? [['使用人', owner(c.memberId) + ' · ' + c.memberId], ['使用方', kinds[c.kind] + ' · ' + c.target]] as [string, string][] : []),
      ]} />
      {(c.action === 'rotate' || c.action === 'pause') && ['connection', 'delivery', 'integration'].includes(current.purpose) &&
        <CredentialUsage compact client={client} item={current} key={current.id + '/' + current.revision} />}
      {plan.impact.consumers.filter(r => c.action === 'withdraw' ? r.referenceId === c.referenceId : r.version === current.version && r.state !== 'revoked')
        .map(r => <div key={r.referenceId} className={s.note}>{kinds[r.kind]} · {r.target} · {owner(r.memberId)} · v{r.version} · {states[r.state]}
          <div className={s.code}>成员　{r.memberId}</div><div className={s.code}>引用　{r.referenceId}</div></div>)}
    </Sensitive>}
  </div>
}
