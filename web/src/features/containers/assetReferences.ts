const categories: Record<string, string> = {
  backup: '应用备份',
  recovery: '重建恢复点',
  transfer: '应用迁移任务',
}

export function assetReferences(value: { references?: string[] }) {
  return (value.references ?? []).map(reason => categories[reason] ?? '平台记录')
}

export function heldBy(value: { references?: string[] }) {
  const refs = assetReferences(value)
  return refs.length ? refs.join('、') + '占用' : ''
}
