import { useRef, useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import type { Credential, VaultChange, VaultImpact } from '../../api/generated'
import { reason } from '../../api/client'
import { useRead } from '../../patterns/useRead'
import { useDraft } from '../../patterns/useDraft'
import { Details } from '../../patterns/Review'
import EditorModal from '../../patterns/EditorModal'
import Sensitive from '../../patterns/Sensitive'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import Targets from './Targets'
import { kinds, options, purposes, states } from './labels'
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

const secretHint = '新凭据内容用于业务连接，例如远端密码、私钥或访问密钥。请勿填写 Matrestra 登录密码。保存后无法查看原文。'

export default function Vault({ client, account }: Context) {
  const list = useRead(client, 'vaultList')
  const users = useRead(client, 'vaultUsers')
  const [query, search] = useState('')
  const [draft, edit] = useState<VaultChange>()
  const [value, setValue] = useState('')
  const saving = useRef(false)
  const oversized = new TextEncoder().encode(value).length > 16384
  const [detail, show] = useState<VaultImpact>()
  const [plan, review] = useState<{ change: VaultChange; impact: VaultImpact }>()
  const [notice, report] = useState('')
  const [problem, fail] = useState('')
  const [busy, wait] = useState(false)
  const purpose = draft?.action === 'attach' ? list.data?.find(v => v.id === draft.id)?.purpose : undefined
  const changed = !!draft && (draft.action === 'create' ? !!draft.name || !!value || draft.purpose !== 'connection' :
    !!draft.target || !!draft.memberId || draft.kind !== initialKind(purpose))
  const discard = useDraft(changed || !!plan)
  function cancel() {
    if (busy) return
    const close = () => { fail(''); setValue(''); edit(undefined) }
    if (changed) discard(close, '关闭后将丢失本次填写的内容。', '放弃编辑')
    else close()
  }
  function reload() { show(undefined); void list.reload(); void users.reload() }
  function start(c: VaultChange) {
    fail('')
    report('')
    edit(c)
    if (c.action === 'attach') void users.reload()
  }
  async function save(change: VaultChange, token: string, secret: string) {
    const result = await client.call('vaultApply', { change, token, value: secret })
    report(labels[change.action] + '成功 · ' + result.name + ' · v' + result.version)
    edit(undefined)
    reload()
  }
  async function create(change: VaultChange) {
    if (saving.current || !change.name || !value || oversized) return
    saving.current = true
    wait(true)
    fail('')
    setValue('')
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
  async function preview(change: VaultChange) {
    wait(true)
    fail('')
    report('')
    try {
      const impact = await client.call('vaultPreview', change)
      if (change.action === 'inspect') show(impact)
      else review({ change, impact })
    } catch (err) { fail(reason(err)); reload() } finally { wait(false) }
  }
  const owner = (id: string) => users.data?.find(u => u.id === id)?.displayName ?? id
  const error = problem || list.error || users.error
  const items = list.data?.filter(v => v.name.toLowerCase().includes(query.trim().toLowerCase()))
  const current = plan?.impact.credential
  const c = plan?.change
  const blocked = !!draft || busy
  return <div className={s.stack}>
    <PageHeader title="凭据管理" description="凭据按用途和版本隔离。轮换前请逐项核对连接、计划与任务。"
      actions={<div className={s.actions}>
        <Button disabled={blocked} onClick={() => { fail(''); report(''); reload() }}>刷新</Button>
        <Button type="primary" disabled={blocked} icon={<PlusOutlined aria-hidden="true" />} onClick={() => start(command('create'))}>新建凭据</Button>
      </div>} />
    {!draft && error && <Alert type="error" showIcon title={error} />}
    {notice && <Alert type="success" showIcon title={notice} />}
    {draft && !plan && <EditorModal title={labels[draft.action]} onCancel={cancel} confirmLoading={busy}
      okText={draft.action === 'create' ? '保存凭据' : '核对影响'} cancelText="取消编辑"
      okButtonProps={{ disabled: busy || (draft.action === 'create' ? !draft.name.trim() || !value || oversized :
        !draft.memberId || !/^[a-zA-Z0-9_.:-]{1,128}$/.test(draft.target)) }}
      onOk={() => draft.action === 'create' ? void create({ ...draft, name: draft.name.trim() }) : void preview(draft)}>
      <div className={s.stack}>
        {draft.action === 'create' && <Alert type="info" showIcon title={secretHint} />}
        {oversized && <Alert type="error" title="新凭据内容不能超过 16384 个 UTF-8 字节。" />}
        {error && <Alert type="error" showIcon title={error} />}
        <div className={s.fields}>
          {draft.action === 'create' ? <>
            <label className={s.field}>凭据名称
              <Input aria-label="凭据名称" value={draft.name} disabled={busy} maxLength={64} placeholder="便于识别的名称，不填秘密" onChange={e => edit({ ...draft, name: e.target.value })} />
            </label>
            <label className={s.field}>用途
              <Select aria-label="用途" disabled={busy} options={options(purposes)} value={draft.purpose} onChange={purpose => edit({ ...draft, purpose })} />
            </label>
            <label className={s.field}>新凭据内容
              <Input type="password" autoComplete="new-password" aria-label="新凭据内容"
                value={value} disabled={busy} onChange={e => setValue(e.target.value)} />
            </label>
          </> : <>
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
          </>}
        </div>
        {draft.action === 'attach' && <Targets key={draft.id + draft.kind} client={client} account={account}
          purpose={purpose ?? ''} kind={draft.kind} target={draft.target} pick={target => edit({ ...draft, target })} />}
        {draft.action === 'attach' && !users.data?.length && <Alert type="info" showIcon title="请先给使用人分配引用权限" />}
      </div>
    </EditorModal>}
    <Panel title={'凭据 · ' + (items?.length ?? 0)}
      extra={<Input style={{ width: 220, maxWidth: '100%' }} allowClear aria-label="搜索凭据" value={query} onChange={e => search(e.target.value)} placeholder="搜索凭据名称" />}>
      {!items ? <LoadState state={list.error ? 'error' : 'loading'} retry={reload} /> : !items.length ? <LoadState state="empty" /> :
        items.map(v => <div key={v.id} role="group" aria-label={v.name} className={s.row}>
          <div className={s.grow}>
            <strong>{v.name}</strong>
            <div className={s.muted}>{purposes[v.purpose]} · v{v.version} · 修订 {v.revision}</div>
          </div>
          <Status tone={v.state === 'active' ? 'success' : 'warning'}>{states[v.state]}</Status>
          <div className={s.actions}>
            <Button disabled={blocked} onClick={() => void preview(command('inspect', v))}>查看影响</Button>
            <Button disabled={blocked || v.state !== 'active'} onClick={() => start(command('attach', v))}>分配引用</Button>
            <Button disabled={blocked} onClick={() => void preview(command('rotate', v))}>轮换</Button>
            <Button danger disabled={blocked || v.state !== 'active'} onClick={() => void preview(command('pause', v))}>暂停</Button>
          </div>
        </div>)}
    </Panel>
    {detail && <Panel title={detail.credential.name + ' · 引用与历史'}>
      {detail.versions.map(v => <div className={s.row} key={v.version}>v{v.version} · {new Date(v.createdAt).toLocaleString('zh-CN')}</div>)}
      {!detail.consumers.length && <LoadState state="empty" />}
      {detail.consumers.map(r => <div className={s.row} key={r.referenceId}>
        <div className={s.grow}>{kinds[r.kind]} · {r.target} · {owner(r.memberId)} · v{r.version}</div>
        <Status tone={r.state === 'active' ? 'success' : 'neutral'}>{states[r.state]}</Status>
        <Button danger disabled={blocked || r.state === 'revoked'} onClick={() => void preview({
          ...command('withdraw', detail.credential), referenceId: r.referenceId })}>撤回引用</Button>
      </div>)}
    </Panel>}
    {plan && current && c && <Sensitive client={client} title={labels[c.action] + ' · 核对影响'} danger={warnings[c.action]!}
      {...(c.action === 'pause' || c.action === 'withdraw' ? {
        acknowledge: () => client.call('vaultReview', { change: c, value: '' }),
        unchanged: async () => JSON.stringify(await client.call('vaultPreview', c)) === JSON.stringify(plan.impact),
      } : {
        secretLabel: c.action === 'rotate' ? '新凭据内容' : undefined,
        verify: (proof, value) => client.call('vaultReview', { change: c, proof, value }),
      })}
      submit={(token, secret) => save(c, token, secret)} close={() => review(undefined)}>
      {c.action === 'rotate' && <div className={s.note}>{secretHint}</div>}
      <Details values={[
        ['凭据', current.name], ['用途', purposes[current.purpose]!],
        ['版本', 'v' + current.version + (c.action === 'rotate' ? ' → v' + (current.version + 1) : '')],
        ...(c.action === 'attach' ? [['使用人', owner(c.memberId) + ' · ' + c.memberId], ['使用方', kinds[c.kind] + ' · ' + c.target]] as [string, string][] : []),
      ]} />
      {plan.impact.consumers.filter(r => c.action === 'withdraw' ? r.referenceId === c.referenceId : r.version === current.version && r.state !== 'revoked')
        .map(r => <div key={r.referenceId} className={s.note}>{kinds[r.kind]} · {r.target} · {owner(r.memberId)} · v{r.version} · {states[r.state]}
          <div className={s.code}>成员　{r.memberId}</div><div className={s.code}>引用　{r.referenceId}</div></div>)}
    </Sensitive>}
  </div>
}
