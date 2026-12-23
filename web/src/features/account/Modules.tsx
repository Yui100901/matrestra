import { useCallback, useEffect, useState } from 'react'
import { Alert, App, Button } from 'antd'
import { reason } from '../../api/client'
import type { ModuleImpact, ModuleStatus } from '../../api/generated'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { Details, Review } from '../../patterns/Review'
import type { Context } from './Workspace'
import s from './account.module.css'

const labels: Record<string, string> = { iam: '身份与访问', platform: '平台内核' }
const states: Record<string, string> = { enabled: '已启用', disabled: '已停用', draining: '排空中' }
export default function Modules({ client }: Context) {
  const [list, setList] = useState<ModuleStatus[]>()
  const [failed, setFailed] = useState(false)
  const [plan, setPlan] = useState<ModuleImpact>()
  const [busy, setBusy] = useState(false)
  const { message } = App.useApp()
  const load = useCallback(async () => {
    setFailed(false)
    try { setList(await client.call('modules', undefined)) }
    catch { if (!client.signal.aborted) setFailed(true) }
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
      void message.success(plan.id + ' · ' + states[result.state])
    } catch (err) {
      if (!client.signal.aborted) void message.error(reason(err))
    } finally {
      setPlan(undefined)
      setBusy(false)
      if (!client.signal.aborted) void load()
    }
  }

  return <>
    <PageHeader title="模块管理" description="变更影响整个平台。停用保留原有数据，未安装的模块需换包重启。"
      actions={<Button onClick={load}>刷新</Button>} />
    <Panel title="已安装模块">
      {failed ? <LoadState state="error" retry={load} /> : !list ? <LoadState state="loading" /> :
        list.map(m => <div key={m.id} className={s.item} aria-label={m.id} role="group">
          <div>
            <strong>{labels[m.id] ?? m.id}</strong>
            <div className={s.muted}>修订 {m.revision} · 依赖 {m.requires.join('、') || '无'}</div>
          </div>
          <div className={s.info}>
            <Status tone={m.state === 'enabled' ? 'success' : m.state === 'draining' ? 'warning' : 'neutral'}>
              {states[m.state]}
            </Status>
            {labels[m.id] ? <span className={s.muted}>必装</span> : m.state !== 'draining' &&
              <Button disabled={busy} danger={m.state === 'enabled'} onClick={() => preview(m)}>
                {m.state === 'enabled' ? '预检停用' : '预检启用'}
              </Button>}
          </div>
        </div>)}
    </Panel>
    <Review open={Boolean(plan)} title="变更影响预览" action={plan?.enable ? '确认启用' : '确认停用'}
      danger={plan && !plan.enable ? '停用后拒绝新任务，等待在途操作完成' : undefined}
      confirm={apply} disabled={busy || !plan?.token} close={() => { if (!busy) setPlan(undefined) }}>
      {plan && <>
        <Details values={[['模块', plan.id], ['修订', String(plan.revision)], ['端口', plan.ports.join('、') || '无'],
          ['配置', plan.settings.join('、') || '无'], ['依赖', plan.requires.join('、') || '无'],
          ['在途', String(plan.outstanding)], ['等待处理', String(plan.waiting)]]} />
        {plan.blockedBy.length > 0
          ? <Alert type="warning" showIcon title={'阻塞项 · ' + plan.blockedBy.join('、')} />
          : <span className={s.muted}>预览有效期 60 秒，变更前将复核当前影响。</span>}
      </>}
    </Review>
  </>
}
