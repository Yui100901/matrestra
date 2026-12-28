import { Alert, Button, Modal } from 'antd'
import type { Client } from '../../api/client'
import type { Project, ProjectChange, ProjectImpact } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import Sensitive from '../../patterns/Sensitive'
import s from '../../patterns/Fields.module.css'

export type Review = { change: ProjectChange; impact: ProjectImpact }
type Props = { client: Client; project: Project; review: Review; close: () => void; saved: (p: Project) => void }

const titles: Record<string, string> = { link: '建立资源引用', unlink: '解除资源引用', delete: '删除项目' }
const effects: Record<string, string> = {
  link: '引用会改变项目可使用的资源范围，仍需单独授权才能读取或执行操作。',
  unlink: '解除后，依赖该引用的项目权限不再生效。共享资源和其他项目的引用会保留。',
  delete: '项目和环境将不可用，依赖它们的业务将受影响。项目引用会解除，对应授权不再适用。共享资源会保留。',
}

export default function ProjectReview({ client, project, review: { change, impact }, close, saved }: Props) {
  if (project.id !== change.projectId) return null
  const title = titles[change.action] ?? '核对项目变更'
  const scenes = new Map(impact.sceneDetails?.map(scene => [scene.id, scene]))
  const environments = new Map(impact.environmentDetails.map(env => [env.id, env.name]))
  const summary = <div className={s.stack}>
    <strong className={s.wrap}>{project.name} · 修订 {change.revision} → {impact.nextRevision}</strong>
    <div>项目编号 <CopyableID value={project.id} label="复制目标项目编号" /></div>
    <div>涉及 {impact.environments.length} 个环境、{impact.hiddenReferences && '可见 '}{impact.references.length} 条引用、{impact.grants} 条相关授权。</div>
    {impact.environmentDetails.map(({ id, name }) => <div className={s.wrap} key={id}>
      环境 {name} <CopyableID value={id} label="复制环境编号" />
    </div>)}
    {impact.resource && <div className={s.wrap}>新增引用 {impact.resource.name} <CopyableID value={impact.resource.id} label="复制资源编号" />
      <div>{change.entry} · 能力版本 {impact.capability} · {change.fields?.join('、')}</div></div>}
    {impact.removals.map(ref => <div key={ref.id} className={s.wrap}>
      解除引用 {ref.name} <CopyableID value={ref.id} label="复制引用编号" />
      <div>{ref.entry} · {ref.fields.join('、')}</div>
    </div>)}
    {impact.hiddenReferences && <div>还有不可见的引用。变更也会解除这些引用。</div>}
    {impact.scenes.length > 0 && <div>
      {impact.blocked ? '仍在使用资源引用的可见场景' : '删除项目后，以下可见场景将不可用'}
      {impact.scenes.map(id => {
        const scene = scenes.get(id)
        const environment = scene && environments.get(scene.environment)
        return <div className={s.row} key={id}>
          <div className={s.grow}>
            <strong className={s.wrap}>{scene?.name || '场景'}</strong> <CopyableID value={id} label="复制场景编号" />
            {scene && environment && <div className={s.wrap}>所属环境 {environment} <CopyableID value={scene.environment} label="复制所属环境编号" /></div>}
            <div className={s.muted}>{impact.blocked ? '需先改绑或停用该场景，才能解除引用。' : '删除项目后，该场景及其操作将不可用。'}</div>
          </div>
        </div>
      })}
    </div>}
  </div>
  if (impact.blocked) return <Modal open title={title} onCancel={close} footer={<Button onClick={close}>关闭</Button>}>
    <Alert type="warning" showIcon title="仍有场景在使用资源引用，请先由有权限的成员改绑或停用对应场景。" />
    {summary}
  </Modal>
  return <Sensitive client={client} title={title} danger={effects[change.action] ?? '请核对变更范围。'}
    acknowledge={() => client.call('projectReview', { change, stamp: impact.stamp })}
    submit={async token => saved(await client.call('projectApply', { change, token }))}
    close={close}>
    {summary}
  </Sensitive>
}
