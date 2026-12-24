import { useState } from 'react'
import { Alert, Button } from 'antd'
import type { VaultUse } from '../../api/generated'
import { reason } from '../../api/client'
import { useRead } from '../../patterns/useRead'
import NextStep from '../../patterns/NextStep'
import { PageLink } from '../../patterns/Navigation'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import { kinds, purposes, states } from './labels'
import s from '../../patterns/Fields.module.css'

export default function References({ client, account }: Context) {
  const { data, error, reload } = useRead(client, 'vaultReferences')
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
      {data ? !data.length ? (account.permissions.includes('vault.manage') ?
        <NextStep kind="required" message="在凭据管理中为具体目标和用途分配引用。"
          action={<PageLink to="vault" label="前往凭据管理" />} /> :
        <NextStep kind="readonly" message="请联系凭据管理员为你的账号分配目标和用途，再刷新引用。无需传递凭据原文。" />) : data.map(r => <div className={s.row} key={r.referenceId}>
        <div className={s.grow}>
          <strong>{kinds[r.kind]} · {r.target}</strong>
          <div className={s.muted}>{purposes[r.purpose]} · v{r.version}</div>
          <div className={s.code}>{r.referenceId}</div>
        </div>
        <Status tone={r.state === 'active' ? 'success' : 'neutral'}>{states[r.state]}</Status>
        <Button disabled={busy || r.state !== 'active'} onClick={() => void probe(r)}>检查引用</Button>
      </div>) : <LoadState state={error ? 'error' : 'loading'} retry={reload} />}
    </Panel>
  </div>
}
