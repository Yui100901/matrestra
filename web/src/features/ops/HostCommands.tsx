import { useState } from 'react'
import { Alert, Button, Select } from 'antd'
import type { NodeDetail, OpsCommand, OpsHostCommand, SSHDetail } from '../../api/generated'
import type { Client } from '../../api/client'
import { useAction } from '../../patterns/useAction'
import { useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import Sensitive from '../../patterns/Sensitive'
import CommandInput from './CommandInput'
import HostReceipt from './HostReceipt'
import { results } from './CommandOutput'
import s from '../../patterns/Fields.module.css'

type Choice = { item: OpsCommand; change: OpsHostCommand }
const reasons: Record<string, string> = {
  permission: '执行命令需要当前服务器的运维命令和 SSH 使用授权。',
  unconfigured: '请先配置 SSH 接入。', untrusted: '请先核验当前主机身份。',
  credential: '请核对本人有效的连接凭据引用。', protected: '主机保护策略禁止运行此类命令。',
}

function Impact({ detail, node, choice }: { detail: SSHDetail; node: NodeDetail; choice: Choice }) {
  const { item, change } = choice
  const b = detail.binding
  return <div className={s.note}>
    <strong>{node.name} · {item.id}</strong> · {item.readOnly ? '只读查询' : '可能更改主机'}
    <div>{item.description}</div>
    <div>执行身份 {b.user}@{b.address} · 超时 {item.timeoutSeconds} 秒</div>
    <div>仅此服务器 · 服务器修订 {node.revision} · 接入修订 {b.revision} · 凭据 v{b.version}</div>
    <div>参数组 {item.presets.find(p => p.id === change.preset)?.label ?? '默认参数'}</div>
  </div>
}

export default function HostCommands({ client, node, detail, disabled }: {
  client: Client; node: NodeDetail; detail: SSHDetail; disabled: boolean
}) {
  const { params, replaceQuery } = useNavigation()
  const [page, turn] = useState(1)
  const [finished, finish] = useState('')
  const [command, select] = useState('')
  const [preset, configure] = useState('')
  const [plan, review] = useState<Choice>()
  const [key, renew] = useState(() => crypto.randomUUID())
  const { busy, run, error, clear } = useAction()
  const b = detail.binding
  const history = useQuery(client, 'opsHost', { nodeId: node.id, page }, true, b.revision + '/' + finished)
  const data = history.data
  const target = data?.target
  const current = target && target.nodeId === node.id && target.nodeRevision === node.revision && target.revision === b.revision
  const incoming = params.get('commandRun')
  const id = incoming && params.getAll('commandRun').length === 1 && /^[a-zA-Z0-9_.-]{1,80}$/.test(incoming) ? incoming : ''
  const dedicated = params.get('server') === node.id && params.get('tab') === 'ops'
  const open = dedicated || params.get('commands') === '1' || !!id
  const item = data?.commands.find(v => v.id === command)
  const choice: Choice | undefined = current && data.version && item && (!preset || item.presets.some(v => v.id === preset)) ?
    { item, change: { target, command, preset, version: data.version, requestId: key } } : undefined
  function reset(next = '', option = '') {
    select(next)
    configure(option)
    renew(crypto.randomUUID())
    clear()
  }
  function show(runId: string) {
    replaceQuery(q => { q.set('commands', '1'); q.set('commandRun', runId) })
  }
  async function submit(change: OpsHostCommand, token?: string) {
    try {
      const receipt = await client.call('opsHostApply', { change, token })
      reset()
      turn(1)
      show(receipt.runId)
    } finally {
      // On a lost HTTP response, read history. Never retransmit here.
      history.reload()
    }
  }
  function execute(next?: Choice) {
    if (!next || busy || disabled || plan) return
    if (!next.item.readOnly) review(next)
    else void run(() => submit(next.change))
  }
  if (history.denied) return null
  if (history.error) return <Alert type="warning" title="单机命令暂不可用" action={<Button onClick={history.reload}>重试读取</Button>} />
  if (!open && !data) return null
  return <section className={s.stack} aria-label="单机命令">
    <div className={s.actions}>
      <strong className={s.grow}>单机命令</strong>
      {open && <Button onClick={() => { turn(1); history.reload() }} disabled={busy}>刷新执行历史</Button>}
      {!dedicated && <Button disabled={busy} onClick={() => replaceQuery(q => {
        if (open) { q.delete('commands'); q.delete('commandRun') }
        else q.set('commands', '1')
      })}>{open ? '收起单机命令' : '查看单机命令'}</Button>}
    </div>
    {open && <>
      {error && <Alert showIcon type="error" title={error} description="请先核对执行历史，避免重复操作。" />}
      {!data ? <span>正在读取授权与历史…</span> : data.blocked ? <div className={s.muted}>{reasons[data.blocked] ?? '当前无法执行命令。'}</div> :
        !current ? <Alert type="warning" title="服务器接入已变化，请刷新 SSH 接入。" /> : <>
          {dedicated && !!data.commands.length && <CommandInput key={data.version} commands={data.commands}
            disabled={busy || disabled || !!plan} submit={(item, preset) => {
              if (data.version) execute({ item, change: { target, command: item.id, preset, version: data.version, requestId: crypto.randomUUID() } })
            }} />}
          {dedicated && <div className={s.actions}>
            {data.commands.filter(v => v.readOnly).slice(0, 6).map(v =>
              <Button key={v.id} disabled={busy || disabled} onClick={() => reset(v.id)}>{v.description}</Button>)}
          </div>}
          {!data.commands.length && <Alert type="info" title="此服务器暂时没有启用的命令，请核对运维设置。" />}
          <div className={s.fields}>
            <label className={s.field}>已授权命令<Select aria-label="已授权命令" showSearch={{ optionFilterProp: 'label' }} disabled={busy || disabled}
              placeholder="选择命令" value={command || undefined} onChange={v => reset(v)}
              options={data.commands.map(v => ({ value: v.id, label: v.id + ' · ' + v.description }))} /></label>
            {!!item?.presets.length && <label className={s.field}>参数组<Select aria-label="命令参数组" value={preset}
              disabled={busy || disabled} onChange={v => reset(command, v)}
              options={[{ value: '', label: '默认参数' }, ...item.presets.map(p => ({ value: p.id, label: p.label }))]} /></label>}
          </div>
          {choice && <>
            <Impact node={node} detail={detail} choice={choice} />
            <div><Button type="primary" disabled={disabled || !!plan} loading={busy} onClick={() => execute(choice)}>
              {item?.readOnly ? '运行只读命令' : '核对运行影响'}</Button></div>
          </>}
        </>}
      {id && !history.error && <HostReceipt key={id} id={id} binding={b} client={client} finish={finish} />}
      {data && <div>
        <strong>我的单机执行历史</strong>
        {!data.runs.length && <div className={s.muted}>本页暂无执行记录。</div>}
        {data.runs.map(v => <div key={v.id} className={s.row}>
          <div className={s.grow}>{v.name} · {results[v.status] ?? v.status}
            <div className={s.muted}>{new Date(v.startedAt).toLocaleString('zh-CN')}</div>
            <code className={s.code}>{v.id}</code>
          </div>
          <Button disabled={busy || id === v.id} onClick={() => show(v.id)}>{id === v.id ? '正在查看' : '查看回执'}</Button>
        </div>)}
        {(page > 1 || data.more) && <div className={s.actions}>
          <Button disabled={busy || page === 1} onClick={() => turn(page - 1)}>上一页</Button>
          <span>第 {page} 页</span>
          <Button disabled={busy || !data.more} onClick={() => turn(page + 1)}>下一页</Button>
        </div>}
      </div>}
    </>}
    {plan && <Sensitive client={client} title="确认单机命令" danger="该操作可能修改服务器，已发生的更改不会自动撤销。"
      acknowledge={() => client.call('opsHostReview', plan.change)}
      submit={token => submit(plan.change, token)} close={() => review(undefined)}>
      <Impact node={node} detail={detail} choice={plan} />
    </Sensitive>}
  </section>
}
