import { useState } from 'react'
import { Alert, Button, Checkbox, Input, InputNumber, Select, Switch, Tag } from 'antd'
import type { Node, OpsCommandRule, OpsPresetRule, OpsServerPolicy, OpsSettings } from '../../api/generated'
import type { Client } from '../../api/client'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { requestLeave, useDraft } from '../../patterns/useDraft'
import { PageHeader, Panel } from '../../ui'
import Sensitive from '../../patterns/Sensitive'
import ServerLink from './ServerLink'
import s from '../../patterns/Fields.module.css'

const validId = /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$/
const validRoot = (v: string) => v === '' || v.startsWith('/') && v.split('/').length >= 3 && v.slice(1).length <= 200 && v.slice(1).split('/').every(part => validId.test(part))
const split = (v: string) => v ? v.split('\n') : []
const text = (v: string) => !!v.trim() && v.length <= 256
const replace = <T,>(items: T[], i: number, next: T) => items.map((item, j) => j === i ? next : item)
const emptyRule = (): OpsCommandRule => ({ id: '', description: '', args: [''], timeoutSeconds: 8, presets: [] })
const emptyPreset = (): OpsPresetRule => ({ id: '', label: '', args: [] })
const checkArgs = (args: string[]) => args.length <= 32 && args.every(v => !!v && v.length <= 512)
const source = (id: string) => ['disk', 'kernel', 'uptime'].includes(id) ? '内置' : '环境预置'

function invalid(policy: OpsServerPolicy, settings: OpsSettings) {
  if (!validRoot(policy.root)) return '目录至少两级，不能包含空格、上级目录或结尾斜杠。'
  const ids = new Set(settings.base.map(c => c.id))
  for (const [i, c] of policy.commands.entries()) {
    const prefix = '命令 ' + (i + 1) + ' · '
    if (!validId.test(c.id) || ids.has(c.id)) return prefix + '请填写唯一标识，以字母或数字开头，可含点、下划线和短横线。'
    ids.add(c.id)
    if (!text(c.description)) return prefix + '请说明用途。'
    if (!c.args[0]?.startsWith('/') || !checkArgs(c.args)) return prefix + '请填写可执行文件绝对路径，检查参数行是否为空或过长。'
    const presets = new Set<string>()
    for (const preset of c.presets) {
      if (!validId.test(preset.id) || presets.has(preset.id) || !text(preset.label) || !preset.args.length || !checkArgs([...c.args, ...preset.args])) return prefix + '检查参数预设的唯一标识、名称与追加参数。'
      presets.add(preset.id)
    }
  }
  return ''
}

function Rule({ rule: c, edit, remove }: { rule: OpsCommandRule; edit: (c: OpsCommandRule) => void; remove: () => void }) {
  function update(patch: Partial<OpsCommandRule>) { edit({ ...c, ...patch }) }
  function preset(i: number, v: OpsPresetRule) { update({ presets: replace(c.presets, i, v) }) }
  return <div className={s.stack}>
    <div className={s.fields}>
      <label className={s.field}>命令标识<Input value={c.id} maxLength={80} placeholder="例如 clock" onChange={e => update({ id: e.target.value })} /></label>
      <label className={s.field}>命令用途<Input value={c.description} maxLength={128} placeholder="查看服务器时间" onChange={e => update({ description: e.target.value })} /></label>
      <label className={s.field}>可执行文件<Input value={c.args[0]} maxLength={512} placeholder="/usr/bin/date" onChange={e => update({ args: [e.target.value, ...c.args.slice(1)] })} /></label>
      <div className={s.field}>超时（秒）<InputNumber aria-label="超时秒数" value={c.timeoutSeconds} min={1} max={8} precision={0} onChange={n => update({ timeoutSeconds: n || 8 })} /></div>
    </div>
    <label className={s.field}>固定参数（可选）<Input.TextArea rows={2} value={c.args.slice(1).join('\n')} placeholder="每行一个参数，无需引号" onChange={e => update({ args: [c.args[0] ?? '', ...split(e.target.value)] })} /></label>
    {c.presets.map((p, j) => <div className={s.fields} key={j}>
      <label className={s.field}>预设标识<Input maxLength={80} placeholder="utc" value={p.id} onChange={e => preset(j, { ...p, id: e.target.value })} /></label>
      <label className={s.field}>预设名称<Input maxLength={128} placeholder="世界时" value={p.label} onChange={e => preset(j, { ...p, label: e.target.value })} /></label>
      <label className={s.field}>追加参数<Input.TextArea rows={2} placeholder="-u" value={p.args.join('\n')} onChange={e => preset(j, { ...p, args: split(e.target.value) })} /></label>
      <Button onClick={() => update({ presets: c.presets.filter((_, k) => j !== k) })}>删除预设</Button>
    </div>)}
    <div className={s.actions}>
      <Button disabled={c.presets.length >= 32} onClick={() => update({ presets: [...c.presets, emptyPreset()] })}>添加参数预设</Button>
      <Button danger onClick={remove}>删除命令</Button>
    </div>
  </div>
}

function Editor({ client, initial, reload }: { client: Client; initial: OpsSettings; reload: () => void }) {
  const [settings, set] = useState(initial)
  const [draft, change] = useState<OpsServerPolicy>()
  const [review, confirm] = useState(false)
  const p = draft ?? settings.policy
  const update = (v: Partial<OpsServerPolicy>) => change({ ...p, ...v })
  const problem = invalid(p, settings)
  const enabled = settings.base.filter(v => !p.disabled.includes(v.id)).map(v => v.id)
  const names = [...enabled, ...p.commands.map(c => c.id)].join('、')
  const changed = !!draft && JSON.stringify(draft) !== JSON.stringify(settings.policy)
  useDraft(changed)
  return <>
    <Panel title={settings.name + ' · ' + (p.revision ? '策略修订 ' + p.revision : '继承默认配置')}
      extra={<Button onClick={() => requestLeave(reload)}>刷新策略</Button>}>
      <div className={s.stack}>
        {settings !== initial && !draft && <Alert type="success" title="策略已生效" />}
        <div className={s.actions}>
          <ServerLink id={p.nodeId} label="返回服务器运维" />
          <PageLink to="ops" params={{ nodes: p.nodeId, kind: 'command' }} label="新建命令方案" />
        </div>
        <strong>启用的预置命令</strong>
        {settings.base.map(v => <div className={s.row} key={v.id}>
          <Checkbox checked={!p.disabled.includes(v.id)} onChange={e => update({ disabled: e.target.checked ? p.disabled.filter(k => k !== v.id) : [...p.disabled, v.id] })}>{v.id}</Checkbox>
          <div className={s.grow}><Tag>{source(v.id)}</Tag>{v.description} · {v.timeoutSeconds} 秒
            {!!v.presets.length && <div>参数预设 · {v.presets.map(v => v.label).join('、')}</div>}
          </div>
        </div>)}
        <label className={s.field}>文件根目录<Input value={p.root} maxLength={201} placeholder={settings.baseRoot} onChange={e => update({ root: e.target.value.trim() })} /></label>
        <div className={s.muted}>留空继承默认目录 {settings.baseRoot}。请先在服务器上准备好目录，方案中的文件路径相对于此目录。</div>
        <div className={s.actions}>
          <Switch aria-label="允许重启和下线" checked={p.lifecycle} onChange={lifecycle => update({ lifecycle })} />
          <span>允许重启和下线 · 默认{settings.baseLifecycle ? '开启' : '关闭'}，仍需相应操作权限</span>
        </div>
      </div>
    </Panel>
    <Panel title="自定义命令" extra={<Button disabled={p.commands.length >= 64} onClick={() => update({ commands: [...p.commands, emptyRule()] })}>添加命令</Button>}>
      <div className={s.stack}>
        <div className={s.muted}>仅填写受信任的可执行文件与固定参数。每行一个参数，含路径最多 32 项，支持命名的追加参数。请勿填写凭据或密钥。自定义命令执行前需要确认。</div>
        {p.commands.map((c, i) => <Rule key={i} rule={c} edit={next => update({ commands: replace(p.commands, i, next) })}
          remove={() => update({ commands: p.commands.filter((_, j) => j !== i) })} />)}
        {problem && <Alert type="warning" title={problem} />}
        <div>可用命令 · {names || '无'}</div>
        <div className={s.actions}>
          <Button type="primary" disabled={!changed || !!problem} onClick={() => confirm(true)}>保存运维策略</Button>
          <Button disabled={!changed} onClick={() => change(undefined)}>撤销编辑</Button>
        </div>
      </div>
    </Panel>
    {review && <Sensitive client={client} title="更新服务器运维策略"
      danger="变更将立即生效，旧的预检和未派发操作将失效。需要重新保存受影响的定时方案。"
      acknowledge={() => client.call('opsSettingsReview', p)}
      submit={async token => { const result = await client.call('opsSettingsApply', { policy: p, token }); set(result); change(undefined) }}
      close={() => confirm(false)}>
      <div className={s.stack}>
        <strong>{settings.name} · 修订 {p.revision} → {p.revision + 1}</strong>
        <div>可用命令 · {names || '无'}</div>
        {p.commands.map(c => <div key={c.id}>{c.id} · <code>{JSON.stringify(c.args)}</code> · {c.timeoutSeconds} 秒
          {c.presets.map(v => <div key={v.id}>{v.label} · <code>{JSON.stringify(v.args)}</code></div>)}</div>)}
        <div>文件根目录 · {p.root || settings.baseRoot}</div>
        <div>重启和下线 · {p.lifecycle ? '允许' : '停用'}</div>
      </div>
    </Sensitive>}
  </>
}

export default function Settings({ client, nodes, initial, canGroup }: { client: Client; nodes: Node[]; initial: string; canGroup: boolean }) {
  const { replaceQuery } = useNavigation()
  const groups = useRead(client, 'nodeGroups', canGroup)
  const [group, select] = useState<string>()
  const filter = groups.data?.find(g => g.id === group)
  const hosts = nodes.filter(n => n.kind === 'server' && !n.retired && (!group || filter?.members.some(v => v.id === n.id)))
  const id = hosts.find(v => v.id === initial)?.id
  const settings = useQuery(client, 'opsSettings', { id: id ?? '' }, !!id)
  function pick(id?: string) { replaceQuery(p => p.set('settings', id || 'all')) }
  return <div className={s.stack}>
    <PageHeader title="运维设置" description="按服务器维护命令、文件访问范围和生命周期操作。可先按分组筛选，再查看各台服务器的生效策略。"
      actions={<PageLink to="ops" label="返回分批运维" />} />
    <div className={s.fields}>
      {canGroup && <div className={s.field}>服务器分组<Select aria-label="服务器分组" allowClear value={group} placeholder="全部分组"
        options={groups.data?.filter(g => !g.retired && g.servers).map(g => ({ value: g.id, label: g.name }))}
        onChange={v => requestLeave(() => { select(v); pick() })} /></div>}
      <div className={s.field}>选择服务器<Select aria-label="选择服务器" showSearch={{ optionFilterProp: 'label' }} value={id} placeholder="请选择服务器"
        options={hosts.map(n => ({ value: n.id, label: n.name + ' · ' + n.id.slice(0, 6) }))}
        onChange={v => requestLeave(() => pick(v))} /></div>
    </div>
    {groups.error && <Alert type="warning" title={groups.error} />}
    {initial !== 'all' && !id && <Alert type="warning" title="指定服务器不可用，请重新选择。" />}
    {settings.error && <Alert type="error" title={settings.error} action={<Button onClick={settings.reload}>重试</Button>} />}
    {settings.data && <Editor key={id} client={client} initial={settings.data} reload={settings.reload} />}
  </div>
}
