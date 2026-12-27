import { useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { Context } from '../account/Workspace'
import { LoadState, PageHeader, Panel } from '../../ui'
import { useNavigation } from '../../patterns/Navigation'
import { requestLeave, useDraft } from '../../patterns/useDraft'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { useCreateProject } from './useCreateProject'
import { useRead } from '../../patterns/useRead'
import s from '../../patterns/Fields.module.css'

// Each step is an explicit write. After the first commit the URL addresses
// the new project, never a replayable create request or a serialized draft.
export default function ProjectSetup({ client }: Context) {
  const { params, replaceQuery, hasReturn } = useNavigation()
  const projects = params.getAll('project')
  const id = projects.length === 1 ? projects[0] ?? '' : ''
  const first = projects.length === 0
  const read = !!id && id.trim() === id
  const [name, edit] = useState('')
  const [saved, announce] = useState('')
  const [description, describe] = useState('')
  const creation = useCreateProject(client, true)
  const { busy, run, error, clear } = useAction()
  const detail = useQuery(client, 'projectDetail', { id }, read)
  const grants = useRead(client, 'capabilities', read, id)
  const current = detail.data?.project
  const canManage = grants.data?.objects.some(o =>
    o.module === 'projects' && o.id === id && o.actions.includes('projects.manage'))
  useDraft(!!name || !!description || busy)

  function save() {
    if (!name.trim() || (!first && !(current && canManage))) return
    void run(async () => {
      if (first) {
        await creation.create(name.trim(), project => {
          edit('')
          describe('')
          replaceQuery(q => q.set('project', project.id))
        }, description.trim())
        return
      }
      await client.call('projectApply', { change: {
        action: 'environment', projectId: id, revision: current?.revision ?? 0, name: name.trim(),
      }, token: '' })
      edit('')
      announce('已添加环境「' + name.trim() + '」')
      detail.reload()
    })
  }

  function finish(open: boolean) {
    requestLeave(() => replaceQuery(q => {
      q.delete('create')
      if (!open) q.delete('project')
    }))
  }
  const label = first ? '项目名称' : '环境名称'
  const form = <div className={s.stack} key={label}>
    <label className={s.field}>{label}
      <Input aria-label={label} value={name} autoFocus maxLength={100} disabled={busy}
        onChange={e => { clear(); creation.clear(); edit(e.target.value) }} onPressEnter={e => {
          if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return
          e.preventDefault()
          save()
        }} />
    </label>
    {first && <label className={s.field}>项目说明（可选）
      <Input aria-label="项目说明" maxLength={500} value={description} disabled={busy}
        onChange={e => { clear(); describe(e.target.value) }} />
    </label>}
    {creation.duplicate && <Alert type="warning" title="已有同名项目，可以换个名称或保留同名。" />}
    {error && <Alert type="error" title={error} showIcon />}
    <div className={s.actions}>
      <Button type="primary" disabled={!name.trim()} loading={busy} onClick={save}>
        {first ? creation.duplicate ? '仍然创建同名项目' : '创建项目并继续' : '添加环境'}
      </Button>
      {first && <Button disabled={busy} onClick={() => hasReturn ? history.back() : finish(false)}>取消初始化</Button>}
    </div>
  </div>
  return <div className={s.stack}>
    <PageHeader title="初始化项目" description="创建项目并添加运行环境，随后可在项目中管理变量、仓库和执行链。" />
    {first ? <Panel title="1 · 项目基本信息">{form}</Panel> :
      !read ? <Alert type="warning" title="项目链接不明确或没有读取权限，请返回项目列表。" /> :
      detail.error || grants.error ? <Alert type="error" title={detail.error || grants.error}
        action={<Button onClick={() => { detail.reload(); void grants.reload() }}>重试</Button>} /> :
      !detail.data || !grants.data ? <LoadState state="loading" /> :
      <Panel title={'2 · 为「' + detail.data.project.name + '」添加环境（可选）'}>
        <div className={s.stack}>
          {saved && <Alert type="success" title={saved} showIcon />}
          {detail.data.environments.map(e => <div key={e.id} className={s.wrap}>{e.name}</div>)}
          {canManage ? form : <p className={s.muted}>添加环境需要这个项目的管理权限。</p>}
          <p className={s.muted}>所有环境都可继承项目变量。需要独立取值时，在项目的「环境变量」中切换相应环境。</p>
          <div className={s.actions}>
            <Button disabled={busy} onClick={() => finish(true)}>完成并查看项目</Button>
          </div>
        </div>
      </Panel>}
    {!first && <div className={s.actions}>
      <Button disabled={busy} onClick={() => hasReturn ? history.back() : finish(false)}>返回项目列表</Button>
    </div>}
  </div>
}
