import { useEffect, useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { Client } from '../../api/client'
import type { ContainerHost, GraphDraft, GraphNode, StepSpec } from '../../api/generated'
import EditorModal from '../../patterns/EditorModal'
import { useQuery } from '../../patterns/useQuery'
import ComposeSource from './ComposeSource'
import type { Reader } from './composePlan'
import { actions, availableHost, dockerPreset, imagesFor, imageStep, settings, type Settings } from './dockerPresets'
import { hostLabel, hostPin } from './dockerSteps'
import { named } from './model'
import type { ChainScope } from './ProjectScope'
import s from '../../patterns/Fields.module.css'

type Context = { client: Client; project: ChainScope; busy: boolean }
export function useComposeReader(enabled: boolean) {
  const [reader, ready] = useState<Reader>()
  useEffect(() => {
    if (!enabled) return
    let active = true
    void import('yaml').then(module => { if (active) ready(module) }, () => { if (active) ready(null) })
    return () => { active = false }
  }, [enabled])
  return reader
}

type Props = Context & {
  form: Settings; update: (next: Settings) => void; host?: ContainerHost
  result: ReturnType<typeof dockerPreset>; previous?: boolean; built?: boolean
}

export function DockerPresetFields({ client, project, busy, form, update, host, result, previous, built }: Props) {
  const patch = (change: Partial<Settings>) => update({ ...form, ...change })
  const [lookup, load] = useState('')
  const key = host && availableHost(project.id, host) ? JSON.stringify(host) : ''
  const local = result.needImage && !built && form.source === 'local'
  const inventory = useQuery(client, 'containerInventory', {
    projectId: project.id, targetId: host?.targetId ?? '', revision: host?.revision ?? 0,
  }, !!key && lookup === key && (local || result.variables.length > 0), key)
  const images = host && inventory.data && imagesFor(host, inventory.data)
  const choose = (name: string, change: (digest: string) => void) => images?.length ?
    <Select aria-label={name} showSearch={{ optionFilterProp: 'label' }} disabled={busy} placeholder="按标签查找，选中后填入固定镜像 ID"
      options={images} value={undefined} onChange={change} /> : null
  const options = [
    ...(previous ? [{ value: 'previous', label: '上一步的镜像' }] : []),
    { value: 'artifact', label: '用项目可执行产物构建' },
    { value: 'local', label: '目标服务器已有镜像' },
    ...(form.action !== 'push' && host?.registry ? [{ value: 'pull', label: '从绑定私库按摘要拉取' }] : []),
  ]
  return <div className={s.stack}>
    {form.action === 'compose' && <ComposeSource key={project.id} client={client} projectId={project.id} busy={busy}
      value={form.manifest} change={manifest => patch({ manifest, group: undefined })} />}
    {key && (local || result.variables.length > 0) && <div className={s.actions}>
      <Button size="small" disabled={busy} loading={lookup === key && !inventory.data && !inventory.error}
        onClick={() => lookup === key ? inventory.reload() : load(key)}>{lookup === key ? '刷新目标机镜像' : '读取目标机镜像'}</Button>
      {inventory.error && <span className={s.problem}>{inventory.error}</span>}
      {inventory.data && !images && <span className={s.problem}>目标配置发生变化，请重新选择。</span>}
      {images && !images.length && <span>没有与目标平台匹配的镜像。</span>}
    </div>}
    {result.needImage && !built && <>
      <div className={s.fields}>
        <div className={s.field}>镜像来源
          <Select aria-label="Docker 镜像来源" disabled={busy} value={form.source} options={options}
            onChange={source => patch({ source, digest: '', artifact: undefined })} />
        </div>
        {['pull', 'local'].includes(form.source) && <label className={s.field}>
          {form.source === 'pull' ? '私库清单摘要' : '目标服务器镜像 ID'}
          <Input aria-label="Docker 镜像摘要" disabled={busy} value={form.digest} placeholder="sha256:…"
            onChange={e => patch({ digest: e.target.value.trim() })} />
        </label>}
      </div>
      {local && choose('选择目标机镜像', digest => patch({ digest }))}
      {form.source === 'artifact' && <div className={s.field}>构建来源 · 当前项目可执行产物
        {project.renderResource({ name: 'image', kind: 'artifact', label: '可执行产物', required: true },
          form.artifact, artifact => patch({ artifact }), busy, true)}
      </div>}
    </>}
    {result.variables.map(key => <div key={key} className={s.field}>镜像组 · {key}
      <Input aria-label={'镜像组 ' + key} disabled={busy} value={form.group?.[key] ?? ''} placeholder="目标机的 sha256 镜像 ID 或绑定私库路径@sha256:摘要"
        onChange={e => patch({ group: { ...form.group, [key]: e.target.value.trim() } })} />
      {choose('为 ' + key + ' 选择目标机镜像', digest => patch({ group: { ...form.group, [key]: digest } }))}
    </div>)}
    {form.action === 'deploy' && <label className={s.field}>新容器名称
      <Input aria-label="新容器名称" value={form.name} maxLength={120} disabled={busy} onChange={e => patch({ name: e.target.value })} />
    </label>}
    {form.action === 'push' && <label className={s.field}>发布标签
      <Input aria-label="推送镜像标签" value={form.tag} maxLength={128} disabled={busy} onChange={e => patch({ tag: e.target.value })} />
    </label>}
    {host && <div className={s.note}>
      <strong>{hostLabel(host)}</strong>
      {host.registry && <div>绑定私库 · {host.registry}</div>}
      {form.action === 'push' ? <div>运行时会写入此标签，请核对私库与目标版本。</div> :
        <div>镜像需内置健康检查且未声明数据卷。只新建隔离测试容器，遇到同名容器或健康检查失败会停止，已创建的容器保留。</div>}
      {(built || form.source === 'artifact') && result.needImage && <div>使用可执行文件配方时，原件需与目标平台匹配、能独立启动，并支持 /app health 健康检查。</div>}
      {result.services.map((v, i) => <div className={s.row} key={v.key}>
        <strong>{i + 1}. {v.key} → {v.name}</strong>
        <span className={s.code}>{v.image}</span>
        {!!v.after.length && <span>依赖 {v.after.join('、')}</span>}
      </div>)}
    </div>}
    {result.error && <Alert type="warning" title={result.error} />}
  </div>
}

type DialogProps = Context & {
  draft: GraphDraft; selected?: GraphNode; catalog: StepSpec[]
  close: () => void; edit: (draft: GraphDraft, selected: string) => void
}

export default function DockerPresetDialog({ client, project, busy, draft, selected, catalog, close, edit }: DialogProps) {
  const fallback = draft.nodes.filter(n => n.type === 'engine.end')
  const anchor = selected ?? (fallback.length === 1 ? fallback[0] : undefined)
  const links = draft.edges.map((e, value) => ({ value, label: e.from + (e.when ? ' [' + e.when + ']' : '') + ' → ' + e.to }))
  const near = links.filter(({ value }) => (anchor?.type === 'engine.end' ? draft.edges[value]?.to : draft.edges[value]?.from) === anchor?.id)
  const [index, insert] = useState(near.length === 1 ? near[0]!.value : links.length === 1 ? 0 : -1)
  const [binding, select] = useState('')
  const [form, update] = useState(() => settings())
  const targets = project.docker.filter(h => availableHost(project.id, h))
  const host = targets.find(h => hostPin(h) === binding)
  const left = (position: number) => draft.nodes.find(n => n.id === draft.edges[position]?.from)
  function reset(position: number, pin: string) {
    insert(position)
    select(pin)
    const previous = imageStep(left(position), project.id, targets.find(h => hostPin(h) === pin))
    update({ ...form, source: previous ? 'previous' : 'local', digest: '', group: undefined })
  }
  const reader = useComposeReader(form.action === 'compose')
  const result = dockerPreset({ draft, index, project: project.id, host, catalog, form, reader })
  return <EditorModal width={790} title="插入 Docker 预设" onCancel={close}
    footer={<div className={s.actions}>
      <Button onClick={close}>取消</Button>
      <Button type="primary" disabled={!result.draft || busy} onClick={() => {
        if (result.draft && result.first) { edit(result.draft, result.first); close() }
      }}>插入画布</Button>
    </div>}>
    <div className={s.stack}>
      <div className={s.fields}>
        <div className={s.field}>预设操作
          <Select aria-label="Docker 预设操作" value={form.action} disabled={busy} options={named(actions)}
            onChange={action => update({ ...form, action, source: action === 'push' && form.source === 'pull' ? 'local' : form.source })} />
        </div>
        <div className={s.field}>插入位置
          <Select aria-label="Docker 插入位置" options={links} value={index >= 0 ? index : undefined} disabled={busy}
            placeholder="选择连线" onChange={v => reset(v, binding)} />
        </div>
      </div>
      <div className={s.field}>Docker 服务器
        <Select aria-label="Docker 预设服务器" disabled={busy} loading={project.dockerLoading}
          value={host && binding} placeholder="选择测试服务器" showSearch={{ optionFilterProp: 'label' }}
          options={targets.map(h => ({ value: hostPin(h), label: hostLabel(h) }))} onChange={v => reset(index, v)} />
      </div>
      <DockerPresetFields client={client} project={project} busy={busy} form={form} update={update} host={host}
        result={result} previous={imageStep(left(index), project.id, host)} />
      {result.draft && <span>将在所选连线上插入 {result.draft.nodes.length - draft.nodes.length} 个可编辑节点，保存草稿后再预检和发布。</span>}
    </div>
  </EditorModal>
}
