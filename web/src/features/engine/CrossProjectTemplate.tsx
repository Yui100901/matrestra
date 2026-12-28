import { useRef, useState, type ReactNode, type Ref } from 'react'
import { Alert, Button, InputNumber, Select } from 'antd'
import type { Client } from '../../api/client'
import type { GraphDraft, GraphSummary, GraphTemplateField, GraphTemplatePlan, GraphTemplatePoint,
  GraphTemplatePreview, StepSpec } from '../../api/generated'
import { productLabel, productPort } from '../../api/productPorts'
import EditorModal from '../../patterns/EditorModal'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import Canvas from './Canvas'
import { pin, targetLabel, type ChainScope } from './ProjectScope'
import { bindingValue, selectBinding, templatePlan, templateReady, type Choices } from './templatePlan'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client
  project: ChainScope
  catalog: StepSpec[]
  name: string
  draft: GraphDraft
  target: GraphTemplatePoint
  busy: boolean
  unavailable: boolean
  appended: (summary: GraphSummary, added: GraphDraft) => void
  scope: (busy: boolean) => ReactNode
  close: () => void
}

const roles: Record<string, string> = { profile: '构建配置与服务器', repository: '仓库锁定版本',
  target: '部署服务与服务器', product: '构建产物', artifact: '历史产物', workspace: '历史工作目录',
  variables: '变量集合', settings: '变量范围', seconds: '等待秒数' }

type FieldProps = {
  firstMissing?: Ref<HTMLDivElement>
  project: ChainScope
  field: GraphTemplateField
  values: Choices
  fields: GraphTemplateField[]
  disabled: boolean
  change: (next?: string) => void
}
function Binding({ field: f, project, values, fields, disabled, change, firstMissing }: FieldProps) {
  const role = roles[f.kind] ?? '未知输入'
  const value = values[f.key]
  const group = fields.filter(v => v.step === f.step && v.kind === f.kind)
  const title = '步骤 ' + f.step + ' · ' + role + (group.length > 1 ? ' ' + (group.indexOf(f) + 1) : '')
  let options: { label: string; value: string }[] = []
  let input: ReactNode
  let help = ''
  let problem = ''
  switch (f.kind) {
    case 'profile':
      options = project.canBuild ? project.profiles.map(p => ({ value: pin(p),
        label: p.name + ' · 修订 ' + p.revision + ' · ' + project.machineName(p.machine) })) : []
      if (!options.length) problem = project.canBuild ? '目标项目暂无可选配置，请先登记构建配置和服务器。'
        : '请核对目标项目的构建权限，恢复后刷新并清空选择。'
      break
    case 'target':
      options = project.targets.filter(t => t.stage === 'production' ? project.canExecute : project.canDeploy)
        .map(t => ({ value: pin(t), label: targetLabel(t, project) + ' · 修订 ' + t.revision }))
      if (!options.length) problem = !project.canReadArtifacts ? '请核对目标项目的产物读取权限。'
        : '没有可选的服务实例，请核对目标项目的服务配置和对应环境的部署权限。'
      break
    case 'product': {
      const profile = project.profiles.find(p => pin(p) === values[f.parent ?? ''])
      help = profile ? '仅列出' + profile.name + '提供的' + (f.productKind === 'directory' ? '目录' : '文件') + '产物。' :
        '请先选择步骤 ' + fields.find(v => v.key === f.parent)?.step + ' 的构建配置。'
      options = (profile?.products ?? []).filter(p => p.kind === f.productKind)
        .map(p => ({ value: productPort(p.name), label: productLabel(p) }))
      if (profile && !options.length) {
        problem = '所选配置没有可用的' + (f.productKind === 'directory' ? '目录' : '文件') + '产物，请改选构建配置。'
        help = ''
      }
      break
    }
    case 'repository': case 'artifact': case 'workspace': {
      const kind = f.kind === 'repository' ? 'repository' : 'artifact'
      input = project.renderResource({ kind, required: true, name: f.kind, label: title }, value, change, disabled,
        false, undefined, f.kind === 'workspace' || f.productKind === 'directory') ||
        <span className={s.problem}>没有可用的目标项目资源，请先核对权限。</span>
      if (f.productKind === 'file' && project.canReadArtifacts) help = '请选择文件原件。'
      break
    }
    case 'variables': case 'settings':
      options = f.options ?? []
      help = '仅列出包含全部 ' + f.count + ' 个同名、同类型变量的可用范围。'
      break
    case 'seconds':
      input = <InputNumber aria-label={title} min={1} max={86400} precision={0} disabled={disabled}
        value={value ? Number(value) : null} onChange={v => change(v ? String(v) : undefined)} placeholder="1 至 86400" />
      break
    default:
      problem = '当前版本不支持此绑定类型，请改选其他入口。'
  }
  return <div className={s.field} ref={firstMissing} tabIndex={-1} role="group" aria-label={title}>
    {title}
    {input ?? <Select aria-label={title} showSearch={{ optionFilterProp: 'label' }} allowClear value={value}
      onChange={change} disabled={disabled || project.loading || !options.length} options={options} placeholder={'选择' + role}
      notFoundContent="暂无可选项，请核对目标项目资源和权限" />}
    {help && <span className={s.muted}>{help}</span>}
    {!project.loading && problem && <span className={s.problem}>{problem}</span>}
  </div>
}

export default function CrossProjectTemplate({ client, project, catalog, name, draft, target, busy,
  unavailable, appended, scope, close }: Props) {
  const action = useAction()
  const [keyword, find] = useState('')
  const [source, setSource] = useState<{ id: string; name: string }>()
  const [chain, choose] = useState('')
  const [entry, select] = useState<number>()
  const [values, set] = useState<Choices>({})
  const [preview, display] = useState<{ plan: GraphTemplatePlan; result: GraphTemplatePreview }>()
  const projects = useQuery(client, 'projectSearch', { keyword, offset: 0, limit: 100 }, !unavailable)
  const all = useRead(client, 'graphList', !unavailable)
  const presets = useQuery(client, 'flowPresets', { id: source?.id ?? '' }, !!source && !unavailable)
  const graphs = source && source.id !== target.projectId ? [
    ...(all.data?.filter(v => v.projectId === source.id) ?? []).map(g => ({ ...g, key: g.id, preset: false })),
    ...(presets.data ?? []).map(p => ({ ...p, key: 'preset:' + p.id, latest: 0, preset: true })),
  ] : []
  const selected = graphs.find(g => g.key === chain)
  const query = { source: { projectId: source?.id ?? '', id: selected?.id ?? '', revision: selected?.revision ?? 0,
    latest: selected?.latest ?? 0, ...(selected?.preset && { preset: true }) }, target }
  const entries = useQuery(client, 'graphTemplateEntries', query, !!selected && !unavailable)
  const current = entries.data?.find(v => v.index === entry)
  const firstMissing = useRef<HTMLDivElement>(null)
  const missing = current?.fields.filter(field => !bindingValue(field, values)) ?? []
  const plan = templatePlan(query, current, values)
  const result = preview && JSON.stringify(plan) === JSON.stringify(preview.plan) ? preview.result : undefined
  const ready = !!result && templateReady(draft, result)
  const pending = busy || action.busy
  const disabled = !plan || unavailable || pending || project.loading || !!result && (!ready || !!action.error)
  const error = action.error || entries.error || projects.error || all.error || presets.error

  function reset(index?: number) {
    action.clear()
    select(index)
    set({})
    display(undefined)
  }
  function refresh() {
    setSource(undefined)
    find('')
    choose('')
    reset()
    projects.reload()
    void all.reload()
    project.refresh()
  }
  function submit() {
    if (!plan || disabled) return
    void action.run(async () => {
      if (!result?.fragment) {
        const v = await client.call('graphTemplatePreview', plan)
        if (!v.issues.length && !templateReady(draft, v)) throw new Error('预览信息不完整，请刷新后重新选择。')
        display({ plan, result: v })
        return
      }
      const saved = await client.call('graphTemplateAppend', { plan, digest: result.digest })
      if (saved.id !== target.id || saved.projectId !== target.projectId || saved.revision !== target.revision + 1)
        throw new Error('请刷新目标草稿，核对最新修订。')
      appended(saved, result.fragment)
      close()
    })
  }
  return <EditorModal width={850} title="复用项目链" onCancel={close} confirmLoading={pending} onOk={submit}
    okText={ready ? '确认追加并保存草稿' : '预览变更'} okButtonProps={{ disabled }}>
    <div className={s.stack}>
      <div className={s.actions}>
        {scope(pending)}
        {!unavailable && !ready && <Button disabled={pending} size="small" onClick={refresh}>刷新并清空选择</Button>}
      </div>
      {unavailable ? <Alert showIcon type="info" title="请先保存目标草稿并处理修订冲突，再从其他项目复用。" /> : <>
        <div className={s.note}>追加到 {project.name} · {name} · 草稿修订 {target.revision}
          <div>只追加选中入口。请重新选择目标项目资源，新增入口默认暂停，不继承凭据、变量值和触发规则。</div>
        </div>
        {!ready ? <>
          <div className={s.fields}>
            <div className={s.field}>来源项目
              <Select aria-label="来源项目" placeholder="搜索有权读取的项目" disabled={pending}
                showSearch={{ filterOption: false, onSearch: find }} value={source?.id}
                options={projects.data?.items.filter(p => !p.retired && p.id !== target.projectId &&
                  all.data?.some(g => g.projectId === p.id)).map(p => ({ value: p.id, label: p.name }))}
                onChange={id => { setSource(projects.data?.items.find(v => v.id === id)); choose(''); reset(); find('') }}
                labelRender={v => source?.name ?? v.label} loading={!projects.data && !projects.error || !all.data && !all.error}
                notFoundContent="未找到其他可见的项目执行链" />
              {projects.data && projects.data.total > projects.data.items.length &&
                <span className={s.muted}>目前仅筛选前 {projects.data.items.length} 个项目，请输入名称缩小范围。</span>}
            </div>
            <div className={s.field}>来源执行链或预设
              <Select aria-label="来源执行链或预设" disabled={!source || pending} placeholder="选择已保存的草稿或预设"
                showSearch={{ optionFilterProp: 'label' }} options={graphs.map(g => ({ value: g.key, label: g.name + (g.preset ? ' · 预设修订 ' : ' · 草稿修订 ') + g.revision }))}
                value={selected?.key} onChange={id => { choose(id); reset() }} />
            </div>
          </div>
          {selected && <div className={s.field}>来源入口
            <Select aria-label="来源入口" value={entry} placeholder="选择完整入口" onChange={reset}
              options={entries.data?.map(v => ({ value: v.index, label: '入口 ' + v.index + ' · ' +
                v.steps.slice(0, 6).join('、') + (v.steps.length > 6 ? '… 共 ' + v.steps.length + ' 步' : '') +
                (v.issues.length ? ' · 需调整' : '') }))} disabled={pending} notFoundContent="来源草稿没有入口" />
          </div>}
          {current && <>
            <div className={s.actions}>
              <strong className={s.grow}>重新绑定到 {project.name}</strong>
              {!current.issues.length && !!current.fields.length && <>
                <span role="status">{missing.length ? '待绑定 ' + missing.length + ' 项' : '已完成全部绑定'}</span>
                {!!missing.length && <Button size="small" disabled={pending || project.loading} onClick={() => {
                  const field = firstMissing.current
                  if (!field) return
                  field.scrollIntoView({ block: 'center' })
                  const input = field.querySelector<HTMLElement>('input:not([disabled]):not([type=hidden])') ?? field
                  input.focus({ preventScroll: true })
                }}>定位待绑定项</Button>}
              </>}
            </div>
            {current.issues.map(v => <Alert key={v} title={v} type="warning" showIcon />)}
            {current.fields.map(f => <Binding key={f.key} field={f} project={project} values={values}
              fields={current.fields} disabled={pending} firstMissing={f === missing[0] ? firstMissing : undefined}
              change={v => { set(selectBinding(current, values, f.key, v)); display(undefined); action.clear() }} />)}
          </>}
        </> : result?.fragment && <>
          <div className={s.actions}><strong>核对变更</strong>
            <Button size="small" disabled={pending} onClick={() => { display(undefined); action.clear() }}>返回修改绑定</Button>
          </div>
          <div>{source?.name} · {selected?.name} · 修订 {selected?.revision} · 入口 {entry}</div>
          <div>目标草稿修订 {target.revision} → {target.revision + 1} · 新增 {result.fragment.nodes.length} 个节点、
            {result.fragment.edges.length} 条连线。现有节点和发布版保持不变。</div>
          {result.changes.map((v, i) => <div className={s.code} key={i}>{v}</div>)}
          <Canvas draft={result.fragment} catalog={catalog} />
        </>}
        {result?.issues.map(v => <Alert key={v} title={v} type="warning" showIcon />)}
        {error && <Alert type="error" showIcon title={error}
          description="请核对两端项目权限、草稿修订和目标资源版本。若提交结果不明，请先刷新目标草稿，避免重复追加。" />}
      </>}
    </div>
  </EditorModal>
}
