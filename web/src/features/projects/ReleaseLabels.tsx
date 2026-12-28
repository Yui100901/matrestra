import { Tag } from 'antd'

const states: Record<string, string> = {
  success: '成功', failed: '失败', review: '待核对', running: '执行中', pending: '等待执行',
  paused: '已暂停', cancelled: '已取消', skipped: '已跳过', queued: '排队中', timeout: '超时',
}
export const health: Record<string, string> = {
  passed: '发布时健康检查通过', failed: '发布时健康检查失败', unchecked: '未配置健康检查', unknown: '发布时健康状态未知',
}

export function AttemptStatus({ value }: { value: string }) {
  const color = value === 'success' ? 'success' : ['failed', 'timeout'].includes(value) ? 'error' :
    value === 'review' ? 'warning' : 'default'
  return <Tag color={color}>{states[value] ?? value}</Tag>
}
