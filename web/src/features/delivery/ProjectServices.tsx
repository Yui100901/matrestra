import { useEffect, useState } from 'react'
import { Alert, Button, Input, Tag } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { Project, ProjectService } from '../../api/generated'
import { LoadState, Panel } from '../../ui'
import { useNavigation } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import RuntimeLogs from './RuntimeLogs'
import { ProjectLink } from './ProjectLink'
import { machines } from './machines'
import { Targets } from './Deployments'
import s from '../../patterns/Fields.module.css'
import css from './Delivery.module.css'

// The complete console is the only assembly combining project delivery and logs.
const withLogs = import.meta.env.MODE === 'complete'

export default function ProjectServices({ client, project, canCreateLogs }: {client: Client; project: Project;canCreateLogs:boolean}) {
  const list = useQuery(client, 'deployTargets', { id: project.id })
  const context = useQuery(client, 'projectDetail', { id: project.id })
  const [edit, set] = useState<ProjectService>()
  const { params, replaceQuery, links } = useNavigation()
  const logs = useRead(client, 'logSources', withLogs && links.some(v=>v.id==='logs') && !!list.data?.targets.length)
  const [configure, setup] = useState('')
  const following = logs.data?.items.some(v => v.projectId === project.id && v.follow && v.enabled)
  const refreshLogs = logs.reload
  useEffect(() => {
    if (!following) return
    const id = window.setInterval(() => {
      if (document.visibilityState === 'visible') void refreshLogs()
    }, 12000)
    return () => window.clearInterval(id)
  }, [following, refreshLogs])
  const canBind = withLogs && canCreateLogs && links.some(v=>v.id==='logs')
  const [binding, select] = useState<string | undefined>(() => params.get('project') === project.id && params.getAll('service').length === 1 ? params.get('service') || undefined : undefined)
  const bind = (value?: string) => {
    select(value)
    if (!value && params.has('service')) replaceQuery(q => q.delete('service'))
  }
  const { busy, run, clear, error } = useAction()
  useDraft(!!edit)
  const data = list.data, detail = context.data
  function reload() { list.reload(); context.reload() }
  if (list.error || context.error) return <Alert type="error" title={list.error || context.error} action={<Button onClick={reload}>重试</Button>} />
  if (!data || !detail) return <LoadState state="loading" />
  const entries = new Map(data.services.map(v => [v.service, v]))
  for (const t of data.targets) if (!entries.has(t.service)) {
    entries.set(t.service, { projectId: project.id, name: t.name, service: t.service, revision: 0 })
  }
  const options = machines(detail)
  const valid = !!edit && !!edit.name.trim() && /^[a-z][a-z0-9_]{0,39}$/.test(edit.service)
  const selected = binding && data.canConfigure && options.length ? entries.get(binding) : undefined
  const link = { project: project.id }
  return <div className={s.stack}>
    <Panel title="项目服务" extra={<div className={s.actions}>
      <ProjectLink {...link} panel="hosts" label="项目服务器" />
      {!edit && !selected && data.canConfigure && <Button type="primary" icon={<PlusOutlined />} onClick={() => {
        clear(); set({ projectId: project.id, name: '', service: '', revision: 0 })
      }}>登记服务</Button>}
    </div>}>
      {edit && <div className={s.stack}>
        <div className={s.fields}>
          <label className={s.field}>服务名称<Input aria-label="服务名称" autoFocus value={edit.name} placeholder="例如 订单接口" maxLength={100}
            onChange={e => set({ ...edit, name: e.target.value })} /></label>
          <label className={s.field}>服务标识<Input aria-label="服务标识" value={edit.service} placeholder="orders_api" maxLength={40}
            disabled={!!edit.revision} onChange={e => set({ ...edit, service: e.target.value })} /></label>
        </div>
        <div className={s.muted}>标识用于匹配各环境的部署目录，保存后固定。以小写字母开头，可含数字和下划线。稍后可绑定多台服务器。</div>
        {error && <Alert type="error" title={error} />}
        <div className={s.actions}><Button type="primary" loading={busy} disabled={!valid} onClick={() => void run(async () => {
          await client.call('projectServiceApply', { ...edit, name: edit.name.trim() })
          set(undefined); reload()
        })}>保存服务</Button><Button disabled={busy} onClick={() => set(undefined)}>取消</Button></div>
      </div>}
      {!edit && !entries.size && <p className={s.muted}>{data.canConfigure ?
        '先登记要部署的服务，例如管理前端或 API。服务器可以稍后绑定。' : '当前没有可见服务。请联系有部署目标配置权限的成员登记。'}</p>}
      {!edit && !selected && <div className={css.cards}>{[...entries.values()].map(v => {
        const targets = data.targets.filter(t => t.service === v.service)
        return <article key={v.service} className={css.service}>
          <div className={s.actions}><strong className={s.grow}>{v.name}</strong><Tag>{v.service}</Tag>
            {data.canConfigure && <Button type="link" size="small" onClick={() => { clear(); set(v) }}>{v.revision ? '重命名' : '补全登记'}</Button>}
          </div>
          {targets.map(t => <div key={t.id} className={css.instance}>
            <div><Tag color={t.stage === 'production' ? 'orange' : 'green'}>{t.stage === 'production' ? '生产' : '测试'}</Tag>{t.name}</div>
            <div className={s.muted}>{options.find(o => o.value === t.machine.reference)?.label}</div>
            <code>{t.path}</code>
            {withLogs && logs.data && <RuntimeLogs client={client} target={t} logs={logs.data} changed={logs.reload}
              canCreate={canBind} start={configure===t.id} close={()=>setup('')} />}
            <div className={s.actions}>{t.stage === 'test' ?
              <><ProjectLink {...link} panel="chains" extra={{ targetId: t.id }} label="创建部署链" />
              <ProjectLink {...link} panel="deploy" extra={{ targetId: t.id }} label="部署已有产物" /></> :
              <ProjectLink {...link} panel="releases" label="生产审批" />}</div>
          </div>)}
          {!targets.length && <span className={s.muted}>尚未绑定部署目标</span>}
          <div className={s.actions}>
            {data.canConfigure && (options.length ?
              <Button onClick={() => bind(v.service)}>绑定服务器</Button> :
              <ProjectLink {...link} panel="hosts" extra={{ service: v.service }} label="接入服务器" />)}
            <ProjectLink {...link} panel="chains" label="项目执行链" />
          </div>
        </article>
      })}</div>}
      {selected && <div className={s.actions}>为「{selected.name}」添加实例<Button onClick={() => bind(undefined)}>返回全部服务</Button></div>}
    </Panel>
    {selected && <Targets key={selected.service} client={client} detail={detail} data={data} service={selected}
      afterBind={canBind ? setup : undefined}
      reload={() => { bind(undefined); reload() }} cancel={() => bind(undefined)} />}
    {withLogs && logs.error && <Alert type="warning" title="暂时无法读取此项目的日志来源" action={<Button onClick={logs.reload}>重试</Button>} />}
  </div>
}
