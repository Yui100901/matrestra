import { useState } from 'react'
import { Alert, Button, Checkbox, Input } from 'antd'
import { Failure, type Client } from '../../api/client'
import type { Project } from '../../api/generated'
import NameEditor from '../../patterns/NameEditor'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useCreateProject } from './useCreateProject'
import s from '../../patterns/Fields.module.css'

// The editor owns one snapshot. Never pair an old draft with a revision from a later read.
export default function ProjectEditor({ client, project, canRead, saved, close, reload, allowSetup }: {
  client: Client; project?: Project; canRead: boolean; saved: (p: Project, setup?: boolean) => void; allowSetup?: boolean
  close: () => void; reload: () => void
}) {
  const [name, rename] = useState(project?.name ?? '')
  const [description, describe] = useState(project?.description ?? '')
  const [stale, conflict] = useState(false)
  const [setup, configure] = useState(false)
  const creation = useCreateProject(client, canRead)
  const action = useAction()
  const changed = name !== (project?.name ?? '') || description !== (project?.description ?? '')
  useDraft(changed || action.busy)
  function clear() {
    action.clear()
    creation.clear()
  }
  function save() {
    if (stale) return
    void action.run(async () => {
      if (!project) return creation.create(name.trim(), p => saved(p, allowSetup && setup), description.trim())
      try {
        saved(await client.call('projectApply', { change: {
          action: 'edit', projectId: project.id, revision: project.revision,
          name: name.trim(), description: description.trim(),
        }, token: '' }))
      } catch (err) {
        if (err instanceof Failure && err.code === 'conflict') conflict(true)
        else throw err
      }
    })
  }
  return <NameEditor title={project ? '编辑项目信息' : '新建项目'} label="项目名称" value={name} limit={100}
    change={value => { clear(); rename(value) }} busy={action.busy} error={action.error}
    disabled={stale || (!!project && !changed)} action={creation.duplicate ? '仍然创建同名项目' : '保存'}
    submit={save} close={close}>
    {creation.duplicate && <Alert type="warning" showIcon title="已有同名项目。可以换个名称，或保留同名并通过编号区分。" />}
    <label className={s.field}>项目说明
      <Input aria-label="项目说明" maxLength={500} value={description} disabled={action.busy}
        onChange={e => { clear(); describe(e.target.value) }} />
    </label>
    {!project && allowSetup && <Checkbox checked={setup} disabled={action.busy}
      onChange={event => configure(event.target.checked)}>保存后配置初始资源</Checkbox>}
    {stale && <Alert type="warning" showIcon title="项目信息已更新，本次修改未保存。可复制草稿，刷新后重新核对。"
      action={<Button size="small" onClick={() => { close(); reload() }}>关闭并刷新</Button>} />}
  </NameEditor>
}
