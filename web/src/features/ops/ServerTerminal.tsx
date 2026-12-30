import { useState } from 'react'
import { Alert, Button, Tag } from 'antd'
import { CodeOutlined, ReloadOutlined } from '@ant-design/icons'
import type { OpsCommand, OpsPreview, Server } from '../../api/generated'
import { Failure } from '../../api/client'
import { newRequestId } from '../../api/requestId'
import EditorModal from '../../patterns/EditorModal'
import { PageLink } from '../../patterns/Navigation'
import Sensitive from '../../patterns/Sensitive'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import type { Context } from '../account/Workspace'
import { useBatchReceipt } from './BatchResults'
import { matchesCommand } from './Broadcast'
import CommandInput from './CommandInput'
import { results } from './CommandOutput'
import { LiveOutput, sessionProgress, useSession } from './CommandSession'
import { fresh, splitHosts } from './Definition'
import { Exclusions } from './GroupSource'
import Impact, { warning } from './Impact'
import s from '../../patterns/Fields.module.css'
import css from './Terminal.module.css'

type Props = Context & { servers: Server[]; close: () => void }
type PendingReceipt = { plan: OpsPreview; session: string }

// The selection is frozen when the operator opens the dialog. A filter change,
// late inventory response or new group member must never enlarge a broadcast.
export default function ServerTerminal({ client, account, servers, close, accessCheck }: Props) {
  const [recipient, choose] = useState('')
  const [run, follow] = useState('')
  const [revision, refresh] = useState(0)
  const [confirmation, confirm] = useState<PendingReceipt>()
  const review = confirmation?.plan
  const [uncertain, lock] = useState<PendingReceipt>()
  const [notice, report] = useState('')
  const action = useAction()
  const receipt = useBatchReceipt(client, run || undefined)
  const live = useSession(client, run, revision)
  const detail = receipt.data
  const data = live?.data
  const rows = recipient ? servers.filter(v => v.id === recipient) : servers
  const ids = rows.map(v => v.id)
  const check = useQuery(client, 'opsExpand', { nodes: ids, kind: 'command', snapshotId: '', scheduled: false },
    ids.length > 0 && ids.length <= 32, JSON.stringify([accessCheck, run]))
  const targets = check.data?.targets ?? []
  const catalog = check.data?.commands ?? []
  const exact = !!rows.length && targets.length === rows.length && !check.data?.excluded.length &&
    targets.every((v, i) => v.node === rows[i]?.id && v.nodeRevision === rows[i]?.revision)
  const denied = !!detail?.outputHidden || !!receipt.error || !!live?.error
  const progress = data && detail && !denied ? sessionProgress(data, detail, recipient) : undefined
  const running = data && progress?.running
  const finished = progress?.finished
  const ready = !run || progress?.next
  const busy = action.busy || !!review
  const disabled = busy || !!uncertain || !ready || !exact || !catalog.length
  const paused = !denied && data && !running && !finished && ['paused', 'review', 'unknown'].includes(data.status)
  const all = servers.length > 1 && !recipient
  const label = all ? '广播命令' : '单台命令输入'
  const session = data && (ids.length === 1 ? data.definition.nodes.includes(ids[0]!) :
    data.definition.nodes.length === ids.length && ids.every((id, i) => id === data.definition.nodes[i])) ? data.session : 'new'

  function preview(command: OpsCommand, preset: string) {
    if (disabled) return
    report('')
    const definition = { ...fresh(), name: '模拟终端 · ' + ids.length + ' 台服务器',
      nodes: ids, batches: splitHosts(ids.length), command: command.id, preset: preset || undefined }
    const requestId = newRequestId()
    void action.run(async () => {
      const plan = await client.call('opsPreview', { action: 'run', definition, requestId, session,
        run: { id: '', revision: 0 }, node: '', outcome: '', evidence: '' })
      if (!matchesCommand(plan, { definition, targets })) {
        report('预检的目标、修订或命令已变化。请重新核对，未执行本轮命令。')
        check.reload()
        return
      }
      confirm({ plan, session })
    })
  }
  async function submit(token: string) {
    if (!confirmation || !review || uncertain) return
    try {
      const result = await client.call('opsApply', { id: review.id, token })
      if (!result?.runId || (review.expectedRunId && review.expectedRunId !== result.runId)) {
        throw new Error('回执编号与预检不一致')
      }
      follow(result.runId)
    } catch (err) {
      if (!(err instanceof Failure) || err.status >= 500 || err.status === 408) {
        // Leave the previous output and confirmation behind. Do not retry apply.
        follow('')
        lock(confirmation)
        confirm(undefined)
      }
      throw err
    }
  }
  function lookup() {
    if (!uncertain || busy) return
    const { plan, session: original } = uncertain
    const id = plan.expectedRunId
    if (!id) return
    report('')
    void action.run(async () => {
      const receipt = await client.call('opsDetail', { id, revision: 0 }).catch(() => undefined)
      if (client.signal.aborted) return
      if (!receipt || receipt.outputHidden) {
        report('暂时无法核对本轮回执。请检查权限或稍后再查，不要重复发送。')
        return
      }
      const expected = original === 'new' ? id : original
      if (receipt.summary.id !== id || receipt.summary.kind !== 'command' || receipt.summary.session !== expected ||
          receipt.summary.member !== account.member.id ||
          !matchesCommand(plan, receipt) || !receipt.targets.every((t, i) =>
            t.batch === plan.targets[i]?.batch && t.bindingRevision === plan.targets[i]?.bindingRevision &&
            t.credentialVersion === plan.targets[i]?.credentialVersion)) {
        report('回执与本轮预检不一致。请在执行历史核对，未重新发送。')
        return
      }
      // The normal session reader rechecks live authorization and busy targets.
      lock(undefined)
      follow(id)
    })
  }
  function stop(node?: string) {
    void action.run(async () => {
      await client.call('opsCommandStop', { run, node })
      refresh(v => v + 1)
      receipt.reload()
    })
  }
  function reload() {
    action.clear()
    report('')
    check.reload()
    if (run) { refresh(v => v + 1); receipt.reload() }
  }
  return <EditorModal title={<div className={s.actions}>
    <CodeOutlined aria-hidden="true" />模拟终端<Tag>{servers.length} 台服务器</Tag>
  </div>} width={1080} keyboard={!busy} closable={!busy} onCancel={() => { if (!busy) close() }} footer={null}>
    <div className={s.stack}>
      <div className={s.actions}>
        <div className={s.grow}>仅运行授权命令和参数组。每轮独立预检并确认，不保留上轮的目录和环境。</div>
        <Button icon={<ReloadOutlined aria-hidden="true" />} disabled={busy} onClick={reload}>刷新状态</Button>
        {run && <PageLink to="ops" params={{ run }} label="完整回执" newTab />}
      </div>
      {uncertain && <Alert type="warning" showIcon title="提交结果未知，已暂停发送。核对只读取回执，不会重发命令。"
        description={uncertain.plan.expectedRunId && <>本轮编号　<code>{uncertain.plan.expectedRunId}</code></>}
        action={<div className={s.actions}>
          {uncertain.plan.expectedRunId && <Button loading={action.busy} onClick={lookup}>核对本轮回执</Button>}
          <PageLink to="ops" label="执行历史" newTab />
        </div>} />}
      {(notice || action.error || check.error) && <Alert showIcon type="warning" title={notice || action.error || check.error} />}
      {denied && <Alert type="warning" title="当前无法核实会话权限或回执，已隐藏输出。请刷新状态。" />}
      {check.data && !exact && (check.data.excluded.length ? <Exclusions rows={check.data.excluded} /> :
        <Alert type="warning" title="服务器清单或修订已变化，请关闭终端并刷新服务器列表。" />)}
      {exact && !catalog.length && <Alert type="info" title={all ? '所选主机没有共同授权的命令，请选择单台或检查运维设置。' : '此主机没有可用的授权命令。'} />}
      {running && <div className={s.actions}>
        <span className={s.grow}>{data.queued ? '本批排队中' : '正在分批执行'} · 关闭窗口不会停止任务</span>
        <Button danger disabled={busy || !data.targets.some(v => !v.stopping && ['pending','inflight'].includes(v.status))}
          onClick={() => stop()}>停止本轮</Button>
      </div>}
      {paused && !data.hold && <Alert type="warning" showIcon title="本轮未完成，已暂停发送。请在完整回执中核对执行结果。" />}
      {!denied && data?.limited && <Alert type="info" title="实时回显已达上限，请在结束后核对完整回执。" />}
      {!denied && data?.hold && <Alert type="warning" title="存在暂停或待核对的操作，请先处理。"
        action={<PageLink to="ops" params={{ run: data.hold }} label="核对该轮" newTab />} />}
      {progress && !data?.hold && progress.nodes.length > 1 && !!progress.busy.size &&
        <div className={s.muted} role="status">
          {progress.available.length
            ? progress.available.length + ' 台可单独续发，点就绪主机的「只发本机」。'
            : '当前会话中的所有主机都在忙碌。'}
          全部就绪后可再次广播。
        </div>}
      <div className={css.screens}>
        {servers.map(server => {
          const target = data?.targets.find(v => v.node === server.id)
          const result = detail?.results.find(v => v.node === server.id)
          const selected = all || ids.includes(server.id)
          const active = progress?.busy.get(server.id)
          const another = active && active !== run && !data?.hold
          const waiting = uncertain ? (selected ? '本轮待核对' : '本轮未发送') : !run ? '等待命令' : '本轮未发送'
          return <section key={server.id} aria-label={server.name + ' 模拟终端'} className={css.terminal} data-recipient={selected}>
            <div className={css.bar}>
              <strong title={server.id}>{server.name} · {server.id.slice(0, 6)}</strong>
              {!!progress?.busy.size && progress.nodes.length > 1 && !data?.hold &&
                <span>{active ? '忙碌' : '就绪'}</span>}
              {servers.length > 1 && <Button size="small" disabled={busy || !!uncertain} aria-pressed={recipient === server.id}
                aria-label={'只发给 ' + server.name} onClick={() => choose(server.id)}>只发本机</Button>}
              {running && target && ['pending','inflight'].includes(target.status) &&
                <Button danger size="small" disabled={busy || target.stopping} onClick={() => stop(server.id)}>
                  {target.stopping ? '正在停止' : '停止本机'}</Button>}
            </div>
            <div className={css.screen} role="log" aria-label={server.name + ' 命令输出'}>
              {denied ? <span>输出已隐藏</span> : run && (!data || !detail) ? <span>正在核对回执…</span> :
                another ? <div className={s.actions}>
                  <span>本机正在执行其他轮次</span>
                  <Button size="small" disabled={busy} aria-label={'查看 ' + server.name + ' 正在执行的轮次'}
                    onClick={() => { report(''); action.clear(); follow(active) }}>查看执行</Button>
                </div> : !target || !detail ? <span>{waiting}</span> : <>
                  <div className={css.prompt}>$ {detail.definition.command} {detail.definition.preset}</div>
                  {running ? <LiveOutput lines={data.echo.filter(v => v.node === server.id)} /> :
                    result && <pre className={css.output} dir="ltr">{result.output}{result.stderr && <span className={css.stderr}>{result.output && !result.output.endsWith('\n') && '\n'}{result.stderr}</span>}</pre>}
                  <span>{results[target.status] ?? '待核对'}{!running && result && result.attempt > 0 && result.exit >= 0 ? ' · 退出码 ' + result.exit : ''}</span>
                </>}
            </div>
          </section>
        })}
      </div>
      <div className={s.actions}>
        {servers.length > 1 && <Button disabled={busy || !!uncertain} type={all ? 'primary' : 'default'} aria-pressed={all}
          onClick={() => choose('')}>全部目标（{servers.length}）</Button>}
        <strong>{all ? '广播到所选主机' : '单独发送至 ' + rows[0]?.name}</strong>
        <span className={s.muted}>{all ? '按勾选顺序分批，首批 1 台，失败 1 台即暂停后续批次' : '其他主机不会收到该命令'}</span>
      </div>
      <CommandInput key={recipient} label={label} quick commands={catalog} disabled={disabled}
        action={all ? '预检广播' : '预检单台命令'} submit={preview} />
      {data && !denied && data.rounds.length > 1 && <details>
        <summary>会话记录 · 最近 {data.rounds.length} 轮</summary>
        {data.rounds.map(v => <div key={v.id} className={s.actions}>
          <strong>{v.command} {v.preset}</strong><span className={s.grow}>{new Date(v.at).toLocaleString()} · {v.count} 台</span>
          {run === v.id ? '当前轮次' : <PageLink to="ops" params={{ run: v.id }} label="查看回执" newTab />}
        </div>)}
      </details>}
    </div>
    {review && <Sensitive client={client} title={confirmation.session === 'new' ? '开启命令会话' : '发送本轮命令'} danger={warning(review)}
      {...(review.requiresProof
        ? { verify: proof => client.call('opsReview', { proof, id: review.id }) }
        : { acknowledge: () => client.call('opsReview', { id: review.id }) })}
      submit={submit} close={() => confirm(undefined)}>
      <Impact review={review} actor={account.member.displayName + '（' + account.member.handle + '）'} />
    </Sensitive>}
  </EditorModal>
}
