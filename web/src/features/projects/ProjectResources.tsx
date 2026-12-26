import { useState } from 'react'
import { Alert, Button, Input, Modal, Select } from 'antd'
import type { Capabilities, Project, ProjectChange, ProjectDetail, ProjectLink, Resource } from '../../api/generated'
import { LoadState, Panel, Status } from '../../ui'
import CopyableID from '../../patterns/CopyableID'
import { useAction } from '../../patterns/useAction'
import { useNavigation } from '../../patterns/Navigation'
import { requestLeave, useDraft } from '../../patterns/useDraft'
import type { Context } from '../account/Workspace'
import ProjectReview, { type Review } from './ProjectReview'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = {
  READ: '读取', LOG: '日志', SUBSCRIBE: '订阅', CONTROL: '控制', AUTOMATE: '自动化',
}

export default function ProjectResources({ client, account, detail, env, canLink, changeEnvironment, saved }:
  Pick<Context, 'client' | 'account'> & {
    detail: ProjectDetail; env: string; canLink: boolean; changeEnvironment: (value: string) => void; saved: (p: Project) => void
  }) {
  const current = detail.project
  const references = detail.references.filter(r => !env || r.environment === env)
  const has = (point: string) => account.permissions.includes(point)
  const { params, replaceQuery } = useNavigation()
  const canAdd = canLink && account.scoped.includes('catalog.read') && detail.environments.length > 0
  const adding = canAdd && params.getAll('create').length === 1 && params.get('create') === 'reference'
  const close = () => replaceQuery(q => q.delete('create'))
  const action = useAction()
  const [term, setTerm] = useState('')
  const [review, setReview] = useState<Review>()
  const [lookup, setLookup] = useState<Capabilities[]>()
  const [options, setOptions] = useState<Resource[]>([])
  const [target, setTarget] = useState('')
  const [entry, setEntry] = useState('panel')
  const [fields, setFields] = useState<string[]>(['summary'])
  const [notice, notify] = useState('')
  useDraft(!!target || entry !== 'panel' || fields.length !== 1 || fields[0] !== 'summary')
  function preview(actionName: string, patch: Partial<ProjectChange>) {
    const change: ProjectChange = { action: actionName, projectId: current.id, revision: current.revision, ...patch }
    void action.run(async () => setReview({ change, impact: await client.call('projectPreview', change) }))
  }
  function lookupReference(r: ProjectLink) {
    void action.run(async () => setLookup(await client.call('effectivePermissions', { memberId: '', target: { module: 'projects', id: r.id } })))
  }
  const resource = options.find(r => r.id === target)
  return <>
    {!adding && <Panel title="资源引用" extra={canAdd &&
      <Button type="primary" onClick={() => replaceQuery(q => q.set('create', 'reference'))}>添加资源引用</Button>}>
      {action.error && <Alert type="error" title={action.error} />}
      {!references.length && <p className={s.muted}>暂无可见的资源引用</p>}
      {references.map(r => <div className={s.row} key={r.id}>
        <div className={s.grow}><strong>{r.resource.name}</strong>
          <p>{detail.environments.find(e => e.id === r.environment)?.name} · {r.entry} · 能力版本 {r.capability}</p>
          <p className={s.code}>{r.fields.join(' · ')}</p>
          <Status>{r.resource.historical ? '提供方已离线' : r.purposes.map(p => labels[p]).join('、') || '仅引用'}</Status>
        </div>
        {has('iam.members') && has('iam.bindings') && <Button onClick={() => lookupReference(r)}>反查授权</Button>}
        {canLink && <Button danger disabled={action.busy} onClick={() => preview('unlink', { reference: r.id })}>预览解绑</Button>}
      </div>)}
    </Panel>}
    {adding && <Panel title="添加资源引用" extra={<Button onClick={() => requestLeave(close)}>取消添加</Button>}>
      {action.error && <Alert type="error" title={action.error} />}
      {notice && <Alert type="info" title={notice} />}
      <div className={s.stack}>
        <label className={s.field}>引用环境<Select aria-label="引用环境" value={env || undefined} placeholder="先选择引用环境" onChange={changeEnvironment} options={detail.environments.map(e => ({ value: e.id, label: e.name }))} /></label>
        <Input.Search aria-label="查找资源" disabled={!env || action.busy} value={term}
          onChange={e => { setTerm(e.target.value); setTarget(''); setOptions([]); notify('') }} placeholder="输入目标名称或标识" enterButton="查找资源" onSearch={keyword => void action.run(async () => {
          const results = await client.call('catalogSuggest', { keyword, kind: '', limit: 50, offset: 0, includeRetired: false })
          setOptions(results.items); setTarget(results.items.length === 1 ? results.items[0]!.id : '')
          if (!results.total) notify('没有匹配的可用资源')
        })} />
        {options.length > 0 && <>
          <label className={s.field}>目录资源<Select aria-label="目录资源" value={target || undefined} onChange={setTarget} placeholder="选择可见资源"
            options={options.map(o => ({ value: o.id, label: o.name + ' · ' + o.kind }))} /></label>
          <label className={s.field}>入口标识<Input value={entry} maxLength={80} onChange={e => setEntry(e.target.value)} /></label>
          <label className={s.field}>引用字段<Select aria-label="引用字段" mode="tags" value={fields} onChange={setFields}
            options={[{ label: '目录摘要', value: 'summary' }]} /></label>
          <span className={s.muted}>可输入已发布的属性、事件或动作键，如 property.temperature。</span>
          <Button disabled={!env || !resource || !entry || !fields.length} onClick={() => preview('link', { target,
            targetRevision: resource?.revision, environment: env, entry, fields,
            environmentRevision: detail.environments.find(e => e.id === env)?.revision })}>预览引用</Button>
        </>}
      </div>
    </Panel>}
    {lookup && <Modal open title="引用授权" footer={null} onCancel={() => setLookup(undefined)}>
      {!lookup.length && <LoadState state="empty" />}
      {lookup.map(m => <div className={s.row} key={m.memberId}><CopyableID value={m.memberId} label="复制成员编号" />
        {m.objects.flatMap(o => o.actions).join('、')}</div>)}
    </Modal>}
    {review && <ProjectReview client={client} project={current} review={review}
      close={() => setReview(undefined)} saved={p => { if (adding) close(); saved(p) }} />}
  </>
}
