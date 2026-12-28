import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { Alert, Button, Checkbox, Input, Tag } from 'antd'
import type { AssistantAsk, AssistantCitation, AssistantContext, AssistantSession, AssistantSource, AssistantTurn } from '../../api/generated'
import { blankPlan, DraftOptions, DraftReport } from './Drafts'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useListPosition, type ListMemory } from '../../patterns/visits'
import { useQuery } from '../../patterns/useQuery'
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
  draft_ready: '草稿预览', draft_blocked: '草稿需核对',
  restricted: '来源已变化或失去权限，历史内容已隐藏', answered: '已回答', running: '问答进行中，请稍后刷新会话', interrupted: '本轮已中断，未采纳答复',
  timeout: '本轮预算已用完', exhausted: '所有候选模型均不可用', model_denied: '模型拒绝访问，请核对授权',
  model_invalid: '模型响应无效，已停止切换', unconfigured: '请先配置并启用模型',
}

const names: Record<string, string> = { project: '项目', node: '设备', run: '运行', log: '日志源' }

function Citations({ entries }: { entries: AssistantCitation[] }) {
  return entries.map(c => <div className={s.row} key={c.number}>
    <div className={s.grow}>
      <strong>[{c.number}] {names[c.source.kind]}</strong> · <span className={s.code}>{c.source.id}</span>
      <div>{c.state === 'ready' ? c.summary : '该来源未安装、未启用或不支持本地摘要，无法作为诊断依据。'}</div>
    </div>
  </div>)
}

function Turn({ turn, submitted, children }: { turn: AssistantTurn; submitted: boolean; children: ReactNode }) {
  return <article className={s.note}>
    <strong>第 {turn.revision} 轮 · {states[turn.state] ?? '适配器不可用，请检查配置'}</strong>
    <p>{turn.question}</p>
    {turn.text && <pre className={s.wrap}>{turn.text}</pre>}
    <Citations entries={turn.citations} />
    {turn.suggestion && <DraftReport data={turn.suggestion} reviewing={submitted} />}
    {turn.attempts.map(a => <Tag key={a.id}>{a.id} · {attempts[a.state]} · {a.durationMs} 毫秒</Tag>)}
    {children}
  </article>
}

// Back from the graph directory re-reads the authorized conversation.
// Retain only its locator on the same in-memory navigation entry.
const returns = new WeakMap<ListMemory, { owner: string; id: string }>()
const empty: AssistantSession = { id: '', revision: 0, turns: [] }
const requestId = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('')

type Props = Context & {
  submitted: string[]
  proposal: (turn: AssistantTurn, working: boolean) => ReactNode
  offline?: boolean
  active: boolean
  onDraft?: (unsent: boolean) => void
  settings: () => void
}
export default function Conversation({ client, account, proposal, submitted, offline, settings, active, onDraft }: Props) {
  const { memory } = useNavigation()
  const owner = JSON.stringify([account.viewKey, account.space.id, account.member.id])
  const [prior] = useState(() => returns.get(memory))
  const [current, setSession] = useState<AssistantSession>()
  const resume = !!prior?.id && prior.owner === owner && !current
  const restored = useQuery(client, 'assistantSession', { id: prior?.id || '' }, resume)
  const session = current ?? restored.data ?? empty
  useListPosition(memory, !resume || !!restored.data || !!restored.error)
  const [question, edit] = useState('')
  const editor = useRef<HTMLLabelElement>(null)
  const composer = useRef<HTMLDivElement>(null)
  const example = useRef<HTMLButtonElement>(null)
  const submit = useRef<HTMLButtonElement>(null)
  const moveFocus = useRef<'template' | 'example' | null>(null)
  const range = useRef<[number, number, HTMLTextAreaElement['selectionDirection']] | null>(null)
  // Only tell the other sections whether a draft exists. The text and
  // selection live with this mounted editor and never cross the tab boundary.
  const unsent = !!question
  useLayoutEffect(() => {
    onDraft?.(unsent)
    if (!unsent) range.current = null
  }, [onDraft, unsent])
  const previous = useRef(active)
  useLayoutEffect(() => {
    const returning = active && !previous.current
    previous.current = active
    const field = editor.current?.querySelector('textarea')
    if (!returning || !field || !unsent) return
    field.focus({ preventScroll: true })
    if (range.current) field.setSelectionRange(...range.current)
    field.scrollIntoView({ block: 'nearest' })
  }, [active, unsent])
  const [diagnose, setDiagnose] = useState(false)
  const [drafting, setDrafting] = useState(false)
  const [plan, setPlan] = useState(blankPlan)
  const [ids, setIds] = useState<Record<string, string>>({})
  const [preview, setPreview] = useState<AssistantContext>()
  const sources: AssistantSource[] = Object.keys(names).flatMap(kind => {
    const id = ids[kind]?.trim()
    return id ? [{ kind, id }] : []
  })
  const [pending, remember] = useState<AssistantAsk>()
  const [notice, report] = useState('')
  const { busy, error, run, clear } = useAction()
  useDraft(!!question || busy)
  const hasKey = account.permissions.includes('vault.use')
  const template = drafting && plan.method === 'template'
  const canUse = hasKey || template
  const create = account.permissions.includes('engine.create')
  const manual = [...account.permissions, ...account.scoped].includes('engine.read')
  const manage = account.permissions.includes('ai.manage')
  const running = session.turns.at(-1)?.state === 'running'
  // Only a deliberate shortcut moves focus. A background update, resizing
  // the viewport or typing after filling the example must never move it.
  useLayoutEffect(() => {
    const source = moveFocus.current
    if (!source || !active || !template || !composer.current) return
    moveFocus.current = null
    const next = source === 'example' ? submit.current : example.current
    const field = editor.current?.querySelector('textarea')
    const target = next && !next.disabled ? next : field
    target?.focus({ preventScroll: true })
    const bounds = composer.current.getBoundingClientRect()
    const height = window.visualViewport?.height ?? window.innerHeight
    if (bounds.bottom > height || bounds.top < 0) composer.current.scrollIntoView({ block: 'center' })
  }, [template, active, unsent])
  async function read(id: string) {
    report('')
    const latest = await client.call('assistantSession', { id })
    setSession(latest)
    if (!latest.id) report('还没有会话记录')
  }
  async function send() {
    report('')
    const input = pending ?? {
      mode: drafting ? 'draft' : diagnose ? 'diagnosis' : 'chat', ...(drafting ? { plan } : {}),
      sources: diagnose ? sources : [],
      contextRevision: diagnose ? preview?.revision ?? '' : '', question, sessionId: session.id, revision: session.revision, requestId: requestId(),
    }
    remember(input)
    const turn = await client.call('assistantAsk', input)
    remember(undefined)
    if (!turn.id) { report(states[turn.state] ?? '未获取答复'); return }
    edit('')
    setPreview(undefined)
    await read(turn.sessionId)
  }
  function toggleDraft(enabled: boolean) {
    setDrafting(enabled); setDiagnose(false); setPreview(undefined); setPlan(blankPlan); remember(undefined); clear(); report('')
  }
  return <Panel title="问答与草稿预览" extra={<div className={s.actions}>
    {(manual || create) && !drafting && <Button type="primary" disabled={busy} onClick={() => { moveFocus.current = 'template'; toggleDraft(true) }}>使用离线模板</Button>}
    {(manual || create) && <PageLink to="engine" label="查看已有执行图" onVisit={() => {
      if (session.id) returns.set(memory, { owner, id: session.id })
      else returns.delete(memory)
    }} />}
    {manage && <Button onClick={settings}>检查模型设置</Button>}
  </div>}>
    <div className={s.stack}>
      {restored.error && <Alert type="warning" title="无法恢复原会话，请核对权限或重新读取会话。" />}
      {(drafting || session.turns.some(t => t.suggestion)) && <div className={s.muted}>查看执行图只打开目录，不保存建议。返回后会重新读取本会话。</div>}
      {offline && !drafting && <div className={s.note}>{manual || create ?
        '未配置外部模型，可直接使用离线模板预览执行图。' : '未配置外部模型，请联系管理员配置。离线模板需要执行图读取或创建权限。'}</div>}
      <div className={s.row}>
        <Button disabled={busy} onClick={() => void run(() => read(session.id))}>
          {session.id ? '刷新会话' : '读取最近会话'}
        </Button>
        {session.id && <>
          <span className={s.muted}>本人最近 20 轮 · 修订 {session.revision}</span>
          <Button disabled={busy} onClick={() => { returns.delete(memory); setSession(empty); remember(undefined); report(''); clear() }}>新建会话</Button>
        </>}
      </div>
      <div role="log" className={s.stack} aria-label="会话记录">
        {session.turns.map(turn => <Turn key={turn.id} turn={turn} submitted={submitted.includes(turn.id)}>{turn.revision === session.revision && proposal(turn, busy)}</Turn>)}
      </div>
      {(manual || create) && <Checkbox checked={drafting} disabled={busy} onChange={e => toggleDraft(e.target.checked)}>生成执行图草稿</Checkbox>}
      {drafting && <details open={!create}>
        <summary>生成方式与目标图 · {template ? '离线模板' : plan.method === 'model' ? '模型建议' : '模板与模型组合'}
          {plan.graphId ? ' · 目标修订 ' + plan.graphRevision : create ? ' · 独立预览' : ' · 请选择目标图'}</summary>
        <DraftOptions client={client} plan={plan} busy={busy} read={manual} create={create} models={hasKey && !offline}
          change={p => { setPlan(p); remember(undefined); clear(); report('') }} />
      </details>}
      {!drafting && <Checkbox checked={diagnose} disabled={busy} onChange={e => {
        setDiagnose(e.target.checked); setPreview(undefined); remember(undefined); clear(); report('')
      }}>引用授权摘要进行诊断</Checkbox>}
      {diagnose && <>
        <div className={s.muted}>从相应工作台复制标识。每类可选一条。预览只在本地读取，不会调用模型。</div>
        <div className={s.fields}>
          {Object.entries(names).map(([kind, name]) => <label className={s.field} key={kind}>{name}标识
            <Input aria-label={name + '标识'} value={ids[kind] ?? ''} maxLength={80} disabled={busy}
              onChange={e => { setIds({ ...ids, [kind]: e.target.value }); setPreview(undefined); remember(undefined); clear() }} />
          </label>)}
        </div>
        <div><Button disabled={busy || !sources.length} onClick={() => void run(async () => {
          setPreview(undefined)
          remember(undefined)
          setPreview(await client.call('assistantContext', { sources }))
        })}>预览诊断依据</Button></div>
        {preview && <div className={s.note}><Citations entries={preview.citations} />
          <div className={s.muted}>{preview.revision ? '仅发送上列编号、类型和摘要，不含对象标识。' : '移除不可用的来源后请重新预览。'}</div>
        </div>}
      </>}
      <div ref={composer} className={s.stack}>
        <div className={s.muted}>{template ? '模板在本机生成，无需模型或适配器。预览不会保存、发布或运行。' :
          <>{!drafting && '仅发送本轮问题和已预览的摘要，不发送历史。'}请勿输入凭据、敏感日志或个人信息。模型建议需要人工核对。</>}</div>
        {!canUse ? <Alert type="info" showIcon title="提问需要凭据使用权和本人获准的模型连接。" /> :
          <label ref={editor} className={s.field}>本轮问题
            <Input.TextArea onBlur={({ currentTarget: input }) => {
              range.current = [input.selectionStart, input.selectionEnd, input.selectionDirection]
            }} aria-label="本轮问题" rows={template ? 2 : 3} maxLength={2048} disabled={busy}
              placeholder={template ? '例如，并行等待，汇合后结束' : '例如，如何核对部署步骤的输入？'} value={question}
              onChange={e => { edit(e.target.value); remember(undefined); clear(); report('') }} />
          </label>}
        {error && <Alert type="error" showIcon title={error} description="可读取会话核对结果。如未发出，请检查问题是否含敏感字段、模型连接或权限是否已变更。" />}
        {notice && <Alert type="info" showIcon title={notice} />}
        {canUse && <div className={s.actions}>
          <Button ref={submit} type="primary" aria-busy={busy} disabled={busy || !question.trim() || (!template && !!offline) || running || (drafting && !create && !plan.graphId) || (diagnose && !preview?.revision)} onClick={() => void run(send)}>
            {busy ? '处理中…' : pending ? '核对原请求' : drafting ? '生成并检查' : '发送问题'}
          </Button>
          {template && !question && <Button ref={example} disabled={busy} onClick={() => {
            moveFocus.current = 'example'
            edit('并行等待，汇合后结束')
          }}>填入示例</Button>}
          {question && <Button disabled={busy} onClick={() => { edit(''); remember(undefined); clear(); report('') }}>清空问题</Button>}
        </div>}
      </div>
    </div>
  </Panel>
}
