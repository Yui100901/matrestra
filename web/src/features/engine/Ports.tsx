import { useContext } from 'react'
import { ProductChoice } from './ArtifactBuildPicker'
import { useQuery } from '../../patterns/useQuery'
import { PageLink } from '../../patterns/Navigation'
import { pin, ProjectScope, targetLabel } from './ProjectScope'
import { portName, productPort } from '../../api/productPorts'
import { outputChoices, profilePin, referencedProfiles, shell } from './products'
import { ImageProductSelect } from './ImageProductFields'
import { ComposeDetails, useStackDefinition } from './ComposeDetails'
import { dockerBinding, hostLabel, hostPin, imageSteps, locationFields } from './dockerSteps'
import CopyableID from '../../patterns/CopyableID'
import { Button, Checkbox, Input, InputNumber, Select } from 'antd'
import { features } from '@features'
import type { Client } from '../../api/client'
import type { Context } from '../account/Workspace'
import type { GraphInput, GraphNode, GraphPort, GraphValue, StepSpec } from '../../api/generated'
import { Series } from '../../patterns/Series'
import { channels, named, safePort, selected, specFor, valid } from './model'
import s from '../../patterns/Fields.module.css'
import c from './Editor.module.css'

const kinds: Record<string, string> = { text: '文本', number: '数值', boolean: '布尔', select: '选项', credential: '凭据引用', integer: '整数', multi: '受限多选', repository: '仓库锁定版本', artifact: '历史产物' }
export const identifier = /^[a-zA-Z_][a-zA-Z0-9_-]{0,63}$/
const port = (): GraphPort => ({ name: '', label: '', kind: 'text', required: false })
const first = (p: GraphPort) => p.kind === 'multi' ? '[]' : p.kind === 'boolean' ? 'false' : p.kind === 'select' ? p.options?.[0] ?? '' : ''
const explain = (v?: string | null) => v == null ? '未填写' : v === '' ? '空字符串' : v

function Value({ port: p, label, value, set }: { port: GraphPort; label: string; value: string; set: (value: string) => void }) {
  const options = p.kind === 'boolean' ? ['true', 'false'] : p.kind === 'select' ? p.options ?? [] : null
  return <div className={s.field}>
    {p.kind === 'multi' ? <Select aria-label={label} mode="multiple" maxCount={p.limit} options={(p.options ?? []).map(value => ({ value, label: value }))}
      value={selected(value) ?? []} onChange={items => set(JSON.stringify(items))} /> : options ? <Select aria-label={label} options={options.map(value => ({ value, label: value }))} value={value || undefined} onChange={set} /> :
      <Input aria-label={label} autoComplete="off" value={value} maxLength={1024} onChange={e => set(e.target.value)}
        placeholder={p.kind === 'credential' ? '引用标识@版本' : ['repository', 'artifact'].includes(p.kind) ? '填写版本标识' : ['number', 'integer'].includes(p.kind) ? '例如 0' : '空字符串'} />}
    {p.kind === 'credential' && <span className={s.muted}>仅使用受控引用标识和版本，请勿输入秘密。</span>}
    {!valid(p, value) && <span className={c.issue}>请检查{kinds[p.kind]}的取值、长度与必填要求。</span>}
  </div>
}

export function Ports({ label, ports, set, entry }: {
  label: string; ports: GraphPort[]; set: (values: GraphPort[]) => void; entry?: Context
}) {
  const project = useContext(ProjectScope)
  const SettingBinding = features.find(v => v.id === 'engine')?.SettingBinding
  return <Series label={label} items={ports} limit={32} template={port} change={set}>
    {(p, change, i) => <>
      <label className={s.field}>标识<Input aria-label={label + i + '标识'} maxLength={64} value={p.name} onChange={e => change({ ...p, name: e.target.value })} /></label>
      {(!identifier.test(p.name) || ports.some((q, j) => i !== j + 1 && p.name === q.name)) && <span className={c.issue}>请输入唯一的英文标识，首字符使用字母或下划线。</span>}
      {!safePort(p) && <span className={c.issue}>MATRESTRA_ 前缀为系统保留，敏感参数须使用凭据引用。</span>}
      <label className={s.field}>显示名<Input aria-label={label + i + '显示名'} maxLength={100} value={p.label} onChange={e => change({ ...p, label: e.target.value })} /></label>
      <label className={s.field}>类型<Select aria-label={label + i + '类型'} options={named(kinds)} value={p.kind}
        disabled={!!p.setting} onChange={kind => change({ ...p, kind, product: undefined, limit: kind === 'multi' ? 1 : undefined, options: undefined, default: undefined })} /></label>
      {(p.kind === 'select' || p.kind === 'multi') && <label className={s.field}>备选项（按回车添加）<Select aria-label={label + i + '备选项'} mode="tags" maxCount={32} value={p.options ?? []} onChange={options => change({ ...p, options })} /></label>}
      {p.kind === 'multi' && <label className={s.field}>最多可选<InputNumber aria-label={label + i + '多选上限'} min={1} max={p.options?.length || 1}
        precision={0} value={p.limit} onChange={limit => change({ ...p, limit: limit ?? 1 })} /></label>}
      <Checkbox checked={p.required} onChange={e => change({ ...p, required: e.target.checked })}>必填</Checkbox>
      {entry && p.kind === 'artifact' && project?.canReadArtifacts && <ProductChoice client={entry.client}
        projectId={project.id} value={p.product ?? undefined} label={label + i + '项目产物'} change={product => change({ ...p, product })} />}
      {entry && SettingBinding && ['text', 'number', 'boolean'].includes(p.kind) &&
        <SettingBinding context={entry} port={p} change={change} />}
      {entry && !SettingBinding && p.setting && <span>配置引用不可用，无法发布此参数。</span>}
      {entry && !p.setting && <>
        <Checkbox checked={p.default != null} onChange={e => change({ ...p, default: e.target.checked ? first(p) : undefined })}>设置默认值</Checkbox>
        {p.default != null && (project && p.kind === 'repository'
          ? project.renderResource(p, p.default || undefined, value => change({ ...p, default: value ?? '' }), false)
          : <Value port={p} label={label + i + '默认值'} value={p.default} set={v => change({ ...p, default: v })} />)}
        {p.kind === 'repository' && project?.addRepository && <Button size="small"
          onClick={() => project.addRepository?.(value => change({ ...p, default: value }))}>添加项目仓库并设置默认提交</Button>}
        <label className={s.field}>可覆盖来源<Select aria-label={label + i + '覆盖来源'} mode="multiple" options={named(channels)}
          placeholder="沿用入口允许来源" value={p.overrides ?? []} onChange={overrides => change({ ...p, overrides })} /></label>
      </>}
    </>}
  </Series>
}

export function Bindings({ client, n, ports, nodes, catalog, update }: {
  client: Client
  n: GraphNode; ports: GraphPort[]; nodes: GraphNode[]; catalog: StepSpec[]; update: (inputs: GraphInput[]) => void
}) {
  const project = useContext(ProjectScope)
  const inputs = n.inputs ?? []
  const docker = project && imageSteps.some(([key]) => key === n.type) &&
    !inputs.some(i => locationFields.includes(i.name) && i.from)
  const managed = n.type === 'containers.compose'
  const candidates = (managed ? project?.stackTargets : project?.docker) ?? []
  const stack = useStackDefinition(client, n, project?.id)
  const host = docker && project && candidates.find(h => inputs.some(i => i.name === 'target' && i.value === hostPin(h)) &&
    inputs.some(i => i.name === 'project' && i.value === project.id) && inputs.some(i => i.name === 'platform' && i.value === h.platform))
  const profiles = referencedProfiles(nodes, catalog)
  const active = features.some(item => item.id === 'delivery') && profiles.length > 0 && (shell(n) || ports.some(p => p.kind === 'artifact'))
  const result = useQuery(client, 'deliveryBuildProducts', { profiles }, active)
  const current = result.data?.find(row => row.profile === profilePin(n))
  const dynamic = nodes.filter(v => shell(v) && v.id !== n.id && !profilePin(v) && specFor(v, catalog))
  return <>
    {active && <div className={s.note}>
      {result.error ? result.error : !result.data ? '正在读取可见产物…' :
        current ? '配置产物 · ' + (current.products.map(p => p.name).join('、') || '不导出') :
        result.data.length < profiles.length ? '部分配置版本不可用或没有读取权限，请核对构建步骤。' : '按名称选择已登记的构建产物。'}
      <Button size="small" onClick={result.reload}>刷新可见产物</Button>
    </div>}
    {docker && project && <div className={s.field}>
      <span>项目 Docker 服务器</span>
      <Select aria-label="项目 Docker 服务器" value={host ? hostPin(host) : undefined}
        showSearch={{ optionFilterProp: 'label' }} placeholder={managed ? "选择项目服务" : "选择测试服务器"} loading={project.dockerLoading}
        options={candidates.map(h => ({ value: hostPin(h), label: hostLabel(h) }))}
        onChange={v => update([...dockerBinding(project.id, candidates.find(h => hostPin(h) === v)),
          ...inputs.filter(i => !locationFields.includes(i.name))])} />
      {host && <div>{host.registry ? '镜像仓库 · ' + host.registry : '未配置镜像仓库'}</div>}
      {!host && !project.dockerLoading && <span role="alert">{managed ? "请选择有发布权限的项目服务。" : "请绑定当前项目中支持镜像操作的测试服务器。"}换机或修订变化后请重新选择。</span>}
      {n.type === 'containers.build' && <div>镜像构建需要与所选平台匹配的可执行文件产物。</div>}
      {n.type === 'containers.dockerfile' && <div>选择与目标平台匹配的目录产物。上下文填 . 或产物内子目录，Dockerfile 路径相对上下文。经典构建器的 RUN 指令无网络。</div>}
      <div className={s.actions}>
        <Button size="small" onClick={project.refresh}>刷新项目资源</Button>
        {host ? <PageLink to="images" params={{ project: project.id, target: host.targetId }} label="查看服务器镜像" newTab /> :
          <PageLink to="servers" label="管理服务器" newTab />}
      </div>
    </div>}
    {managed && project && <div className={s.note}>
      {stack.data ? <ComposeDetails value={stack.data} /> : stack.error || '使用 Docker 预设导入清单，或填写现有清单编号。'}
    </div>}
    {ports.map((p, i) => {
      if (docker && locationFields.includes(p.name)) return null
      const binding = inputs.find(v => v.name === p.name)
      if (managed && project && /^image[0-9]+$/.test(p.name)) {
        const service = stack.data?.services[Number(p.name.slice(5)) - 1]
        if (!service && !binding) return null
        if (service) p = { ...p, label: service.name + ' 镜像摘要', required: true }
      }
      const set = (v?: GraphInput) => update([...inputs.filter(x => x.name !== p.name), ...(v ? [v] : [])])
      if (project && n.type === 'containers.record' && p.name === 'product') {
        return <ImageProductSelect key={p.name} required client={client} projectId={project.id}
          value={binding?.value ?? undefined} change={value => set(value ? { name: p.name, value } : undefined)} />
      }
      const image = n.type === 'containers.build'
      const directory = n.type === 'containers.dockerfile' || n.type === 'delivery.shell' && p.name === 'workspace'
      const groups = image || directory ? result.data?.map(v => ({ ...v, products: v.products.filter(p => p.kind === (directory ? 'directory' : 'file')) })) : result.data
      const references = outputChoices(nodes.filter(v => v.id !== n.id), catalog, p, binding, groups)
      const isProduct = p.kind === 'artifact'
      const parameter = isProduct && dynamic.find(v => v.id === binding?.from && binding.port?.startsWith('product_'))
      const mode = parameter ? 'dynamic:' + parameter.id : binding ? binding.value != null ? 'literal' : binding.from + '.' + binding.port : 'absent'
      const missing = isProduct && binding?.from && !parameter && !references.some(v => v.value === mode) && (!active || result.data || result.error)
      const build = n.type === 'delivery.shell' && p.name === 'profile'
      const deploy = n.type === 'delivery.deploy' && p.name === 'target'
      if (project && (build || deploy) && !binding?.from) {
        const label = build ? '构建配置' : '部署服务'
        const profile = project.profiles.find(v => pin(v) === binding?.value)
        const latest = (build ? project.profiles : project.targets).find(v => v.id === binding?.value?.split('@')[0])
        const options = build ? project.profiles.map(v => ({ value: pin(v), label: v.name + ' · ' + project.machineName(v.machine) + ' · 修订 ' + v.revision })) :
          project.targets.map(v => ({ value: pin(v), label: targetLabel(v, project) + ' · 修订 ' + v.revision }))
        return <div className={s.field} key={p.name}>
          <span>{label} · 必填</span>
          <Select aria-label={'项目' + label} allowClear showSearch={{ optionFilterProp: 'label' }}
            value={binding?.value || undefined} options={options} placeholder={'选择当前项目的' + label}
            onChange={value => set(value ? { name: p.name, value } : undefined)} />
          {binding?.value && !options.some(v => v.value === binding.value) && <span role="alert">原绑定已过期或不可见，请重新选择。</span>}
          {latest && pin(latest) !== binding?.value && <div className={s.note}>
            <strong>{latest.name} · 新修订 {latest.revision}</strong>
            <div>{project.machineName(latest.machine)}</div>
            {'path' in latest ? <div>{latest.stage === 'production' ? '生产' : '测试'} · {latest.path}</div> :
              latest.script && <details><summary>核对新脚本</summary><pre className={s.wrap}>{latest.script}</pre></details>}
            <Button size="small" onClick={() => set({ name: p.name, value: pin(latest) })}>更新到此修订</Button>
          </div>}
          {build && profile && <>
            <div>{project.machineName(profile.machine)} · {profile.timeout} 秒</div>
            {profile.script && <details><summary>查看构建脚本</summary><pre className={s.wrap}>{profile.script}</pre></details>}
          </>}
          <div className={s.actions}>
            {build ? project.renderProfile?.(profile, value => set({ name: p.name, value })) :
              project.addService ? <Button size="small" onClick={() => project.addService?.(v => set({ name: p.name, value: pin(v) }))}>添加项目服务</Button> :
              <a href={'/console/projects?tab=delivery&project=' + encodeURIComponent(project.id) + '&panel=services'}
                target="_blank" rel="noopener noreferrer">在新标签页管理部署服务</a>}
            <Button size="small" onClick={project.refresh}>刷新项目资源</Button>
          </div>
        </div>
      }
      return <div className={s.field} key={i}>
        <span>{p.label || p.name} · {kinds[p.kind]}{p.required && ' · 必填'}</span>
        <Select aria-label={'绑定 ' + p.name} value={mode} showSearch={isProduct ? { optionFilterProp: 'label' } : false} options={[
          { value: 'absent', label: p.default == null ? '未填写' : '默认 · ' + explain(p.default) },
          { value: 'literal', label: '固定值' }, ...references,
          ...(isProduct ? dynamic.map(v => ({ value: 'dynamic:' + v.id, label: v.id + ' → 按产物名称绑定' })) : []),
          ...(missing ? [{ value: mode, label: '待修复 · ' + mode, disabled: true }] : []),
        ]} onChange={key => {
          if (key === 'absent') set()
          else if (key === 'literal') set({ name: p.name, value: first(p) })
          else if (isProduct && dynamic.some(v => key === 'dynamic:' + v.id)) set({ name: p.name, from: key.slice(8), port: productPort('') })
          else { const ref = references.find(v => v.value === key); if (ref) set({ name: p.name, from: ref.from, port: ref.port }) }
        }} />
        {missing && <span role="alert">产物 {portName(binding?.port) ?? binding?.port} 已失效或不可见，请核对配置并重新选择此输入。</span>}
        {parameter && <label className={s.field}>运行时产物名称<Input aria-label={'绑定产物名称 ' + p.name} maxLength={40}
          value={binding?.port?.slice(8, -3) ?? ''} onChange={e => set({ name: p.name, from: parameter.id, port: productPort(e.target.value) })} />
          {!portName(binding?.port) && <span>请输入以小写字母开头的产物名称，可含数字和下划线。</span>}</label>}
        {binding?.value != null && (project?.renderResource(p, binding.value || undefined, value => set({ name: p.name, value: value || '' }), false, image, undefined, directory)
          || <Value port={p} label={'固定值 ' + p.name} value={binding.value} set={value => set({ name: p.name, value })} />)}
        {project?.addRepository && n.type === 'delivery.shell' && p.name === 'repository' && !binding?.from &&
          !inputs.some(i => i.name === 'workspace') && <Button size="small"
            onClick={() => project.addRepository?.(value => set({ name: p.name, value }))}>添加项目仓库并固定提交</Button>}
      </div>
    })}
    {inputs.map((v, i) => !ports.some(p => p.name === v.name) && <div className={s.row} key={i}>
      <span>已失效的输入 · {v.name}</span><Button onClick={() => update(inputs.filter((_, j) => j !== i))}>移除绑定</Button>
    </div>)}
  </>
}

export function PinnedInputs({ client, nodes }: { client: Client; nodes: GraphNode[] }) {
  const Pins = features.find(v => v.id === 'engine')?.SettingPins
  const pins = nodes.filter(n => n.type === 'engine.start').flatMap(n => (n.parameters ?? [])
    .filter(p => p.setting && ['text', 'number', 'boolean'].includes(p.kind) && safePort(p))
    .map(port => ({ entry: n.id, port })))
  if (!pins.length) return null
  if (!Pins) return <div className={s.note}>当前安装无法读取固定配置。</div>
  // Limit every lookup to at most one full entry's worth of references.
  return <>{Array.from({ length: Math.ceil(pins.length / 32) }, (_, i) =>
    <Pins key={i} client={client} pins={pins.slice(i * 32, i * 32 + 32)} />)}</>
}

export function Parameters({ ports, source, inputs, set, renderResource }: {
  ports: GraphPort[]; source: string; inputs: GraphValue[]; set: (v: GraphValue[]) => void
  renderResource?: (port: GraphPort, value: string | undefined, change: (v?: string) => void) => React.ReactNode
}) {
  return <>{ports.map(p => {
    if (p.setting) return <div className={s.note} key={p.name}>
      <strong>{p.label || p.name} · {kinds[p.kind]}</strong>
      <div>固定配置 v{p.setting.version} · <CopyableID value={p.setting.id} label="复制配置编号" /></div>
      由执行人权限读取，不可覆盖。
    </div>
    const value = inputs.find(v => v.name === p.name)
    const change = (v?: string) => set([...inputs.filter(i => i.name !== p.name), ...(v != null ? [{ name: p.name, value: v }] : [])])
    const allowed = !p.overrides?.length || p.overrides.includes(source)
    const resource = allowed && renderResource?.(p, value?.value, change)
    return <div key={p.name} className={s.note}>
      <div className={s.field}>
        <strong>{p.label || p.name} · {kinds[p.kind]} · {p.required ? '必填' : '可选'}</strong>
        <span>默认值　{explain(p.default)}</span>
        {resource || (allowed ? <Checkbox checked={!!value} onChange={e => change(e.target.checked ? first(p) : undefined)}>填写 {p.name}</Checkbox> : <span>此来源不可覆盖</span>)}
        {!resource && value && allowed && <Value port={p} label={'参数 ' + p.name} value={value.value} set={change} />}
      </div>
    </div>
  })}</>
}
