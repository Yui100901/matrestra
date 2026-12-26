import { useEffect, useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import { DownOutlined } from '@ant-design/icons'
import Segments from '../../patterns/Segments'
import CopyValue from '../../patterns/CopyValue'
import { shortID } from '../../patterns/identifier'
import a from './Audit.module.css'
import { actionWords, batchWords } from '../../patterns/businessWords'
import { useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = { ok: '成功', denied: '拒绝', failed: '失败', unknown: '结果不明' }
const names = new Map([
  ['account.login', '登录'], ['account.logout', '退出登录'], ['account.password', '修改密码'],
  ['account.password_skip', '跳过初始改密提醒'], ['root.install', '添加安装超级管理员'], ['root.refresh', '更新安装账号权限'],
  ['account.revoke', '撤销会话'], ['account.switch', '切换空间'], ['account.verify', '身份验证'],
  ['module.enabled', '启用模块'], ['module.disabled', '停用模块'], ['module.draining', '模块排空中'],
  ['members.add', '添加成员'], ['members.status', '变更成员状态'], ['role.create', '创建角色'],
  ['role.update', '修改角色'], ['binding.create', '分配角色'], ['binding.revoke', '撤回授权'],
  ['confirmation.issue', '签发确认'], ['confirmation.consume', '使用确认'], ['limit.adopt', '追加委派上限'],
  ['identity.device.heartbeat', '设备心跳'], ['actions.result.succeeded', '动作成功'], ['actions.result.failed', '动作失败'],
  ['batches.accept', '群控受理'], ['batches.pause.threshold', '群控因失败项达到上限而暂停'], ['batches.continue', '群控继续'],
  ['batches.finished.success', '群控全部成功'], ['actions.accept', '受理动作'], ['actions.dispatch', '发送动作'],
  ['actions.received', '设备收到动作'], ['actions.confirm', '状态已确认'], ['actions.late.succeeded', '成功回执迟到'],
  ['actions.reconcile.executed', '人工核对已执行'], ['actions.reconcile.not_executed', '人工核对未执行'],
  ['identity.exchange', '设备交换'], ['identity.device.renew', '设备续期'], ['identity.device.connect', '设备连接'],
  ['job.failed', '任务失败'], ['job.done', '任务完成'], ['job.reject', '拒绝任务'], ['job.lost', '任务失联'],
])

const initial = { category: 'people', query: '', field: '', start: '', end: '', outcome: '' }
const time = (v: number) => new Date(v).toLocaleString('zh-CN', { hour12: false })

export default function Audit({ client }: Context) {
  const { params } = useNavigation()
  const cause = params.get('cause')
  const [filter, set] = useState(() => cause === null ? initial : { ...initial, category: '', field: 'cause', query: cause })
  const [more, expand] = useState(false)
  const [pages, jump] = useState<string[]>([])
  const [term, debounce] = useState(cause ?? '')
  function change(patch: Partial<typeof initial>) {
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
  }, !invalid && !missing && filter.query === term)
  const results = data?.items
  return <div className={s.stack}>
    <PageHeader title="空间审计" description="默认查看人员操作，切换到全部可检索所有留存记录。时间按本地时区，每页最多 100 条。"
      actions={<Button onClick={() => { jump([]); reload() }}>刷新记录</Button>} />
    <Panel>
      <div className={a.sources}>
        <Segments label="记录来源" options={{ people: '人员操作', devices: '设备通讯', '': '全部' }}
          value={category} change={category => change({ category })} />
        <Button onClick={() => change(initial)}>清除筛选</Button>
      </div>
      <div className={a.filters} data-expanded={more}>
        <label className={s.field}>查找记录<Input aria-label="查找记录" value={filter.query} allowClear maxLength={160}
          placeholder={field === 'cause' ? '粘贴完整的群控号或操作号' : '群控、登录、设备名或业务关联号'} onChange={e => change({ query: e.target.value })} /></label>
        <div className={a.more}>
          <Button type="link" aria-expanded={more} onClick={() => expand(!more)}>
            {more ? '收起筛选' : '更多筛选'}{!more && (field || outcome || start || end) && ' · 已生效'}
          </Button>
        </div>
        <label className={s.field}>查找范围<Select aria-label="查找范围" value={field} onChange={field => change(field === 'cause' ? { field, category: '' } : { field })}
          options={[{ value: '', label: '操作、主体、目标和关联号' }, { value: 'cause', label: '关联编号（精确）' }, { value: 'action', label: '仅操作' },
            { value: 'subject', label: '仅主体' }, { value: 'target', label: '仅目标' }]} /></label>
        <label className={s.field}>执行结果<Select aria-label="执行结果" value={outcome} onChange={outcome => change({ outcome })}
          options={['', ...Object.keys(labels)].map(v => ({ value: v, label: !v ? '全部结果' : labels[v] }))} /></label>
        <label className={s.field}>开始时间（含）<Input aria-label="开始时间" type="datetime-local" value={start}
          onChange={e => change({ start: e.target.value })} /></label>
        <label className={s.field}>结束时间（不含）<Input aria-label="结束时间" type="datetime-local" value={end}
          onChange={e => change({ end: e.target.value })} /></label>
        <div className={s.actions}>
          {field === 'cause' && <span>按写入先后查看全过程，仅匹配完整的群控号或操作号。</span>}
          {(!field || field === 'action') && batchWords.includes(word) && <span>包含群控事件 · batches</span>}
          {(!field || field === 'action') && actionWords.includes(word) && <span>动作名只匹配有权查看的操作记录</span>}
          {alias && <span>操作键 {alias[0]}</span>}
        </div>
      </div>
    </Panel>
    {missing ? <Alert type="info" title="请填写完整的业务关联号" /> :
      invalid ? <Alert type="warning" title="请选择有效的时间范围，结束时间须晚于开始时间" /> :
      error ? <Alert type="error" showIcon title={error} action={<Button onClick={reload}>重试</Button>} /> :
      !data || !results ? <LoadState state="loading" /> :
        <Panel title={'第 ' + (pages.length + 1) + ' 页 · 本页 ' + results.length + ' 条'}>
          {!results.length ? <LoadState state="empty" /> : <div className={s.muted}>
            本页写入顺序从 {time(results[0]!.at)} 到 {time(results.at(-1)!.at)}
          </div>}
          {!!results.length && <div className={a.header} aria-hidden="true">
            <span>本地时间</span><span>操作</span><span>主体</span><span>目标</span><span>结果</span>
          </div>}
          {results.map((row, i) => <article key={i} className={a.row} aria-label={row.action}>
            <details>
              <summary>
                <time dateTime={new Date(row.at).toISOString()}>{time(row.at)}</time>
                <strong>{names.get(row.action) ?? row.action}</strong>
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
                  {(field !== 'cause' || category || outcome || start || end) &&
                    <Button type="link" onClick={() => change({ ...initial, category: '', query: row.cause!, field: 'cause' })}>查看全过程</Button>}
                </div>}
              </div>
            </details>
          </article>)}
          {(pages.length > 0 || data.next) && <div className={s.actions}>
            <Button disabled={!pages.length} onClick={() => jump(pages.slice(0, -1))}>上一页</Button>
            <Button disabled={!data.next} onClick={() => jump([...pages, data.next])}>{field === 'cause' ? '后续记录' : '更早记录'}</Button>
          </div>}
        </Panel>}
  </div>
}
