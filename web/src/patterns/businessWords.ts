// Shared public vocabulary. Matches narrow the authorized menu or result
// set, and never grant a route, a role, or permission to read an object.
export const batchWords = ['群控', '群组', '群组控制', '群体控制', '批量控制', '批量设备动作']
export const actionWords = ['单控', '单台控制', '单台设备动作', '设备动作', '下发指令', '动作回执', '调光', 'dim']
export function businessWords(id: string) {
  switch (id.split('.')[0]) {
    case 'batches': return batchWords
    case 'actions': return actionWords
    default: return []
  }
}
