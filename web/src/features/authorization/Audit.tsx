import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Select, type InputRef } from 'antd'
import { actionWords, batchWords } from '../../patterns/businessWords'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import NextStep from '../../patterns/NextStep'
import { useQuery } from '../../patterns/useQuery'
import { useListPosition } from '../../patterns/visits'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = { ok: '成功', denied: '拒绝', failed: '失败', unknown: '结果不明' }
const names = new Map([
  ['account.login', '登录'], ['account.logout', '退出登录'], ['account.password', '修改密码'],
  ['account.password_skip', '跳过初始改密提醒'], ['root.install', '添加安装超级管理员'], ['root.refresh', '更新安装账号权限'],
  ['account.revoke', '撤销会话'], ['account.switch', '切换空间'], ['account.verify', '身份验证'],
  ['members.add', '添加成员'], ['members.status', '变更成员状态'], ['role.create', '创建角色'],
  ['role.update', '修改角色'], ['binding.create', '分配角色'], ['binding.revoke', '撤回授权'],
  ['confirmation.issue', '签发确认'], ['confirmation.consume', '使用确认'], ['limit.adopt', '追加委派上限'],
  ['identity.device.heartbeat', '设备心跳'], ['actions.result.succeeded', '动作成功'], ['actions.result.failed', '动作失败'],
  ['batches.accept', '群控受理'], ['batches.pause.threshold', '群控因失败项达到上限而暂停'], ['batches.continue', '群控继续'],
  ['batches.reserve', '群控目标已预留'], ['batches.release', '群控批次已放行'], ['batches.pause.between', '群控批间暂停'],
  ['batches.target.queued', '群控单台动作已排队'], ['batches.target.sent', '群控单台动作已发送'],
  ['batches.target.received', '设备已收到群控动作'], ['batches.target.succeeded', '群控单台动作成功'],
  ['batches.finished.success', '群控全部成功'], ['actions.accept', '受理动作'], ['actions.dispatch', '发送动作'],
  ['actions.received', '设备收到动作'], ['actions.confirm', '状态已确认'], ['actions.late.succeeded', '成功回执迟到'],
  ['actions.reconcile.executed', '人工核对已执行'], ['actions.reconcile.not_executed', '人工核对未执行'],
  ['identity.exchange', '设备交换'], ['identity.device.renew', '设备续期'], ['identity.device.connect', '设备连接'],
  ['job.failed', '任务失败'], ['job.done', '任务完成'], ['job.reject', '拒绝任务'], ['job.lost', '任务失联'],
])

const initial = { category: '', query: '', field: '', start: '', end: '', outcome: '' }
const time = (v: number) => new Date(v).toLocaleString('zh-CN', { hour12: false })
const tracePath = (cause: string) => '/console/audit?' + new URLSearchParams({ cause })

function CopyTrace({ cause }: { cause: string }) {
  const [state, set] = useState<'ready' | 'copied' | 'manual'>('ready')
  const link = new URL(tracePath(cause), location.origin).href
  async function copy() {
    try {
      await navigator.clipboard.writeText(link)
      set('copied')
    } catch {
      set('manual')
    }
  }
  return <>
    <Button onClick={() => void copy()}>复制全过程链接</Button>
    {state === 'copied' && <span role="status">已复制全过程链接</span>}
    {state === 'manual' && <label className={s.field}>请手动复制全过程链接
      <Input readOnly value={link} onFocus={e => e.target.select()} />
    </label>}
  </>
}

export default function Audit({ client }: Context) {
  const { params, memory, navigate, replaceQuery } = useNavigation()
  const input = useRef<InputRef>(null)
  const causes = params.getAll('cause')
  const cause = causes[0]
  // Same identifier alphabet as the audit writer. A well-formed ID still
  // has to resolve through the current space's authorized business records.
  const badLink = causes.length > 1 || cause !== undefined && !/^[a-zA-Z0-9_.:-]{1,128}$/.test(cause)
  const saved = memory.filters
  const [filter, set] = useState(() => {
    if (badLink) return initial
    if (saved?.audit) {
      const { category, field, start, end, outcome } = saved.audit
      return { category, field, start, end, outcome, query: saved.keyword }
    }
    return cause ? { ...initial, field: 'cause', query: cause } : initial
  })
  const [pages, jump] = useState<string[]>(() => saved?.audit?.pages ?? [])
  const [term, debounce] = useState(filter.query)
  function change(patch: Partial<typeof initial>) {
    if (cause !== undefined && (patch.query !== undefined || patch.field !== undefined)) {
      replaceQuery(p => p.delete('cause'))
    }
    set(old => ({ ...old, ...patch }))
    jump([])
  }
  useEffect(() => {
    const timer = window.setTimeout(() => debounce(filter.query), 200)
    return () => window.clearTimeout(timer)
  }, [filter.query])
  const { start, end, field, outcome, category } = filter
  const from = start ? Date.parse(start) : 0
  const until = end ? Date.parse(end) : 0
  const invalid = from < 0 || until < 0 || !Number.isFinite(from + until) || !!end && from >= until
  const word = term.trim()
  const missing = field === 'cause' && !filter.query.trim()
  const alias = (!field || field === 'action') && [...names].find(([, label]) => word === label)
  const { data, error, reload } = useQuery(client, 'auditSearch', {
    before: pages.at(-1) ?? '', field, query: alias ? alias[0] === 'account.login' ? 'login' : alias[0] : word,
    outcome, category, start: from, end: until,
  }, !badLink && !invalid && !missing && filter.query === term)
  const results = data?.items
  useListPosition(memory, !!data, { keyword: filter.query, audit: { category, field, start, end, outcome, pages } })
  return <div className={s.stack}>
    <PageHeader title="空间审计" description="在当前空间的全部留存记录中查询，按业务关联号精确查找时从受理开始，其他查询从最新开始。每页最多 100 条。时间按本地时区。"
      actions={<Button onClick={() => { jump([]); reload() }}>刷新记录</Button>} />
    <div role="group" aria-label="记录来源" className={s.actions}>
      {Object.entries({ '': '全部', people: '人员操作', devices: '设备通讯' }).map(([value, label]) =>
        <Button key={value} type={category === value ? 'primary' : 'default'} aria-pressed={category === value}
          onClick={() => change({ category: value })}>{label}</Button>)}
    </div>
    <div className={s.fields}>
      <label className={s.field}>查找记录<Input ref={input} aria-label="查找记录" value={filter.query} allowClear maxLength={160}
        placeholder={field === 'cause' ? '粘贴完整的群控号或操作号' : '群控、登录、设备名或业务关联号'} onChange={e => change({ query: e.target.value })} /></label>
      <label className={s.field}>查找范围<Select aria-label="查找范围" value={field} onChange={field => change({ field })}
        options={[{ value: '', label: '操作、主体、目标和关联号' }, { value: 'cause', label: '关联编号（精确）' }, { value: 'action', label: '仅操作' },
          { value: 'subject', label: '仅主体' }, { value: 'target', label: '仅目标' }]} /></label>
      <label className={s.field}>执行结果<Select aria-label="执行结果" value={outcome} onChange={outcome => change({ outcome })}
        options={['', ...Object.keys(labels)].map(v => ({ value: v, label: !v ? '全部结果' : labels[v] }))} /></label>
      <label className={s.field}>开始时间（含）<Input aria-label="开始时间" type="datetime-local" value={start}
        onChange={e => change({ start: e.target.value })} /></label>
      <label className={s.field}>结束时间（不含）<Input aria-label="结束时间" type="datetime-local" value={end}
        onChange={e => change({ end: e.target.value })} /></label>
    </div>
    <div className={s.actions}>
      <Button onClick={() => change(initial)}>清除筛选</Button>
      {cause && results?.some(row => row.cause === cause) && <CopyTrace cause={cause} />}
      {field === 'cause' && <span>按写入先后查看全过程，仅匹配完整的群控号或操作号。</span>}
      {(!field || field === 'action') && batchWords.includes(word) && <span>包含群控事件 · batches</span>}
      {(!field || field === 'action') && actionWords.includes(word) && <span>动作名只匹配有权查看的操作记录</span>}
      {alias && <span>操作键 {alias[0]}</span>}
    </div>
    {badLink ? <Alert type="warning" title="关联链接无效，请清除筛选后重新查询" /> :
      missing ? <Alert type="info" title="请填写完整的业务关联号" /> :
      invalid ? <Alert type="warning" title="请选择有效的时间范围，结束时间须晚于开始时间" /> :
      error ? <NextStep kind="error" message={error} retry={reload} /> :
      !data || !results ? <LoadState state="loading" /> :
        <Panel title={'第 ' + (pages.length + 1) + ' 页 · 本页 ' + results.length + ' 条'}>
          {!results.length ? <NextStep kind="empty"
            message="名称只匹配当前有权读取的节点和成员。可清除筛选，或使用完整的操作号或群控号查找。"
            action={<>
              <Button onClick={() => {
                change({ ...initial, field: 'cause' })
                input.current?.focus()
              }}>按操作号或群控号查找</Button>
              <PageLink to="capabilities" label="查看我的权限" />
            </>} /> : <div className={s.muted}>
            本页写入顺序从 {time(results[0]!.at)} 到 {time(results.at(-1)!.at)}
          </div>}
          {results.map((row, i) => <article key={i} className={s.row} aria-label={row.action}
            data-list-row={[row.cause, row.action, row.target, row.at].join('/')}>
            <div className={s.grow}>
              {names.has(row.action) && <strong>{names.get(row.action)} </strong>}
              <span className={s.code}>{row.action}</span>
              {row.subjectName && <div>操作主体 · {row.subjectName}</div>}
              <div className={s.code}>主体 {row.subject}</div>
              {row.targetName && <div>当前目标 · {row.targetName}</div>}
              <div className={s.code}>目标 {row.target}</div>
              {row.cause && <div className={s.code}>关联号 {row.cause}
                {!cause && <Button type="link" onClick={() => navigate(tracePath(row.cause!))}>查看全过程</Button>}
              </div>}
              <time className={s.muted} dateTime={new Date(row.at).toISOString()}>
                {time(row.at)}
              </time>
            </div>
            <Status tone={row.outcome === 'ok' ? 'success' : row.outcome === 'denied' ? 'warning' : 'neutral'}>
              {labels[row.outcome] || row.outcome}
            </Status>
          </article>)}
          {(pages.length > 0 || data.next) && <div className={s.actions}>
            <Button disabled={!pages.length} onClick={() => jump(pages.slice(0, -1))}>上一页</Button>
            <Button disabled={!data.next} onClick={() => jump([...pages, data.next])}>{field === 'cause' ? '后续记录' : '更早记录'}</Button>
          </div>}
        </Panel>}
  </div>
}
