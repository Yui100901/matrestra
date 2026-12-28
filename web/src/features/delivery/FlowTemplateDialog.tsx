import { useState } from 'react'
import { Alert, Button, ConfigProvider, Input, Radio, Select } from 'antd'
import type { Client } from '../../api/client'
import type { GraphDraft, ProjectService } from '../../api/generated'
import EditorModal from '../../patterns/EditorModal'
import { useAction } from '../../patterns/useAction'
import Canvas from '../engine/Canvas'
import { pin, targetLabel, type ChainScope } from '../engine/ProjectScope'
import { projectPlan, resourceSelections } from '../engine/projectPlan'
import { emptyRoute, flowInput, flowProducts, flowTargets, flowTemplate, initialFlow, recipes,
  type FlowRecipe, type FlowSelection } from './flowTemplate'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client; scope: ChainScope; services: ProjectService[]; draft: GraphDraft
  edit: (next: GraphDraft, id: string) => void; examples: () => void; close: () => void
}

export default function FlowTemplateDialog({ client, scope, services, draft, edit, examples, close }: Props) {
  const [v, set] = useState(() => initialFlow(!scope.canBuild ? 'HISTORY_DEPLOY' :
    scope.canDeploy || scope.canExecute ? 'BUILD_DISTRIBUTE' : 'BUILD_ONLY'))
  const [preview, show] = useState<{ draft: GraphDraft; resources: React.ReactNode }>()
  const [expanded, expand] = useState(false)
  const { run, busy, error, clear } = useAction()
  const current = flowTemplate(scope, services, draft, v)
  const productChoices = flowProducts(scope, v)
  const input = flowInput(v)
  const parallel = v.recipe === 'PARALLEL_DEPLOY'
  const history = v.recipe === 'HISTORY_DEPLOY'
  const ready = preview && JSON.stringify(preview.draft) === JSON.stringify(current.added)
  function update(change: Partial<FlowSelection>) {
    clear(); show(undefined); set({ ...v, ...change })
  }
  function route(i: number, value: Partial<FlowSelection['routes'][number]>) {
    update({ routes: v.routes.map((r, index) => i === index ? { ...r, ...value } : r) })
  }
  function build(i: number, value: string) {
    if (i < 0) { update({ check: value, checkInput: '' }); return }
    const prior = v.builds[i] + '/'
    update({ builds: v.builds.map((id, index) => i === index ? value : id),
      checkInput: v.checkInput.startsWith(prior) ? '' : v.checkInput,
      routes: v.routes.map(r => r.product.startsWith(prior) ? emptyRoute() : r) })
  }
  function profile(i: number, label: string) {
    const value = i < 0 ? v.check : v.builds[i]
    const selected = scope.profiles.find(p => pin(p) === value)
    return <div key={i} className={s.field}>
      <label>{label}</label>
      <Select aria-label={label} value={value || undefined} showSearch={{ optionFilterProp: 'label' }}
        placeholder={i < 0 ? '不加检查，全部构建成功后部署' : '选择构建配置'} allowClear={i < 0}
        options={scope.profiles.filter(p => p.projectId === scope.id).map(p => ({
          value: pin(p), label: p.name + ' · ' + scope.machineName(p.machine) + ' · 修订 ' + p.revision,
          disabled: i >= 0 && pin(p) !== value && v.builds.includes(pin(p)),
        }))} onChange={id => build(i, id ?? '')} />
      {scope.renderProfile && <details><summary>管理构建配置</summary>
        <div className={s.actions}>{scope.renderProfile(selected, value => build(i, value))}</div>
      </details>}
    </div>
  }
  async function submit() {
    if (!current.next || !current.added || busy) return
    const id = scope.id
    const targets = v.routes.length ? await client.call('deployTargets', { id }) : undefined
    const builds = history ? undefined : await client.call('deliveryBuilds', { id })
    const next = flowTemplate({ ...scope, profiles: builds?.profiles ?? [], targets: targets?.targets ?? [],
      canBuild: !!builds?.canBuild, canDeploy: !!targets?.canDeploy, canExecute: !!targets?.canExecute },
      targets?.services ?? [], draft, v)
    if (!next.next || !next.added || JSON.stringify(next.added) !== JSON.stringify(current.added)) {
      scope.refresh()
      throw new Error(next.error || '配置已变化，请刷新后重新核对。')
    }
    const entry = next.added.nodes[0]!
    const verified = await scope.verifySelections(resourceSelections(next.added.nodes, entry, []))
    if (verified.blocked) throw new Error('默认仓库提交或产物已不可用，请重新选择。')
    if (ready) edit(next.next, entry.id)
    else show({ draft: next.added, resources: verified.rows })
  }
  return <EditorModal title="添加执行流" width={890} onCancel={close} confirmLoading={busy}
    okText={ready ? '确认追加到画布' : '预览执行流'} okButtonProps={{ disabled: !current.next || scope.loading }}
    onOk={() => void run(submit)}>
    <div className={s.stack}>
      {error && <Alert type="error" title={error} />}
      {ready ? <>
        <div className={s.actions}>
          <strong className={s.grow}>{v.label} · {preview.draft.nodes.length} 个节点</strong>
          <Button disabled={busy} onClick={() => show(undefined)}>修改配置</Button>
        </div>
        <div className={s.note}>保留原图，新增入口默认暂停。只修改当前画布，可撤销。保存和发布需另行确认。</div>
        <Canvas draft={preview.draft} catalog={scope.catalog} />
        {preview.resources}
        {projectPlan(preview.draft.nodes, scope).map(({ node, profile, target, product }) =>
          <div className={s.note} key={node.id}>
            {profile && <><strong>{node.label || profile.name}</strong> · {scope.machineName(profile.machine)} · 修订 {profile.revision}
              {profile.script && <details><summary>查看脚本</summary><pre className={s.wrap}>{profile.script}</pre></details>}</>}
            {target && <><strong>{product || '历史产物'} → {targetLabel(target, scope)}</strong> · 修订 {target.revision}</>}
          </div>)}
      </> : <>
        <div className={s.actions}>
          <strong className={s.grow}>选择流程模板</strong><Button type="link" onClick={examples}>查看计算和等待示例</Button>
        </div>
        <ConfigProvider componentDisabled={busy}>
          <Radio.Group aria-label="流程模板" value={v.recipe} onChange={e => update(initialFlow(e.target.value as FlowRecipe))}
            options={Object.entries(recipes).map(([value, label]) => ({ value, label,
              disabled: value !== 'HISTORY_DEPLOY' && !scope.canBuild ||
                value !== 'BUILD_ONLY' && (!scope.canReadArtifacts || !scope.canDeploy && !scope.canExecute),
            }))} />
          <label className={s.field}>入口名称<Input aria-label="入口名称" maxLength={100} value={v.label} onChange={e => update({ label: e.target.value })} /></label>
          {!history && <Radio.Group aria-label="构建来源" value={v.source} onChange={e => update({ source: e.target.value, input: '' })}
            options={[{ value: 'repository', label: '仓库提交' }, { value: 'workspace', label: '历史工作目录', disabled: !scope.canReadArtifacts },
              { value: 'empty', label: '空目录' }]} />}
          {input && <details key={input.name} open={expanded} onToggle={e => expand(e.currentTarget.open)}><summary>指定默认{input.label}（可在运行时选择）</summary>
            {expanded && scope.renderResource(input, v.input || undefined, id => update({ input: id ?? '' }), busy, false, undefined, input.name === 'workspace')}
          </details>}
          {parallel && <span className={s.muted}>各分支使用同一份输入，在各自的独立工作目录中构建。任何一路失败或未完成都会阻止部署。</span>}
          <div className={s.fields}>{v.builds.map((_, i) => profile(i, parallel ? '第 ' + (i + 1) + ' 路构建' : '构建配置'))}</div>
          {parallel && <>
            <div className={s.actions}>
              <Button disabled={v.builds.length >= 6} onClick={() => update({ builds: [...v.builds, ''] })}>增加构建分支</Button>
              {v.builds.length > 2 && <Button onClick={() => update({ builds: v.builds.slice(0, -1), routes: [emptyRoute()], checkInput: '' })}>移除末路</Button>}
            </div>
            {profile(-1, '汇合检查（可选）')}
            {v.check && <label className={s.field}>检查输入<Select aria-label="检查输入" value={v.checkInput}
              options={[{ value: '', label: '与各分支相同的初始输入' },
                ...productChoices.filter(o => o.product.kind === 'directory').map(({ value, label }) => ({ value, label }))]}
              onChange={checkInput => update({ checkInput })} /></label>}
          </>}
          {v.routes.map((r, i) => <div key={i} className={s.note}>
            <div className={s.actions}>
              <strong className={s.grow}>{history ? '部署历史产物' : '部署 ' + (i + 1)}</strong>
              {v.routes.length > 1 && <Button size="small" onClick={() => update({ routes: v.routes.filter((_, j) => j !== i) })}>移除此部署</Button>}
            </div>
            <div className={s.fields}>
              {!history && <label className={s.field}>部署产物<Select aria-label={'部署产物 ' + (i + 1)} value={r.product || undefined}
                showSearch={{ optionFilterProp: 'label' }} options={productChoices.map(({ value, label }) => ({ value, label }))}
                placeholder="选择构建产物" onChange={product => route(i, { product, target: '' })} /></label>}
              <label className={s.field}>服务实例<Select aria-label={'服务实例 ' + (i + 1)} value={r.target || undefined}
                showSearch={{ optionFilterProp: 'label' }} options={flowTargets(scope, services, v, i).map(t => ({ value: pin(t), label: targetLabel(t, scope) }))}
                placeholder="选择部署目标" onChange={target => route(i, { target })} /></label>
            </div>
            {scope.addService && <Button size="small" type="link" onClick={() => scope.addService?.(t => route(i, { target: pin(t) }))}>添加服务实例</Button>}
          </div>)}
          {!history && !!v.routes.length && <div className={s.actions}>
            <Button disabled={v.routes.length >= 6} onClick={() => update({ routes: [...v.routes, emptyRoute()] })}>继续添加部署</Button>
            <span className={s.muted}>按顺序部署，前一步未成功时停止。</span>
          </div>}
        </ConfigProvider>
        {current.error && <Alert type="info" title={current.error} />}
      </>}
    </div>
  </EditorModal>
}
