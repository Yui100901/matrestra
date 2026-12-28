import { useState } from 'react'
import { Alert, Button, Checkbox } from 'antd'
import type { Client } from '../../api/client'
import type { ArtifactCandidate } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import EditorModal from '../../patterns/EditorModal'
import Sensitive from '../../patterns/Sensitive'
import { LoadState } from '../../ui'
import s from '../../patterns/Fields.module.css'

const reasons: Record<string, string> = { days: '超过保留天数', count: '超出构建次数', both: '天数和次数均超出' }
const bytes = (n: number) => n < 1024 ? n + ' 字节' : n < 1048576 ? (n / 1024).toFixed(1) + ' KiB' : (n / 1048576).toFixed(1) + ' MiB'
const total = (items: ArtifactCandidate[]) => bytes(items.reduce((sum, item) => sum + item.bytes, 0))

export default function ArtifactCleanup({ client, projectId, name, done }: {
  client: Client; projectId: string; name: string; done: (message: string) => void
}) {
  const [open, show] = useState(false)
  const [offset, move] = useState(0)
  const [ids, select] = useState<string[]>([])
  const [review, set] = useState<ArtifactCandidate[]>()
  const { data, error, reload } = useQuery(client, 'artifactCleanup', { projectId, offset }, open)
  const selected = (data?.items ?? []).filter(v => ids.includes(v.id))
  const page = (at: number) => { select([]); move(at) }
  const selection = review && { projectId, items: review.map(({ id, digest }) => ({ id, digest })) }
  return <>
    <Button onClick={() => { page(0); show(true) }}>清理预览</Button>
    {open && !review && <EditorModal title={name + ' · 清理产物预览'} width={780} onCancel={() => show(false)}
      okText={`清理所选（${selected.length}）`} okButtonProps={{ danger: true, disabled: !selected.length }}
      onOk={() => { if (selected.length) set(selected) }}>
      <div className={s.stack}>
        <div>按归档时间从早到晚检查。已固定、有引用、仍在保留期或数据异常的原件不会被列入候选。</div>
        {error ? <Alert type="error" title={error} action={<Button onClick={reload}>重试</Button>} /> :
          !data ? <LoadState state="loading" /> : <>
            <div className={s.actions}>
              <strong>本页可清理 {data.items.length} 项，已保护 {data.protected} 项</strong>
              <Button onClick={() => { select([]); reload() }}>重新检查</Button>
            </div>
            {data.items.length > 0 ? <>
              <Checkbox checked={selected.length === data.items.length} indeterminate={!!selected.length && selected.length < data.items.length}
                onChange={e => select(e.target.checked ? data.items.map(v => v.id) : [])}>全选本页候选 · 已选 {total(selected)}</Checkbox>
              {data.items.map(v => <div key={v.id} className={s.row}>
                <Checkbox aria-label={'清理原件 ' + v.id} checked={ids.includes(v.id)}
                  onChange={e => select(e.target.checked ? [...ids, v.id] : ids.filter(id => id !== v.id))} />
                <div className={s.grow}>
                  <strong>{v.product}</strong> · {new Date(v.createdAt).toLocaleString()} · {bytes(v.bytes)}
                  <div className={s.code}>构建 {v.buildId}　原件 {v.id}</div>
                  <div>{reasons[v.reason]} · 从新到旧第 {v.rank} 次构建</div>
                </div>
              </div>)}
            </> : <span>本页暂无可清理的原件。</span>}
            {(offset > 0 || data.more) && <div className={s.actions}>
              <Button disabled={offset === 0} onClick={() => page(Math.max(0, offset - 50))}>上一批</Button>
              <Button disabled={!data.more} onClick={() => page(data.next)}>下一批</Button>
              {selected.length > 0 && '换页会清空本页选择'}
            </div>}
          </>}
      </div>
    </EditorModal>}
    {review && selection && <Sensitive client={client} title="确认清理所选原件"
      danger="将永久删除所选原件，保留执行和审计记录。任一项变为受保护状态，整批取消。"
      acknowledge={() => client.call('artifactCleanupReview', selection)}
      submit={async token => {
        await client.call('artifactCleanupApply', { selection, token })
        show(false)
        done(`已清理 ${review.length} 个原件，共 ${total(review)}。`)
      }} close={() => { set(undefined); select([]); reload() }}>
      <div className={s.stack}>
        <strong>{name} · {review.length} 项 · {total(review)}</strong>
        {review.map(v => <div key={v.id}>{v.product} · {bytes(v.bytes)} · {new Date(v.createdAt).toLocaleString()}
          <div className={s.code}>{v.id} · SHA-256 {v.digest}</div>
        </div>)}
      </div>
    </Sensitive>}
  </>
}
