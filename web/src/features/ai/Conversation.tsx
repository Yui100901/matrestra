import { useState } from 'react'
import { Alert, Button, Input, Tag } from 'antd'
import type { AssistantAsk, AssistantSession, AssistantTurn } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

const attempts: Record<string, string> = {
  ok: '已收到答复', timeout: '超时', quota: '额度不足', unavailable: '暂时不可用',
  denied: '访问被拒绝', stopped: '已停止', invalid: '响应无效', interrupted: '已中断',
}
const states: Record<string, string> = {
  answered: '已回答', running: '问答进行中，请稍后刷新会话', interrupted: '本轮已中断，未采纳答复',
  timeout: '本轮预算已用完', exhausted: '所有候选模型均不可用', model_denied: '模型拒绝访问，请核对授权',
  model_invalid: '模型响应无效，已停止切换', unconfigured: '请先配置并启用模型',
}

function Turn({ turn }: { turn: AssistantTurn }) {
  return <article className={s.note}>
    <strong>第 {turn.revision} 轮 · {states[turn.state] ?? '适配器不可用，请检查配置'}</strong>
    <p>{turn.question}</p>
    {turn.text && <pre className={s.wrap}>{turn.text}</pre>}
    {turn.attempts.map(a => <Tag key={a.id}>{a.id} · {attempts[a.state]} · {a.durationMs} 毫秒</Tag>)}
  </article>
}

const empty: AssistantSession = { id: '', revision: 0, turns: [] }
const requestId = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('')

export default function Conversation({ client, account }: Context) {
  const [session, setSession] = useState(empty)
  const [question, edit] = useState('')
  const [pending, remember] = useState<AssistantAsk>()
  const [notice, report] = useState('')
  const { busy, error, run, clear } = useAction()
  useDraft(!!question || busy)
  const canUse = account.permissions.includes('vault.use')
  const manual = [...account.permissions, ...account.scoped].includes('engine.read')
  const running = session.turns.at(-1)?.state === 'running'
  async function read(id: string) {
    report('')
    const latest = await client.call('assistantSession', { id })
    setSession(latest)
    if (!latest.id) report('还没有会话记录')
  }
  async function send() {
    report('')
    const input = pending ?? {
      mode: 'chat', question, sessionId: session.id, revision: session.revision, requestId: requestId(),
    }
    remember(input)
    const turn = await client.call('assistantAsk', input)
    remember(undefined)
    if (!turn.id) { report(states[turn.state] ?? '未获取答复'); return }
    edit('')
    await read(turn.sessionId)
  }
  return <Panel title="只读问答" extra={manual && <Button href="/console/engine">打开手工工作台</Button>}>
    <div className={s.stack}>
      <div className={s.row}>
        <Button disabled={busy} onClick={() => void run(() => read(session.id))}>
          {session.id ? '刷新会话' : '读取最近会话'}
        </Button>
        {session.id && <>
          <span className={s.muted}>本人最近 20 轮 · 修订 {session.revision}</span>
          <Button disabled={busy} onClick={() => { setSession(empty); remember(undefined); report(''); clear() }}>新建会话</Button>
        </>}
      </div>
      <div role="log" className={s.stack} aria-label="会话记录">
        {session.turns.map(turn => <Turn key={turn.id} turn={turn} />)}
      </div>
      <div className={s.muted}>每次仅发送本轮问题，不发送历史。请勿输入凭据、敏感日志或个人信息。模型建议需要人工核对。</div>
      {!canUse ? <Alert type="info" showIcon title="提问需要凭据使用权和本人获准的模型连接。" /> :
        <label className={s.field}>本轮问题
          <Input.TextArea aria-label="本轮问题" rows={3} maxLength={2048} disabled={busy}
            placeholder="例如，如何核对部署步骤的输入？" value={question}
            onChange={e => { edit(e.target.value); remember(undefined); clear(); report('') }} />
        </label>}
      {error && <Alert type="error" showIcon title={error} description="可读取会话核对结果。如未发出，请检查问题是否含敏感字段、模型连接或权限是否已变更。" />}
      {notice && <Alert type="info" showIcon title={notice} />}
      {canUse && <div className={s.actions}>
        <Button type="primary" aria-busy={busy} disabled={busy || !question.trim() || running} onClick={() => void run(send)}>
          {busy ? '处理中…' : pending ? '核对原请求' : '发送问题'}
        </Button>
        {question && <Button disabled={busy} onClick={() => { edit(''); remember(undefined); clear(); report('') }}>清空问题</Button>}
      </div>}
    </div>
  </Panel>
}
