import CopyableID from '../../patterns/CopyableID'
import { useState } from 'react'
import { Alert, Button, Input, Modal, Select, Switch } from 'antd'
import type { Setting, SettingChange, SettingImpact, SettingRef, SettingScope, SettingUse } from '../../api/generated'
import type { Client } from '../../api/client'
import { parkedForm } from '../../patterns/parked'
import { PageLink } from '../../patterns/Navigation'
import Sensitive from '../../patterns/Sensitive'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { layer, sameScope } from './SettingScopePicker'
import VariableBatch, { type BatchMode } from './VariableBatch'
import { variableProblem } from './dotenv'
import s from '../../patterns/Fields.module.css'

const kinds: Record<string, string> = { text: '文本', number: '数字', boolean: '开关' }
const ref = ({ id, version }: Setting): SettingRef => ({ id, version })
const display = (kind: string, value: string) => kind === 'boolean' ? (value === 'true' ? '开启' : '关闭') : value || '（空）'
const described = (v: Setting) => layer(v) + ' · v' + v.version + ' · ' + display(v.kind, v.value)

export default function Settings({ client, account }: Context) {
  return <div className={s.stack}>
    <PageHeader title="全局变量" description="在当前空间内共享。项目可覆盖全局变量，具体环境的同名变量优先生效。" />
    <Values account={account} client={client} scope={{ projectId: '', environment: '' }} label="空间默认" />
  </div>
}

const settingScope = ({ projectId, environment, setId }: SettingScope) => ({ projectId, environment, setId })
const useSettingDraft = parkedForm<SettingChange>(change => ({ ...change }),
  '暂存不发布，也不保留预览或确认结果。请勿填写密码、令牌或密钥。',
  async (_, saved, client) => (await client.call('projectSettings', settingScope(saved))).editable)

type ScopeProps = Pick<Context, 'account' | 'client'> & { scope: SettingScope; label: string; onSaved?: () => void }

export function Values({ account, client, scope, label, onSaved }: ScopeProps) {
  const { data, error, reload } = useQuery(client, 'projectSettings', scope)
  const [filter, search] = useState('')
  const [edit, start] = useState<SettingChange>()
  const [batch, setBatch] = useState<BatchMode>()
  const [history, show] = useState<Setting>()
  const [notice, notify] = useState('')
  const [impact, preview] = useState<SettingImpact>()
  const action = useAction()
  function close(v?: Setting) {
    start(undefined)
    preview(undefined)
    action.clear()
    if (v) { notify('已发布 ' + v.name + ' v' + v.version); search(''); reload(); onSaved?.() }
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
  const matches = values.filter(v => v.name.toLowerCase().includes(filter.trim().toLowerCase()))
  function open(v?: Setting) {
    notify('')
    const source = v && sameScope(scope, v) ? v.source : undefined
    start({ ...scope, name: v?.name ?? '', kind: v?.kind ?? 'text', value: source ? '' : v?.value ?? '',
      base: v ? ref(v) : { id: '', version: 0 }, source, change: '' })
  }
  return <Panel title={label} extra={<div className={s.actions}>
    <Button onClick={reload}>刷新</Button>
    {editable && !parked.pending && <>
      <Button onClick={() => setBatch('import')}>导入 .env</Button>
      <Button onClick={() => setBatch('edit')}>批量编辑</Button>
      <Button type="primary" onClick={() => open()}>新增变量</Button>
    </>}
  </div>}>
    <div className={s.stack}>
      <div className={s.actions}>
        <span className={s.muted}>{scope.setId ? '在执行图入口选用这个集合。已固定版本的执行图不会自动变更。' : '构建和部署会自动注入普通变量，值以明文显示。'}密码、密钥和令牌请存入凭据库。</span>
        <PageLink to="vault" label="管理凭据" />
      </div>
      {parked.prompt}
      {parked.panel}
      {notice && <Alert type="success" title={notice} />}
      {!editable && <div className={s.note}>当前范围只读，可查看历史和引用。</div>}
      {values.length > 0 && <Input placeholder="按名称查找" aria-label="筛选变量" allowClear value={filter} onChange={e => search(e.target.value)} />}
      {!matches.length && <p className={s.muted}>{values.length ? '没有匹配的变量，请清空筛选。' : '当前范围还没有变量。'}</p>}
    </div>
    {matches.map(v => <div key={v.id} className={s.row}>
      <div className={s.grow}><strong>{v.name}</strong> · {kinds[v.kind]}
        <div className={s.wrap}>{described(v)}</div>
        {v.source && <div className={s.muted}>固定引用 {values.find(x => x.id === v.source?.id)?.name ?? <CopyableID value={v.source.id} label="复制配置编号" />} v{v.source.version}</div>}
        <div className={s.muted}>{v.change}</div>
      </div>
      <Button onClick={() => show(v)}>历史与引用</Button>
      {editable && !parked.pending && <>
        <Button onClick={() => open(v)}>{sameScope(scope, v) ? '编辑' : '覆盖'}</Button>
        {sameScope(scope, v) && <Button danger onClick={() => setBatch(v)}>移除</Button>}
      </>}
    </div>)}
    {edit && editable && <Editor client={client} change={edit} set={start} label={label} values={values}
      impact={impact} preview={preview} action={action} parked={parked} close={close} />}
    {batch && editable && <VariableBatch mode={batch} client={client} values={values} scope={scope} label={label}
      close={message => {
        setBatch(undefined)
        if (message) { notify(message); search(''); reload(); onSaved?.() }
      }} />}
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
  const problem = variableProblem(change.name, direct ? change.value : selected?.value ?? '', change.kind)
  const valid = !duplicate && !stale && !problem
  const publish = { ...change, change: change.change.trim() || (existing ? '修改变量' : '新增变量') }
  if (impact) return <Sensitive client={client} title="保存变量" danger="未单独覆盖的下级范围会继承新值。"
    acknowledge={() => client.call('settingReview', { change: publish, stamp: impact.stamp })}
    submit={async token => close(await client.call('settingApply', { change: publish, token }))}
    close={() => preview(undefined)}>
    <div className={s.stack}>
      <strong className={s.wrap}>{label} · {change.name}</strong>
      <div className={s.wrap}>原值　{impact.before ? described(impact.before) : '未设置'}</div>
      <div className={s.wrap}>新值　{layer(change)} · v{impact.version} · {display(change.kind, impact.value)}</div>
      {change.source && <div>固定引用 {selected?.name} v{change.source.version}</div>}
      <div className={s.wrap}>{publish.change}</div>
      <div className={s.note}>可见的继承范围{!impact.inheriting.length && '为空'}
        {impact.inheriting.map(v => <div key={v}>{v}</div>)}
        {impact.more && <div>仅展示前 100 项，另有更多范围。</div>}
      </div>
      <Users users={impact.users} />
    </div>
  </Sensitive>
  return <Modal open title={(existing ? '保存变量' : '新增变量') + ' · ' + label}
    onCancel={() => { if (!action.busy) close() }} okText="预览变更" cancelText="取消"
    footer={(_, { OkBtn, CancelBtn }) => <div className={s.actions}>{parked.button}<CancelBtn /><OkBtn /></div>}
    confirmLoading={action.busy} okButtonProps={{ disabled: !valid }}
    onOk={() => action.run(async () => {
      preview(await client.call('settingPreview', publish))
    })}>
    <div className={s.stack} inert={action.busy}>
      {parked.hint}
      <label className={s.field}>变量名
        <Input aria-label="变量名" disabled={existing} maxLength={128} value={change.name} placeholder="例如 NODE_ENV"
          onChange={e => set({ ...change, name: e.target.value })} />
      </label>
      <div className={s.muted}>{duplicate ? '名称已存在，请从列表进入编辑或覆盖。' : '区分大小写，可使用英文字母、数字和下划线，不能以数字开头。'}</div>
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
        <label className={s.field}>变量值<Input.TextArea aria-label="变量值" autoSize={{ minRows: 2, maxRows: 7 }} maxLength={4096} autoComplete="off" value={change.value}
          onChange={e => set({ ...change, value: e.target.value })} /></label>)}
      {problem && change.name && <Alert type="warning" title={problem} />}
      <label className={s.field}>变更说明（选填）<Input aria-label="变更说明" placeholder={publish.change} maxLength={160} value={change.change}
        onChange={e => set({ ...change, change: e.target.value })} /></label>
      {action.error && <Alert type="error" title={action.error + '。检查值、引用或关闭并刷新后重试。'} />}
    </div>
  </Modal>
}
