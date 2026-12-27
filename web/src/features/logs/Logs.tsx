import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Select, Switch } from 'antd'
import Directory from './Directory'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { labels, scope } from './sources'
import { SourceDetail } from './Source'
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
import s from '../../patterns/Fields.module.css'

const picks: Record<string, string> = { file: '/var/log/app/main.log', journal: 'example.service', device: '日志事件键，例如 log', container: '完整容器 ID' }
const fresh = (): LogSource => ({ id: '', revision: 0, name: '', kind: 'service', target: '', selector: '', enabled: false })

export default function Logs({ account, client }: Context) {
  const { params, returnPath } = useNavigation()
  const create = account.permissions.includes('logs.create')
  const [revision, refresh] = useState(0)
  const list = useRead(client, 'logSources', true, String(revision))
  const { busy, run, error, clear } = useAction()
  const [draft, edit] = useState<LogSource>()
  const [reading, watch] = useState<Pick<LogSummary, 'id' | 'revision'>>()
  const { items, source, title, missing } = scope(params, list.data?.items ?? [])
  const shortcut = items.find(v => v.id === reading?.id)
  const detail = source ?? shortcut
  const viewing = detail?.available && detail.id === reading?.id && detail.revision === reading.revision
  const scoped = !!title || params.has('source') || missing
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
    const { id, revision, name, kind, target, selector, enabled } = v
    clear()
    watch(undefined)
    report('')
    edit({ id, revision, name, kind, target, selector, enabled })
  }
  const previous = draft?.id && list.data?.items.find(v => v.id === draft.id)
  const invalidRun = draft?.kind === 'task' && !validRunTarget(draft.target)
  // Keep the inventory picker out of builds without a container provider.
  const container = import.meta.env.MODE === 'complete' && draft?.kind === 'container'
  const invalidContainer = container && !validContainerID(draft.selector)
  const valid = draft?.name.trim() && draft.target.trim() && !invalidRun && !invalidContainer && (!picks[draft.kind] || draft.selector.trim())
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
    <PageHeader title="统一日志" description="多人共享同一采集源，按当前账号权限显示脱敏记录。"
      actions={!draft && <div className={s.actions}>
        {list.data && scoped && returnPath !== '/console/logs' && <PageLink to="logs" label="全部日志源" />}
        {!detail && create && !missing && <Button type="primary" onClick={() => start(fresh())}>登记日志源</Button>}
      </div>} />
    {list.error && <NextStep kind="error" message={list.error} retry={list.reload} />}
    {status && <Alert showIcon type="success" title={status} />}
    {draft ? <Panel title="采集设置">
      <div className={s.stack}>
        <div className={s.fields}>
          <label className={s.field}>来源名称<Input maxLength={80} value={draft.name} onChange={e => edit({ ...draft, name: e.target.value })} /></label>
          <div className={s.field}>来源类型<Select aria-label="来源类型" disabled={!!draft.id} value={draft.kind}
            options={list.data?.kinds.map(value => ({ value, label: labels[value] }))}
            onChange={kind => edit({ ...draft, kind, target: '', selector: '', notifyCollector: undefined })} /></div>
          {!draft.id && (container ?
            <ContainerTarget account={account} client={client} target={draft.target} selector={draft.selector}
              pick={(target, selector) => edit({ ...draft, target, selector })} /> :
            <Targets key={draft.kind} reviewing={!!review} account={account} client={client} kind={draft.kind} target={draft.target} pick={target => edit({ ...draft, target })} />)}
          <div className={s.field}>
            <label>目标标识<Input disabled={!!draft.id || busy} value={draft.target} placeholder={container ? '部署目标 ID' : draft.kind === 'service' ? '服务 ID' : draft.kind === 'task' ? '运行 ID' : '目标 ID'}
              aria-describedby={invalidRun ? 'log-run-format' : undefined} aria-invalid={invalidRun}
              status={invalidRun && draft.target ? 'error' : undefined}
              onChange={e => edit({ ...draft, target: e.target.value.trim(), selector: container ? '' : draft.selector })} /></label>
            {invalidRun && <div id="log-run-format" className={draft.target ? s.problem : s.muted}>
              请输入 1 至 64 位运行编号，以英文字母或数字开头，后续可用英文字母、数字、点、下划线和连字符。
            </div>}
          </div>
          {picks[draft.kind] && <label className={s.field}>采集位置<Input disabled={!!draft.id} placeholder={picks[draft.kind]} value={draft.selector}
            aria-describedby={container ? 'log-container-format' : undefined} aria-invalid={invalidContainer}
            status={invalidContainer && draft.selector ? 'error' : undefined}
            onChange={e => edit({ ...draft, selector: e.target.value.trim() })} /></label>}
        </div>
        {container && <div id="log-container-format" className={invalidContainer && draft.selector ? s.problem : s.muted}>
          目标标识填写部署目标 ID，采集位置填写 64 位小写十六进制容器 ID。可手填或查询清单。容器重建后需登记新来源。
        </div>}
        {!review && draft.kind === 'task' && !invalidRun && <RunSummary account={account} client={client} target={draft.target} />}
        <div className={s.actions}>允许采集<Switch aria-label="允许采集" disabled={busy} checked={draft.enabled}
          onChange={enabled => edit({ ...draft, enabled, notifyCollector: undefined })} /></div>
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
            <SourceDetail item={detail} client={client} account={account} />
            <div className={s.actions}>
              {detail.available && !viewing && <Button type="primary" onClick={() => view(detail)}>查看日志</Button>}
              {detail.canManage && <Button onClick={() => start(detail)}>设置</Button>}
              {!source && !viewing && <Button onClick={stop}>返回来源列表</Button>}
            </div>
          </div> :
          items.length ? <Directory items={items} watch={view} edit={start} client={client} account={account} /> : create ?
            <NextStep kind="empty" message="先选择来源类型，再选择有权查看的目标或填写标识。可先保存，之后再启用采集。"
              action={<Button onClick={() => start(fresh())}>设置第一个来源</Button>} /> :
            <NextStep kind="readonly" message="请联系管理员分配日志读取范围，登记来源还需要日志源登记权限。" />}
      </Panel>
      {detail && viewing && <Viewer key={detail.id + '@' + detail.revision} client={client} source={detail}
        close={stop} reload={list.reload} />}
    </>}
    {review && <Sensitive client={client} title="确认日志来源"
      danger={review.enabled ? '同时有日志及目标读取权的成员可通过你的采集身份读取脱敏内容。' : '停用后所有订阅失效，重新授权后才能读取。'}
      acknowledge={() => client.call('logReview', { source: review })}
      submit={token => save(review, token)} close={() => confirm(undefined)}>
      <div className={s.note}>{review.name} · {labels[review.kind]}<div className={s.code}>{review.target} {review.selector}</div></div>
      {review.enabled && <div>采集人　{account.member.displayName}（{account.member.handle}）</div>}
      {review.id && <div>当前修订 {review.revision} · 更新后原订阅失效{review.kind === 'device' && '，执行图需要更新固定引用'}</div>}
      {review.kind === 'task' && <RunSummary account={account} client={client} target={review.target} />}
      {review.kind === 'device' && <div>{review.notifyCollector && review.enabled ? '匹配的设备事件可通过执行图发送到你的站内收件箱。' : '本次不授权向采集人的站内收件箱发送通知。'}</div>}
    </Sensitive>}
  </div>
}
