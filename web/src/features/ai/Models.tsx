import { useState } from 'react'
import { Alert, Button, InputNumber, Tag } from 'antd'
import type { AssistantOrder } from '../../api/generated'
import { LoadState, Panel } from '../../ui'
import { useDraft } from '../../patterns/useDraft'
import type { useRead } from '../../patterns/useRead'
import { PageLink } from '../../patterns/Navigation'
import Sensitive from '../../patterns/Sensitive'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

export default function Models({ client, account, list, separate }: Context & { separate: boolean; list: ReturnType<typeof useRead<'assistantModels'>> }) {
  const [draft, edit] = useState<AssistantOrder>()
  const [review, confirm] = useState<AssistantOrder>()
  const [notice, report] = useState('')
  useDraft(!!draft)
  const data = list.data
  const manage = account.permissions.includes('ai.manage')
  if (!data) return list.error
    ? <LoadState state="error" retry={() => void list.reload()} /> : <LoadState state="loading" />
  const { order, state, available, catalog } = data
  const ids = draft?.ids ?? (state === 'stale' ? [] : order.ids)
  const ranked = [...available].sort((a,b) => {
    const rank = (id: string) => ids.includes(id) ? ids.indexOf(id) : available.length
    return rank(a.id) - rank(b.id)
  })
  function move(id: string, step: number) {
    if (!draft) return
    const next = ids.filter(v => v !== id)
    next.splice(ids.indexOf(id) + step, 0, id)
    edit({ ...draft, ids: next })
  }
  const begin = () => {
    report('')
    edit({ ...order, catalog, ids: ids.filter(id => available.some(m => m.id === id)) })
  }
  return <Panel title={manage ? '模型优先级' : '可用模型'} extra={manage && !draft && available.length > 0 &&
    <Button onClick={begin}>调整顺序</Button>}>
    <div className={s.stack}>
      {manage && <div className={s.note}>
        <strong>配置模型与凭据</strong>
        <ol>
          <li>请部署管理员安装适配器，在服务端登记模型和服务地址，重启服务并检查适配器。</li>
          <li>在凭据管理新建「模型」凭据，按下方绑定目标为每名使用人分配「连接」引用。使用人还需凭据使用权。</li>
          <li>回到这里调整主备顺序和整轮预算，复核后生效。</li>
        </ol>
        {account.permissions.includes('vault.manage') ? <PageLink to="vault" label="前往凭据管理" /> : '请联系凭据管理员完成绑定。'}
      </div>}
      {!manage && state !== 'configured' && <div>可在「问答与草稿」使用离线模板。没有入口时请申请执行图读取或创建权限。</div>}
      {manage && state === 'invalid' && <Alert type="error" showIcon title="主机模型清单无效，请联系部署管理员核对模型地址和清单格式。" />}
      {state === 'offline' && <Alert type="info" showIcon title="未配置外部模型，可继续在手工工作台操作。"
        description="请由部署管理员在服务端的 AI 模型清单中登记允许使用的模型和服务地址，重启服务后点击「刷新模型清单」。获授权的成员可在这里选择主用模型、备用模型和连接凭据。" action={<Button onClick={() => void list.reload()}>刷新模型清单</Button>} />}
      {(state === 'offline' || state === 'invalid') && <div>{account.permissions.includes('platform.modules')
        ? <PageLink newTab={separate} to="modules" params={{ module: 'ai', check: state === 'invalid' ? 'model_configuration' : 'model_catalog' }} label="查看模块自检" />
        : '请向平台管理员申请核对模型目录，无需提供地址或密钥。'}</div>}
      {manage && state === 'stale' && <Alert type="warning" showIcon title="主机清单已变化，旧顺序已停用。请重新选择模型并核对凭据绑定。" />}
      {manage && state === 'disabled' && !draft && <div>尚未启用模型，请选择主用和可选的备用模型。</div>}
      {notice && <Alert type="success" showIcon title={notice} />}
      {available.length > 0 && <>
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
            {draft && <div className={s.actions}>
              {n >= 0 && <>
                <Button disabled={n === 0} aria-label={'上移 ' + m.id} onClick={() => move(m.id, -1)}>上移</Button>
                <Button disabled={n === ids.length - 1} aria-label={'下移 ' + m.id} onClick={() => move(m.id, 1)}>下移</Button>
              </>}
              <Button aria-label={(n < 0 ? '选用 ' : '移除 ') + m.id}
                onClick={() => edit({ ...draft, ids: n < 0 ? [...ids, m.id] : ids.filter(id => id !== m.id) })}>
                {n < 0 ? '选用' : '移除'}
              </Button>
            </div>}
          </div>
        })}
        {draft ? <div className={s.actions}>
          <label className={s.field}>整轮预算（毫秒）
            <InputNumber min={500} max={25000} step={500} precision={0} value={draft.budgetMs}
              onChange={v => edit({ ...draft, budgetMs: v ?? 0 })} />
          </label>
          <Button onClick={() => edit(undefined)}>取消</Button>
          <Button type="primary" disabled={draft.budgetMs < 500 || draft.budgetMs > 25000}
            onClick={() => confirm(draft)}>复核模型顺序</Button>
        </div> : <div className={s.muted}>整轮预算 {order.budgetMs} 毫秒 · 修订 {order.revision}</div>}
      </>}
    </div>
    {review && <Sensitive client={client} title="复核模型顺序"
      danger={review.ids.length ? '后续问答可能将脱敏内容发送至下列服务。请核对顺序和主机。' : '本空间将停止使用所有外部模型。'}
      verify={proof => client.call('assistantOrderReview',{ order: review, proof })}
      submit={async token => {
        const saved = await client.call('assistantOrderApply',{ order: review, token })
        edit(undefined)
        report('模型顺序已保存 · 修订 ' + saved.revision)
        await list.reload()
      }} close={() => confirm(undefined)}>
      <div>整轮预算 {review.budgetMs} 毫秒</div>
      {review.ids.map((id,i) => <p key={id} className={s.code}>{i + 1}. {id} · {available.find(m => m.id === id)?.host}</p>)}
    </Sensitive>}
  </Panel>
}
