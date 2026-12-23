export const accountRule = {
  required: true, pattern: /^[a-zA-Z0-9][a-zA-Z0-9._-]{1,47}$/,
  message: '请输入 2 至 48 位字母、数字或 ._-，首位为字母或数字',
}
export const secretRules = [{
  required: true,
  validator: async (_: unknown, value?: string) => {
    if (!value || [...value.trim()].length < 12 || new TextEncoder().encode(value).length > 256) {
      throw new Error('至少 12 个字符，最多 256 字节')
    }
  },
}]
