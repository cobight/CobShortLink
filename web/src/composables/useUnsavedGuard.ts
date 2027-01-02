import { onBeforeUnmount, onMounted, ref } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { ElMessageBox } from 'element-plus'
import { setUnsavedWork } from '@/utils/appUpdate'

export interface UseUnsavedGuardOptions {
  snapshot: () => string
  enabled: () => boolean
  workKey?: string
}

// useUnsavedGuard 提供设计器脏状态计算、beforeunload 监听与路由离开二次确认。
export function useUnsavedGuard(options: UseUnsavedGuardOptions) {
  const workKey = options.workKey || 'form-designer'
  const dirty = ref(false)
  let savedRawSnapshot = ''

  // markSaved 记录当前快照为已保存基线并复位未保存登记。
  function markSaved() {
    savedRawSnapshot = options.snapshot()
    dirty.value = false
    setUnsavedWork(workKey, false)
  }

  // refreshDirty 在文档就绪后比对快照并同步脏状态与更新提示登记。
  function refreshDirty() {
    if (!options.enabled()) return
    const next = options.snapshot() !== savedRawSnapshot
    if (dirty.value !== next) dirty.value = next
    setUnsavedWork(workKey, next)
  }

  function isDirtyNow() {
    if (!options.enabled()) return false
    return options.snapshot() !== savedRawSnapshot
  }

  function onBeforeUnload(event: BeforeUnloadEvent) {
    if (!isDirtyNow()) return
    event.preventDefault()
    event.returnValue = ''
  }

  onBeforeRouteLeave(async () => {
    if (!isDirtyNow()) return true
    try {
      await ElMessageBox.confirm('当前模板有未保存的修改，确定离开吗？', '未保存的修改', {
        type: 'warning',
        confirmButtonText: '离开',
        cancelButtonText: '继续编辑',
      })
      return true
    } catch {
      return false
    }
  })

  onMounted(() => {
    window.addEventListener('beforeunload', onBeforeUnload)
  })

  onBeforeUnmount(() => {
    setUnsavedWork(workKey, false)
    window.removeEventListener('beforeunload', onBeforeUnload)
  })

  return {
    dirty,
    markSaved,
    refreshDirty,
    isDirtyNow,
  }
}
