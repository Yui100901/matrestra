import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { ModuleStatus } from '../../api/generated'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import type { Context } from './Workspace'
import { hostSetting, requestedCheck } from './hostSettings'
import { describe, knownModules, searchModules, moduleName, relatedMenus } from './moduleGuide'
import { checksByModule } from './readiness'
import ModuleDetails from './ModuleDetails'
import { states, useModuleChange } from './ModuleChange'
import { useModuleChecks } from './useModuleChecks'
import s from '../../patterns/Fields.module.css'
import styles from './Modules.module.css'

const InstanceBackups = lazy(() => import('./InstanceBackups'))

function pendingSettings(item: ModuleStatus) {
  return item.state === 'enabled' ? item.checks?.filter(check =>
    !check.ready && hostSetting(item.id, check)?.optional === false).length ?? 0 : 0
}

function clearAddress(params: URLSearchParams) {
  for (const key of [...params.keys()]) params.delete(key)
}

function detailTarget(params: URLSearchParams) {
  const id = params.get('module')
  return params.size === 2 && params.get('view') === 'detail' && id && /^[a-z][a-z0-9_]*$/.test(id) ? id : ''
}

export default function Modules({ client, account, accessCheck, refreshAccess, interrupted }: Context) {
  const { list, failed, denied, checks, leaveCheck } = useModuleChecks(client, accessCheck)
  const change = useModuleChange(client, list, refreshAccess, !!interrupted || !!failed || !!checks.stale)
  const { memory, params, navigate, replaceQuery, hasReturn } = useNavigation()
  const detail = detailTarget(params)
  const [request, address] = useState(() => detail ? undefined : params.has('view') ? null : requestedCheck(params))
  const saved = request === undefined ? memory.filters : undefined
  const [query, search] = useState(request?.module ?? saved?.keyword ?? '')
  const [state, filter] = useState(saved?.filter ?? '')
  const [backups, showBackups] = useState(false)
  const [backupBusy, setBackupBusy] = useState(false)
  const canBackUp = account.member.installationRoot && account.permissions.includes('platform.modules')
  const linked = request && list?.some(m => m.id === request.module &&
    m.checks?.some(c => c.code === request.check && hostSetting(m.id, c))) ? request : undefined
  const selected = linked?.module ?? detail
  const pending = new Map(list?.map(m => [m.id, pendingSettings(m)]))
  const attention = list?.filter(m => pending.get(m.id)) ?? []
  const visible = searchModules(state === 'settings' ? attention : list?.filter(m => !state || state === m.state) ?? [], query)
  const missing = (state === 'absent' || !state && query.trim()) && list ?
    searchModules(knownModules.filter(id => !list.some(m => m.id === id)).map(id => ({ id })), query) : []

  // A linked check has a more precise focus target than the enclosing row.
  useListPosition(memory, !!list, request ? undefined : { keyword: query, filter: state })
  const target = useRef<HTMLDivElement>(null)
  const unavailable = useRef<HTMLDivElement>(null)
  const jump = useRef(memory.y == null ? detail : '')
  const refreshButton = useRef<HTMLButtonElement>(null)
  const focus = useRef<string | undefined>('row')
  useEffect(() => {
    if (request === null) replaceQuery(clearAddress)
  }, [request, replaceQuery])
  useEffect(() => {
    // Session readiness can replace the list after its first render. Restore
    // only the check or control the user left focused, never a new selection.
    function remember(event: FocusEvent) {
      const el = event.target
      if (!(el instanceof HTMLElement)) return
      jump.current = ''
      const current = el.closest('[role="group"][aria-current="true"]')
      if (el === refreshButton.current) focus.current = 'refresh'
      else if (current && target.current?.contains(current)) focus.current = el === current ? 'row' : el.dataset.action
      else focus.current = undefined
    }
    document.addEventListener('focusin', remember)
    return () => document.removeEventListener('focusin', remember)
  }, [])
  useEffect(() => {
    if ((linked || unavailable.current) && focus.current === 'refresh') {
      refreshButton.current?.focus({ preventScroll: true })
    } else if (unavailable.current && focus.current) {
      unavailable.current.focus()
    } else if (linked && focus.current) {
      const row = target.current?.querySelector<HTMLElement>('[role="group"][aria-current="true"]')
      const control = Array.from(row?.querySelectorAll<HTMLElement>('[data-action]') ?? [])
        .find(el => el.dataset.action === focus.current)
      const el = control ?? row
      if (!row || !el) return
      // The list and its page header can settle in different frames when
      // navigating from a project. Keep the requested action in view, but
      // never steal focus or scroll back if the operator already moved on.
      const action = control ?? row.querySelector<HTMLElement>('[data-action="recheck"]') ?? row
      action.scrollIntoView({ block: 'center', behavior: 'instant' })
      el.focus({ preventScroll: true })
      const frame = requestAnimationFrame(() => {
        if (!action.isConnected || document.activeElement !== el) return
        const bounds = action.getBoundingClientRect()
        if (bounds.top < 0 || bounds.bottom > window.innerHeight)
          action.scrollIntoView({ block: 'center', behavior: 'instant' })
      })
      return () => cancelAnimationFrame(frame)
    }
    if (selected && jump.current === selected && target.current) {
      jump.current = ''
      target.current.focus()
    }
  }, [selected, linked, !!list])

  function choose(id: string) {
    leaveCheck()
    change.cancel()
    address(undefined)
    replaceQuery(p => {
      clearAddress(p)
      if (id) { p.set('module', id); p.set('view', 'detail') }
    })
  }
  function locate(id: string) {
    // Keep the old visit (including a business check and its return chain).
    navigate('/console/modules?' + new URLSearchParams({ module: id, view: 'detail' }))
  }
  function action(m: ModuleStatus) {
    if (['platform', 'iam'].includes(m.id)) return null
    if (m.state !== 'enabled' && m.state !== 'disabled') return null
    return <Button disabled={change.busy || !!checks.pending || !!checks.stale} danger={m.state === 'enabled'} onClick={() => change.preview(m)}>
      {m.state === 'enabled' ? '预检停用' : '预检启用'}
    </Button>
  }
  return <div className={s.stack}>
    <PageHeader title="模块管理" description="在自检详情中启停模块，变更影响所有空间。停用保留数据。"
      actions={<div className={s.actions}>
        {canBackUp && <Button aria-expanded={backups} disabled={backupBusy} onClick={() => showBackups(!backups)}>
          {backups ? '收起实例备份' : '实例备份'}
        </Button>}
        <Button disabled={!list} onClick={() => locate('platform')}>宿主配置自检</Button>
        <Button ref={refreshButton} onClick={refreshAccess}>刷新</Button>
      </div>} />
    {backups && canBackUp && <Suspense fallback={<LoadState state="loading" />}>
      <InstanceBackups client={client} accessCheck={accessCheck} interrupted={!!interrupted} setBusy={setBackupBusy} />
    </Suspense>}
    {request === null && <Alert type="warning" showIcon title="自检链接不明确，请重新选择模块。" />}
    {request && list && !linked && <div ref={unavailable} tabIndex={-1} className={s.stack}>
      <Alert type="warning" showIcon title="当前安装包未提供该自检项，请联系部署管理员核对。" />
      {hasReturn && <div><Button onClick={() => history.back()}>返回来源页</Button></div>}
    </div>}
    {detail && list && !visible.some(v => v.item.id === detail) && <Alert type="warning" showIcon
      title="指定模块当前不可见，请重新选择模块。" action={<Button onClick={() => choose('')}>返回列表</Button>} />}
    {checks.stale && <Alert type="warning" showIcon title="读取失败。当前列表为旧结果，请刷新或在原检查项重试。" />}
    <Panel title={state === 'absent' ? '未安装模块' : '已安装模块'} extra={list && <span className={s.muted}>
      已安装 {list.length} 个 · 已启用 {list.filter(m => m.state === 'enabled').length} 个
    </span>}>
      <div className={styles.filters}>
        <Input className={styles.keyword} aria-label="查找模块" allowClear placeholder="菜单名、标识或用途，如群控" value={query}
          onChange={e => { search(e.target.value); choose('') }} />
        <div className={styles.condition}>
          <Select aria-label="筛选模块状态" value={state} onChange={v => { filter(v); choose('') }}
            options={[{ value: '', label: '所有已安装状态' }, ...Object.entries(states).map(([value, label]) => ({ value, label })),
              { value: 'settings', label: '配置待查 · ' + attention.length }, { value: 'absent', label: '未安装' }]} />
        </div>
        {(query || state) && <Button type="link" onClick={() => { search(''); filter(''); choose('') }}>清空筛选</Button>}
      </div>
      {denied ? <Alert type="warning" showIcon title="当前无权查看模块，请刷新后核对权限。" /> :
        failed ? <LoadState state="error" retry={refreshAccess} /> : !list ? <LoadState state="loading" /> :
        visible.map(({ item: m, reason, rank }) => <div key={m.id} data-list-row={m.id} className={styles.entry} aria-label={m.id} role="group"
          tabIndex={-1} ref={selected === m.id ? target : undefined}>
          <div className={s.grow}>
            <strong>{describe(m.id).title}</strong> <span className={s.code}>{m.id}</span>
            <div className={selected === m.id || reason ? s.muted : styles.purpose}>{describe(m.id).purpose}</div>
            {reason && <div className={s.muted}>{reason}</div>}
            {reason && rank < 3 && relatedMenus(m.id).length > 0 &&
              <div className={s.muted}>相关菜单 · {relatedMenus(m.id).map(page => page.label).join('、')}</div>}
          </div>
          <div className={styles.state}>
            <Status tone={m.state === 'enabled' ? 'success' : m.state === 'draining' ? 'warning' : 'neutral'}>
              {states[m.state]}
            </Status>
            {['platform', 'iam'].includes(m.id) && <span className={s.muted}>必装</span>}
            {!!pending.get(m.id) && <span className={styles.attention}>配置待查 {pending.get(m.id)}</span>}
          </div>
          <Button type="text" aria-expanded={selected === m.id} onClick={() => choose(selected === m.id ? '' : m.id)}>
            {selected === m.id ? '收起自检' : '查看自检'}
          </Button>
          {selected === m.id && <div className={styles.expanded}>
            {m.id === 'events' && m.state === 'enabled' && account.scoped.includes('events.read') &&
              (account.scoped.includes('events.manage') && account.scoped.includes('telemetry.read') ||
                account.scoped.includes('events.subscribe') && (account.scoped.includes('telemetry.read') || account.scoped.includes('telemetry.events'))) &&
              <PageLink to="telemetry" label="核对待恢复配置" params={{ recover: '1' }} />}
            <ModuleDetails client={client} account={account} item={m} list={list} locate={locate}
              target={linked} read={checks} change={action(m)} />
          </div>}
        </div>)}
      {list && !visible.length && !missing.length && <div className={s.note}>没有匹配的模块，请尝试其他关键词或清空筛选。</div>}
      {missing.length > 0 && <div className={s.note}>以下模块未安装。需要更换包含相应模块的安装包并重启。
        {missing.map(({ item: { id }, reason }) => <div key={id} className={s.row}>
          <div className={s.grow}><strong>{moduleName(id)}</strong><div>{describe(id).purpose}</div>
            {reason && <div className={s.muted}>{reason}</div>}
            {checksByModule.get(id)?.map(v => <div key={v.name} className={s.code}>{v.name} · {[...v.points, ...v.objects].join('、')}</div>)}
          </div>
          <Status>未安装</Status>
        </div>)}
      </div>}
    </Panel>
    {change.review}
  </div>
}
