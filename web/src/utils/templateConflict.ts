import { ApiError } from '@/api'
import type { FormTemplateConflictCurrent } from '@/types'
import { formatUnixTime } from '@/utils/format'

// parseTemplateConflict 从 API 错误中解析模板乐观锁 409 冲突体；
// 非模板版本冲突或缺少 current 时返回 null，由调用方按普通错误处理。
export function parseTemplateConflict(error: unknown): FormTemplateConflictCurrent | null {
  if (!(error instanceof ApiError)) return null
  if (error.status !== 409 || error.code !== 'template_version_conflict') return null
  const current = error.data?.current as Record<string, unknown> | undefined
  if (!current || typeof current !== 'object') return null
  const version = Number(current.currentVersion)
  if (!Number.isFinite(version) || version <= 0) return null
  return {
    templateId: Number(current.templateId) || 0,
    currentVersion: version,
    updatedBy: typeof current.updatedBy === 'number' ? current.updatedBy : undefined,
    updatedByName: typeof current.updatedByName === 'string' ? current.updatedByName : '',
    updatedAt: Number(current.updatedAt) || 0,
    changeNote: typeof current.changeNote === 'string' ? current.changeNote : '',
  }
}

// templateConflictMessage 生成冲突提示文案：
// 模板已被 {操作人} 于 {时间} 保存为 v{currentVersion}（{版本说明}）。
export function templateConflictMessage(current: FormTemplateConflictCurrent): string {
  const actor = current.updatedByName?.trim() || '其他用户'
  const time = formatUnixTime(current.updatedAt)
  const note = current.changeNote?.trim()
  return `模板已被 ${actor} 于 ${time} 保存为 v${current.currentVersion}${note ? `（${note}）` : ''}`
}
