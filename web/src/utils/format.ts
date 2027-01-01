// formatUnixTime 把服务端返回的秒级时间戳格式化为本地时间。
export function formatUnixTime(ts?: number): string {
  if (!ts) return '—'
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}

// errorText 优先使用 ApiError 的中文错误信息，否则返回兜底文案。
export function errorText(error: unknown, fallback: string): string {
  if (error instanceof Error && error.message) return error.message
  return fallback
}
