import { useState } from 'react'
import { Alert, Button, Input, Segmented, Select } from 'antd'
import { AppstoreAddOutlined, ForkOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { GraphDraft, GraphNode, GraphSummary, GraphTemplatePoint, StepSpec } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import EditorModal from '../../patterns/EditorModal'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { append, specFor, title } from './model'
import { asTemplate, extract } from './fragments'
import type { ChainScope } from './ProjectScope'
import Canvas from './Canvas'
import CrossProjectTemplate from './CrossProjectTemplate'
import s from '../../patterns/Fields.module.css'

type Props = {
  addFlow?: () => void
  client: Client; project: ChainScope; draft: GraphDraft; name: string; catalog: StepSpec[]; selected?: GraphNode
  busy: boolean; create: boolean; edit: (next: GraphDraft, id: string) => void; saved: (notice: string) => void
  target: GraphTemplatePoint; unavailable: boolean
  appended: (summary: GraphSummary, added: GraphDraft) => void
}

export default function ProjectTemplates(props: Props) {
  const [mode, show] = useState<'extract' | 'append' | 'save' | 'cross'>()
  const [docker, openDocker] = useState(false)
  return <div className={s.actions}>
    {props.addFlow && <Button size="small" disabled={props.busy} onClick={props.addFlow}>添加执行流</Button>}
    {props.project.renderDockerPreset && (props.project.docker.length > 0 || !!props.project.stackTargets?.length) &&
      <Button size="small" disabled={props.busy || !props.draft.edges.length} onClick={() => openDocker(true)}>Docker 预设</Button>}
    {docker && props.project.renderDockerPreset?.(props.draft, props.selected, props.busy, props.edit, () => openDocker(false))}
    <Button size="small" disabled={props.busy || !props.project.graphs.length} icon={<AppstoreAddOutlined />} onClick={() => show('append')}>复用项目链</Button>
    {props.create && <>
      <Button size="small" disabled={props.busy || !props.draft.nodes.length} onClick={() => show('save')}>另存为预设</Button>
      <Button size="small" disabled={props.busy || !props.draft.nodes.length} icon={<ForkOutlined />} onClick={() => show('extract')}>提取子流</Button>
    </>}
    {mode === 'cross' ? <CrossProjectTemplate {...props} close={() => show(undefined)}
      scope={busy => <ScopeSwitch cross disabled={busy} change={() => show('append')} />} /> :
      mode && <TemplateDialog {...props} mode={mode} cross={() => show('cross')} close={() => show(undefined)} />}
  </div>
}

function ScopeSwitch({ cross, disabled, change }: { cross?: boolean; disabled: boolean; change: () => void }) {
  return <div><Segmented aria-label="选择项目范围" disabled={disabled} value={cross ? '其他项目' : '本项目'}
    options={['本项目', '其他项目']} onChange={change} /></div>
}

function TemplateDialog({ client, project, draft, name, catalog, selected, saved, edit, mode, cross, close }: Props & {
  mode: 'extract' | 'append' | 'save'; close: () => void; cross: () => void
}) {
  const reuse = mode === 'append', subset = mode === 'extract'
  const choices = draft.nodes.filter(n => n.type !== 'engine.start' && n.type !== 'engine.end')
  const [ids, choose] = useState(selected && choices.includes(selected) ? [selected.id] : [])
  const [label, rename] = useState(Array.from(name).slice(0, 90).join('') + (subset ? ' · 子流' : ' · 预设'))
  const [id, select] = useState('')
  const [requestId] = useState(newRequestId)
  const action = useAction()
  const source = useQuery(client, 'graphDetail', { id, version: 0 }, reuse && !!id)
  const extraction = subset ? extract(draft, ids, catalog) : undefined
  const imported = source.data?.projectId === project.id && source.data.id === id ? source.data.draft : undefined
  const fragment = reuse ? imported : subset ? extraction?.draft : asTemplate(draft)
  const ready = !!fragment?.nodes?.length && (reuse ? fragment.nodes.length + draft.nodes.length <= 256 &&
    fragment.nodes.every(n => specFor(n, catalog)) : !!label.trim())
  const error = action.error || source.error || extraction?.error
  function submit() {
    if (!ready || !fragment || action.busy) return
    if (reuse) {
      const next = append(draft, { nodes: fragment.nodes, edges: fragment.edges ?? [] })
      edit(next, next.nodes[draft.nodes.length]!.id)
      close()
      return
    }
    void action.run(async () => {
      await client.call('graphSave', { id: '', projectId: project.id, revision: 0, name: label.trim(), draft: fragment, requestId })
      project.refreshGraphs()
      saved('已在当前项目新建「' + label.trim() + '」草稿，原图保持不变。' +
        (subset ? '发布子流与父图后，请在子流中绑定父图的调用规则。' : '可在其他执行链中选择“复用项目链”。'))
      close()
    })
  }
  return <EditorModal width={820} title={reuse ? '复用项目链' : subset ? '选区提取子流' : '另存为项目预设'}
    onCancel={close} onOk={submit} confirmLoading={action.busy} okButtonProps={{ disabled: !ready }}
    okText={reuse ? '追加到画布' : '保存独立草稿'}>
    <div className={s.stack}>
      {reuse ? <>
        <ScopeSwitch disabled={action.busy} change={cross} />
        <label className={s.field}>项目执行链或预设
          <Select aria-label="复用执行链" options={project.graphs.map(g => ({ value: g.id, label: g.name + ' · 草稿修订 ' + g.revision }))}
            showSearch={{ optionFilterProp: 'label' }} value={id || undefined} onChange={select} />
        </label>
        <span>复制所选草稿的节点、连线与绑定，新增入口默认暂停。不会修改原图或启用触发规则。</span>
        {fragment && !ready && <Alert type="warning" title="草稿为空、步骤版本不可用或追加后超过 256 个节点。" />}
      </> : <>
        <label className={s.field}>名称<Input aria-label="新草稿名称" value={label} maxLength={100} onChange={e => rename(e.target.value)} /></label>
        {subset ? <>
          <div className={s.field}>选区
            <Select aria-label="子流步骤" mode="multiple" options={choices.map(n => ({ value: n.id, label: title(n, catalog) + ' · ' + n.id }))}
              showSearch={{ optionFilterProp: 'label' }} value={ids} onChange={choose} />
          </div>
          <span>点选画布上的处理节点。外部输入会转为入口参数，下游引用会转为命名输出。调用子流只负责启动，因此不会自动替换原步骤。</span>
          <Canvas draft={draft} catalog={catalog} marked={new Set(ids)} toggle={id => {
            if (choices.some(n => n.id === id)) choose(ids.includes(id) ? ids.filter(v => v !== id) : [...ids, id])
          }} />
          {fragment && <div>提取 {ids.length} 个步骤 · 入口参数 {fragment.nodes[0]?.parameters?.length} 项 · 输出 {fragment.nodes.at(-1)?.outputs?.length} 项</div>}
        </> : <span>预设以暂停的草稿保存在本项目中，保留已选配置和服务版本，不复制运行与触发规则。</span>}
      </>}
      {error && <Alert type={action.error || source.error ? 'error' : 'info'} title={error} />}
      {!subset && !!fragment?.nodes?.length && <Canvas key={id} draft={{ nodes: fragment.nodes, edges: fragment.edges ?? [] }} catalog={catalog} />}
    </div>
  </EditorModal>
}
