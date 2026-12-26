import NextStep from '../../patterns/NextStep'
import { DeliveryLink } from './Prerequisites'
import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import type { BuildProfile, DeployTarget, GraphRecord, GraphSummary, Project, SaveGraph } from '../../api/generated'
import { Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { append, blank, title } from '../engine/model'
import { Review } from '../../patterns/Review'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useRead } from '../../patterns/useRead'
import { version } from './machines'
import { fragment, recipes, supported } from './templates'
import type { Recipe, Selection } from './templates'
import s from '../../patterns/Fields.module.css'

const initial: Selection = { recipe: 'BUILD_ONLY', profile: '', repository: false, target: '', product: 'artifact' }

export default function Wizard({ client, account, project }: Context & { project: Project }) {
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
  const [review, preview] = useState<SaveGraph>()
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
    if (account.scoped.includes('delivery.artifacts')) {
      const p = await client.call('deployTargets', { id: project.id })
      setTargets(p.targets.filter(t => t.stage === 'test'))
    }
    setProfiles(page.profiles)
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
  const next = fragment(selection)
  const issues = [
    build && !selection.profile && '尚未绑定构建配置，请在执行图中补充。',
    deploy && build && selection.profile && !profiles.find(v => version(v) === selection.profile)?.products?.[selection.product === 'artifact' ? 0 : 1] && '这份构建配置没有登记所选产物，部署前请更换或修订配置。',
    deploy && !selection.target && '尚未绑定部署目标，请先完成目标配置。',
  ].filter(Boolean)
  const save = () => run(async () => {
    if (!review) return
    const value = await client.call('graphSave', review)
    preview(undefined)
    show(false)
    saved(value)
    void list.reload()
  })
  return <Panel title="项目向导">
    <div className={s.stack}>
      {(error || catalog.error || list.error) && !review && <Alert type="error" title={error || catalog.error || list.error} />}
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
          {build && <div className={s.field}>构建配置<Select aria-label="选择构建配置" value={selection.profile} onChange={profile => change({ profile })}
            options={[{ value: '', label: '稍后绑定' }, ...profiles.map(p => ({ value: version(p), label: p.name + ' · 修订 ' + p.revision }))]} /></div>}
          {deploy && <div className={s.field}>部署目标<Select aria-label="向导测试目标" value={selection.target} onChange={target => change({ target })}
            options={[{ value: '', label: '稍后绑定' }, ...targets.map(t => ({ value: version(t), label: t.name + ' · ' + t.path }))]} /></div>}
          {build && <div className={s.field}>输出产物<Select aria-label="输出产物" value={selection.product} options={[{ value: 'artifact', label: '主产物（可选）' }, { value: 'secondary', label: '次产物（可选）' }]}
            onChange={product => change({ product })} /></div>}
        </div>
        {build && <Checkbox checked={selection.repository} onChange={e => change({ repository: e.target.checked })}>启动时指定仓库锁定版本</Checkbox>}
        {base && !edit && <Alert title="所选执行图没有编辑权限。" type="warning" />}
        <div className={s.note}>{next.nodes.map(n => title(n, steps)).join(' → ')}</div>
        {((build && !profiles.length) || (deploy && !targets.length)) && <NextStep kind="required"
          message="可先保存草稿。发布前请补齐所需配置，核对引用及目标。"
          action={<>{build && !profiles.length && <DeliveryLink project={project.id} panel="builds" />}
            {deploy && !targets.length && account.scoped.includes('delivery.artifacts') && <DeliveryLink project={project.id} panel="deploy" />}</>} />}
        {issues.map(v => <span className={s.muted} key={String(v)}>{v}</span>)}
        <div className={s.actions}>
          <Button disabled={busy || !base || !edit || !(base.id || name.trim()) || !available[selection.recipe]}
            onClick={() => base && preview({ id: base.id, revision: base.revision, name: base.id ? base.name : name.trim(), draft: append({
              nodes: base.draft.nodes ?? [], edges: base.draft.edges ?? [],
            }, next) })}>预览交付草稿</Button>
          <Button disabled={busy} onClick={() => { clear(); show(false) }}>取消向导</Button>
        </div>
      </>}
      {review && <Review open title="核对交付草稿" action="仅保存草稿" disabled={busy} error={error} close={() => { if (!busy) { clear(); preview(undefined) } }} confirm={() => void save()}>
        <strong>{review.name} · {review.id ? '追加到修订 ' + review.revision : '新建'}</strong>
        <div>保留原有节点。仅新增以下步骤，入口来源为空。不会发布、授权、启用触发或运行。</div>
        {review.draft.nodes.slice(-next.nodes.length).map(n => <div className={s.note} key={n.id}>
          <strong>{n.id} · {title(n, steps)}</strong>
          {n.parameters?.map(p => <div key={p.name}>入口参数 {p.label}</div>)}
          {n.inputs?.map(v => <div key={v.name} className={s.code}>{v.name} ← {v.value ?? v.from + '.' + v.port}</div>)}
        </div>)}
        {issues.map(v => <span key={String(v)}>{v}</span>)}
      </Review>}
    </div>
  </Panel>
}
