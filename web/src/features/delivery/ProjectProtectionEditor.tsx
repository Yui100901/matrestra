import { useState } from 'react'
import { Alert, Button, Checkbox, Input, InputNumber, Select } from 'antd'
import type { Client } from '../../api/client'
import type { Project, ProjectUse, ProtectionConfig, ProtectionDatabase } from '../../api/generated'
import { Panel } from '../../ui'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import GitCredential from './GitCredential'
import ProjectServerPicker from './ProjectServerPicker'
import type { machines } from './machines'
import s from '../../patterns/Fields.module.css'

type Options = ReturnType<typeof machines>
type Props = {
  client: Client; project: Project; service: string; initial?: ProtectionConfig; options: Options
  refresh: () => void; loading: boolean; error?: string; done: (saved: boolean) => void
}

function blankMachine(projectId: string): ProjectUse {
  return { projectId, reference: '', target: '', targetRevision: 0, environment: '', entry: '', capability: 0, purpose: 'AUTOMATE', field: 'summary' }
}
function database(projectId: string): ProtectionDatabase {
  return { machine: blankMachine(projectId), database: '', user: '', port: 5432, credentialId: '', version: 0 }
}

function Server({ title, options, value, change }: { title: string; options: Options; value: ProjectUse; change: (v: ProjectUse) => void }) {
  const selected = options.find(v => v.value === value.reference && v.use.target === value.target)
  return <div className={s.field}>{title}
    <Select aria-label={title} showSearch={{ optionFilterProp: 'label' }} value={selected?.value}
      placeholder="选择已关联的服务器" options={options} onChange={id => {
        const option = options.find(o => o.value === id)
        if (option) change(option.use)
      }} />
    {value.reference && (!selected || selected.use.targetRevision !== value.targetRevision ||
      selected.use.capability !== value.capability) && <span className={s.problem}>原服务器引用已变更，请重新选择。</span>}
  </div>
}

function DatabaseFields({ client, options, source, value, change }: {
  client: Client; options: Options; source: boolean; value: ProtectionDatabase; change: (value: ProtectionDatabase) => void
}) {
  const role = source ? '源库' : '演练'
  return <div className={s.stack}>
    <div className={s.fields}>
      <Server title={role + '服务器'} options={options} value={value.machine} change={machine => change({ ...value, machine, credentialId: '', version: 0 })} />
      <label className={s.field}>本机端口<InputNumber min={1} max={65535} precision={0} value={value.port}
        aria-label={role + '端口'} onChange={port => change({ ...value, port: port || 0 })} /></label>
      <label className={s.field}>{source ? '数据库名' : '维护库名'}<Input placeholder={source ? 'orders' : 'postgres'}
        value={value.database} onChange={e => change({ ...value, database: e.target.value })} /></label>
      <label className={s.field}>{role}用户名<Input value={value.user} autoComplete="off" onChange={e => change({ ...value, user: e.target.value })} /></label>
    </div>
    {value.machine.target && <div className={s.note}>
      <GitCredential client={client} purpose="delivery" target={'pg.' + value.machine.target + (source ? '.source' : '.verify')}
        credentialId={value.credentialId} version={value.version} change={item => change({ ...value, ...item })} />
      <p>数据库密码在凭据管理中登记，类型选 delivery，用途选 job，目标为 <code>pg.{value.machine.target}.{source ? 'source' : 'verify'}</code>。</p>
    </div>}
  </div>
}

export default function ProtectionEditor({ client, project, service, initial, options, done, loading, error: loadError, refresh }: Props) {
  const [original] = useState<ProtectionConfig>(() => initial ?? {
    projectId: project.id, service, revision: 0, source: database(project.id), storage: blankMachine(project.id),
    directory: '', retentionDays: 30, autoCleanup: false, requireRows: false, cron: '', timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
  })
  const [form, set] = useState(original)
  const dirty = original !== form
  const discard = useDraft(dirty)
  const update = (patch: Partial<ProtectionConfig>) => set({ ...form, ...patch })
  const { run, busy, error } = useAction()
  const save = () => run(async () => { await client.call('protectionSave', form); done(true) })
  const verify = form.verify
  const same = (...ids: string[]) => options.filter(v => !ids.includes(v.use.target))
  const ready = (d: ProtectionDatabase) => d.machine.target && d.user && d.port && d.database && d.credentialId && d.version
  const readyToSave = !!(ready(form.source) && form.storage.target && form.directory && form.timeZone && form.retentionDays &&
    (!verify || ready(verify) && form.source.credentialId !== verify.credentialId))
  return <div className={s.stack}>
    <Panel title="备份来源" extra={<div className={s.actions}><ProjectServerPicker project={project} client={client} onBound={refresh} /></div>}>
      <div className={s.stack}>
        <p className={s.muted}>选择两台不同的 Linux 服务器。每台需完成 SSH 指纹核验并安装 Python 3。数据库连接固定为该机 127.0.0.1，需 psql、同主版本的 pg_dump 和读取 pg_control_system() 的权限。</p>
        {loadError ? <Alert type="error" title={loadError} action={<Button onClick={refresh}>重试</Button>} />
          : !loading && new Set(options.map(v => v.use.target)).size < 2 && <Alert type="info" title="请先在本项目关联至少两台可用于自动化的服务器。" />}
        <DatabaseFields client={client} source value={form.source} options={same(form.storage.target, verify?.machine.target || '')}
          change={source => update({ source })} />
      </div>
    </Panel>
    <Panel title="保存位置与保留时间">
      <div className={s.stack}>
        <div className={s.fields}>
          <Server title="备份服务器" options={same(form.source.machine.target, verify?.machine.target || '')} value={form.storage} change={storage => update({ storage })} />
          <label className={s.field}>副本目录<Input value={form.directory} placeholder="/srv/backups/orders" onChange={e => update({ directory: e.target.value })} /></label>
          <label className={s.field}>保留天数<InputNumber aria-label="保留天数" min={1} max={36500} precision={0} value={form.retentionDays}
            onChange={n => update({ retentionDays: n || 0 })} /></label>
        </div>
        <span className={s.muted}>使用已存在、由 SSH 用户独占的绝对目录，权限 0700。副本是 PostgreSQL 自定义归档，使用 0600 权限，请妥善保护存储盘。</span>
        <Checkbox checked={form.autoCleanup} onChange={e => update({ autoCleanup: e.target.checked })}>自动清理过期副本</Checkbox>
        {form.autoCleanup && <Alert type="warning" title="保存后将自动永久删除到期文件，保留固定副本、最新备份和最后通过演练的副本。" />}
      </div>
    </Panel>
    <Panel title="定时备份">
      <div className={s.fields}>
        <label className={s.field}>Cron 表达式<Input placeholder="留空仅手动备份" value={form.cron} onChange={e => update({ cron: e.target.value })} /></label>
        <label className={s.field}>时区<Input placeholder="Asia/Shanghai" value={form.timeZone} onChange={e => update({ timeZone: e.target.value })} /></label>
      </div>
      <div className={s.actions}>
        <Button size="small" onClick={() => update({ cron: '0 2 * * *' })}>每天 02:00</Button>
        <Button size="small" onClick={() => update({ cron: '0 2 * * 0' })}>每周日 02:00</Button>
        <Button size="small" onClick={() => update({ cron: '' })}>仅手动</Button>
        <span className={s.muted}>五段格式，按所选时区运行，沿用保存人的授权。</span>
      </div>
    </Panel>
    <Panel title="隔离恢复演练">
      <div className={s.stack}>
        <Checkbox checked={!!verify} onChange={e => update({ verify: e.target.checked ? { ...database(project.id), database: 'postgres' } : undefined,
          checkSchema: undefined, checkTable: undefined, requireRows: false })}>添加演练服务器</Checkbox>
        {verify && <>
          <Alert type="info" title="演练只使用第三台独立主机上的临时空库。"
            description="维护库只用于创建和核对临时库。SSH 用户不能为 root，数据库须用独立的非管理员角色，具备 CREATEDB、读取 pg_control_system() 和运行 pg_restore 的条件。" />
          <DatabaseFields client={client} source={false} value={verify} options={same(form.source.machine.target, form.storage.target)} change={verify => update({ verify })} />
          <div className={s.fields}>
            <label className={s.field}>校验表名（可选）<Input value={form.checkTable || ''} onChange={e => {
              const checkTable = e.target.value
              update({ checkTable, checkSchema: checkTable ? form.checkSchema || 'public' : '', requireRows: !!checkTable && form.requireRows })
            }} /></label>
            {form.checkTable && <label className={s.field}>表所属模式<Input value={form.checkSchema} onChange={e => update({ checkSchema: e.target.value })} /></label>}
          </div>
          {form.checkTable && <Checkbox checked={form.requireRows} onChange={e => update({ requireRows: e.target.checked })}>校验表必须包含数据</Checkbox>}
        </>}
      </div>
    </Panel>
    {error && <Alert type="error" title={error} description="请检查服务器关联、SSH 信任、凭据授权、Cron 和配置版本。" />}
    <div className={s.actions}>
      <Button type="primary" disabled={!readyToSave || !!loadError || loading} loading={busy} onClick={save}>保存保护配置</Button>
      <Button disabled={busy} onClick={() => dirty ? discard(() => done(false)) : done(false)}>取消</Button>
      {!readyToSave && <span className={s.muted}>请补齐服务器、数据库、独立凭据及副本目录。</span>}
    </div>
  </div>
}
