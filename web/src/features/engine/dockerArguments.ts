import type { BuildArgument } from '../../api/generated'

export const emptyArgument = () => ({ name: '', setId: '', setting: { id: '', version: 0 } })

export function argumentProblem(items: BuildArgument[] = []) {
  const names = new Set<string>()
  for (const item of items) {
    if (!/^[a-zA-Z_][a-zA-Z0-9_]{0,127}$/.test(item.name)) return '请填写 Dockerfile 中声明的 ARG 名称。'
    if (/^((?:https?|ftp|all|no)_proxy$|(?:build|target)(?:platform|os|arch|variant)$|buildkit_|docker_|buildx_|matrestra_)/i.test(item.name) ||
        /(password|passwd|secret|token|credential|authorization|api_?key|private_?key)/i.test(item.name)) return '请使用普通应用参数，不能传入密码、令牌或构建器保留参数。'
    if (names.has(item.name)) return '同一个 ARG 名称只能指定一次。'
    if (!item.setId || !item.setting?.id || !Number.isSafeInteger(item.setting.version) || item.setting.version < 1)
      return '请选择本项目变量集合及变量。'
    names.add(item.name)
  }
  return ''
}
