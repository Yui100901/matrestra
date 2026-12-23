export const purposes: Record<string, string> = { connection: '连接', delivery: '交付', integration: '集成', model: '模型' }
export const kinds: Record<string, string> = { connection: '连接', plan: '已批准计划', job: '任务' }
export const states: Record<string, string> = { active: '可用', paused: '已暂停', rotated: '已轮换', revoked: '已撤回' }
export const options = (labels: Record<string, string>) => Object.entries(labels).map(([value, label]) => ({ value, label }))
