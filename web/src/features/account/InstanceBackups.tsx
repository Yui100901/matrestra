import { useEffect, useState } from 'react'
import { Alert, Button, Pagination } from 'antd'
import { reason, type Client } from '../../api/client'
import type { InstanceBackup } from '../../api/generated'
import { useRead } from '../../patterns/useRead'
import { PageLink } from '../../patterns/Navigation'
import Sensitive from '../../patterns/Sensitive'
import { Details } from '../../patterns/Review'
import { LoadState, Panel } from '../../ui'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; accessCheck: number; interrupted: boolean; setBusy: (busy: boolean) => void }
type Review = { operation: 'create'; item?: never } | { operation: 'download'; item: InstanceBackup }
type Result = { id: string; message: string; failed?: boolean }
const pageSize = 6

function bytes(n: number) {
  const exponent = Math.max(0, Math.min(4, Math.floor(Math.log2(n || 1) / 10)))
  return (n / 1024 ** exponent).toLocaleString('zh-CN', { maximumFractionDigits: 1 }) +
    ' ' + ['B', 'KiB', 'MiB', 'GiB', 'TiB'][exponent]
}

function time(at: number) {
  return new Date(at).toLocaleString('zh-CN', { hour12: false })
}

function save(archive: Blob, id: string) {
  const a = document.createElement('a')
  a.download = 'matrestra-' + id + '.tar.gz'
  a.href = URL.createObjectURL(archive)
  try { a.click() } finally { setTimeout(() => URL.revokeObjectURL(a.href), 1000) }
}

export default function InstanceBackups({ client, accessCheck, interrupted, setBusy }: Props) {
  const list = useRead(client, 'instanceBackups', !interrupted, '', accessCheck)
  const [page, turn] = useState(1)
  const [review, open] = useState<Review>()
  const [result, report] = useState<Result>()
  const [working, setWorking] = useState('')
  const items = list.data?.items ?? []
  const current = Math.max(1, Math.min(page, Math.ceil(items.length / pageSize)))
  const disabled = !!working || interrupted || !!review

  useEffect(() => {
    if (interrupted) {
      open(undefined)
      report(undefined)
    }
  }, [interrupted])

  function progress(id: string) {
    setBusy(!!id)
    setWorking(id)
  }

  async function verify(id: string) {
    progress(id)
    report(undefined)
    try {
      await client.call('instanceBackupVerify', { id })
      report({ id, message: '校验通过，文件摘要、签名和数据库一致。' })
    } catch (e) {
      report({ id, message: '校验失败。' + reason(e), failed: true })
    } finally { progress('') }
  }

  async function submit(ticket: string) {
    if (!review) return
    progress(review.operation)
    report(undefined)
    try {
      if (review.operation === 'download') {
        const { id } = review.item
        const archive = await client.call('instanceBackupDownload', { id, ticket })
        save(archive, id)
        report({ id, message: '已校验并请求浏览器保存归档，请核对下载结果。' })
      } else {
        const item = await client.call('instanceBackupCreate', { ticket })
        turn(1)
        report({ id: item.id, message: '已创建并校验备份。' })
        await list.reload()
      }
    } finally { progress('') }
  }

  return <Panel title="实例数据备份" extra={<div className={s.actions}>
    <Button disabled={disabled} onClick={() => { report(undefined); void list.reload() }}>刷新备份</Button>
    <Button type="primary" disabled={disabled || !list.data} onClick={() => open({ operation: 'create' })}>创建备份</Button>
  </div>}>
    <div className={s.stack}>
      <Alert showIcon type="warning" title="包含本实例所有空间的数据，归档未加密。" description="请将归档保存在受保护的位置，主密钥须另行保管。恢复只能离线执行。" />
      {interrupted ? <Alert type="warning" title="连接已中断，请在重新连接后核对备份结果。" /> :
        list.error ? <Alert type="error" showIcon title={list.error} /> :
          !list.data ? <LoadState state="loading" /> : <>
            {list.data.skipped > 0 && <Alert type="warning" showIcon title={'有 ' + list.data.skipped + ' 份备份的清单无法验证，已隐藏。请在本机检查原件。'} />}
            {!items.length ? <div className={s.muted}>暂无可用的在线备份。</div> : <div>
              <div className={s.muted}>共 {items.length} 份 · 按创建时间倒序 · 显示归档前的数据大小</div>
              {items.slice((current - 1) * pageSize, current * pageSize).map(item =>
                <div key={item.id} className={s.row} role="group" aria-label={'备份 ' + item.id}>
                  <div className={s.grow}>
                    <strong>{time(item.createdAt)}</strong>
                    <div className={s.code}>{item.id}</div>
                    {result?.id === item.id && <div role="status" className={result.failed ? s.problem : undefined}>{result.message}</div>}
                  </div>
                  <div>{bytes(item.bytes)} · {item.files} 个文件 · {item.modules} 个模块</div>
                  <div className={s.actions}>
                    <Button disabled={disabled} loading={working === item.id} onClick={() => void verify(item.id)}>校验备份</Button>
                    <Button disabled={disabled} onClick={() => open({ operation: 'download', item })}>下载归档</Button>
                    <PageLink to="audit" params={{ target: item.id }} label="本空间审计" />
                  </div>
                </div>)}
              {items.length > pageSize && <Pagination pageSize={pageSize} current={current} total={items.length} onChange={turn} showSizeChanger={false} />}
            </div>}
          </>}
      <details>
        <summary>备份内容和离线恢复说明</summary>
        <p>在线备份包含数据库和已提交的关联文件。主密钥、宿主配置、主机日志和安装口令文件不在归档中。每次创建均保留独立副本，请留意可用磁盘空间。</p>
        <p>下载后在受限的新目录中解压，使用对应版本的命令行和原主密钥执行 <code>backup verify</code>。先停服，再用 <code>backup restore</code> 恢复到全新目录，核对在途操作后再解除冻结。</p>
      </details>
    </div>
    {review && !interrupted && <Sensitive client={client} title={review.item ? '下载实例备份' : '创建实例备份'}
      danger={review.item ? '归档包含所有空间的敏感数据，下载后请妥善保管。' : '将在本机生成所有空间的完整副本，占用额外磁盘空间。'}
      verify={proof => client.call('instanceBackupReview', { operation: review.operation, id: review.item?.id, proof })}
      submit={submit} close={() => open(undefined)}>
      {review.item ? <Details values={[['备份编号', review.item.id], ['创建时间', time(review.item.createdAt)], ['数据大小', bytes(review.item.bytes)]]} /> :
        <p>创建后会自动校验，原有备份保持不变。</p>}
      {!!working && <div role="status">{review.item ? '正在校验并准备归档…' : '正在创建并校验备份…'}</div>}
    </Sensitive>}
  </Panel>
}
