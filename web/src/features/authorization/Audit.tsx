import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Select, type InputRef } from 'antd'
import { DownOutlined } from '@ant-design/icons'
import Segments from '../../patterns/Segments'
import CopyValue from '../../patterns/CopyValue'
import { shortID } from '../../patterns/identifier'
import a from './Audit.module.css'
import { initial, restoredAudit, sizeOptions, useAuditRefresh } from './auditFilters'
import { listOwner } from './accessObjects'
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
  ['notifications.inbox.read', '标记站内通知已读'], ['notifications.inbox.subscribe', '更新站内订阅'],
  ['notifications.configure', '配置邮件发信通道'], ['notifications.verify.request', '申请邮箱验证'],
  ['notifications.verify.confirm', '确认邮箱验证码'], ['notifications.preferences', '更新邮件偏好'],
  ['notifications.queue.verify', '验证邮件入队'], ['notifications.queue.test', '测试邮件入队'],
  ['notifications.queue.device', '设备告警邮件入队'], ['notifications.queue.service', '服务告警邮件入队'],
  ['notifications.mail.sent', '邮件已获服务器接收'], ['notifications.mail.failed', '邮件提交失败'],
  ['notifications.mail.queued', '邮件等待重试'], ['notifications.mail.unknown', '邮件提交结果不明'],
  ['notifications.mail.cancelled', '取消邮件'], ['notifications.reconcile.retry', '复核后重试邮件'],
  ['notifications.reconcile.confirmed', '确认邮件已提交'], ['notifications.reconcile.abandoned', '放弃未确认邮件'],
  ['ai.control.policy.enabled', '启用助手受限工具策略'], ['ai.control.policy.disabled', '停用助手受限工具策略'], ['ai.tool.policy', '修改助手草稿工具策略'],
  ['account.login', '登录'], ['account.logout', '退出登录'], ['account.password', '修改密码'],
  ['account.password_skip', '跳过初始改密提醒'], ['root.install', '添加安装超级管理员'], ['root.refresh', '更新安装账号权限'],
  ['account.revoke', '撤销会话'], ['account.switch', '切换空间'], ['account.verify', '身份验证'],
  ['members.rename', '修改成员显示名称'], ['members.password.reset', '重置成员临时密码'],
  ['space.create', '创建空间'], ['space.rename', '修改空间名称'],
  ['module.enabled', '启用模块'], ['module.disabled', '停用模块'], ['module.draining', '模块排空中'],
  ['instance.backup.list', '查看实例备份'], ['instance.backup.transfer', '传输实例备份'],
  ['instance.backup.create.review', '复核创建实例备份'], ['instance.backup.download.review', '复核下载实例备份'],
  ['instance.backup.create.start', '开始创建实例备份'], ['instance.backup.create', '创建实例备份'],
  ['instance.backup.verify.start', '开始校验实例备份'], ['instance.backup.verify', '校验实例备份'],
  ['instance.backup.download.start', '开始准备备份归档'], ['instance.backup.download', '授权下载实例备份'],
  ['members.add', '添加成员'], ['members.status', '变更成员状态'], ['role.create', '创建角色'],
  ['role.update', '修改角色'], ['binding.create', '分配角色'], ['binding.revoke', '撤回授权'],
  ['group.create', '新建授权组'], ['group.update', '编辑授权组'], ['limit.create', '分配委派上限'], ['limit.revoke', '撤回委派上限'],
  ['confirmation.issue', '签发确认'], ['confirmation.consume', '使用确认'], ['limit.adopt', '追加委派上限'],
  ['ops.diagnostic.accept', '受理只读诊断'],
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

for (const [tool, label] of Object.entries({ run_execution_flow: '运行纯计算图', inspect_servers: '单机巡检', execute_command: '固定只读命令' })) {
  for (const [state, title] of Object.entries({ pending: '发起提案', approved: '独立复核通过', rejected: '驳回提案',
    revoked: '撤回提案', admitted: '业务已受理', reconciled: '核对原回执' })) {
    names.set('ai.control.' + tool + '.' + state, label + ' · ' + title)
  }
}

for (const [channel, label] of Object.entries({ agent: '节点代理', ssh: 'SSH' })) {
  for (const [state, title] of Object.entries({ queued: '已排队', offered: '待开始', running: '处理中', success: '成功',
    failed: '失败', rejected: '已拒绝', offline: '离线', timeout: '已超时', cancelled: '已取消', unknown: '结果未知' })) {
    names.set('ops.diagnostic.' + channel + '.' + state, label + ' 只读诊断 · ' + title)
  }
}

const receipt = /^[a-zA-Z0-9_.:-]{1,128}$/
const matched: Record<string, string> = { action: '操作命中', subject: '主体命中', target: '目标命中', cause: '关联号命中' }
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

export default function Audit({ client, account }: Context) {
  const { params, memory, navigate, replaceQuery } = useNavigation()
  const input = useRef<InputRef>(null)
  const resultArea = useRef<HTMLDivElement>(null)
  const causes = params.getAll('cause')
  const cause = causes[0]
  const targets = params.getAll('target')
  const target = targets[0]
  // Same identifier alphabet as the audit writer. A well-formed ID still
  // has to resolve through the current space's authorized business records.
  const badLink = causes.length + targets.length > 1 ||
    [...causes, ...targets].some(id => !receipt.test(id))
  const exact = badLink || cause !== undefined || target !== undefined
  const owner = listOwner(account, false)
  const saved = !exact && memory.filters?.filter === owner ? memory.filters : undefined
  const [restored] = useState(() => exact || saved ? undefined : restoredAudit(owner))
  const [filter, set] = useState(() => {
    if (badLink) return initial
    if (saved?.audit) {
      const { category, field, subject, target, start, end, outcome, limit } = saved.audit
      return { category, field, subject, target, start, end, outcome, limit, query: saved.keyword }
    }
    return cause ? { ...initial, category: '', field: 'cause', query: cause } :
      target ? { ...initial, category: '', field: 'target', query: target } : restored?.filter ?? initial
  })
  const [more, expand] = useState(saved?.audit?.expanded ?? restored?.expanded ?? false)
  useAuditRefresh(exact ? '' : owner, filter, more)
  const [pages, jump] = useState<string[]>(() => saved?.audit?.pages ?? [])
  function turn(next: string[]) {
    resultArea.current?.focus({ preventScroll: true })
    resultArea.current?.scrollIntoView({ block: 'start' })
    jump(next)
  }
  const [terms, debounce] = useState(filter)
  function change(patch: Partial<typeof initial>) {
    if ((cause !== undefined || target !== undefined) && (patch.query !== undefined || patch.field !== undefined)) {
      replaceQuery(p => { p.delete('cause'); p.delete('target') })
    }
    set(old => ({ ...old, ...patch, ...(patch.field !== undefined && patch.field !== 'combined' && { subject: '', target: '' }) }))
    jump([])
  }
  useEffect(() => {
    const timer = window.setTimeout(() => debounce(filter), 200)
    return () => window.clearTimeout(timer)
  }, [filter])
  const { start, end, field, outcome, category, limit } = filter
  const from = start ? Date.parse(start) : 0
  const until = end ? Date.parse(end) : 0
  const invalid = from < 0 || until < 0 || !Number.isFinite(from + until) || !!end && from >= until
  const combined = field === 'combined'
  const ready = terms.query === filter.query && terms.subject === filter.subject && terms.target === filter.target
  const word = filter.query.trim()
  const empty = combined && !word && !filter.subject.trim() && !filter.target.trim()
  const missing = field === 'cause' && !filter.query.trim()
  const alias = (!field || field === 'action' || combined) && [...names].find(([, label]) => word === label)
  const { data, error, reload } = useQuery(client, 'auditSearch', {
    before: pages.at(-1) ?? '', field, query: alias ? alias[0] === 'account.login' ? 'login' : alias[0] : word,
    ...(combined && { subject: filter.subject.trim(), target: filter.target.trim() }),
    outcome, category, limit, start: from, end: until,
  }, !badLink && !invalid && !missing && !empty && ready)
  const results = data?.items
  // Only an exact, server-confirmed business receipt may leave this visit.
  // The title of an action might have been translated to another query.
  const shortcut = !field && !alias && data?.hasTrace && receipt.test(word)
  useListPosition(memory, !!data, { filter: owner, keyword: filter.query, audit: { category, field, subject: filter.subject, target: filter.target, start, end, outcome, limit, pages, expanded: more } })
  return <div className={s.stack}>
    <PageHeader title="空间审计" description="默认查看人员操作，切换到全部可检索所有留存记录。时间按本地时区。"
      actions={<Button onClick={() => { jump([]); reload() }}>刷新记录</Button>} />
    <Panel>
      <div className={a.sources}>
        <Segments label="记录来源" options={{ people: '人员操作', devices: '设备通讯', system: '系统及其他', '': '全部' }}
          value={category} change={category => change({ category })} />
        <div className={s.actions}>
          <Button onClick={() => change({ ...initial, limit })}>清除筛选</Button>
          {cause && results?.some(row => row.cause === cause) && <CopyTrace key={cause} cause={cause} />}
        </div>
      </div>
      {category === 'system' && <div className={a.searchNote}>含应用、系统任务和未关联人员的记录，不含设备通讯。以人员身份执行的任务仍归入人员操作。</div>}
      <div className={a.filters} data-expanded={more}>
        <label className={s.field}>{combined ? '操作' : '查找记录'}<Input ref={input} aria-label={combined ? '操作' : '查找记录'} value={filter.query} allowClear maxLength={160}
          placeholder={combined ? '操作名称或操作键' : field === 'cause' ? '粘贴完整的群控号或操作号' : '群控、可见登录名、设备名或关联号'} onChange={e => change({ query: e.target.value })} /></label>
        <div className={a.more}>
          <Button type="link" aria-expanded={more} onClick={() => expand(!more)}>
            {more ? '收起筛选' : '更多筛选'}{!more && (field || outcome || start || end) && ' · 已生效'}
          </Button>
        </div>
        <label className={s.field}>查找范围<Select aria-label="查找范围" value={field} onChange={field => change(field === 'cause' ? { field, category: '' } : { field })}
          options={[{ value: '', label: '操作、主体、目标和关联号' }, { value: 'combined', label: '组合筛选' },
            { value: 'cause', label: '关联编号（精确）' }, { value: 'action', label: '仅操作' },
            { value: 'subject', label: '仅主体' }, { value: 'target', label: '仅目标' }]} /></label>
        {combined && <>
          <label className={s.field}>主体<Input aria-label="主体" value={filter.subject} allowClear maxLength={160}
            placeholder="登录名、名称或编号" onChange={e => change({ subject: e.target.value })} /></label>
          <label className={s.field}>目标<Input aria-label="目标" value={filter.target} allowClear maxLength={160}
            placeholder="目标名称或编号" onChange={e => change({ target: e.target.value })} /></label>
        </>}
        <label className={s.field}>执行结果<Select aria-label="执行结果" value={outcome} onChange={outcome => change({ outcome })}
          options={['', ...Object.keys(labels)].map(v => ({ value: v, label: !v ? '全部结果' : labels[v] }))} /></label>
        <label className={s.field}>开始时间（含）<Input aria-label="开始时间" type="datetime-local" value={start}
          onChange={e => change({ start: e.target.value })} /></label>
        <label className={s.field}>结束时间（不含）<Input aria-label="结束时间" type="datetime-local" value={end}
          onChange={e => change({ end: e.target.value })} /></label>
        <div className={s.actions}>
          {combined && <span>同一条记录须符合所有已填条件。</span>}
          {field === 'cause' && <span>按写入先后查看全过程，仅匹配完整的群控号或操作号。</span>}
          {(!field || field === 'action' || combined) && batchWords.includes(word) && <span>包含群控事件 · batches</span>}
          {(!field || field === 'action' || combined) && actionWords.includes(word) && <span>动作名只匹配有权查看的操作记录</span>}
          {alias && <span>操作键 {alias[0]}</span>}
        </div>
      </div>
    </Panel>
    <div ref={resultArea} tabIndex={-1} role="region" aria-label="审计结果">
      {badLink ? <Alert type="warning" title="关联链接无效，请清除筛选后重新查询" /> :
        empty ? <Alert type="info" title="请至少填写操作、主体或目标中的一项" /> :
        missing ? <Alert type="info" title="请填写完整的业务关联号" /> :
        invalid ? <Alert type="warning" title="请选择有效的时间范围，结束时间须晚于开始时间" /> :
        error ? <NextStep kind="error" message={error} retry={reload} /> :
        !data || !results ? <LoadState state="loading" /> :
          <Panel title={'第 ' + (pages.length + 1) + ' 页 · 本页 ' + results.length + ' 条'}
            extra={(pages.length > 0 || !!data.next || results.length > initial.limit) &&
              <Select aria-label="审计每页条数" options={sizeOptions} value={limit} onChange={limit => change({ limit })} />}>
            {!field && word && <div className={a.searchNote}>
              <span>普通检索会查找操作、主体、目标和关联号。同一条记录只计一次。</span>
              {shortcut && <div className={s.actions}>
                <Button data-list-row="exact-trace" onClick={() => navigate(tracePath(word))}>仅看精确关联</Button>
                <span>按写入顺序查看该编号的全部记录，返回后保留当前筛选。</span>
              </div>}
            </div>}
            {!results.length ? <NextStep kind="empty"
              message="名称只匹配当前有权读取的节点和成员。可清除筛选，或使用完整的操作号或群控号查找。"
              action={<>
                <Button onClick={() => {
                  change({ ...initial, limit, category: '', field: 'cause' })
                  input.current?.focus()
                }}>按操作号或群控号查找</Button>
                <PageLink to="capabilities" label="查看我的权限" />
              </>} /> : <div className={s.muted}>
              本页写入顺序从 {time(results[0]!.at)} 到 {time(results.at(-1)!.at)}
            </div>}
            {!!results.length && <div className={a.header} aria-hidden="true">
              <span>本地时间</span><span>操作</span><span>主体</span><span>目标</span><span>结果</span>
            </div>}
            {results.map((row, i) => <article key={[row.cause, row.action, row.target, row.at, i].join('/')} className={a.row}
              aria-label={row.action} data-list-row={[row.cause, row.action, row.target, row.at].join('/')}>
              <details>
                <summary>
                  <time dateTime={new Date(row.at).toISOString()}>{time(row.at)}</time>
                  <span>
                    <strong>{names.get(row.action) ?? row.action}</strong>
                    {!!row.matched?.length && <span className={a.matches}>
                      {row.matched.map(key => matched[key] && <span key={key}>{matched[key]}</span>)}
                    </span>}
                  </span>
                  <span>{row.subjectName || shortID(row.subject) || '—'}</span>
                  <span>{row.targetName || shortID(row.target) || '—'}</span>
                  <span><Status tone={row.outcome === 'ok' ? 'success' : row.outcome === 'denied' ? 'warning' : 'neutral'}>
                    {labels[row.outcome] || row.outcome}
                  </Status></span>
                  <DownOutlined aria-hidden="true" />
                </summary>
                <div className={a.details}>
                  <div>操作键 <code>{row.action}</code> · 结果 <code>{row.outcome}</code></div>
                  {row.subjectName && <div>操作主体 · {row.subjectName}</div>}
                  <div>主体 <code>{row.subject}</code></div>
                  {row.targetName && <div>当前目标 · {row.targetName}</div>}
                  <div>目标 <code>{row.target}</code></div>
                  {row.cause && <div className={s.actions}>
                    <span>关联号 <code>{row.cause}</code></span>
                    <CopyValue value={row.cause} label="复制关联号" />
                    {!cause && <Button type="link" onClick={() => navigate(tracePath(row.cause!))}>查看全过程</Button>}
                  </div>}
                </div>
              </details>
            </article>)}
            {(pages.length > 0 || data.next) && <div className={s.actions}>
              <Button disabled={!pages.length} onClick={() => turn(pages.slice(0, -1))}>上一页</Button>
              <Button disabled={!data.next} onClick={() => turn([...pages, data.next])}>{field === 'cause' ? '后续记录' : '更早记录'}</Button>
            </div>}
          </Panel>}
    </div>
  </div>
}
