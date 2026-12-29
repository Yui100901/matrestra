import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Spin } from 'antd'
import { PlusOutlined, ReloadOutlined, SendOutlined } from '@ant-design/icons'
import type { AssistantAsk } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useRead } from '../../patterns/useRead'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { requestId, states } from './conversationState'
import s from './AssistantDock.module.css'

type Props = Context & { open: boolean }
type Reply = { question: string; answer: string }
type Help = Reply & { match: RegExp }
const empty = { id: '', revision: 0 }
const unavailable: Record<string, string> = {
  offline: '尚未配置外部模型', disabled: '模型尚未启用', stale: '模型目录已变更', invalid: '模型配置不可用',
}

// These are local instructions, never generated answers. In particular, a
// help search must not silently become a prompt if a model is enabled later.
function useHelp(account: Context['account']) {
  const { links } = useNavigation()
  const can = (id: string) => links.some(link => link.id === id)
  const allowed = (point: string) => account.permissions.includes(point) || account.scoped.includes(point)
  const hasTerminal = links.some(link => link.id === 'ops' && 'ServerTerminal' in link)
  const help: Help[] = []
  if (can('servers') && can('ops') && allowed('ops.command') && allowed('ssh.use')) help.push({
    question: '怎样给多台服务器发送命令？', match: /多台|群控|群体|批量|终端|广播|命令|服务器/,
    answer: hasTerminal
      ? '到「服务器」勾选目标，选择「模拟终端」。点快捷命令填入，预检广播后核对目标并确认。只操作一台时，先在对应窗口选「只发本机」。可用命令由授权清单决定。'
      : '到「服务器」勾选目标，选择「群体控制」。在分批运维中核对目标和授权命令，预检广播后确认。',
  })
  if (can('servers')) help.push({
    question: 'SSH 连不上，先检查什么？', match: /ssh|连接|主机|指纹|凭据/i,
    answer: '在「服务器」核对地址、端口、登录账号和凭据授权。通过独立渠道比对主机指纹，再测试连接。指纹改变时，先确认主机是否重装或换钥。',
  })
  if (can('engine') && (allowed('engine.read') || allowed('engine.create'))) help.push({
    question: '离线时如何预览执行图？', match: /离线|模板|草稿|流程|执行图/,
    answer: '打开「完整助手」，在「问答与草稿」选择「使用离线模板」，填写需求后生成并检查。预览不会自动发布或执行。',
  })
  help.push({
    question: '怎样启用模型问答？', match: /模型|设置|问答|助手|ai/i,
    answer: '请管理员在「模型设置」配置服务并启用模型，再为你授权对应的模型连接和凭据使用权。完成后点击上方刷新按钮。请勿把密钥粘贴到问题里。',
  })
  return help
}

export default function QuickChat({ client, account, open, accessCheck, interrupted, reconnect }: Props) {
  const [ref, follow] = useState(empty)
  const [question, edit] = useState('')
  const [pending, remember] = useState<AssistantAsk>()
  const [notice, report] = useState('')
  const [search, query] = useState('')
  const [local, show] = useState<Reply[]>([])
  const { run, busy, error, clear } = useAction()
  const help = useHelp(account)
  const thread = useRef<HTMLDivElement>(null)
  const composer = useRef<HTMLDivElement>(null)
  const scope = JSON.stringify([accessCheck, reconnect])
  const models = useRead(client, 'assistantModels', open && !interrupted, scope)
  const hasKey = account.permissions.includes('vault.use')
  const connected = models.data?.state === 'configured' && hasKey
  const offline = !!models.data && !connected
  const current = useQuery(client, 'assistantSession', { id: ref.id }, connected && !!ref.id, scope)
  const session = current.data
  const mismatch = !!session && (session.id !== ref.id || session.revision < ref.revision ||
    session.turns.some(t => t.sessionId !== ref.id || t.mode !== 'chat' || t.citations.length > 0 ||
      t.suggestion || t.state === 'restricted'))
  const turns = !mismatch && session ? session.turns : []
  const running = turns.at(-1)?.state === 'running'
  const live = connected && (!ref.id || !!session && !mismatch) && !running
  const input = offline ? search : question
  const disabled = busy || (!live && !offline)
  const status = models.data?.state
  useEffect(() => {
    if (!open || !models.data) return
    const field = composer.current?.querySelector('textarea')
    if (field && document.activeElement === field.closest('aside')) field.focus({ preventScroll: true })
  }, [open, status])
  useEffect(() => {
    if (open && thread.current) thread.current.scrollTop = thread.current.scrollHeight
  }, [open, status, local, session, busy, error, notice])

  function reset() {
    follow(empty); remember(undefined); report(''); clear(); edit(''); query(''); show([])
  }
  function find(value: string) {
    const item = help.find(v => v.question === value) ?? help.find(v => v.match.test(value))
    const answer = item?.answer ?? '离线帮助里暂时没有匹配的内容。可以试试上面的常见问题，或配置模型后提问。'
    show(rows => [...rows.slice(-5), { question: value, answer }])
    query('')
  }
  async function ask() {
    report('')
    const input: AssistantAsk = pending ?? { mode: 'chat', sources: [], contextRevision: '', question: question.trim(),
      sessionId: ref.id, revision: session?.revision ?? 0, requestId: requestId() }
    remember(input)
    const turn = await client.call('assistantAsk', input)
    if (client.signal.aborted) return
    if (!turn.id) { remember(undefined); report(states[turn.state] ?? '未获取答复'); return }
    if (!turn.sessionId || (input.sessionId && input.sessionId !== turn.sessionId) || turn.mode !== 'chat' ||
        turn.revision !== input.revision + 1) {
      report('返回的会话信息不匹配，请到完整助手核对。')
      return
    }
    remember(undefined); edit('')
    follow({ id: turn.sessionId, revision: turn.revision })
    current.reload()
  }
  function send() {
    if (disabled || !input.trim()) return
    if (offline) { find(search.trim()); return }
    void run(ask)
  }
  return <div className={s.chat}>
    <div className={s.tools}>
      <span className={s.meta} data-ready={connected}>
        {connected ? '模型问答' : offline ? '离线帮助' : interrupted || models.error ? '暂时不可用' : '正在连接'}
      </span>
      <Button type="text" size="small" aria-label="刷新助手" title="刷新助手" icon={<ReloadOutlined />}
        disabled={busy} onClick={() => { void models.reload(); current.reload() }} />
      <Button type="text" size="small" icon={<PlusOutlined aria-hidden="true" />} disabled={busy}
        onClick={reset}>新对话</Button>
    </div>
    <div ref={thread} className={s.thread} role="log" aria-label="侧栏问答">
      {interrupted || models.error ? <Alert type="warning" title="无法读取助手状态，请稍后刷新。" /> :
        !models.data ? <Spin /> : offline ? <>
          <div className={s.welcome}>
            <h3>需要哪方面的帮助？</h3>
            <p>{unavailable[status ?? ''] ?? '问答需要凭据使用权'}。以下是本地操作说明，搜索内容不会发送给模型。</p>
            {help.map(v => <button type="button" key={v.question} className={s.prompt} onClick={() => find(v.question)}>{v.question}</button>)}
          </div>
          {local.map((v, i) => <article key={i} className={s.turn}>
            <p className={s.ask}>{v.question}</p><div className={s.answer}>{v.answer}</div>
          </article>)}
        </> : <>
          {!ref.id && <div className={s.welcome}>
            <h3>有什么可以帮你？</h3>
            <p>这里只发送你输入的问题，不会自动附带当前页面的内容。引用授权摘要、生成草稿请打开完整助手。</p>
          </div>}
          {current.error || mismatch ? <Alert type="warning" title="无法核对本次会话，记录已隐藏。请刷新或开启新对话。" /> :
            ref.id && !session ? <Spin /> : turns.map(v => <article className={s.turn} key={v.id}>
              <p className={s.ask}>{v.question}</p>
              <div className={s.hint}>AI 助手 · {states[v.state] ?? '请核对模型状态'}</div>
              {v.text && <div className={s.answer}>{v.text}</div>}
            </article>)}
          {busy && <p className={s.hint}>正在等待答复…</p>}
          {error && <Alert type="warning" title={error} description="请先核对原请求。修改问题后将作为新请求发送。" />}
          {notice && <Alert type="info" title={notice} />}
        </>}
    </div>
    <div className={s.composer} ref={composer}>
      <Input.TextArea aria-label={offline ? '搜索离线帮助' : '侧栏问题'} placeholder={offline ? '输入操作关键词' : '输入问题，请勿填写密码或密钥'}
        rows={3} maxLength={2048} value={input} disabled={disabled}
        onChange={e => {
          if (offline) query(e.target.value)
          else { edit(e.target.value); remember(undefined); clear(); report('') }
        }}
        onKeyDown={e => {
          if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing && e.keyCode !== 229) {
            e.preventDefault()
            send()
          }
        }} />
      <div className={s.actions}>
        {offline ? <PageLink to="ai" params={{ section: 'models' }}
          label={account.permissions.includes('ai.manage') ? '模型设置' : '模型状态'} newTab /> :
          <span className={s.hint}>Enter 发送 · Shift + Enter 换行</span>}
        <Button type="primary" icon={<SendOutlined aria-hidden="true" />} disabled={disabled || !input.trim()}
          onClick={send}>{offline ? '查帮助' : pending && !busy ? '核对原请求' : '发送问题'}</Button>
      </div>
    </div>
  </div>
}
