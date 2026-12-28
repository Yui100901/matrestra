import { useLayoutEffect, useRef, useState } from 'react'
import { Button, Modal, Tag } from 'antd'
import { Failure, type Client, reason } from '../../api/client'
import type { Server, SSHStatus } from '../../api/generated'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { addresses } from './ServerCard'
import s from '../../patterns/Fields.module.css'
import css from './Servers.module.css'

const labels: Record<string, string> = {
  queued: '等待中', running: '测试中', stopped: '已停止', connected: '连接通过',
  changed: '指纹变化，已阻断', unreachable: '无法连通', authentication_failed: '认证失败',
  unconfigured: '未配置 SSH', unverified: '待观测指纹', pending: '待核验指纹',
  stale: '接入已变更，请刷新', credential_expired: '凭据版本失效',
  denied: '缺少测试或凭据使用权限', hidden: '接入信息不可用',
}
type Target = { server: Server; status?: SSHStatus }
type Test = Target & { result: string; error?: string }
type Report = { client: Client; tests: Test[]; busy: boolean; stopping: boolean }
const retryable = (test: Test) => ['unreachable', 'stopped', 'error'].includes(test.result)
const waiting = (test: Test) => ['queued', 'running'].includes(test.result)

function prepare({ server, status }: Target): Test {
  const result = !status ? 'hidden' : status.nodeRevision !== server.revision ? 'stale'
    : status.state !== 'trusted' ? status.state : status.probeRevision ? 'queued' : 'denied'
  return { server, status, result }
}

// A batch is local to this view. Freeze the exact node and binding revisions
// on the initiating click. Never observe a key, elevate trust, or retry on load.
export function useConnectionTests(client: Client, reload: () => Promise<void>) {
  const { memory } = useNavigation()
  const job = useRef<Report | undefined>(undefined)
  const [report, show] = useState<Report>()
  useLayoutEffect(() => {
    show(undefined)
    return () => { job.current = undefined }
  }, [client, memory])

  function start(tests: Test[]) {
    if (job.current?.busy || !tests.length || tests.length > 32) return
    const run: Report = { client, tests, busy: true, stopping: false }
    job.current = run
    const current = () => job.current === run && !client.signal.aborted
    const publish = () => {
      if (current()) show({ ...run, tests: run.tests.slice() })
    }
    const queue = tests.map((test, index) => test.result === 'queued' ? index : -1).filter(i => i >= 0)
    const worker = async () => {
      while (current() && !run.stopping && queue.length) {
        const i = queue.shift()!
        const { server, status } = run.tests[i]!
        run.tests[i] = { server, status, result: 'running' }
        publish()
        try {
          const response = await client.call('sshProbe', {
            nodeId: server.id, nodeRevision: server.revision, revision: status!.probeRevision!,
          })
          run.tests[i] = { server, status, result: response.status }
        } catch (e) {
          const result = e instanceof Failure && e.status === 403 ? 'denied'
            : e instanceof Failure && e.status === 409 ? 'stale' : 'error'
          run.tests[i] = { server, status, result, error: result === 'error' ? reason(e) : undefined }
        }
        publish()
      }
    }
    void Promise.all(Array.from({ length: Math.min(3, queue.length) }, worker)).then(() => {
      if (!current()) return
      for (const i of queue) run.tests[i] = { ...run.tests[i]!, result: 'stopped' }
      run.busy = false
      publish()
      void reload()
    })
  }
  function stop() {
    if (!job.current) return
    job.current.stopping = true
    show({ ...job.current, tests: job.current.tests.slice() })
  }
  const startTests = (targets: Target[]) => start(targets.map(prepare))
  if (!report || report.client !== client) return { startTests, results: null }
  const { tests, busy, stopping } = report
  const passed = tests.filter(t => t.result === 'connected').length
  const pending = tests.filter(waiting).length
  const retry = tests.filter(retryable).length
  const close = () => { if (!busy) { job.current = undefined; show(undefined) } }
  const results = <Modal open title="SSH 连接测试" width={720} closable={!busy} onCancel={close} footer={
    busy ? <Button disabled={stopping} onClick={stop}>{stopping ? '等待当前测试结束' : '停止后续测试'}</Button> : <>
      {!!retry && <Button onClick={() => start(tests.map(t => retryable(t) ? prepare(t) : t))}>重试未完成的 {retry} 台</Button>}
      <Button type="primary" aria-label="完成" onClick={close}>完成</Button>
    </>
  }>
    <div className={s.stack}>
      <strong role="status">共 {tests.length} 台 · 通过 {passed} 台 · 需检查 {tests.length - passed - pending} 台 · 待完成 {pending} 台</strong>
      <span className={s.muted}>只测试已核验且当前账号有权使用的连接。每次最多同时测试 3 台，不执行命令。</span>
      <div className={css.checks}>{tests.map(({ server, status, result, error }) => <div key={server.id} className={s.row}>
        <div className={s.grow}><strong>{server.name}</strong>
          <div className={css.endpoint}>{status?.address ?? addresses(server)}</div>
        </div>
        <Tag className={css.tag} color={result === 'connected' ? 'green' : ['queued', 'running'].includes(result) ? 'blue' : 'orange'}>
          {error || labels[result] || '需检查接入'}
        </Tag>
        {!busy && status && <PageLink to="servers" label={result === 'connected' ? '测试记录' : '检查接入'}
          params={{ server: server.id, tab: 'ssh' }} onVisit={close} />}
      </div>)}</div>
    </div>
  </Modal>
  return { startTests, results }
}
