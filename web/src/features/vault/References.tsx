import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { VaultUse } from '../../api/generated'
import { reason } from '../../api/client'
import { useRead } from '../../patterns/useRead'
import NextStep from '../../patterns/NextStep'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import CopyValue from '../../patterns/CopyValue'
import { matchesSearch } from '../../patterns/search'
import { useListPosition } from '../../patterns/visits'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { kinds, purposes, states } from './labels'
import s from '../../patterns/Fields.module.css'

export default function References({ client, account }: Context) {
  const { data, error, reload } = useRead(client, 'vaultReferences')
  const { memory } = useNavigation()
  const [query, search] = useState(memory.filters?.keyword ?? '')
  const visible = data?.filter(r => matchesSearch(query, r.referenceId, r.target, 'v' + r.version,
    kinds[r.kind] ?? '', purposes[r.purpose] ?? '', states[r.state] ?? '')) ?? []
  useListPosition(memory, !!data, { keyword: query })
  const [notice, report] = useState('')
  const [problem, fail] = useState('')
  const [busy, wait] = useState(false)
  async function probe({ referenceId, kind, target, purpose, version }: VaultUse) {
    wait(true)
    report('')
    fail('')
    try {
      await client.call('vaultProbe', { referenceId, kind, target, purpose, version })
      report('本地检查通过 · ' + target + ' · v' + version)
    } catch (err) {
      fail(reason(err))
      await reload()
    } finally { wait(false) }
  }
  return <div className={s.stack}>
    <PageHeader title="我的引用" description="按授权的目标检查固定版本。检查只在服务器本地执行。"
      actions={<Button onClick={() => { report(''); fail(''); void reload() }}>刷新引用</Button>} />
    {(error || problem) && <Alert showIcon type="error" title={error || problem} />}
    {notice && <Alert type="success" showIcon title={notice} />}
    <Panel title="已分配的引用">
      {!!data?.length && <Input allowClear aria-label="筛选我的引用" placeholder="目标、用途、版本、状态或编号"
        data-list-row="reference-filter" value={query} onChange={e => search(e.target.value)} />}
      {!data && <LoadState state={error ? 'error' : 'loading'} retry={reload} />}
      {data?.length === 0 && (account.permissions.includes('vault.manage') ?
        <NextStep kind="required" message="在凭据管理中为具体目标和用途分配引用。"
          action={<PageLink to="vault" label="前往凭据管理" />} /> :
        <NextStep kind="readonly" message="请联系凭据管理员为你的账号分配目标和用途，再刷新引用。无需传递凭据原文。" />)}
      {!!data?.length && !visible.length &&
        <Alert type="info" showIcon title="没有匹配的引用" action={<Button onClick={() => search('')}>清空筛选</Button>} />}
      {visible.map(r => <div className={s.row} key={r.referenceId} data-list-row={r.referenceId}
        role="group" aria-label={r.target + ' · v' + r.version}>
        <div className={s.grow}>
          <strong>{kinds[r.kind]} · {r.target}</strong>
          <div className={s.muted}>{purposes[r.purpose]} · v{r.version}</div>
          <div className={s.identifier}>
            <code className={s.code}>{r.referenceId}</code>
            <CopyValue compact label="复制引用编号" value={r.referenceId} />
          </div>
        </div>
        <Status tone={r.state === 'active' ? 'success' : 'neutral'}>{states[r.state]}</Status>
        <Button disabled={busy || r.state !== 'active'} onClick={() => void probe(r)}>检查引用</Button>
      </div>)}
    </Panel>
  </div>
}
