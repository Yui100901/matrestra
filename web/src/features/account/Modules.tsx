import { useEffect, useRef, useState } from 'react'
import { Alert, App, Button, Input, Select } from 'antd'
import { features } from '@features'
import { reason } from '../../api/client'
import type { ModuleImpact, ModuleStatus } from '../../api/generated'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { Details, Review } from '../../patterns/Review'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useRead } from '../../patterns/useRead'
import { useListPosition } from '../../patterns/visits'
import type { Context } from './Workspace'
import { requestedCheck } from './hostSettings'
import { describe, knownModules, searchModules, moduleName, relatedMenus } from './moduleGuide'
import { checksByModule } from './readiness'
import ModuleDetails from './ModuleDetails'
import s from '../../patterns/Fields.module.css'

const states: Record<string, string> = { enabled: '已启用', disabled: '已停用', draining: '排空中' }
function clearAddress(params: URLSearchParams) {
  for (const key of [...params.keys()]) params.delete(key)
}

export default function Modules({ client, account, accessCheck, refreshAccess }: Context) {
  const { data: list, error: failed } = useRead(client, 'modules', true, String(accessCheck))
  const [plan, setPlan] = useState<ModuleImpact>()
  const impact = plan && features.find(v => v.stopImpact?.module === plan.id)?.stopImpact
  const [busy, setBusy] = useState(false)
  const { memory, params, replaceQuery } = useNavigation()
  const [request, address] = useState(() => requestedCheck(params))
  const saved = request === undefined ? memory.filters : undefined
  const [query, search] = useState(request?.module ?? saved?.keyword ?? '')
  const [state, filter] = useState(saved?.filter ?? '')
  const [expanded, select] = useState(saved?.kind ?? '')
  const linked = request && list?.some(m => m.id === request.module && m.checks?.some(c => c.code === request.check)) ? request : undefined
  const selected = linked?.module ?? expanded
  // A deep link restores its check, not the surrounding module card. Restoring
  // both would send focus to the parent first and cancel the narrower target.
  useListPosition(memory, !!list, request ? undefined : { keyword: query, filter: state, kind: selected })
  const target = useRef<HTMLDivElement>(null)
  const jump = useRef('')
  const refreshButton = useRef<HTMLButtonElement>(null)
  const focus = useRef<'row' | 'return' | 'refresh' | undefined>('row')
  useEffect(() => {
    if (request === null) replaceQuery(clearAddress)
  }, [request, replaceQuery])
  useEffect(() => {
    if (!request) return
    // A delayed session check can replace the entire module list. Restore
    // only the linked control, never take focus back from a new selection.
    function remember(event: FocusEvent) {
      const el = event.target
      if (!(el instanceof HTMLElement)) return
      const current = el.closest('[role="group"][aria-current="true"]')
      if (el === refreshButton.current) focus.current = 'refresh'
      else if (current && target.current?.contains(current)) focus.current = el === current ? 'row' : 'return'
      else focus.current = undefined
    }
    document.addEventListener('focusin', remember)
    return () => document.removeEventListener('focusin', remember)
  }, [request])
  useEffect(() => {
    if (linked && focus.current === 'refresh') {
      // Manual access checks temporarily make the workspace inert.
      refreshButton.current?.focus({ preventScroll: true })
    } else if (linked && focus.current) {
      const row = target.current?.querySelector<HTMLElement>('[role="group"][aria-current="true"]')
      const el = focus.current === 'return' ? row?.querySelector('button') : row
      el?.focus({ preventScroll: true })
      row?.scrollIntoView({ block: 'center' })
    }
    if (selected && jump.current === selected) target.current?.focus()
    jump.current = ''
  }, [selected, linked])
  const { message } = App.useApp()

  async function preview(m: ModuleStatus) {
    setBusy(true)
    try { setPlan(await client.call('previewModule', { enable: m.state === 'disabled' }, m.id)) }
    catch (err) { if (!client.signal.aborted) void message.error(reason(err)) }
    finally { setBusy(false) }
  }
  async function apply() {
    if (!plan?.token || busy) return
    setBusy(true)
    try {
      const result = await client.call('applyModule', { token: plan.token })
      void message.success(describe(plan.id).title + ' · ' + states[result.state])
    } catch (err) {
      if (!client.signal.aborted) void message.error(reason(err))
    } finally {
      setPlan(undefined)
      setBusy(false)
      if (!client.signal.aborted) refreshAccess()
    }
  }

  const visible = searchModules(list?.filter(m => !state || state === m.state) ?? [], query)
  const missing = (state === 'absent' || !state && query.trim()) && list ?
    searchModules(knownModules.filter(id => !list.some(m => m.id === id)).map(id => ({ id })), query) : []
  function choose(id: string) {
    if (request !== undefined) {
      address(undefined)
      replaceQuery(clearAddress)
    }
    select(id)
  }
  function locate(id: string) {
    jump.current = id
    search(id)
    filter('')
    choose(id)
  }
  return <div className={s.stack}>
    <PageHeader title="模块管理" description="变更影响整个平台。停用保留原有数据，未安装的模块需换包重启。"
      actions={<div className={s.actions}>
        <Button disabled={!list} onClick={() => locate('platform')}>宿主配置自检</Button>
        <Button ref={refreshButton} onClick={refreshAccess}>刷新</Button>
      </div>} />
    {request === null && <Alert type="warning" showIcon title="自检链接不明确，请重新选择模块。" />}
    {request && list && !linked && <Alert type="warning" showIcon title="当前安装包未提供该自检项，请联系部署管理员核对。" />}
    <Panel title="查找模块">
      <div className={s.fields}>
        <Input aria-label="查找模块" allowClear placeholder="菜单名、标识或用途，如群控" value={query}
          onChange={e => { search(e.target.value); choose('') }} />
        <Select aria-label="筛选模块状态" value={state} onChange={v => { filter(v); choose('') }}
          options={[{ value: '', label: '所有已安装状态' }, ...Object.entries(states).map(([value, label]) => ({ value, label })),
            { value: 'absent', label: '未安装' }]} />
      </div>
      {list && <div className={s.actions}>
        <span className={s.muted}>已安装 {list.length} 个 · 已启用 {list.filter(m => m.state === 'enabled').length} 个</span>
        {(query || state) && <Button type="link" onClick={() => locate('')}>清空筛选</Button>}
      </div>}
    </Panel>
    <Panel title={state === 'absent' ? '未安装模块' : '已安装模块'}>
      {failed ? <LoadState state="error" retry={refreshAccess} /> : !list ? <LoadState state="loading" /> :
        visible.map(({ item: m, reason, rank }) => <div key={m.id} data-list-row={m.id} className={s.row} aria-label={m.id} role="group"
          tabIndex={-1} ref={selected === m.id ? target : undefined}>
          <div className={s.grow}>
            <strong>{describe(m.id).title}</strong> <span className={s.code}>{m.id}</span>
            <div>{describe(m.id).purpose}</div>
            {reason && <div className={s.muted}>{reason}</div>}
            {reason && rank < 3 && relatedMenus(m.id).length > 0 &&
              <div className={s.muted}>相关菜单 · {relatedMenus(m.id).map(page => page.label).join('、')}</div>}
            <div className={s.muted}>修订 {m.revision} · 依赖 {m.requires.map(id => describe(id).title).join('、') || '无'}</div>
          </div>
          <div className={s.actions}>
            <Status tone={m.state === 'enabled' ? 'success' : m.state === 'draining' ? 'warning' : 'neutral'}>
              {states[m.state]}
            </Status>
            {m.id === 'events' && m.state === 'enabled' && account.scoped.includes('events.read') &&
              (account.scoped.includes('events.manage') && account.scoped.includes('telemetry.read') ||
                account.scoped.includes('events.subscribe') && (account.scoped.includes('telemetry.read') || account.scoped.includes('telemetry.events'))) &&
              <PageLink to="telemetry" label="核对待恢复配置" params={{ recover: '1' }} />}
            <Button aria-expanded={selected === m.id} onClick={() => choose(selected === m.id ? '' : m.id)}>
              {selected === m.id ? '收起自检' : '查看自检'}
            </Button>
            {['platform', 'iam'].includes(m.id) ? <span className={s.muted}>必装</span> : m.state !== 'draining' &&
              <Button disabled={busy} danger={m.state === 'enabled'} onClick={() => preview(m)}>
                {m.state === 'enabled' ? '预检停用' : '预检启用'}
              </Button>}
          </div>
          {selected === m.id && <div style={{ flexBasis: '100%', minWidth: 0 }}>
            <ModuleDetails client={client} account={account} item={m} list={list} locate={locate} target={linked} />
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
    <Review open={Boolean(plan)} title="变更影响预览" action={plan?.enable ? '确认启用' : '确认停用'}
      danger={plan && !plan.enable ? '停用后拒绝新任务，等待在途操作完成' : undefined}
      confirm={apply} disabled={busy || !plan?.token} close={() => { if (!busy) setPlan(undefined) }}>
      {plan && <>
        <Details values={[['模块', moduleName(plan.id)], ['修订', String(plan.revision)], ['端口', plan.ports.join('、') || '无'],
          ['配置', plan.settings.join('、') || '无'], ['依赖', plan.requires.map(moduleName).join('、') || '无'],
          ['在途', String(plan.outstanding)], ['等待处理', String(plan.waiting)]]} />
        {plan.configurations?.length ? <Alert type="warning" showIcon title="将停用的配置 · 当前空间"
          description={<>
            {plan.configurations.map(item => <div key={item.code}>
              {impact?.labels[item.code] ?? item.code}
              {' · '}{item.count === undefined ? '无权查看总数' : item.count}
            </div>)}
            {impact && <div>{impact.note}</div>}
          </>} /> : null}
        {plan.blockedBy.length > 0
          ? <Alert type="warning" showIcon title={'阻塞项 · ' + plan.blockedBy.join('、')}
            description={plan.blockedBy.map(id => describe(id).title).join('、') + '。请先处理依赖并重新预检。'} />
          : <span className={s.muted}>预览有效期 60 秒，变更前将复核当前影响。</span>}
      </>}
    </Review>
  </div>
}
