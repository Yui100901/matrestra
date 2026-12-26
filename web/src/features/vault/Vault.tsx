import { useState } from 'react'
import { flushSync } from 'react-dom'
import { Alert, Button, Input, Select } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import type { Credential, VaultChange, VaultImpact } from '../../api/generated'
import { reason } from '../../api/client'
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
  create: '保存后无法再次显示凭据原文，请在独立的安全位置留存。',
  rotate: '旧版本的所有引用都将失效。新版本需重新授权，计划需重新审批。',
  pause: '将立即阻止使用。恢复前需要轮换并重新分配引用。',
  attach: '使用人只能使用指定版本和目标，请核对使用人及目标标识。',
  withdraw: '这条引用将立即失效，其余引用保持原状。',
}

const steps = '第 1 步核对名称与用途，第 2 步在身份复核窗口中输入密文并加密保存。'

export default function Vault({ client, account }: Context) {
  const { params, returnPath, navigate, replaceQuery } = useNavigation()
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
  const [plan, review] = useState<{ change: VaultChange; impact: VaultImpact }>()
  const [notice, report] = useState('')
  const [problem, fail] = useState('')
  const [busy, wait] = useState(false)
  const draft = input ?? (assigning && selected?.state === 'active' ? command('attach', selected) : undefined)
  const changed = !!draft && (draft.action === 'create' ? !!draft.name || draft.purpose !== 'connection' :
    !!draft.target || !!draft.memberId || draft.kind !== initialKind(selected?.purpose))
  const discard = useDraft(changed || !!plan)
  function cancel() {
    if (busy) return
    const close = () => {
      flushSync(() => { fail(''); edit(undefined) })
      if (!assigning) return
      if (returnPath === '/console/vault') history.back()
      else replaceQuery(q => q.delete('section'))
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
  async function preview(change: VaultChange) {
    wait(true)
    fail('')
    report('')
    try {
      const impact = await client.call('vaultPreview', change)
      review({ change, impact })
    } catch (err) { fail(reason(err)); reload() } finally { wait(false) }
  }
  const owner = (id: string) => users.data?.find(u => u.id === id)?.displayName ?? id
  const error = problem || list.error || users.error || info.error
  const current = plan?.impact.credential
  const c = plan?.change
  const blocked = !!draft || busy || !!plan
  const stale = draft?.action === 'attach' && selected?.revision !== draft.revision
  const missing = invalid || !!id && !!list.data && !selected
  return <div className={s.stack}>
    <PageHeader title={assigning ? '分配引用' : id ? '凭据详情' : '凭据管理'}
      description="凭据按用途和版本隔离。轮换前请逐项核对连接、计划与任务。"
      actions={<div className={s.actions}>
        {(invalid || id) && returnPath !== '/console/vault' &&
          <Button onClick={() => navigate(vaultPath(params))}>返回凭据管理</Button>}
        {!invalid && !assigning && <Button disabled={blocked} onClick={() => { fail(''); report(''); reload() }}>刷新</Button>}
        {!invalid && !id && <Button type="primary" disabled={blocked} icon={<PlusOutlined aria-hidden="true" />}
          onClick={() => { fail(''); report(''); edit(command('create')) }}>新建凭据</Button>}
      </div>} />
    {draft?.action !== 'create' && error && <Alert type="error" showIcon title={error}
      action={<Button disabled={busy} onClick={() => { fail(''); reload() }}>重新加载</Button>} />}
    {notice && <Alert type="success" showIcon title={notice} />}
    {draft?.action === 'create' && !plan && <EditorModal title={labels.create} onCancel={cancel} confirmLoading={busy}
      okText="核对影响" cancelText="取消编辑" okButtonProps={{ disabled: !draft.name.trim() }}
      onOk={() => void preview({ ...draft, name: draft.name.trim() })}>
      <div className={s.stack}>
        <Alert type="info" showIcon title={steps} />
        {error && <Alert type="error" showIcon title={error} />}
        <div className={s.fields}>
          <label className={s.field}>凭据名称
            <Input aria-label="凭据名称" value={draft.name} maxLength={64} placeholder="便于识别的名称，不填秘密" onChange={e => edit({ ...draft, name: e.target.value })} />
          </label>
          <label className={s.field}>用途
            <Select aria-label="用途" options={options(purposes)} value={draft.purpose} onChange={purpose => edit({ ...draft, purpose })} />
          </label>
        </div>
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
      info.data ? <CredentialDetail detail={info.data} owner={owner} blocked={blocked}
        act={(action, referenceId = '') => void preview({ ...command(action, info.data!.credential), referenceId })} /> :
      !info.error && <LoadState state="loading" />}
    {plan && current && c && <Sensitive client={client} title={labels[c.action] + ' · 核对影响'} danger={warnings[c.action]!}
      secretLabel={c.action === 'create' || c.action === 'rotate' ? '新凭据内容' : undefined}
      verify={(proof, value) => client.call('vaultReview', { change: c, proof, value })}
      submit={async (token, value) => {
        const result = await client.call('vaultApply', { change: c, token, value })
        report(labels[c.action] + '成功 · ' + result.name + ' · v' + result.version)
        edit(undefined)
        if (c.action === 'attach') replaceQuery(q => q.delete('section'))
        // Resolve the next revision before inspecting again. Using the
        // pre-mutation revision here would race the refreshed list.
        refresh(n => n + 1)
      }} close={() => review(undefined)}>
      {(c.action === 'rotate' || c.action === 'create') && <div className={s.note}>{steps}</div>}
      <Details values={[
        ['凭据', current.name], ['用途', purposes[current.purpose]!],
        ['版本', 'v' + current.version + (c.action === 'rotate' ? ' → v' + (current.version + 1) : '')],
        ...(c.action === 'attach' ? [['使用人', owner(c.memberId) + ' · ' + c.memberId], ['使用方', kinds[c.kind] + ' · ' + c.target]] as [string, string][] : []),
      ]} />
      {plan.impact.consumers.filter(r => c.action === 'withdraw' ? r.referenceId === c.referenceId : r.version === current.version && r.state !== 'revoked')
        .map(r => <div key={r.referenceId} className={s.note}>{kinds[r.kind]} · {r.target} · {owner(r.memberId)} · v{r.version} · {states[r.state]}</div>)}
    </Sensitive>}
  </div>
}
