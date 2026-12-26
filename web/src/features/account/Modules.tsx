import { useCallback, useEffect, useRef, useState } from 'react'
import { Alert, App, Button, Input, Select } from 'antd'
import { reason } from '../../api/client'
import type { ModuleImpact, ModuleStatus } from '../../api/generated'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { Details, Review } from '../../patterns/Review'
import { useNavigation } from '../../patterns/Navigation'
import { useListPosition } from '../../patterns/visits'
import type { Context } from './Workspace'
import { describe, knownModules, searchModules, moduleName, relatedMenus } from './moduleGuide'
import { checksByModule } from './readiness'
import ModuleDetails from './ModuleDetails'
import s from '../../patterns/Fields.module.css'

const states: Record<string, string> = { enabled: '已启用', disabled: '已停用', draining: '排空中' }
export default function Modules({ client, account }: Context) {
  const [list, setList] = useState<ModuleStatus[]>()
  const [failed, setFailed] = useState(false)
  const [plan, setPlan] = useState<ModuleImpact>()
  const [busy, setBusy] = useState(false)
  const { memory } = useNavigation()
  const [query, search] = useState(memory.filters?.keyword ?? '')
  const [state, filter] = useState(memory.filters?.filter ?? '')
  const [selected, select] = useState(memory.filters?.kind ?? '')
  useListPosition(memory, !!list, { keyword: query, filter: state, kind: selected })
  const target = useRef<HTMLDivElement>(null)
  const jump = useRef('')
  useEffect(() => {
    if (selected && jump.current === selected) target.current?.focus()
    jump.current = ''
  }, [selected])
  const version = useRef(0)
  const { message } = App.useApp()
  const load = useCallback(async () => {
    const request = ++version.current
    setFailed(false)
    setList(undefined)
    try {
      const data = await client.call('modules', undefined)
      if (request === version.current && !client.signal.aborted) setList(data)
    } catch { if (request === version.current && !client.signal.aborted) setFailed(true) }
  }, [client])
  useEffect(() => { void load() }, [load])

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
      if (!client.signal.aborted) void load()
    }
  }

  const visible = searchModules(list?.filter(m => !state || state === m.state) ?? [], query)
  const missing = (state === 'absent' || !state && query.trim()) && list ?
    searchModules(knownModules.filter(id => !list.some(m => m.id === id)).map(id => ({ id })), query) : []
  function locate(id: string) {
    jump.current = id
    search(id)
    filter('')
    select(id)
  }
  return <div className={s.stack}>
    <PageHeader title="模块管理" description="变更影响整个平台。停用保留原有数据，未安装的模块需换包重启。"
      actions={<div className={s.actions}>
        <Button disabled={!list} onClick={() => locate('platform')}>宿主配置自检</Button>
        <Button onClick={load}>刷新</Button>
      </div>} />
    <Panel title="查找模块">
      <div className={s.fields}>
        <Input aria-label="查找模块" allowClear placeholder="菜单名、标识或用途，如群控" value={query}
          onChange={e => { search(e.target.value); select('') }} />
        <Select aria-label="筛选模块状态" value={state} onChange={v => { filter(v); select('') }}
          options={[{ value: '', label: '所有已安装状态' }, ...Object.entries(states).map(([value, label]) => ({ value, label })),
            { value: 'absent', label: '未安装' }]} />
      </div>
      {list && <div className={s.actions}>
        <span className={s.muted}>已安装 {list.length} 个 · 已启用 {list.filter(m => m.state === 'enabled').length} 个</span>
        {(query || state) && <Button type="link" onClick={() => locate('')}>清空筛选</Button>}
      </div>}
    </Panel>
    <Panel title={state === 'absent' ? '未安装模块' : '已安装模块'}>
      {failed ? <LoadState state="error" retry={load} /> : !list ? <LoadState state="loading" /> :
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
            <Button aria-expanded={selected === m.id} onClick={() => select(selected === m.id ? '' : m.id)}>
              {selected === m.id ? '收起自检' : '查看自检'}
            </Button>
            {['platform', 'iam'].includes(m.id) ? <span className={s.muted}>必装</span> : m.state !== 'draining' &&
              <Button disabled={busy} danger={m.state === 'enabled'} onClick={() => preview(m)}>
                {m.state === 'enabled' ? '预检停用' : '预检启用'}
              </Button>}
          </div>
          {selected === m.id && <div style={{ flexBasis: '100%', minWidth: 0 }}>
            <ModuleDetails client={client} account={account} item={m} list={list} locate={locate} />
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
        {plan.blockedBy.length > 0
          ? <Alert type="warning" showIcon title={'阻塞项 · ' + plan.blockedBy.join('、')}
            description={plan.blockedBy.map(id => describe(id).title).join('、') + '。请先处理依赖并重新预检。'} />
          : <span className={s.muted}>预览有效期 60 秒，变更前将复核当前影响。</span>}
      </>}
    </Review>
  </div>
}
