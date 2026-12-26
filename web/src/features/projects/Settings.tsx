import CopyableID from '../../patterns/CopyableID'
import { useState } from 'react'
import { Alert, Button, Input, Modal, Select, Switch } from 'antd'
import type { Setting, SettingChange, SettingImpact, SettingRef, SettingScope, SettingUse } from '../../api/generated'
import type { Client } from '../../api/client'
import { parkedForm } from '../../patterns/parked'
import { requestLeave } from '../../patterns/useDraft'
import { PageLink } from '../../patterns/Navigation'
import { useProjectTarget } from '../../patterns/projectTarget'
import Sensitive from '../../patterns/Sensitive'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import SettingScopePicker, { layer, sameScope } from './SettingScopePicker'
import s from '../../patterns/Fields.module.css'

const kinds: Record<string, string> = { text: '文本', number: '数字', boolean: '开关' }
const ref = ({ id, version }: Setting): SettingRef => ({ id, version })
const display = (kind: string, value: string) => kind === 'boolean' ? (value === 'true' ? '开启' : '关闭') : value
const described = (v: Setting) => layer(v) + ' · v' + v.version + ' · ' + display(v.kind, v.value)

export default function Settings({ client, account }: Context) {
  const [target, select] = useProjectTarget()
  const params = new URLSearchParams(location.search)
  const [environment, setEnvironment] = useState(params.get('environment') ?? '')
  const orphan = params.has('environment') && !params.has('project')
  const scope = { projectId: orphan ? '' : target ?? '', environment }
  const invalid = target === null || (params.has('environment') &&
    (!environment || params.getAll('environment').length !== 1))
  function change(next: SettingScope) {
    requestLeave(() => {
      select(next.projectId || undefined, next.environment)
      setEnvironment(next.environment)
    })
  }
  return <div className={s.stack}>
    <PageHeader title="分层配置" description="同名配置优先使用环境值，其次为项目值，最后为可读的空间默认值。" />
    <div className={s.note}>仅用于普通配置。请将密码、令牌和密钥存入凭据库，在需要时选择凭据引用。
      <PageLink to="vault" label="管理凭据" /></div>
    {invalid ? <Alert type="warning" title="链接中的配置范围不明确，请重新选择。"
      action={<Button onClick={() => change({ projectId: '', environment: '' })}>重新选择范围</Button>} /> :
      <SettingScopePicker client={client} account={account} route={{ scope, change, syncAddress: true }}>
        {(scope, label) => <>
          {scope.projectId && <div>项目编号 <CopyableID value={scope.projectId} label="复制项目编号" /></div>}
          <Values account={account} client={client} scope={scope} label={label} />
        </>}
      </SettingScopePicker>}
  </div>
}

const settingScope = ({ projectId, environment }: SettingScope) => ({ projectId, environment })
const useSettingDraft = parkedForm<SettingChange>(change => ({ ...change }),
  '暂存不发布，也不保留预览或确认结果。请勿填写密码、令牌或密钥。',
  async (_, saved, client) => (await client.call('projectSettings', settingScope(saved))).editable)

type ScopeProps = Pick<Context, 'account' | 'client'> & { scope: SettingScope; label: string }

export function Values({ account, client, scope, label }: ScopeProps) {
  const { data, error, reload } = useQuery(client, 'projectSettings', scope)
  const [filter, search] = useState('')
  const [edit, start] = useState<SettingChange>()
  const [history, show] = useState<Setting>()
  const [notice, notify] = useState('')
  const [impact, preview] = useState<SettingImpact>()
  const action = useAction()
  function close(v?: Setting) {
    start(undefined)
    preview(undefined)
    action.clear()
    if (v) { notify('已发布 ' + v.name + ' v' + v.version); search(''); reload() }
  }
  const parked = useSettingDraft({ account, client, draft: edit, locked: action.busy || !!impact, close,
    resumeHint: saved => sameScope(saved, scope) ? undefined : '请切回暂存时的配置范围后继续编辑。',
    check: async (_, saved) => {
      const fresh = await client.call('projectSettings', settingScope(saved))
      if (!fresh.editable || !sameScope(saved, scope)) return
      const current = fresh.values.find(v => v.name === saved.name)
      if ((current?.id ?? '') !== saved.base.id || (current?.version ?? 0) !== saved.base.version) {
        return { changes: ['同名配置或继承值已变化，请刷新后重新编辑。'] }
      }
      if (saved.source && !fresh.values.some(v => sameScope(v, saved) &&
        v.id === saved.source?.id && v.version === saved.source.version)) {
        return { changes: ['固定引用已变化，请刷新后重新选择。'] }
      }
      return { resume: () => { notify(''); start(saved); reload() } }
    },
  })
  if (!data) return <LoadState state={error ? 'error' : 'loading'} retry={reload} />
  const { editable, values } = data
  const matches = values.filter(v => v.name.includes(filter.trim().toLowerCase()))
  function open(v?: Setting) {
    notify('')
    const source = v && sameScope(scope, v) ? v.source : undefined
    start({ ...scope, name: v?.name ?? '', kind: v?.kind ?? 'number', value: source ? '' : v?.value ?? '',
      base: v ? ref(v) : { id: '', version: 0 }, source, change: '' })
  }
  return <Panel title={label} extra={<div className={s.actions}>
    <Button onClick={reload}>刷新</Button>
    {editable && !parked.pending && <Button type="primary" onClick={() => open()}>新增配置</Button>}
  </div>}>
    {parked.prompt}
    {parked.panel}
    {notice && <Alert type="success" title={notice} />}
    {!editable && <div className={s.note}>当前范围只读，可查看历史和引用。</div>}
    {values.length > 0 && <Input placeholder="按名称查找" aria-label="筛选配置" allowClear value={filter} onChange={e => search(e.target.value)} />}
    {!matches.length && <p className={s.muted}>{values.length ? '没有匹配的配置，请清空筛选。' : '当前范围暂无可见配置。'}</p>}
    {matches.map(v => <div key={v.id} className={s.row}>
      <div className={s.grow}><strong>{v.name}</strong> · {kinds[v.kind]}
        <div className={s.wrap}>{described(v)}</div>
        {v.source && <div className={s.muted}>固定引用 {values.find(x => x.id === v.source?.id)?.name ?? <CopyableID value={v.source.id} label="复制配置编号" />} v{v.source.version}</div>}
        <div className={s.muted}>{v.change}</div>
      </div>
      <Button onClick={() => show(v)}>历史与引用</Button>
      {editable && !parked.pending && <Button onClick={() => open(v)}>{sameScope(scope, v) ? '发布新版' : '在本层覆盖'}</Button>}
    </div>)}
    {edit && editable && <Editor client={client} change={edit} set={start} label={label} values={values}
      impact={impact} preview={preview} action={action} parked={parked} close={close} />}
    {history && <History client={client} item={history} close={() => show(undefined)} />}
  </Panel>
}

function Users({ users }: { users: SettingUse[] }) {
  return <div className={s.note}>
    <strong>可见的固定引用</strong>
    {users.length === 0 && <div>未找到引用。</div>}
    {users.map((v, i) => <div key={i}>{v.kind === 'setting' ? '配置' : '流程'} {v.name} v{v.version} 固定使用 v{v.pinned}</div>)}
    <div className={s.muted}>已固定的引用继续使用原版本，需在使用处主动切换。</div>
  </div>
}

function History({ client, item, close }: { client: Client; item: Setting; close: () => void }) {
  const { data, error, reload } = useQuery(client, 'settingHistory', ref(item))
  return <Modal open title={item.name + ' · 历史与引用'} onCancel={close} footer={<Button onClick={close}>关闭历史</Button>}>
    {!data ? <LoadState state={error ? 'error' : 'loading'} retry={reload} /> : <>
      <Users users={data.users} />
      {data.versions.map(v => <div className={s.row} key={v.version}>
        <div className={s.grow}>
          <strong className={s.wrap}>{described(v)}</strong>
          <div>{v.change}</div>
          {v.source && <div>固定引用 <CopyableID value={v.source.id} label="复制配置编号" /> v{v.source.version}</div>}
          <div className={s.muted}>{new Date(v.at).toLocaleString()} · 成员 {v.member}</div>
        </div>
      </div>)}
    </>}
  </Modal>
}

type EditorProps = {
  client: Client; label: string; values: Setting[]; close: (v?: Setting) => void
  change: SettingChange; set: (v: SettingChange) => void
  impact: SettingImpact | undefined; preview: (v?: SettingImpact) => void
  action: ReturnType<typeof useAction>; parked: ReturnType<typeof useSettingDraft>
}

function Editor({ client, change, set, label, values, close, impact, preview, action, parked }: EditorProps) {
  const existing = !!change.base.id
  const duplicate = !existing && values.some(v => v.name === change.name)
  const sources = values.filter(v => sameScope(v, change) && v.kind === change.kind && v.name !== change.name)
  const direct = !change.source
  const selected = sources.find(v => v.id === change.source?.id)
  const stale = !direct && selected?.version !== change.source?.version
  const valid = !duplicate && !stale && /^[a-z][a-z0-9_]{0,39}$/.test(change.name) && !!change.change.trim() &&
    (!direct || !!change.value.trim() && (change.kind !== 'number' || Number.isFinite(Number(change.value))))
  if (impact) return <Sensitive client={client} title="发布配置" danger="未单独覆盖的下级范围会继承新值。"
    acknowledge={() => client.call('settingReview', { change, stamp: impact.stamp })}
    submit={async token => close(await client.call('settingApply', { change, token }))}
    close={() => preview(undefined)}>
    <div className={s.stack}>
      <strong className={s.wrap}>{label} · {change.name}</strong>
      <div className={s.wrap}>原值　{impact.before ? described(impact.before) : '未设置'}</div>
      <div className={s.wrap}>新值　{layer(change)} · v{impact.version} · {display(change.kind, impact.value)}</div>
      {change.source && <div>固定引用 {selected?.name} v{change.source.version}</div>}
      <div className={s.wrap}>{change.change}</div>
      <div className={s.note}>可见的继承范围{!impact.inheriting.length && '为空'}
        {impact.inheriting.map(v => <div key={v}>{v}</div>)}
        {impact.more && <div>仅展示前 100 项，另有更多范围。</div>}
      </div>
      <Users users={impact.users} />
    </div>
  </Sensitive>
  return <Modal open title={(existing ? '发布配置' : '新增配置') + ' · ' + label}
    onCancel={() => { if (!action.busy) close() }} okText="预览变更" cancelText="取消"
    footer={(_, { OkBtn, CancelBtn }) => <div className={s.actions}>{parked.button}<CancelBtn /><OkBtn /></div>}
    confirmLoading={action.busy} okButtonProps={{ disabled: !valid }}
    onOk={() => action.run(async () => {
      preview(await client.call('settingPreview', change))
    })}>
    <div className={s.stack} inert={action.busy}>
      {parked.hint}
      <label className={s.field}>配置名称
        <Input aria-label="配置名称" disabled={existing} maxLength={40} value={change.name} placeholder="例如 sampling_interval"
          onChange={e => set({ ...change, name: e.target.value })} />
      </label>
      <div className={s.muted}>{duplicate ? '名称已存在，请从列表进入发布或覆盖。' : '以小写字母开头，允许小写字母、数字和下划线。'}</div>
      <div className={s.field}>值类型
        <Select aria-label="值类型" disabled={existing} value={change.kind} options={Object.entries(kinds).map(([value, label]) => ({ value, label }))}
          onChange={kind => set({ ...change, kind, source: undefined, value: kind === 'boolean' ? 'false' : '' })} />
      </div>
      {(sources.length > 0 || stale) && <div className={s.field}>取值方式
        <Select aria-label="取值方式" value={stale ? undefined : change.source?.id ?? ''} placeholder="请选择当前版本或直接填写"
          onChange={id => { const source = sources.find(v => v.id === id)
            set({ ...change, source: source && ref(source), value: source ? '' : change.kind === 'boolean' ? 'false' : '' }) }}
          options={[{ value: '', label: '直接填写' }, ...sources.map(v => ({ value: v.id, label: '固定引用 ' + v.name + ' v' + v.version }))]} />
        {stale && <span>引用已有新版本，请重新选择。原发布版本不受影响。</span>}
      </div>}
      {direct && (change.kind === 'boolean' ?
        <div>配置开关　<Switch aria-label="配置开关" checked={change.value === 'true'} onChange={v => set({ ...change, value: String(v) })} /></div> :
        <label className={s.field}>配置值<Input aria-label="配置值" maxLength={300} autoComplete="off" value={change.value}
          onChange={e => set({ ...change, value: e.target.value })} /></label>)}
      <label className={s.field}>变更说明<Input aria-label="变更说明" maxLength={160} value={change.change}
        onChange={e => set({ ...change, change: e.target.value })} /></label>
      {action.error && <Alert type="error" title={action.error + '。检查值、引用或关闭并刷新后重试。'} />}
    </div>
  </Modal>
}
