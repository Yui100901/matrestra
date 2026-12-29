import { useState } from 'react'
import { Button, Input } from 'antd'
import type { Credential, VaultImpact } from '../../api/generated'
import type { Client } from '../../api/client'
import CredentialUsage from './CredentialUsage'
import { LoadState, Panel, Status } from '../../ui'
import CopyableID from '../../patterns/CopyableID'
import { useNavigation } from '../../patterns/Navigation'
import { targetParam } from '../../patterns/targetParam'
import { useListPosition } from '../../patterns/visits'
import { kinds, purposes, states } from './labels'
import s from '../../patterns/Fields.module.css'

// Forward only object identifiers already accepted by the target selector.
// It verifies the suggestion against the caller's authorized objects again.
export function vaultPath(source: URLSearchParams, credential?: string, assign = false) {
  const query = new URLSearchParams()
  for (const key of ['node', 'endpoint', 'model']) {
    const id = targetParam(source, key)
    if (id) query.set(key, id)
  }
  if (credential) query.set('credential', credential)
  if (assign) {
    query.set('section', 'assign')
    if (credential && targetParam(source, 'credential') === credential) query.set('from', 'detail')
    // Go back to the originating list after assignment so the next Back
    // resumes the SSH editor without copying its state into a URL.
    else if (targetParam(source, 'from') === 'ssh' && query.has('node') && query.has('endpoint')) query.set('from', 'ssh')
  }
  return '/console/vault' + (query.size ? '?' + query : '')
}

export function CredentialList({ data, error, retry }: {
  data?: Credential[]; error: string; retry: () => void
}) {
  const { memory, navigate, params } = useNavigation()
  const [query, search] = useState(memory.filters?.keyword ?? '')
  useListPosition(memory, !!data, { keyword: query })
  const term = query.trim().toLowerCase()
  const items = data?.filter(v => v.name.toLowerCase().includes(term) || v.id.toLowerCase().includes(term))
  return <Panel title={'凭据 · ' + (items?.length ?? 0)}
    extra={<Input style={{ width: 220, maxWidth: '100%' }} allowClear aria-label="搜索凭据"
      value={query} onChange={e => search(e.target.value)} placeholder="搜索名称或编号" />}>
    {!items ? <LoadState state={error ? 'error' : 'loading'} retry={retry} /> : !items.length ? <LoadState state="empty" /> :
      items.map(v => <div key={v.id} role="group" aria-label={v.name} data-list-row={v.id} className={s.row}>
        <div className={s.grow}>
          <a href={vaultPath(params, v.id)} onClick={e => {
            if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return
            e.preventDefault()
            navigate(vaultPath(params, v.id))
          }}><strong>{v.name}</strong></a>
          <div className={s.code}>{v.id}</div>
          <div className={s.muted}>{purposes[v.purpose]} · v{v.version} · 当前版本引用 {v.referenceCount ?? 0} 条</div>
        </div>
        <Status tone={v.state === 'active' ? 'success' : 'warning'}>{states[v.state]}</Status>
        {v.state === 'active' && <Button onClick={() => navigate(vaultPath(params, v.id, true))}>分配引用</Button>}
      </div>)}
  </Panel>
}

export function CredentialDetail({ client, detail, owner, blocked, act, rotateFile, reloadCredential }: {
  client: Client
  detail: VaultImpact; owner: (id: string) => string; blocked: boolean
  rotateFile: () => void
  reloadCredential: () => void
  act: (action: 'rotate' | 'pause' | 'withdraw', reference?: string) => void
}) {
  const { navigate, params } = useNavigation()
  const item = detail.credential
  const active = item.state === 'active'
  return <>
    <Panel title={item.name}>
      <div className={s.stack}>
        <CopyableID value={item.id} label="复制凭据编号" />
        <div className={s.actions}>
          <Status tone={active ? 'success' : 'warning'}>{states[item.state]}</Status>
          <span>{purposes[item.purpose]} · v{item.version} · 修订 {item.revision}</span>
        </div>
        <div className={s.actions}>
          {active && <Button type="primary" disabled={blocked}
            onClick={() => navigate(vaultPath(params, item.id, true))}>分配引用</Button>}
          <Button disabled={blocked} onClick={() => act('rotate')}>轮换</Button>
          <Button disabled={blocked} onClick={rotateFile}>从文件轮换</Button>
          {active && <Button danger disabled={blocked} onClick={() => act('pause')}>暂停</Button>}
        </div>
      </div>
    </Panel>
    {['connection', 'delivery', 'integration'].includes(item.purpose) && <CredentialUsage client={client}
      key={item.id + '/' + item.revision} item={item} reloadCredential={blocked ? undefined : reloadCredential} />}
    <Panel title="引用与影响">
      {!detail.consumers.length && <span className={s.muted}>尚无引用。</span>}
      {detail.consumers.map(r => <div className={s.row} key={r.referenceId}>
        <div className={s.grow}>
          <strong>{kinds[r.kind]} · {r.target}</strong>
          <div>{owner(r.memberId)} · v{r.version}</div>
          <div className={s.code}>{r.memberId}</div>
        </div>
        <Status tone={r.state === 'active' ? 'success' : 'neutral'}>{states[r.state]}</Status>
        {r.state !== 'revoked' && <Button danger disabled={blocked}
          onClick={() => act('withdraw', r.referenceId)}>撤回引用</Button>}
      </div>)}
    </Panel>
    <Panel title="版本历史">
      {detail.versions.map(v => <div className={s.row} key={v.version}>
        <strong>v{v.version}</strong>
        {v.version === item.version && <Status>当前版本</Status>}
        <span>{new Date(v.createdAt).toLocaleString('zh-CN')}</span>
      </div>)}
    </Panel>
  </>
}
