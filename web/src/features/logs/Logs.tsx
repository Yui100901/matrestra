import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Checkbox, Input, Segmented, Select, Switch } from 'antd'
import Directory from './Directory'
import { useLogOrigin } from './LogOrigin'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { has } from '../inventory/labels'
import UnitPicker from './UnitPicker'
import { labels, scope, locationName, named, validContainerName, validUnit } from './sources'
import { Activity, SourceDetail } from './Source'
import type { LogSource, LogSummary } from '../../api/generated'
import NextStep from '../../patterns/NextStep'
import { LoadState, PageHeader, Panel } from '../../ui'
import { useRead } from '../../patterns/useRead'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import Sensitive from '../../patterns/Sensitive'
import type { Context } from '../account/Workspace'
import Targets from './Targets'
import ContainerTarget, { validContainerID } from './ContainerTarget'
import { RunSummary, validRunTarget } from './RunTarget'
import Viewer from './Viewer'
import History from './History'
import LogRetention from '../../patterns/LogRetention'
import s from '../../patterns/Fields.module.css'

const picks: Record<string, string> = { file: '/var/log/app/main.log', journal: 'example.service', device: '日志事件键，例如 log', container: '完整容器 ID' }
const fresh = (): LogSource => ({ id: '', revision: 0, name: '', kind: 'service', target: '', selector: '', enabled: false })

function DescriptionBar({ item }: { item: LogSummary }) {
  return <div className={s.actions}>
    <strong>{labels[item.kind]}</strong>
    {item.selector && <span className={s.code}>{locationName(item.selector)}</span>}
    <Activity item={item} />
  </div>
}

export default function Logs({ account, client }: Context) {
  const { params, returnPath } = useNavigation()
  const create = account.permissions.includes('logs.create')
  const [revision, refresh] = useState(0)
  const list = useRead(client, 'logSources', true, String(revision))
  const { busy, run, error, clear } = useAction()
  const [draft, edit] = useState<LogSource>()
  const [reading, watch] = useState<Pick<LogSummary, 'id' | 'revision'> & { history?: boolean }>()
  const { items, source, title, missing, preset } = scope(params, list.data?.items ?? [])
  const origin = useLogOrigin({ client, account }, list.data?.kinds.includes(preset?.kind ?? '') ? preset : undefined, revision)
  const pinned = !!origin && !!draft && !draft.id
  const shortcut = items.find(v => v.id === reading?.id)
  const detail = source ?? shortcut
  const viewing = detail?.available && detail.id === reading?.id && detail.revision === reading.revision
  const scoped = !!title || params.has('source') || missing
  const opened = useRef(false)
  useEffect(() => {
    if (opened.current || !list.data) return
    opened.current = true
    if (source?.available && source.retentionDays && params.get('open') === 'history') watch({ id: source.id, revision: source.revision, history: true })
    if (source?.available && params.get('open') === '1') watch({ id: source.id, revision: source.revision })
  }, [list.data, params, source])
  function view(item: LogSummary) {
    watch({ id: item.id, revision: item.revision })
    report('')
    window.scrollTo(0, 0)
  }
  function stop() {
    watch(undefined)
    void list.reload()
  }
  const [review, confirm] = useState<LogSource>()
  const [status, report] = useState('')
  useDraft(!!draft)
  function start(v: LogSource) {
    const { id, revision, name, kind, target, selector, enabled, follow, retentionDays, projectId, deploymentId, deploymentRevision } = v
    clear()
    watch(undefined)
    report('')
    edit({ id, revision, name, kind, target, selector, enabled, follow, retentionDays, projectId, deploymentId, deploymentRevision })
  }
  function createSource(kind = preset?.kind ?? 'service') {
    const v = { ...fresh(), kind }
    if (preset && kind === preset.kind) {
      v.target = preset.target
      v.selector = preset.selector
      v.name = origin?.name ?? locationName(preset.selector).slice(0, 80)
    }
    start(v)
  }
  const previous = draft?.id && list.data?.items.find(v => v.id === draft.id)
  const invalidRun = draft?.kind === 'task' && !validRunTarget(draft.target)
  // Keep the inventory picker out of builds without a container provider.
  const container = import.meta.env.MODE === 'complete' && draft?.kind === 'container'
  const serverTarget = container && !!preset?.target.startsWith('server.') && preset.target === draft.target
  const byName = !!container && named(draft.selector)
  const invalidContainer = container && !(byName ? validContainerName.test(locationName(draft.selector)) : validContainerID(draft.selector))
  const journal = draft?.kind === 'journal'
  const invalidUnit = journal && !!draft.selector && !validUnit.test(draft.selector)
  const canFollow = container || journal
  const needsMatchingHost = container && !draft.id && !!preset?.project && !draft.deploymentId
  const valid = (!pinned || origin?.item?.id === draft?.target && draft?.kind === preset?.kind) && !needsMatchingHost && draft?.name.trim() && draft.target.trim() && !invalidRun && !invalidContainer && !invalidUnit && (!picks[draft.kind] || draft.selector.trim())
  const supported = !preset || list.data?.kinds.includes(preset.kind)
  const autoCount = list.data?.items.filter(v => v.follow && v.enabled).length ?? 0
  useEffect(() => {
    if (!autoCount || draft || viewing) return
    const timer = window.setInterval(() => { if (!document.hidden) void list.reload() }, 15000)
    return () => window.clearInterval(timer)
  }, [autoCount, !!draft, viewing, list.reload])
  const canStart = !!list.data && create && !missing && supported && (!origin || !!origin.item)
  async function save(source: LogSource, token?: string) {
    const v = await client.call('logApply', { source, token })
    edit(undefined)
    report('已保存 ' + v.name + ' · 修订 ' + v.revision)
    await list.reload()
  }
  function submit() {
    if (!draft || !valid || busy || review) return
    if (draft.enabled || previous && previous.enabled) confirm(draft)
    else void run(() => save(draft))
  }
  return <div className={s.stack}>
    <PageHeader title="统一日志" description="定位服务或服务器，查看脱敏记录与采集状态。"
      actions={!draft && <div className={s.actions}>
        {list.data && scoped && returnPath !== '/console/logs' && <PageLink to="logs" label="全部日志源" />}
        {!detail && canStart && !origin && <Button type="primary" onClick={() => createSource()}>登记日志源</Button>}
      </div>} />
    {origin?.summary}
    {list.error && <NextStep kind="error" message={list.error} retry={list.reload} />}
    {status && <Alert showIcon type="success" title={status} />}
    {draft ? <Panel title="采集设置">
      <div className={s.stack}>
        <div className={s.fields}>
          <label className={s.field}>来源名称<Input maxLength={80} value={draft.name} onChange={e => edit({ ...draft, name: e.target.value })} /></label>
          <div className={s.field}>来源类型<Select aria-label="来源类型" disabled={!!draft.id || pinned} value={draft.kind}
            options={list.data?.kinds.map(value => ({ value, label: labels[value] }))}
            onChange={kind => edit({ ...fresh(), name: draft.name, enabled: draft.enabled, kind })} /></div>
          {!draft.id && !pinned && !serverTarget && (container ?
            <ContainerTarget account={account} client={client} target={draft.target} selector={draft.selector}
              initialProject={preset?.project} linked={!!draft.deploymentId}
              pick={(target, selector, host) => edit({ ...draft, target, selector,
                projectId: host?.projectId, deploymentId: host?.targetId, deploymentRevision: host?.revision })} /> :
            <Targets key={draft.kind} reviewing={!!review} account={account} client={client} kind={draft.kind} target={draft.target} pick={target => edit({ ...draft, target, selector: journal ? '' : draft.selector })} />)}
          <div className={s.field}>
            <label>目标标识<Input disabled={!!draft.id || busy || serverTarget || pinned} value={draft.target} placeholder={container ? '部署目标 ID' : draft.kind === 'service' ? '服务 ID' : draft.kind === 'task' ? '运行 ID' : '目标 ID'}
              aria-describedby={invalidRun ? 'log-run-format' : undefined} aria-invalid={invalidRun}
              status={invalidRun && draft.target ? 'error' : undefined}
              onChange={e => edit({ ...draft, target: e.target.value.trim(), selector: container ? byName ? 'name:' : '' : journal ? '' : draft.selector,
                projectId: undefined, deploymentId: undefined, deploymentRevision: undefined })} /></label>
            {invalidRun && <div id="log-run-format" className={draft.target ? s.problem : s.muted}>
              请输入 1 至 64 位运行编号，以英文字母或数字开头，后续可用英文字母、数字、点、下划线和连字符。
            </div>}
          </div>
          {container && <div className={s.field}>跟踪方式
            <Segmented aria-label="容器跟踪方式" disabled={!!draft.id} value={byName ? 'name' : 'id'}
              options={[{ value: 'name', label: '按名称' }, { value: 'id', label: '固定 ID' }]}
              onChange={mode => edit({ ...draft, selector: mode === 'name' ? 'name:' : '' })} />
          </div>}
          {(import.meta.env.MODE === 'complete' || import.meta.env.MODE === 'ops') && journal && !draft.id && draft.target &&
            has(account, 'ssh.read') && has(account, 'ssh.use') && <UnitPicker key={draft.target} client={client} node={draft.target}
              selector={draft.selector} choose={selector => edit({ ...draft, selector, name: draft.name || selector.slice(0, 80) })} />}
          {picks[draft.kind] && <label className={s.field}>采集位置
            <Input disabled={!!draft.id} placeholder={byName ? '如 orders-api' : picks[draft.kind]}
              value={byName ? locationName(draft.selector) : draft.selector}
              aria-describedby={container ? 'log-container-format' : undefined} aria-invalid={invalidContainer || invalidUnit}
              status={(invalidContainer && locationName(draft.selector) || invalidUnit) ? 'error' : undefined}
              onChange={e => edit({ ...draft, selector: (byName ? 'name:' : '') + e.target.value.trim() })} /></label>}
        </div>
        {container && <div id="log-container-format" className={invalidContainer && locationName(draft.selector) ? s.problem : s.muted}>
          {byName ? '输入完整容器名称，支持字母、数字、点、横线与下划线。重建后自动跟随同名容器。' :
            '固定 ID 只查看同一实例。可查询容器清单或填写 64 位小写十六进制 ID。需要跟随重建时请选择「按名称」。'}
        </div>}
        {journal && <div className={invalidUnit ? s.problem : s.muted}>填写完整的 systemd 服务单元，如 orders.service。</div>}
        {draft.kind === 'file' && <div className={s.muted}>可读取 /var/log/ 下的普通文件，如 /var/log/nginx/access.log。</div>}
        {!review && !origin && draft.kind === 'task' && !invalidRun && <RunSummary account={account} client={client} target={draft.target} />}
        <div className={s.actions}>允许采集<Switch aria-label="允许采集" disabled={busy} checked={draft.enabled}
          onChange={enabled => edit({ ...draft, enabled, notifyCollector: undefined, follow: enabled ? draft.follow : undefined, retentionDays: enabled ? draft.retentionDays : undefined })} /></div>
        {canFollow && <div className={s.actions}>
          <Checkbox disabled={!draft.enabled || busy} checked={!!draft.follow}
            onChange={e => edit({ ...draft, follow: e.target.checked || undefined, retentionDays: e.target.checked ? draft.retentionDays : undefined })}>后台自动采集</Checkbox>
          <span className={s.muted}>启用后即使未打开日志页，平台也会定期连接目标并读取日志。</span>
        </div>}
        {canFollow && draft.enabled && draft.follow && <LogRetention value={draft.retentionDays} disabled={busy}
          change={days => edit({ ...draft, retentionDays: days || undefined })} />}
        {draft.kind === 'device' && <>
          <div className={s.note}>采集位置填写设备已发布的事件键。事件须包含必填文本 level 和 message，可另传公开事件码 code。</div>
          <Checkbox disabled={!draft.enabled || busy} checked={!!draft.notifyCollector} onChange={e => edit({ ...draft, notifyCollector: e.target.checked })}>
            允许执行图将匹配的设备事件通知发到我的站内收件箱（每次保存需重新勾选）
          </Checkbox>
        </>}
        <div className={s.muted}>目标与采集位置在登记后固定。停用时无法订阅，启用时按当前成员及凭据版本重新授权。</div>
        {error && <Alert showIcon type="error" title={error} />}
        <div className={s.actions}>
          <Button type="primary" disabled={!valid} loading={busy} onClick={submit}>
            {draft.enabled ? (previous && previous.enabled ? '更新采集授权' : '保存并启用') : previous && previous.enabled ? '保存并停用' : '保存日志源'}
          </Button>
          <Button disabled={busy} onClick={() => edit(undefined)}>取消</Button>
        </div>
      </div>
    </Panel> : <>
      <Panel title={detail ? '日志源详情' : title ?? '日志来源'}
        extra={<Button onClick={() => { watch(undefined); refresh(n => n + 1) }}>刷新</Button>}>
        {!list.data ? !list.error && <LoadState state="loading" /> : missing ?
          <NextStep kind="readonly" message="未找到可见日志源，请核对链接、采集范围与读取权限。" /> :
          detail ? <div className={s.stack}>
            {viewing ? <DescriptionBar item={detail} /> : <SourceDetail item={detail} client={client} account={account} />}
            <div className={s.actions}>
              {detail.available && (!viewing || reading?.history) && <Button type="primary" onClick={() => view(detail)}>查看日志</Button>}
              {detail.available && !!detail.retentionDays && !(viewing && reading?.history) && <Button
                onClick={() => watch({ id: detail.id, revision: detail.revision, history: true })}>历史日志</Button>}
              {detail.canManage && <Button onClick={() => start(detail)}>设置</Button>}
              {!source && !viewing && <Button onClick={stop}>返回来源列表</Button>}
            </div>
          </div> :
          origin && !origin.item ? null : items.length ? <Directory items={items} watch={view} edit={start} client={client} account={account} /> : !supported ?
            <NextStep kind="readonly" message="该来源类型未启用，请核对模块。" /> : canStart ?
            <NextStep kind="empty" message={preset ? '此目标暂无可见日志源。登记后可按权限采集并查看。' :
              '先选择要查看的日志类型。只登记来源不会连接主机。'}
              action={<div className={s.actions}>
                <Button onClick={() => createSource()}>{origin?.action ?? (preset ? '为此目标设置来源' : '设置第一个来源')}</Button>
                {!preset && list.data.kinds.filter(v => ['journal', 'container', 'file', 'service'].includes(v)).map(kind =>
                  <Button key={kind} onClick={() => createSource(kind)}>{kind === 'journal' ? 'systemd 服务' : labels[kind]}</Button>)}
              </div>} /> :
            <NextStep kind="readonly" message={origin ? '此目标暂无可见日志源。请联系有日志源登记权限的管理员。' :
              '请联系管理员分配日志读取范围，登记来源还需要日志源登记权限。'} />}
      </Panel>
      {detail && viewing && reading?.history && !!detail.retentionDays &&
        <History key={detail.id + '@' + detail.revision} client={client} source={detail} close={stop} />}
      {detail && viewing && !reading?.history && <Viewer key={detail.id + '@' + detail.revision} client={client} source={detail}
        close={stop} reload={list.reload} />}
    </>}
    {review && <Sensitive client={client} title="确认日志来源"
      danger={review.enabled ? '同时有日志及目标读取权的成员可通过你的采集身份读取脱敏内容。' : '停用后所有订阅失效，重新授权后才能读取。'}
      acknowledge={() => client.call('logReview', { source: review })}
      submit={token => save(review, token)} close={() => confirm(undefined)}>
      <div className={s.note}>{review.name} · {labels[review.kind]}<div className={s.code}>{review.target} {review.selector}</div></div>
      {!!review.retentionDays && <div>加密留存脱敏日志 {review.retentionDays} 天</div>}
      {previous && !!previous.retentionDays && <Alert type="warning" title="保存将清除这一来源旧修订的历史日志和读取位置。" />}
      {review.follow && <div>后台自动采集 · 关闭页面后仍会读取此来源。</div>}
      {review.kind === 'container' && named(review.selector) && <div>跟随同名容器，替换实例后将从新容器最近的记录开始读取。</div>}
      {review.enabled && <div>采集人　{account.member.displayName}（{account.member.handle}）</div>}
      {review.id && <div>当前修订 {review.revision} · 更新后原订阅失效{review.kind === 'device' && '，执行图需要更新固定引用'}</div>}
      {review.kind === 'task' && <RunSummary account={account} client={client} target={review.target} />}
      {review.kind === 'device' && <div>{review.notifyCollector && review.enabled ? '匹配的设备事件可通过执行图发送到你的站内收件箱。' : '本次不授权向采集人的站内收件箱发送通知。'}</div>}
    </Sensitive>}
  </div>
}
