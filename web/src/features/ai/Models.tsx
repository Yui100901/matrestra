import { useState } from 'react'
import { Alert, Button, InputNumber, Tag } from 'antd'
import type { AssistantOrder, AssistantOrderImpact } from '../../api/generated'
import { LoadState, Panel } from '../../ui'
import { parkedForm } from '../../patterns/parked'
import { useAction } from '../../patterns/useAction'
import type { useRead } from '../../patterns/useRead'
import { PageLink } from '../../patterns/Navigation'
import Sensitive from '../../patterns/Sensitive'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

const useModelDraft = parkedForm<AssistantOrder>(v => ({ ...v, ids: [...v.ids] }),
  '暂存只保留模型选择、顺序和预算，不改变本空间生效配置。',
  me => me.permissions.includes('ai.manage'))

export default function Models({ client, account, list, separate }: Context & { separate: boolean; list: ReturnType<typeof useRead<'assistantModels'>> }) {
  const [draft, edit] = useState<AssistantOrder>()
  const [review, confirm] = useState<{ order: AssistantOrder; impact: AssistantOrderImpact }>()
  const [notice, report] = useState('')
  const { busy, error, run, clear } = useAction()
  function close() { edit(undefined); clear() }
  const parked = useModelDraft({ client, account, draft, locked: busy || !!review, close,
    check: async (me, saved) => {
      if (!me.permissions.includes('ai.manage')) return
      const fresh = await client.call('assistantModels', undefined)
      if (fresh.catalog !== saved.catalog || fresh.order.revision !== saved.revision) {
        return { changes: ['模型清单或生效顺序已变化，请刷新后重新选择。'] }
      }
      return { resume: () => edit(saved) }
    },
  })
  const data = list.data
  const manage = account.permissions.includes('ai.manage')
  if (!data) return list.error
    ? <LoadState state="error" retry={() => void list.reload()} /> : <LoadState state="loading" />
  const { order, state, available, catalog } = data
  const ids = draft?.ids ?? (state === 'stale' ? [] : order.ids)
  const ranked = [...available].sort((a, b) => {
    const rank = (id: string) => ids.includes(id) ? ids.indexOf(id) : available.length
    return rank(a.id) - rank(b.id)
  })
  function route(next: string[]) {
    report('')
    const change = { ...order, catalog, ids: next }
    void run(async () => confirm({ order: change, impact: await client.call('assistantOrderPreview', change) }))
  }
  function move(id: string, step: number) {
    if (!draft) return
    const next = ids.filter(v => v !== id)
    next.splice(ids.indexOf(id) + step, 0, id)
    edit({ ...draft, ids: next })
  }
  const begin = () => {
    report('')
    clear()
    edit({ ...order, catalog, ids: ids.filter(id => available.some(m => m.id === id)) })
  }
  return <Panel title={manage ? '模型优先级' : '可用模型'} extra={manage && !draft && !parked.pending && (available.length > 0 || state === 'stale') &&
    <Button onClick={begin}>调整顺序</Button>}>
    <div className={s.stack}>
      {parked.prompt}
      {parked.panel}
      {error && <Alert type="error" title={error} />}
      {manage && <div className={s.note}>
        <strong>配置模型与凭据</strong>
        <ol>
          <li>请先检查已安装的运行组件。在空间模型目录中登记服务地址，或选择安装时预置的模型。</li>
          <li>在凭据管理新建「模型」凭据，按下方绑定目标为每名使用人分配「连接」引用。使用人还需凭据使用权。</li>
          <li>回到这里调整主备顺序和整轮预算，复核后生效。</li>
        </ol>
        {account.permissions.includes('vault.manage') ? <PageLink to="vault" label="前往凭据管理" /> : '请联系凭据管理员完成绑定。'}
      </div>}
      {!manage && state !== 'configured' && <div>可在「问答与草稿」使用离线模板。没有入口时请申请执行图读取或创建权限。</div>}
      {manage && state === 'invalid' && <Alert type="error" showIcon title="主机模型清单无效，请联系部署管理员核对模型地址和清单格式。" />}
      {state === 'offline' && <Alert type="info" showIcon title="未配置外部模型，可继续在手工工作台操作。"
        description="拥有模型目录权限的成员可以在本页添加模型、绑定凭据和测试连接。随后由有权成员设置主用模型和备用顺序。" action={<Button onClick={() => void list.reload()}>刷新模型清单</Button>} />}
      {(state === 'offline' || state === 'invalid') && <div>{account.permissions.includes('platform.modules')
        ? <PageLink newTab={separate} to="modules" params={{ module: 'ai', check: state === 'invalid' ? 'model_configuration' : 'model_catalog' }} label="查看模块自检" />
        : '请向平台管理员申请核对模型目录，无需提供地址或密钥。'}</div>}
      {manage && state === 'stale' && <Alert type="warning" showIcon title="主机清单已变化，旧顺序已停用。请重新选择模型并核对凭据绑定。" />}
      {manage && state === 'disabled' && !draft && <div>尚未启用模型，请选择主用和可选的备用模型。</div>}
      {notice && <Alert type="success" showIcon title={notice} />}
      {(available.length > 0 || draft) && <>
        <div className={s.muted}>限额、超时或暂时不可用时按顺序切换。权限错误立即停止。每个候选均需本人获准的模型连接引用。</div>
        {ranked.map(m => {
          const n = ids.indexOf(m.id)
          return <div key={m.id} className={s.row}>
            <div className={s.grow}>
              <Tag color={n < 0 ? undefined : n === 0 ? 'blue' : 'cyan'}>{n < 0 ? '未选用' : n === 0 ? '主用' : '备用 ' + n}</Tag>
              <strong>{m.id}</strong>{manage && ' · ' + m.model}
              <div className={s.muted}>{manage && m.host + ' · '}单次最多 {m.timeoutMs} 毫秒</div>
              {manage && <details><summary>凭据绑定目标</summary><div className={s.code}>{m.target}</div>
                <PageLink to="vault" params={{ model: m.id }} label={'为 ' + m.id + ' 分配连接引用'} />
              </details>}
            </div>
            {manage && !draft && !parked.pending && <div className={s.actions}>
              {n!==0 && <Button aria-label={'设为主用 '+m.id} disabled={busy}
                onClick={()=>route([m.id,...ids.filter(id=>id!==m.id)])}>设为主用</Button>}
              {n<0 && !!ids.length && <Button aria-label={'设为备用 '+m.id} disabled={busy}
                onClick={()=>route([...ids,m.id])}>设为备用</Button>}
              {n>=0 && <Button aria-label={'停用模型 '+m.id} disabled={busy}
                onClick={()=>route(ids.filter(id=>id!==m.id))}>停用模型</Button>}
            </div>}
            {draft && <div className={s.actions}>
              {n >= 0 && <>
                <Button disabled={busy || n === 0} aria-label={'上移 ' + m.id} onClick={() => move(m.id, -1)}>上移</Button>
                <Button disabled={busy || n === ids.length - 1} aria-label={'下移 ' + m.id} onClick={() => move(m.id, 1)}>下移</Button>
              </>}
              <Button disabled={busy} aria-label={(n < 0 ? '选用 ' : '移除 ') + m.id}
                onClick={() => edit({ ...draft, ids: n < 0 ? [...ids, m.id] : ids.filter(id => id !== m.id) })}>
                {n < 0 ? '选用' : '移除'}
              </Button>
            </div>}
          </div>
        })}
        {draft ? <>
          {parked.hint}
          <div className={s.actions}>
            <label className={s.field}>整轮预算（毫秒）
              <InputNumber disabled={busy} min={500} max={25000} step={500} precision={0} value={draft.budgetMs}
                onChange={v => edit({ ...draft, budgetMs: v ?? 0 })} />
            </label>
            {parked.button}
            <Button disabled={busy || !draft.ids.length} onClick={() => edit({ ...draft, ids: [] })}>清空顺序</Button>
            <Button disabled={busy} onClick={close}>取消</Button>
            <Button type="primary" disabled={busy || draft.budgetMs < 500 || draft.budgetMs > 25000}
              onClick={() => void run(async () => confirm({ order: draft, impact: await client.call('assistantOrderPreview', draft) }))}>复核模型顺序</Button>
          </div>
        </> : <div className={s.muted}>整轮预算 {order.budgetMs} 毫秒 · 修订 {order.revision}</div>}
      </>}
    </div>
    {review && <Sensitive client={client} title="复核模型顺序"
      danger={review.impact.requiresProof ? '后续问答可能把脱敏内容发送至新增的外部服务。请核对主机并验证身份。' :
        review.order.ids.length ? '将改变本空间后续问答的顺序、回退路径或整轮预算。' : '本空间将停止使用所有外部模型，不再回退到其他服务。'}
      unchanged={async () => JSON.stringify(await client.call('assistantOrderPreview', review.order)) === JSON.stringify(review.impact)}
      {...(review.impact.requiresProof
        ? { verify: proof => client.call('assistantOrderReview', { order: review.order, proof }) }
        : { acknowledge: () => client.call('assistantOrderReview', { order: review.order }) })}
      submit={async token => {
        const saved = await client.call('assistantOrderApply', { order: review.order, token })
        close()
        report('模型顺序已保存 · 修订 ' + saved.revision)
        await list.reload()
      }} close={() => confirm(undefined)}>
      <div>{account.space.name} · 修订 {review.order.revision} · 整轮预算 {review.impact.budgetMs} → {review.order.budgetMs} 毫秒</div>
      <div>当前生效顺序</div>
      <div className={s.code}>{review.impact.current.map(m => m.id + ' · ' + m.host).join(' → ') || '无'}</div>
      <div>变更后顺序</div>
      {!review.impact.next.length && <div>无</div>}
      {review.impact.next.map((m, i) => <div key={m.id} className={s.code}>
        {!review.impact.current.some(v => v.host === m.host) && <Tag color="orange">新增主机</Tag>}
        <span>{i + 1}. {m.id} · {m.host}</span>
      </div>)}
      <div>本次不会发起问答、授予凭据或启用工具。</div>
    </Sensitive>}
  </Panel>
}
