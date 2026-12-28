import CopyableID from '../../patterns/CopyableID'
import { useRef, useState } from 'react'
import { Button, Input, Modal } from 'antd'
import type { Setting, SettingRef, SettingScope } from '../../api/generated'
import type { Client } from '../../api/client'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import type { SettingControl } from '../packages/core'
import SettingScopePicker, { layer, sameScope } from './SettingScopePicker'
import s from '../../patterns/Fields.module.css'

export default function SettingBinding({ context, port, change }: SettingControl) {
  const { account } = context
  const [open, show] = useState(false)
  if (!account.permissions.includes('projects.defaults') && !account.scoped.includes('projects.settings')) {
    return port.setting ? <div className={s.note}>已固定配置 v{port.setting.version}。请申请读取权限后再修改。</div> : null
  }
  function select({ id, version }: SettingRef) {
    change({ ...port, setting: { id, version }, default: undefined, overrides: undefined })
    show(false)
  }
  return <div className={s.field}>
    {port.setting && <div>已固定配置 v{port.setting.version} · <CopyableID value={port.setting.id} label="复制配置编号" /></div>}
    <div className={s.actions}>
      <Button onClick={() => show(true)}>{port.setting ? '查看或切换配置' : '固定配置版本'}</Button>
      {port.setting && <Button onClick={() => change({ ...port, setting: undefined })}>解除固定</Button>}
    </div>
    {open && <Modal open title={'固定配置 · ' + port.name} footer={null} onCancel={() => show(false)}>
      <div className={s.stack}>
        <div className={s.note}>选用后清空此参数的默认值和覆盖来源。新配置不会自动替换已发布流程里的版本。运行时需要执行人仍有读取权限。</div>
        <Picker context={context} port={port} select={select} />
      </div>
    </Modal>}
  </div>
}

function Picker({ context: { client, account }, port, select }: Pick<SettingControl, 'context' | 'port'> & {
  select: (v: SettingRef) => void
}) {
  const current = port.setting
  const [picked, pick] = useState<SettingScope>()
  const summary = useRef<HTMLDivElement>(null)
  // Resolve the actual owner of a pinned version before listing candidates.
  // A name and version can exist in several environments with different values.
  const { data, error, reload } = useQuery(client, 'settingHistory', current ?? { id: '', version: 0 }, !!current)
  if (error) return <div className={s.note}>当前引用不可读，请复核配置权限。<Button onClick={reload}>重新读取</Button></div>
  if (current && !data) return <LoadState state="loading" />
  const value = data?.versions.find(v => v.version === current?.version)
  const latest = data?.versions[0]
  if (current && !value) return <span>固定版本已不可用。</span>
  const origin = { setId: value?.setId, projectId: value?.projectId ?? '', environment: value?.environment ?? '' }
  return <>
    {value && <div className={s.note} ref={summary} tabIndex={-1}>当前固定 {describe(value)}
      {latest && latest.version > value.version && <div>此配置已有 v{latest.version}，切换后请重新预览并发布执行图。</div>}
      {picked && !sameScope(origin, picked) && <div>正在查看其他范围的配置。
        <Button size="small" onClick={() => {
          // Returning removes this button. Keep keyboard focus in the dialog.
          summary.current?.focus()
          pick(undefined)
        }}>回到已固定范围</Button>
      </div>}
    </div>}
    <SettingScopePicker client={client} account={account} route={{ scope: picked ?? origin, change: pick }}>
      {(scope, label) => <Choices client={client} scope={scope} label={label} kind={port.kind} select={select} />}
    </SettingScopePicker>
  </>
}
const describe = (v: Setting) => v.name + ' · ' + layer(v) + ' v' + v.version + ' · ' +
  (v.kind === 'boolean' ? (v.value === 'true' ? '开启' : '关闭') : v.value)

function Choices({ client, scope, label, kind, select }: {
  client: Client; scope: SettingScope; label: string; kind: string; select: (v: SettingRef) => void
}) {
  const { data, error, reload } = useQuery(client, 'projectSettings', scope)
  const [query, find] = useState('')
  if (!data) return <LoadState state={error ? 'error' : 'loading'} retry={reload} />
  if (data.set?.archived) return <div className={s.note}>此集合已归档，既有引用仍有效。请选择其他集合或恢复使用。</div>
  const options = data.values.filter(v => v.kind === kind && v.name.toLowerCase().includes(query.trim().toLowerCase()))
  return <div>
    <p className={s.wrap}>{label} · 仅显示与参数同类型的可见配置</p>
    <Input aria-label="查找同类型配置" value={query} onChange={e => find(e.target.value)} allowClear placeholder="按名称查找" />
    {!options.length && <p>没有匹配项，可先在项目内或「系统设置 → 全局变量」中添加。</p>}
    {options.map(v => <div key={v.id} className={s.row}>
      <div className={s.grow}><strong>{describe(v)}</strong><div>{v.change}</div></div>
      <Button aria-label={'固定 ' + v.name + ' v' + v.version} onClick={() => select(v)}>选用此版</Button>
    </div>)}
  </div>
}
