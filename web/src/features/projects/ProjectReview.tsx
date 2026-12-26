import { Alert, Modal } from 'antd'
import type { Client } from '../../api/client'
import type { Project, ProjectChange, ProjectImpact } from '../../api/generated'
import Sensitive from '../../patterns/Sensitive'
import CopyableID from '../../patterns/CopyableID'
import s from '../../patterns/Fields.module.css'

const titles: Record<string, string> = { link: '建立资源引用', unlink: '解除资源引用', delete: '删除项目' }
export type Review = { change: ProjectChange; impact: ProjectImpact }

export default function ProjectReview({ client, project, review: { change, impact }, close, saved }: {
  client: Client; project: Project; review: Review; close: () => void; saved: (p: Project) => void
}) {
  if (project.id !== change.projectId) return null
  const title = titles[change.action] ?? '核对项目变更'
  const summary = <div className={s.stack}>
    <div className={s.wrap}><strong>{project.name}</strong> · 下一修订 {impact.nextRevision}</div>
    <CopyableID value={project.id} label="复制目标项目编号" />
    {impact.resource && <p>{impact.resource.name} · 能力版本 {impact.capability} · {change.fields?.join('、')}</p>}
    <div>涉及 {impact.environments.length} 个环境、{impact.references.length} 条引用、{impact.grants} 条授权和 {impact.scenes.length} 个场景。</div>
    {impact.references.map(id => <div key={id}><CopyableID value={id} label="复制引用编号" /></div>)}
  </div>
  if (impact.scenes.length) return <Modal open title={title} centered onCancel={close} footer={null}>
    <Alert type="warning" showIcon title="请先处理依赖此引用的场景，再重试。" />
    {summary}
    {impact.scenes.map(id => <div key={id}>场景 <CopyableID value={id} label="复制场景编号" /></div>)}
  </Modal>
  return <Sensitive client={client} title={title}
    danger={change.action === 'delete' ? '将移除项目、环境及引用，保留共享节点、凭据和其他项目。' : '变更会影响项目内的关联，共享资源仍由原模块保管。'}
    verify={proof => client.call('projectReview', { change, proof })}
    submit={async token => saved(await client.call('projectApply', { change, token }))}
    close={close}>{summary}</Sensitive>
}
