import NextStep from '../../patterns/NextStep'
import { DeliveryLink } from './Prerequisites'
import { useState } from 'react'
import { newRequestId } from '../../api/requestId'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import type { BuildProfile, DeployTarget, GraphRecord, GraphSummary, Project, SaveGraph } from '../../api/generated'
import { Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { append, blank, title } from '../engine/model'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useRead } from '../../patterns/useRead'
import { productOptions } from '../../api/productPorts'
import { version } from './machines'
import { fragment, recipes, supported } from './templates'
import type { Recipe, Selection } from './templates'
import s from '../../patterns/Fields.module.css'

const initial: Selection = { recipe: 'BUILD_ONLY', profile: '', repository: false, target: '', product: '' }

export default function Wizard({ client, account, project, canReadArtifacts }: Context & { project: Project; canReadArtifacts: boolean }) {
  const create = account.permissions.includes('engine.create')
  const canRead = account.scoped.includes('engine.read')
  const list = useRead(client, 'graphList', canRead)
  const catalog = useRead(client, 'graphSteps', create || canRead)
  const [open, show] = useState(false)
  const [selection, select] = useState(initial)
  const [name, rename] = useState('')
  const [targets, setTargets] = useState<DeployTarget[]>([])
  const [profiles, setProfiles] = useState<BuildProfile[]>([])
  const [base, load] = useState<GraphRecord>()
  const [requestId, renew] = useState(newRequestId)
  const [result, saved] = useState<GraphSummary>()
  const { busy, run, error, clear } = useAction()
  useDraft(open)
  const steps = catalog.data ?? []
  const available = supported(steps)
  const options = (Object.keys(recipes) as Recipe[]).filter(v => available[v]).map(value => ({ value, label: recipes[value] }))
  const destinations = [
    ...(create ? [{ value: '', label: '新建执行图' }] : []),
    ...(list.data ?? []).map(g => ({ value: g.id, label: '追加到 ' + g.name })),
  ]
  const start = () => run(async () => {
    const page = await client.call('deliveryBuilds', { id: project.id })
    if (canReadArtifacts) {
      const p = await client.call('deployTargets', { id: project.id })
      setTargets(p.targets.filter(t => t.stage === 'test'))
    }
    setProfiles(page.profiles)
    renew(newRequestId())
    saved(undefined)
    load(create ? blank() : undefined)
    rename((project.name + ' · 构建').slice(0, 100))
    select({ ...initial, recipe: options[0]?.value ?? initial.recipe })
    show(true)
  })
  const change = (v: Partial<Selection>) => select({ ...selection, ...v })
  const build = selection.recipe !== 'HISTORY_DEPLOY'
  const deploy = selection.recipe !== 'BUILD_ONLY'
  const edit = base?.actions.includes('engine.edit')
  const products = productOptions(profiles.find(v => version(v) === selection.profile)?.products)
  const selected = products.find(v => v.value === selection.product)
  const next = fragment({ ...selection, product: selected?.value ?? '' })
  const issues = [
    build && !selection.profile && '尚未绑定构建配置，请在执行图中补充。',
    deploy && build && !selected && (selection.profile && !products.length
      ? '这份构建配置没有声明产物。请登记产物或更换配置，再指定分发内容。'
      : '尚未选择分发产物。草稿会留空该输入，发布前请按名称选择。'),
    deploy && !selection.target && '尚未绑定部署目标，请先完成目标配置。',
  ].filter(Boolean)
  const review: SaveGraph | undefined = base && {
    id: base.id, revision: base.revision, name: base.id ? base.name : name.trim(),
    draft: append({ nodes: base.draft.nodes ?? [], edges: base.draft.edges ?? [] }, next),
  }
  const save = () => run(async () => {
    if (!review) return
    const value = await client.call('graphSave', review.id ? review : { ...review, requestId })
    show(false)
    saved(value)
    void list.reload()
  })
  return <Panel title="项目向导">
    <div className={s.stack}>
      {(error || catalog.error || list.error) && <Alert type="error" title={error || catalog.error || list.error} />}
      {!open && <>
        <div>从项目资源生成可编辑的执行图。新入口保持暂停，发布、授权和触发规则需另行设置。</div>
        {result && <div className={s.note}>已保存草稿 · {result.name} · 修订 {result.revision}
          {canRead && <div><a href={'/console/engine?graph=' + encodeURIComponent(result.id)}>继续编辑执行图</a></div>}
        </div>}
        {destinations.length && options.length ? <Button disabled={busy} onClick={() => void start()}>生成交付草稿</Button> :
          <NextStep kind="readonly" message="暂无可用步骤或可编辑执行图。请核对模块状态，并申请新建或编辑执行图权限。" />}
      </>}
      {open && <>
        <div className={s.fields}>
          <div className={s.field}>流程模板<Select aria-label="流程模板" value={selection.recipe} options={options} onChange={recipe => change({ recipe })} /></div>
          <div className={s.field}>保存位置<Select aria-label="草稿保存位置" disabled={busy} value={base?.id} options={destinations}
            onChange={id => void run(async () => load(id ? await client.call('graphDetail', { id, version: 0 }) : blank()))} /></div>
          {base?.id === '' && <label className={s.field}>执行图名称<Input aria-label="草稿名称" value={name} maxLength={100} onChange={e => rename(e.target.value)} /></label>}
          {build && <div className={s.field}>构建配置<Select aria-label="选择构建配置" value={selection.profile} onChange={profile => change({ profile, product: '' })}
            options={[{ value: '', label: '稍后绑定' }, ...profiles.map(p => ({ value: version(p), label: p.name + ' · 修订 ' + p.revision }))]} /></div>}
          {deploy && <div className={s.field}>部署目标<Select aria-label="向导测试目标" value={selection.target} onChange={target => change({ target })}
            options={[{ value: '', label: '稍后绑定' }, ...targets.map(t => ({ value: version(t), label: t.name + ' · ' + t.path }))]} /></div>}
          {build && <div className={s.field}>输出产物<Select aria-label="输出产物" showSearch={{ optionFilterProp: 'label' }}
            disabled={!products.length} value={selected?.value ?? ''} options={[
              { value: '', label: deploy ? '稍后指定分发产物' : '不指定流程输出' }, ...products,
            ]} onChange={product => change({ product })} /></div>}
        </div>
        {build && selected && <div className={s.code}>已选择 · {selected.label}</div>}
        {build && <Checkbox checked={selection.repository} onChange={e => change({ repository: e.target.checked })}>启动时指定仓库锁定版本</Checkbox>}
        {base && !edit && <Alert title="所选执行图没有编辑权限。" type="warning" />}
        <div className={s.note}>{next.nodes.map(n => title(n, steps)).join(' → ')}</div>
        {((build && !profiles.length) || (deploy && !targets.length)) && <NextStep kind="required"
          message="可先保存草稿。发布前请补齐所需配置，核对引用及目标。"
          action={<>{build && !profiles.length && <DeliveryLink project={project.id} panel="builds" />}
            {deploy && !targets.length && canReadArtifacts && <DeliveryLink project={project.id} panel="deploy" />}</>} />}
        {issues.map(v => <span className={s.muted} key={String(v)}>{v}</span>)}
        {review && <div className={s.stack}>
          <strong>{review.name} · {review.id ? '追加到修订 ' + review.revision : '新建'}</strong>
          <div>保留原有节点，仅新增以下步骤。新增入口来源为空。保存不会发布、授权、启用触发或运行。</div>
          {review.draft.nodes.slice(-next.nodes.length).map(n => <div className={s.note} key={n.id}>
            <strong>{n.id} · {title(n, steps)}</strong>
            {n.parameters?.map(p => <div key={p.name}>入口参数 {p.label}</div>)}
            {n.inputs?.map(v => <div key={v.name} className={s.code}>{v.name} ← {v.value ?? v.from + '.' + v.port}</div>)}
          </div>)}
        </div>}
        <div className={s.actions}>
          <Button type="primary" loading={busy} disabled={!base || !edit || !(base.id || name.trim()) || !available[selection.recipe]}
            onClick={() => void save()}>仅保存草稿</Button>
          <Button disabled={busy} onClick={() => { clear(); show(false) }}>取消向导</Button>
        </div>
      </>}
    </div>
  </Panel>
}
