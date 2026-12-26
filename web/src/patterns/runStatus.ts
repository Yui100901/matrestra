const labels: Record<string, string> = { running: '执行中', waiting: '等待中', success: '成功', failed: '失败', review: '待核对', cancelled: '已取消', skipped: '已跳过', pending: '等待调度', partial: '部分完成', timeout: '超时' }

export function runStatus(status: string) {
  return labels[status] ?? status
}
