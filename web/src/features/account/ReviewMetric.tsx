import { PageLink } from '../../patterns/Navigation'
import Metric from './Metric'
import { useReviews } from './useReviews'
import type { Context } from './Workspace'

export default function ReviewMetric(props: Context) {
  const { loading, total, problems, enabled, reload } = useReviews(props)
  if (!enabled.length) return null
  const failed = problems.length === enabled.length
  const link = <PageLink to="tasks" params={{ view: 'reviews' }} label="查看待我审批" />
  return <Metric title="待我审批" refresh="刷新待我审批" reload={reload}
    error={failed ? <>审批来源暂时不可用，请重试。{link}</> : undefined}
    value={loading ? undefined : total} unit="项" attention={total > 0}
    hint={problems.length ? '仅统计已读取的来源，' + problems.length + ' 个来源读取失败' : '含仅可驳回的申请'}>
    {link}
  </Metric>
}
