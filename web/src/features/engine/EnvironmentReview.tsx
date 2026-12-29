import { useEffect, useState } from 'react'
import { Alert, Button } from 'antd'
import { useQuery } from '../../patterns/useQuery'
import { reason, type Client } from '../../api/client'
import type { GraphEnvironmentPreview, GraphEnvironmentSource, VariableSet } from '../../api/generated'
import { layerOrder, type environmentReviewPlan } from './environmentPlan'
import s from '../../patterns/Fields.module.css'

type Plan = ReturnType<typeof environmentReviewPlan>
type Response = { client: Client; key: string; revision: number; results?: GraphEnvironmentPreview[]; error?: string }

export function sourceName(v: GraphEnvironmentSource, sets?: VariableSet[]) {
  return v.kind === 'set' ? '变量集合 · ' + (sets?.find(item => item.id === v.setId && item.revision === v.revision)?.name ?? v.setId) + ' · 修订 ' + v.revision :
    'Git 文件 · ' + v.alias + '/' + v.path + ' · ' + v.commit?.slice(0, 12)
}

export function EnvironmentLayers({ result, sets }: { result: GraphEnvironmentPreview; sets?: VariableSet[] }) {
  return <div className={s.note}>
    <strong>变量覆盖顺序</strong>
    <div>先应用目标环境变量，再按顺序合并来源，最后应用同名固定入口变量。</div>
    {layerOrder(result).map((row, index) => <div className={s.row} key={index}>
      <div className={s.grow}>
        <strong>{index + 1}. {row.source ? sourceName(row.source, sets) : row.kind === 'target' ? '目标环境变量' : '固定入口变量'}</strong>
        {row.source?.kind === 'file' && <div className={s.code}>提交 {row.source.commit} · 锁定记录 {row.source.lockId}</div>}
        {!!row.effective.length && <div className={s.code}>生效 · {row.effective.join('、')}</div>}
        {!!row.superseded.length && <div className={s.code}>已被覆盖 · {row.superseded.join('、')}</div>}
        {!row.keys.length && <div>无可用变量</div>}
      </div>
    </div>)}
    {result.sources.some(v => v.kind === 'file') && <Alert type="info" showIcon title="使用 Git 文件时隐藏构建命令日志和文本输出（MATRESTRA_OUTPUT），文件和目录产物正常收取。" />}
  </div>
}

// Resolve only while a review is open. Never reuse data across spaces,
// entries, target environments, edits or reopening the confirmation.
export function useEnvironmentReview(client: Client, plan: Plan) {
  const [revision, refresh] = useState(0)
  const [response, update] = useState<Response>()
  const key = JSON.stringify(plan)
  const names = useQuery(client, 'variableSets', { id: plan[0]?.query.projectId ?? '' },
    plan.some(v => v.query.sources.some(s => s.kind === 'set')))
  useEffect(() => {
    if (key === '[]') { update(undefined); return }
    const controller = new AbortController()
    const visible = () => !client.signal.aborted && !controller.signal.aborted
    void (async () => {
      const results = []
      for (const item of JSON.parse(key) as Plan) {
        if (!visible()) return
        results.push(await client.call('deliveryEnvironmentPreview', item.query, undefined, controller.signal))
      }
      if (visible()) update({ client, revision, key, results })
    })().catch(err => { if (visible()) update({ client, revision, key, error: reason(err) }) })
    return () => controller.abort()
  }, [client, key, revision])
  const current = response?.client === client && response.key === key && response.revision === revision ? response : undefined
  const rows = !plan.length ? null : current?.error ? <Alert type="error" showIcon title="变量来源核验失败"
    description={current.error + '。请核对仓库锁、集合修订和读取权限。'}
    action={<Button onClick={() => refresh(n => n + 1)}>重新核验</Button>} /> :
    current?.results ? plan.map(({ entry, query }, index) => <div key={index} className={s.stack}>
      <strong>入口 {entry} · {query.environment ? '环境 ' + query.environment : '运行时按目标环境补入基础变量'}</strong>
      <EnvironmentLayers result={current.results![index]!} sets={names.data?.items} />
    </div>) : <span role="status">正在核验变量来源…</span>
  return { rows, blocked: !!plan.length && !current?.results }
}
