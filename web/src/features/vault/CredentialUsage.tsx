import { useState } from 'react'
import { Alert, Button, Input, Pagination } from 'antd'
import { Failure, type Client } from '../../api/client'
import type { Credential, VaultConsumer, VaultConsumerResult, VaultUsage } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { PageLink } from '../../patterns/Navigation'
import { LoadState, Panel, Status } from '../../ui'
import s from '../../patterns/Fields.module.css'

const kinds: Record<string, string> = {
  ssh: 'SSH 接入', repository: '项目仓库', ops_plan: '群控方案', ops_run: '群控任务', lock: '仓库锁定',
  profile: '构建配置', target: '部署目标', hook: 'Webhook 签名', registry: '项目镜像仓库', host_registry: '单机镜像仓库',
  backup_source: '备份源 SSH', backup_storage: '备份存储 SSH', backup_verify: '恢复验证 SSH',
  backup_database: '备份源数据库', verify_database: '恢复验证数据库',
}
const states: Record<string, string> = {
  trusted: '已信任主机', pending: '待信任', unverified: '未核验', changed: '主机身份已变更', stale: '配置已过期',
  enabled: '已启用', disabled: '已停用', frozen: '版本已固定',
  configured: '已配置', locked: '已锁定', scheduled: '定时执行', saved: '已保存',
  running: '执行中', queued: '等待执行', succeeded: '已完成', failed: '失败', paused: '暂停', review: '待核对',
  stopped: '已停止', cancelled: '已取消', partial: '部分完成', completed: '已完成', success: '成功', blocked: '已阻止',
}
const checks: Record<string, string> = {
  connected: '连接成功', changed: '主机身份已变更', authentication_failed: '认证失败',
  unreachable: '无法连接', failed: '验证失败，请到使用位置核对配置和授权',
}
const keyOf = (v: VaultConsumer) => JSON.stringify([v.kind, v.id, v.revision, v.nodeRevision, v.version, v.alias, v.recordId])
const label = (v: VaultConsumer) => v.name + (v.alias && v.kind !== 'host_registry' ? ' · ' + v.alias : '')

function LocationLink({ row }: { row: VaultConsumer }) {
  const project = row.id
  const alias = row.alias ?? ''
  const open = (panel: string, text: string, extra: Record<string, string> = {}) =>
    <PageLink to="projects" params={{ project, tab: 'delivery', panel, ...extra }} label={text} newTab />
  switch (row.kind) {
    case 'ssh': return <PageLink to="servers" params={{ server: row.id, tab: 'ssh' }} label="查看接入" newTab />
    case 'ops_plan': return <PageLink to="ops" params={{ plan: row.id }} label="查看方案" newTab />
    case 'ops_run': return <PageLink to="ops" params={{ run: row.id }} label="查看任务" newTab />
    case 'registry': return <PageLink to="images" params={{ project, view: 'project-settings' }} label="查看镜像仓库" newTab />
    case 'host_registry': return <PageLink to="images" params={{ project, target: alias, view: 'settings' }} label="查看镜像仓库" newTab />
    case 'repository': return open('repos', '查看仓库', { repository: alias })
    case 'lock': return open('repos', '查看仓库')
    case 'hook': return open('hooks', '查看触发配置')
    case 'target': return open('services', '查看服务', { focusService: alias })
    case 'profile': return <PageLink to="projects" params={{ project }} label="查看项目" newTab />
    case 'backup_source': case 'backup_storage': case 'backup_verify': case 'backup_database': case 'verify_database':
      return open('protection', '查看数据保护', { service: alias })
    default: return null
  }
}

export default function CredentialUsage({ client, item, compact = false, reloadCredential }: {
  client: Client; item: Credential; compact?: boolean; reloadCredential?: () => void
}) {
  const credential = { id: item.id, revision: item.revision }
  const query = useQuery(client, 'vaultUsage', credential)
  const [history, showHistory] = useState(false)
  const [filter, search] = useState('')
  const [page, selectPage] = useState(1)
  const [pending, busy] = useState('')
  const [checksAt, setChecks] = useState<{ source: VaultUsage; results: Record<string, VaultConsumerResult> }>()
  const [problem, fail] = useState('')
  const data = query.data
  const items = (history ? data?.history : data?.current) ?? []
  const rows = filter.trim() ? items.filter(row => [label(row), kinds[row.kind], row.recordId, 'v' + row.version]
    .join(' ').toLowerCase().includes(filter.trim().toLowerCase())) : items
  const size = 6
  const current = Math.min(page, Math.max(1, Math.ceil(rows.length / size)))
  function reload() {
    setChecks(undefined); fail(''); search(''); query.reload()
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
    } catch (err) {
      if (!client.signal.aborted) {
        reload()
        fail(err instanceof Failure && err.status === 403
          ? '当前位置或授权已变化。请核对凭据使用权限和目标授权，恢复后刷新位置。'
          : '验证未完成。请重新核对当前凭据、位置和授权。')
      }
    } finally { busy('') }
  }
  const scope = data?.sources.map(source => ({
    ssh: 'SSH 接入', ops: '本人的群控方案和最近 100 次任务', delivery: '项目仓库和本人最近 100 次锁定',
    containers: '镜像仓库配置', protection: '数据保护', machines: '部署目标和构建配置', hooks: 'Webhook 签名',
  } as Record<string, string>)[source]).filter(Boolean).join('、')
  // A second usage read with the old revision cannot recover from a rotation.
  // In a confirmation dialog leave the original decision untouched.
  const recover = query.conflict || query.denied
  const warning = query.conflict ? '凭据修订已变化，请重新加载凭据和使用位置。'
    : query.denied ? '当前无权查看使用位置，请核对凭据管理权限，恢复后重新加载凭据。'
    : '未能加载使用位置，请刷新后重试。'
  const prompt = query.error ? <Alert type="warning" title={warning}
    description={compact && recover ? '请先取消本次操作，再刷新凭据详情。' : undefined} />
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
  return <Panel title="使用位置" extra={recover
    ? <Button disabled={!!pending || !reloadCredential} onClick={reloadCredential}>重新加载凭据</Button>
    : <Button disabled={!!pending} onClick={reload}>刷新位置</Button>}>
    {problem && !recover && <Alert type="warning" title={problem} />}
    {prompt}
    {data && <div className={s.stack}>
      <div className={s.actions}>
        <Button type={history ? 'default' : 'primary'} onClick={() => { showHistory(false); selectPage(1); search('') }}>当前绑定（{data.current.length}）</Button>
        {data.sources.some(v => v === 'ops' || v === 'delivery') && <Button type={history ? 'primary' : 'default'}
          onClick={() => { showHistory(true); selectPage(1); search('') }}>本人历史（{data.history.length}）</Button>}
      </div>
      <div className={s.muted}>{scope ? '查询范围限于获权的' + scope + '。' : '当前模块暂无可查记录。'}
        {history ? '任务和锁定记录只说明当时选用的版本，不能证明登录成功。' : '未列出的使用方仍可能受轮换影响。'}</div>
      {items.length > size && <Input allowClear aria-label="查找使用位置" placeholder="按名称、类型、编号或版本筛选" value={filter}
        onChange={e => { search(e.target.value); selectPage(1) }} />}
      {!rows.length && <div>{filter.trim() ? '没有符合筛选条件的记录。' : history ? '没有可见的本人历史。' : '没有可见的当前绑定。'}</div>}
      {rows.slice((current - 1) * size, current * size).map(row => {
        const key = keyOf(row)
        const result = row.canVerify && checksAt?.source === data ? checksAt.results[key] : undefined
        return <div className={s.row} key={key}>
          <div className={s.grow}>
            <strong>{label(row)}</strong>
            <div>{kinds[row.kind]} · {states[row.state] ?? '已记录'}{row.at ? ' · ' + new Date(row.at).toLocaleString() : ''}</div>
            {row.recordId && <div className={s.code}>{row.kind === 'lock' ? '锁定' : kinds[row.kind]}编号　{row.recordId}</div>}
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
