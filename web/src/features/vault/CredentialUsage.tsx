import { useState } from 'react'
import { Alert, Button, Pagination } from 'antd'
import type { Client } from '../../api/client'
import type { Credential, VaultConsumer, VaultConsumerResult, VaultUsage } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { LoadState, Panel, Status } from '../../ui'
import s from '../../patterns/Fields.module.css'

const kinds: Record<string, string> = {
  ssh: 'SSH 接入', repository: '项目仓库', ops_plan: '群控方案', ops_run: '群控任务', lock: '仓库锁定',
}
const states: Record<string, string> = {
  trusted: '已信任主机', pending: '待信任', unverified: '未核验', changed: '主机身份已变更', stale: '接入已过期',
  configured: '已配置', locked: '已锁定', scheduled: '定时执行', saved: '已保存',
  running: '执行中', queued: '等待执行', succeeded: '已完成', failed: '失败', paused: '暂停', review: '待核对',
  stopped: '已停止', cancelled: '已取消', partial: '部分完成', completed: '已完成', success: '成功', blocked: '已阻止',
}
const checks: Record<string, string> = {
  connected: '连接成功', changed: '主机身份已变更', authentication_failed: '认证失败',
  unreachable: '无法连接', failed: '验证失败，请到使用位置核对配置和授权',
}
const keyOf = (v: VaultConsumer) => JSON.stringify([v.kind, v.id, v.revision, v.nodeRevision, v.version, v.alias, v.recordId])
const label = (v: VaultConsumer) => v.name + (v.alias ? ' · ' + v.alias : '')

function LocationLink({ row }: { row: VaultConsumer }) {
  const { links } = useNavigation()
  if (row.kind === 'ssh') return links.some(v => v.id === 'servers')
    ? <PageLink to="servers" params={{ server: row.id, tab: 'ssh' }} label="查看接入" newTab /> : null
  if (row.kind === 'ops_plan' || row.kind === 'ops_run') return links.some(v => v.id === 'ops')
    ? <PageLink to="ops" params={row.kind === 'ops_plan' ? { plan: row.id } : { run: row.id }}
      label={row.kind === 'ops_plan' ? '查看方案' : '查看任务'} newTab /> : null
  return links.some(v => v.id === 'projects')
    ? <PageLink to="projects" params={{ project: row.id, tab: 'delivery', panel: 'repos' }} label="查看仓库" newTab /> : null
}

export default function CredentialUsage({ client, item, compact = false }: {
  client: Client; item: Credential; compact?: boolean
}) {
  const credential = { id: item.id, revision: item.revision }
  const query = useQuery(client, 'vaultUsage', credential)
  const [history, showHistory] = useState(false)
  const [page, selectPage] = useState(1)
  const [pending, busy] = useState('')
  const [checksAt, setChecks] = useState<{ source: VaultUsage; results: Record<string, VaultConsumerResult> }>()
  const [problem, fail] = useState('')
  const data = query.data
  const rows = (history ? data?.history : data?.current) ?? []
  const size = 6
  const current = Math.min(page, Math.max(1, Math.ceil(rows.length / size)))
  function reload() {
    setChecks(undefined); fail(''); query.reload()
  }
  async function verify(row: VaultConsumer) {
    if (pending || !row.canVerify || !data) return
    const { kind, id, revision, nodeRevision, alias } = row
    const key = keyOf(row)
    busy(key); fail('')
    try {
      const result = await client.call('vaultVerifyConsumer', { credential, location: { kind, id, revision, nodeRevision, alias } })
      if (!client.signal.aborted) setChecks(all => ({
        source: data, results: { ...(all?.source === data ? all.results : {}), [key]: result },
      }))
    } catch {
      if (!client.signal.aborted) {
        reload()
        fail('验证未完成。请重新核对当前凭据、位置和授权。')
      }
    } finally { busy('') }
  }
  const scope = data?.sources.map(source => ({
    ssh: 'SSH 接入', ops: '本人的群控方案和最近 100 次任务', delivery: '项目仓库和本人最近 100 次锁定',
  } as Record<string, string>)[source]).filter(Boolean).join('、')
  const prompt = query.error ? <Alert type="warning" title="未能加载使用位置，请刷新后重试。" />
    : !data ? <LoadState state="loading" /> : null
  if (compact) {
    const active = data?.current.filter(row => row.version === item.version) ?? []
    return prompt ?? <div className={s.note}>
      {active.length ? <details open>
        <summary>可见的当前版本绑定（{active.length}）</summary>
        {active.map(row => <div key={keyOf(row)}>{kinds[row.kind]} · {label(row)}</div>)}
      </details> : '没有查到当前版本的可见绑定。'}
      <div>仅供核对，未覆盖的使用方仍可能受影响。</div>
    </div>
  }
  return <Panel title="使用位置" extra={<Button disabled={!!pending} onClick={reload}>刷新位置</Button>}>
    {problem && <Alert type="warning" title={problem} />}
    {prompt}
    {data && <div className={s.stack}>
      <div className={s.actions}>
        <Button type={history ? 'default' : 'primary'} onClick={() => { showHistory(false); selectPage(1) }}>当前绑定（{data.current.length}）</Button>
        <Button type={history ? 'primary' : 'default'} onClick={() => { showHistory(true); selectPage(1) }}>本人历史（{data.history.length}）</Button>
      </div>
      <div className={s.muted}>{scope ? '查询范围限于获权的' + scope + '。' : '当前模块暂无可查记录。'}
        {history ? '任务和锁定记录只说明当时选用的版本，不能证明登录成功。' : '未列出的使用方仍可能受轮换影响。'}</div>
      {!rows.length && <div>{history ? '没有可见的本人历史。' : '没有可见的当前绑定。'}</div>}
      {rows.slice((current - 1) * size, current * size).map(row => {
        const key = keyOf(row)
        const result = row.canVerify && checksAt?.source === data ? checksAt.results[key] : undefined
        return <div className={s.row} key={key}>
          <div className={s.grow}>
            <strong>{label(row)}</strong>
            <div>{kinds[row.kind]} · {states[row.state] ?? '已记录'}{row.at ? ' · ' + new Date(row.at).toLocaleString() : ''}</div>
            {row.recordId && <div className={s.code}>锁定编号　{row.recordId}</div>}
            {result && <div role="status" className={result.status === 'connected' ? s.muted : s.problem}>
              {checks[result.status]} · {new Date(result.checkedAt).toLocaleString()}
            </div>}
          </div>
          <Status tone={row.version === item.version ? 'neutral' : 'warning'}>v{row.version}{row.version !== item.version && ' · 旧版本'}</Status>
          <LocationLink row={row} />
          {row.canVerify && <Button disabled={!!pending} loading={pending === key} onClick={() => void verify(row)}>验证连接</Button>}
        </div>
      })}
      {rows.length > size && <Pagination current={current} pageSize={size} total={rows.length} showSizeChanger={false} onChange={selectPage} />}
    </div>}
  </Panel>
}
