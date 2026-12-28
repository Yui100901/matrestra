import { useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { FlowPreset, FlowPresetRef, GraphDraft, RuleSpec } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import EditorModal from '../../patterns/EditorModal'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import Canvas from './Canvas'
import { append } from './model'
import { presetSelection } from './fragments'
import { targetLabel, type ChainScope } from './ProjectScope'
import { projectPlan } from './projectPlan'
import type { ProjectTemplateProps } from './ProjectTemplates'
import s from '../../patterns/Fields.module.css'

type Props = ProjectTemplateProps & { creating: boolean; close: () => void; scope: (busy: boolean) => React.ReactNode }
type Mode = 'create' | 'preview' | 'replace' | 'rename' | 'remove'
const captions = { create: '保存预设', preview: '追加到画布', replace: '确认更新预设', rename: '保存名称与说明', remove: '确认删除预设' }

export function presetRef({ projectId, id, revision }: FlowPresetRef) {
  return { projectId, id, revision }
}

export function dependencyText(rule: RuleSpec, project: ChainScope) {
  const from = project.graphs.find(g => g.id === rule.upstream.id)
  const event = !rule.event ? '成功' : rule.event === 'failed' ? '失败、部分失败或超时' : '任意结束'
  return (from?.name ?? rule.upstream.id) + ' · v' + rule.upstream.version + ' · ' + event + ' → ' + rule.entry
}

export default function FlowPresetLibrary(props: Props) {
  const { client, project, creating } = props
  const [id, select] = useState('')
  const library = useQuery(client, 'flowPresets', { id: project.id }, !creating)
  const info = library.data?.find(p => p.id === id)
  const detail = useQuery(client, 'flowPreset', info ? presetRef(info) : { projectId: project.id, id: '', revision: 0 }, !!info)
  return <PresetDialog key={detail.data?.id ?? ''} {...props} preset={detail.data} error={library.error || detail.error}
    picker={busy => <div className={s.field}>选择项目预设
      <Select aria-label="选择项目预设" disabled={busy} value={id || undefined} onChange={select}
        showSearch={{ optionFilterProp: 'label' }} placeholder="搜索预设名称" loading={!library.data && !library.error}
        options={library.data?.map(p => ({ value: p.id, label: p.name + ' · 预设修订 ' + p.revision }))} />
      {library.data?.length === 0 && <span>还没有预设。保存草稿后可在编辑器中选择“另存为预设”。</span>}
    </div>} />
}

function PresetDialog({ client, project, name, draft, catalog, ruleSource, target, unavailable, scope, creating, close, saved, edit,
  preset, picker, error }: Props & { preset?: FlowPreset; picker: (busy: boolean) => React.ReactNode; error?: string }) {
  const [mode, change] = useState<Mode>(creating ? 'create' : 'preview')
  const action = useAction()
  const [requestId] = useState(newRequestId)
  const [label, rename] = useState(preset?.name ?? Array.from(name).slice(0, 90).join('') + ' · 预设')
  const [description, describe] = useState(preset?.description ?? '')
  const snapshot = mode === 'create' || mode === 'replace'
  const [chosen, choose] = useState<string[]>()
  const [links, link] = useState<string[]>([])
  const source = snapshot ? draft : preset?.draft
  const starts = source?.nodes.filter(n => n.type === 'engine.start') ?? []
  const entries = chosen ?? starts.map(n => n.id)
  const part = source && (snapshot || mode === 'preview') ? presetSelection(source, entries, catalog) : undefined
  const rules = useQuery(client, 'graphRules', { id: target.id, version: target.latest }, snapshot && ruleSource && !unavailable)
  const dependencies = rules.data?.rules.filter(r => r.spec.source === 'UPSTREAM' && r.spec.version === target.latest &&
    entries.includes(r.spec.entry) && !r.spec.inputs?.length && !Object.values(r.spec.project).some(Boolean) &&
    project.graphs.some(g => g.id === r.spec.upstream.id && g.latest === r.spec.upstream.version)) ?? []
  const fitting = (f: GraphDraft) => f.nodes.length + draft.nodes.length <= 256 && f.edges.length + draft.edges.length <= 1024
  const problem = snapshot && unavailable ? '请先保存当前草稿并处理修订冲突。' : part?.error ||
    (mode === 'preview' && part?.draft && !fitting(part.draft) ? '追加后会超过 256 个节点或 1024 条连线，请减少入口。' : '')
  const ready = !problem && (mode === 'preview' ? !!part?.draft : mode === 'remove' ? !!preset :
    !!label.trim() && (!snapshot || !!part?.draft && links.every(id => dependencies.some(r => r.id === id))))
  const notice = action.error || error || (snapshot && rules.error)
  function switchMode(next: Mode) {
    change(next); choose(undefined); link([]); action.clear()
    if (preset) { rename(preset.name); describe(preset.description) }
  }
  function submit() {
    if (!ready) return
    void action.run(async () => {
      if (preset && mode === 'preview') {
        const current = await client.call('flowPreset', presetRef(preset))
        const { draft: fragment, error } = presetSelection(current.draft, entries, catalog)
        if (!fragment || !fitting(fragment)) throw new Error(error || '预设或画布已改变，请重新核对。')
        const next = append(draft, fragment)
        edit(next, next.nodes[draft.nodes.length]!.id)
        saved('已追加「' + current.name + '」。入口默认暂停，请核对绑定、设置来源并保存草稿。' +
          (current.rules.some(r => entries.includes(r.entry)) ? '需要上游联动时，请选择“上游完成”，发布后在触发规则中从预设导入。' : ''))
      } else if (preset && mode === 'remove') {
        await client.call('flowPresetRemove', presetRef(preset))
        saved('已删除项目预设「' + preset.name + '」，已有执行链保持不变。')
      } else {
        const info = await client.call('flowPresetSave', {
          ...(preset ? presetRef(preset) : { projectId: project.id, id: '', revision: 0, requestId }),
          name: label.trim(), description: description.trim(),
          ...(snapshot && { source: target, entries, rules: dependencies.filter(r => links.includes(r.id)).map(({ id, revision }) => ({ id, revision })) }),
        })
        saved('已保存项目预设「' + info.name + '」修订 ' + info.revision + '。可在“复用项目链”中选择“项目预设”。')
      }
      close()
    })
  }
  return <EditorModal width={820} title={creating ? '另存为项目预设' : '复用项目链'} onCancel={close} confirmLoading={action.busy}
    okButtonProps={{ disabled: !ready, danger: mode === 'remove' }} okText={captions[mode]} onOk={submit}>
    <div className={s.stack} inert={action.busy}>
      {mode === 'preview' && <>{scope(action.busy)}{picker(action.busy)}</>}
      {mode === 'preview' && preset && <>
        <div className={s.actions}>
          <strong className={s.grow}>{preset.name} · {preset.entries} 个入口 · 修订 {preset.revision}</strong>
          {preset.writable && <>
            <Button size="small" onClick={() => switchMode('rename')}>修改名称与说明</Button>
            <Button size="small" onClick={() => switchMode('replace')}>用当前草稿更新</Button>
            <Button size="small" danger onClick={() => switchMode('remove')}>删除预设</Button>
          </>}
        </div>
        {preset.description && <div className={s.wrap}>{preset.description}</div>}
      </>}
      {preset && mode !== 'preview' && <div className={s.actions}>
        <Button size="small" onClick={() => switchMode('preview')}>返回预设</Button>
        <span>{preset.name} · 修订 {preset.revision}</span>
      </div>}
      {mode === 'remove' && <Alert type="warning" title="删除后无法再从此预设追加入口或导入关联规则。已复制的执行链和已有规则继续保留。" />}
      {(snapshot || mode === 'rename') && <>
        {snapshot && <div className={s.note}>保存「{name}」草稿修订 {target.revision} 中的完整路径。入口暂停，预设本身无法运行。
          {mode === 'replace' && <div className={s.problem}>将替换原有入口和上游关联，读取权限跟随当前执行链。已追加的内容不会改变。</div>}
        </div>}
        <div className={s.fields}>
          <label className={s.field}>预设名称<Input aria-label="预设名称" maxLength={100} value={label} onChange={e => rename(e.target.value)} /></label>
          <label className={s.field}>说明<Input aria-label="预设说明" maxLength={400} value={description} onChange={e => describe(e.target.value)} /></label>
        </div>
      </>}
      {part && starts.length > 1 && <div className={s.field}>执行入口
        <Select mode="multiple" aria-label="预设执行入口" value={entries} onChange={ids => { choose(ids); link([]) }}
          options={starts.map(n => ({ value: n.id, label: n.label ? n.label + ' · ' + n.id : n.id }))} />
      </div>}
      {snapshot && !!dependencies.length && <div className={s.field}>可选的上游关联
        <Select mode="multiple" aria-label="预设上游关联" placeholder="按需保留，使用时单独导入为停用规则" value={links} onChange={link}
          options={dependencies.map(r => ({ value: r.id, label: dependencyText(r.spec, project) + ' · 规则修订 ' + r.revision }))} />
      </div>}
      {problem && <Alert type="warning" title={problem} />}
      {notice && <Alert type="error" title={notice} />}
      {part?.draft && !problem && <div className={s.stack}>
        <strong>核对 {entries.length} 个入口 · {part.draft.nodes.length} 个节点</strong>
        {mode === 'preview' && <div>保留已绑定的项目资源与修订。追加后可在节点中改选，入口默认暂停，不自动保存或执行。</div>}
        <Bindings draft={part.draft} project={project} />
        {mode === 'preview' && preset?.rules.filter(r => entries.includes(r.entry)).map((r, i) =>
          <div key={i}>上游关联 · {dependencyText(r, project)} · 发布后可另行导入</div>)}
        <Canvas draft={part.draft} catalog={catalog} />
      </div>}
    </div>
  </EditorModal>
}

function Bindings({ draft, project }: { draft: GraphDraft; project: ChainScope }) {
  if (project.loading) return <span>正在读取项目配置…</span>
  return projectPlan(draft.nodes, project).map(({ node, profile, target, input, issue }) =>
    <div className={s.note} key={node.id}>{node.label || node.id}
      {profile && <> · {profile.name} · 修订 {profile.revision} · {project.machineName(profile.machine)}</>}
      {target && <> · {targetLabel(target, project)} · 修订 {target.revision}</>}
      {input?.from && <> · 运行时输入 {input.from}.{input.port}</>}
      {issue && <div className={s.problem}>{issue}</div>}
    </div>)
}
