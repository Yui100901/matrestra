import CopyableID from '../../patterns/CopyableID'
import CopyValue from '../../patterns/CopyValue'
import { useLayoutEffect, useReducer, useRef, useState } from 'react'
import { Alert, Button, ConfigProvider } from 'antd'
import { Failure } from '../../api/client'
import { newRequestId } from '../../api/requestId'
import type { Account, SceneBinding, SceneChange, SceneImpact, SceneInstance, SceneOperation } from '../../api/generated'
import { useDraft } from '../../patterns/useDraft'
import { useAction } from '../../patterns/useAction'
import Sensitive from '../../patterns/Sensitive'
import { Bindings, Template } from './Bindings'
import { ArgumentIssues } from './Parameters'
import { nameIssue, publicKey, templateFieldIssue } from './arguments'
import { useRoleTypes } from './useRoleTypes'
import Operation from './Operation'
import { parkFlow } from './flowDraft'
import { useFlow } from './useFlow'
import { previewEvidence, previewHint, type Attempt } from './previewEvidence'
import { projectionIssue, roleIssue } from './projection'
import { keyOf, schema, sources, templateFor, titles, version, type Data } from './common'
import s from '../../patterns/Fields.module.css'
import EditorModal from '../../patterns/EditorModal'
import { useNavigation } from '../../patterns/Navigation'
import css from './Editor.module.css'

export function Description({ item: o }: { item: SceneOperation }) {
  return <div className={s.note}>
    <strong>{o.name} · {version(o.ref)}</strong>
    <div>{sources[o.source]} · 绑定修订 {o.bindingRevision} · {o.kind === 'action' ? '单台动作' : '流程 v' + o.graphVersion} · 入口 {o.entry}</div>
    {o.source === 'APP' && <div>仅接受另行获授权的控制端应用调用。</div>}
    {o.graphId && <div>流程 <CopyableID value={o.graphId} label="复制流程编号" /></div>}
    {o.callerProject && <div>允许的上游项目 <CopyableID value={o.callerProject} label="复制上游项目编号" /></div>}
    {o.trigger && <div>触发条件 · {o.trigger.role} / {o.trigger.field} / {o.trigger.kind}</div>}
    <div>{o.timeoutSeconds} 秒 · 最多并发 {o.concurrency} · 累计展开 {o.maxExpanded}</div>
    {o.inputs?.map(f => <div key={f.key}>输入 · {schema(f)}</div>)}
    {o.outputs?.map(f => <div key={f.key}>输出 · {schema(f)}</div>)}
    {[...o.effects ?? [], ...o.children ?? []].map((v,i) => <div key={i}>
      {v.end && v.end + ' → '}{'role' in v ? v.role + ' / ' + v.action : <>实例 <CopyableID value={v.operation.instanceId} label="复制实例编号" /> / {version(v.operation)}</>}
      {v.inputs?.map(a => <div key={a.key}>{a.key} ← {a.from || a.literalJson}</div>)}
    </div>)}
  </div>
}

export function Summary({ change }: { change: SceneChange }) {
  const { template: t, instance: v, operation: o } = change
  if (t) return <div className={s.note}>
    <strong>{t.name} · 模板 v{t.version}</strong>
    {t.roles?.map(r => <div key={r.key}>{r.key} × {r.count} · {r.typeId} v{r.capability} · {r.fields.join('、')}</div>)}
    {t.inputs?.map(f => <div key={f.key}>输入 · {schema(f)}</div>)}
    {t.outputs?.map(f => <div key={f.key}>输出 · {schema(f)}</div>)}
  </div>
  if (v) return <div className={s.note}>{v.name} · 模板 {v.templateId} v{v.templateVersion} · 绑定修订 {v.revision}{v.disabled ? ' · 停用' : ''}</div>
  if (o) return <Description item={o} />
  return null
}

function incomplete({ catalog }: Data, { action, instance, operation, template }: SceneChange, target?: SceneInstance) {
  if (template) {
    const issue = nameIssue(template.name, '模板名称') ||
      templateFieldIssue(template.inputs ?? [], '输入参数') || templateFieldIssue(template.outputs ?? [], '输出字段')
    if (issue) return issue
  }
  if (template?.roles?.some(r => !r.key.trim() || !r.typeId || !r.fields.length)) {
    return '请为每个设备角色填写标识，选择设备类型和至少一项能力。'
  }
  if (action === 'bind' && instance) {
    const issue = nameIssue(instance.name, '实例名称')
    if (issue) return issue
    if (!instance.environment) return '请先选择项目环境。'
    const template = templateFor(catalog.templates, instance)
    if (!template) return '请先选择模板版本。'
    for (const role of template.roles ?? []) {
      const count = instance.bindings?.filter(b => b.role === role.key).length ?? 0
      if (count !== role.count) return `请为角色 ${role.key} 绑定 ${role.count} 台设备，当前已选 ${count} 台。`
    }
  }
  if (action !== 'publish') return
  if (!operation || !target || target.disabled || target.revision !== operation.bindingRevision) {
    return '实例不可用或绑定已变化，请取消编辑并刷新场景。'
  }
  const current = templateFor(catalog.templates, target)
  if (!current) return '当前实例的绑定模板不可见，请取消编辑并刷新场景。'
  const name = nameIssue(operation.name, '操作名称')
  if (name) return name
  if (!operation.ref.key.trim()) return '请填写操作标识。'
  if (!publicKey(operation.ref.key)) return '操作标识须以小写字母开头，只含小写字母、数字或下划线，最长 48 位，不可使用场景保留名称。'
  if (operation.source === 'FLOW_CALL' && !operation.callerProject) return '请选择允许的上游项目。'
  const issue = projectionIssue(current, operation) || roleIssue(current, operation)
  if (issue) return issue
  if (operation.kind === 'flow') {
    if (!operation.graphId || operation.graphVersion < 1) return '请选择固定流程和流程版本。'
    if (!operation.entry) return '请选择与调用来源匹配的固定入口。'
  }
}

export default function Editor({ data, initial, saved, close, canReadTypes, back, account, resumed }: {
  back?: boolean
  account: Account
  resumed: boolean
  canReadTypes: boolean
  data: Data; initial: SceneChange; saved: (next: SceneChange) => void; close: () => void
}) {
  const [original] = useState(initial)
  const [argumentIssues, reportIssue] = useReducer((count: number, delta: number) => count + delta, 0)
  const [draft, update] = useState(original)
  const [requestId] = useState(newRequestId)
  const first = draft.template ? !draft.template.id : draft.action === 'bind' && !draft.instance?.id
  const rename = draft.action === 'bind' && !!original.instance && !!draft.instance &&
    JSON.stringify({ ...original.instance, name: draft.instance.name }) === JSON.stringify(draft.instance) &&
    !data.catalog.operations.some(o => !o.disabled && o.ref.instanceId === draft.instance?.id && o.bindingRevision === draft.instance.revision)
  const direct = draft.action === 'template' || first || rename
  const target = data.catalog.instances.find(v => v.id === (draft.operation?.ref ?? draft.ref)?.instanceId)
  const [preview, show] = useState<{ change: SceneChange; result: SceneImpact }>()
  const [failure, remember] = useState<{ change: SceneChange; text: string; hint: string; review: boolean }>()
  const sequence = useRef(0)
  const lastPreview = useRef<string | null>(null)
  // Only the exact draft the user previewed can advance to review and apply.
  const types = useRoleTypes(data.client, original.template, canReadTypes, !!draft.template?.roles?.length)
  const hint = types.message ? undefined : incomplete(data, draft, target)
  const impact = preview?.change === draft && !types.message && !hint ? preview.result : undefined
  const availability = useFlow(data, account, draft.operation)
  const blocked = !!types.message || !!hint || !!availability.issue || argumentIssues > 0
  const { busy, run, error, clear } = useAction()
  const { client, detail } = data
  const params = { ...data, draft, update }
  const stop = ['disable', 'retire'].includes(draft.action)
  const leaving = useRef(false)
  const discard = useDraft(resumed || draft !== original || !!impact, proceed => {
    if (leaving.current) proceed()
    else discard(proceed)
  })
  const { localReturn, memory, navigate } = useNavigation()
  function prepare() {
    const href = availability.prepare
    const o = draft.operation
    if (busy || !o || !href || !target) return
    discard(() => {
      parkFlow(memory, account, target, o)
      leaving.current = true
      try { navigate(href) } finally { leaving.current = false }
    }, '仅在本次会话暂存操作名称、标识和调用来源。其他配置需重新填写。发布执行图后，返回此实例继续编辑。刷新页面会清除暂存。', '暂存并去准备')
  }
  useLayoutEffect(() => {
    if (stop) return
    localReturn(true)
    window.scrollTo(0, 0)
    return () => localReturn(false)
  }, [localReturn, stop])
  function binding(b: SceneBinding) {
    const name = detail.references.find(link => link.id === b.reference)?.resource.name
    return b.role + ' · ' + (name ?? b.target) + ' · 修订 ' + b.targetRevision + ' · ' + b.entry
  }
  function cancel() {
    if (busy) return
    if (back) { history.back(); return }
    if (!resumed && draft === original) close()
    else discard(close)
  }
  async function attempt<T>(phase: Attempt['phase'], send: () => Promise<T>) {
    if (phase === 'initial') lastPreview.current = null
    else remember(undefined)
    if (phase !== 'review') sequence.current++
    const sent = { phase, sequence: sequence.current, previewRequestId: lastPreview.current,
      sentAt: Date.now(), width: window.innerWidth, height: window.innerHeight }
    try {
      return await send()
    } catch (err) {
      if (err instanceof Failure && !client.signal.aborted && (phase !== 'review' || [400, 409].includes(err.status))) {
        const text = previewEvidence(draft, target, sent, err)
        if (text) remember({ change: draft, text, hint: previewHint(draft, sent, err), review: phase === 'review' })
      }
      throw err
    }
  }
  function readPreview(phase: 'initial' | 'recheck') {
    return attempt(phase, () => client.call('scenePreview', draft, undefined, undefined, id => { lastPreview.current = id }))
  }
  function inspect() {
    if (blocked || impact) return
    void run(async () => {
      show(undefined)
      remember(undefined)
      if (direct) {
        saved(await client.call('sceneApply', { change: draft, requestId: first ? requestId : undefined }))
      } else {
        show({ change: draft, result: await readPreview('initial') })
      }
    })
  }
  const title = titles[draft.action] ?? '场景配置'
  const diagnosis = failure && <details className={css.diagnosis}>
    <summary>{failure.review ? '查看复核排查信息' : '查看预览排查信息'}</summary>
    {failure.hint && <p>{failure.hint}</p>}
    <p>记录预览或复核失败时的版本、数量和请求编号。仅在本次编辑中保留，请核对后再分享。</p>
    <pre>{failure.text}</pre>
    <CopyValue label="复制排查信息" value={failure.text} />
  </details>
  const hintLine = hint && <Alert type="info" title={hint} />
  const feedback = <>
    {preview && !impact && <Alert type="warning" title="预览期间内容已修改，请按当前内容重新预览。" />}
    {failure && failure.change !== draft && <Alert type="warning" title="上次失败对应修改前的内容，请按当前内容重新预览。" />}
    {error && <Alert type="error" title={error} />}
    {!impact && diagnosis}
  </>
  return <>
    {stop ? !impact && <EditorModal title={title} onCancel={cancel}
      okText="预览变更" confirmLoading={busy} okButtonProps={{ disabled: blocked }} onOk={inspect}>
      <Alert type="warning" title={draft.ref ? '停用 ' + version(draft.ref) : '停用实例 ' + draft.instance?.name} />
      {feedback}
    </EditorModal> : <section className={css.editor} aria-label="场景配置" inert={!!impact}>
      <header className={css.toolbar}>
        <h1>{title}</h1>
        <div className={s.actions}>
          <Button disabled={busy} onClick={cancel}>取消</Button>
          <Button className={direct ? undefined : css.preview} type="primary" disabled={blocked || !!impact} loading={busy} onClick={inspect}>{direct ? '保存' : '预览变更'}</Button>
        </div>
      </header>
      <div className={s.stack}>
        <div className={s.muted}>{detail.project.name} · {draft.instance?.id ? '原绑定修订 ' + draft.instance.revision :
          draft.operation ? '绑定修订 ' + draft.operation.bindingRevision : '保存后可继续配置场景'}</div>
        {feedback}
        {resumed && <Alert type="info" title="已恢复暂存操作，请重新选择流程、版本和入口，并核对其他配置。" />}
        <ConfigProvider componentDisabled={busy && direct}>
          {draft.template ? <Template {...params} types={types} /> : draft.instance ? <Bindings {...params} /> :
            <ArgumentIssues.Provider value={reportIssue}>
              <Operation {...params} availability={availability} prepare={!busy && availability.prepare ? prepare : undefined} />
            </ArgumentIssues.Provider>}
        </ConfigProvider>
        {hintLine}
      </div>
    </section>}
    {impact && <Sensitive client={client} title={titles[draft.action] ?? '复核变更'}
      danger={stop ? '停用后停止新的调用和未下发的动作，已发出的命令仍需核实。' :
        draft.action === 'bind' ? '旧绑定的操作将失效。请复核设备及需要重新发布的操作。' : '请核对本次发布的范围和版本。'}
      unchanged={async () => JSON.stringify(await readPreview('recheck')) === JSON.stringify(impact)}
      {...(impact.verification ? { verify: proof => attempt('review', () => client.call('sceneReview', { change: draft, proof })) } :
        { acknowledge: () => attempt('review', () => client.call('sceneReview', { change: draft })) })}
      submit={async token => saved(await client.call('sceneApply',{ change: draft, token }))}
      close={() => { show(undefined); remember(undefined); clear() }}>
      {diagnosis}
      {target && <div className={s.note}>
        <strong>实例 · {target.name}</strong> <CopyableID value={target.id} label="复制实例编号" />
        {target.bindings?.map(b => <div key={b.reference}>{binding(b)}</div>)}
      </div>}
      {impact.verification && <div>发布后应用或资源事件可以触发操作，请核对来源和执行范围。</div>}
      {impact.previous && <><strong>变更前</strong><Summary change={impact.previous} /></>}
      <strong>变更后</strong>
      {impact.next.ref ? <div>停用 {version(impact.next.ref)}</div> : <Summary change={impact.next} />}
      {impact.removed.map(b => <div key={b.reference}>移除 · {binding(b)}</div>)}
      {impact.added.map(b => <div key={b.reference}>新增 · {binding(b)}</div>)}
      {!!impact.affected.length && <div className={s.note}><strong>受影响操作</strong>
        {impact.affected.map(r => <div key={keyOf(r)}>{version(r)}</div>)}
      </div>}
    </Sensitive>}
  </>
}
