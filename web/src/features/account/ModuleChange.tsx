import { useEffect, useRef, useState } from 'react'
import { Alert, App } from 'antd'
import { features } from '@features'
import { type Client, reason } from '../../api/client'
import type { ModuleImpact, ModuleStatus } from '../../api/generated'
import { Details, Review } from '../../patterns/Review'
import { moduleName } from './moduleGuide'
import s from '../../patterns/Fields.module.css'

export const states: Record<string, string> = { enabled: '已启用', disabled: '已停用', draining: '排空中' }

function blocker(plan: ModuleImpact, id: string) {
  if (id === 'state') return '本模块为必装模块、正在排空或状态已变更，请刷新后核对。'
  if (id === 'pending_work') return '仍有等待处理的工作，请先核对队列和回执。'
  return plan.enable ? '请先启用依赖模块「' + moduleName(id) + '」。' :
    '「' + moduleName(id) + '」仍依赖本模块，请先核对其使用情况。'
}

type Preview = { plan: ModuleImpact; modules: ModuleStatus[] }

export function useModuleChange(client: Client, list: ModuleStatus[] | undefined, refreshAccess: () => void, unavailable: boolean) {
  const { message } = App.useApp()
  const [reviewed, setReviewed] = useState<Preview>()
  const plan = reviewed?.plan
  const impact = plan && features.find(v => v.stopImpact?.module === plan.id)?.stopImpact
  const [busy, setBusy] = useState(false)
  const [expired, expire] = useState(false)
  const reading = useRef<AbortController | undefined>(undefined)
  const applying = useRef(false)

  // A delayed SSE echo may cause a second inventory read. Suspend confirmation
  // until that read finishes, then check every provider revision again.
  const changed = reviewed && list && (reviewed.modules.length !== list.length ||
    reviewed.modules.some(old => !list.some(m => m.id === old.id && m.revision === old.revision && m.state === old.state)))
  useEffect(() => () => reading.current?.abort(), [client])
  useEffect(() => {
    if (!unavailable) return
    reading.current?.abort()
    setReviewed(undefined)
    if (!applying.current) setBusy(false)
  }, [unavailable])
  useEffect(() => {
    if (!plan?.expiresAt) return
    const timer = window.setTimeout(() => expire(true), Math.max(0, plan.expiresAt - Date.now()))
    return () => window.clearTimeout(timer)
  }, [plan])

  function cancel() {
    if (applying.current) return
    reading.current?.abort()
    setBusy(false)
    setReviewed(undefined)
  }
  async function preview(m: ModuleStatus) {
    if (busy || plan || unavailable || !list?.includes(m)) return
    const request = new AbortController()
    reading.current?.abort()
    reading.current = request
    setBusy(true)
    try {
      const result = await client.call('previewModule', { enable: m.state === 'disabled' }, m.id, request.signal)
      if (request.signal.aborted || client.signal.aborted) return
      expire(!!result.expiresAt && result.expiresAt <= Date.now())
      setReviewed({ plan: result, modules: list })
    } catch (err) {
      if (!client.signal.aborted && !request.signal.aborted) void message.error(reason(err))
    } finally {
      if (!request.signal.aborted) setBusy(false)
    }
  }

  async function apply() {
    if (!plan?.token || busy || applying.current || plan.blockedBy.length || !list || unavailable || changed) return
    if (!plan.expiresAt || plan.expiresAt <= Date.now()) { expire(true); return }
    applying.current = true
    setBusy(true)
    try {
      const result = await client.call('applyModule', { token: plan.token })
      if (!client.signal.aborted) void message.success(moduleName(plan.id) + ' · ' + states[result.state] + ' · 影响所有空间')
    } catch (err) {
      if (!client.signal.aborted) void message.error(reason(err))
    } finally {
      applying.current = false
      setReviewed(undefined)
      setBusy(false)
      if (!client.signal.aborted) refreshAccess()
    }
  }

  const review = <Review open={!!plan && !unavailable} title="变更影响预览" action={plan?.enable ? '确认启用' : '确认停用'}
    danger={plan && !plan.enable ? '停用影响所有空间。拒绝新任务，等待在途操作完成，保留已有数据。' : undefined}
    confirm={apply} disabled={!list || !!changed || busy || expired || !plan?.token || !plan.expiresAt || !!plan.blockedBy.length} close={cancel}>
    {plan && <>
      {plan.enable && <Alert type="info" showIcon title="启用影响所有空间。已有授权可能恢复可用，使用入口仍需相应权限。" />}
      <Details values={[['模块', moduleName(plan.id)], ['当前状态', states[plan.state]], ['修订', String(plan.revision)],
        ['端口', plan.ports.join('、') || '无'], ['配置', plan.settings.join('、') || '无'],
        ['依赖', plan.requires.map(moduleName).join('、') || '无'],
        ['所有空间在途', String(plan.outstanding)], ['所有空间等待处理', String(plan.waiting)]]} />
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
          description={plan.blockedBy.map(id => blocker(plan, id)).join('')} />
        : !list ? <span role="status">正在重新核对模块状态…</span>
        : changed ? <Alert type="warning" showIcon title="模块状态或依赖已变更，请取消后重新预检。" />
        : expired ? <Alert type="warning" showIcon title="预览已过期，请取消后重新预检。" /> :
          <span className={s.muted}>预览有效期 60 秒，变更前将复核当前影响。</span>}
    </>}
  </Review>
  return { preview, busy, cancel, review }
}
