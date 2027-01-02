import { onBeforeUnmount, onMounted, type ComputedRef, type Ref } from 'vue'
import type { DesignerField } from '@/utils/formDesigner'

export interface UseDesignerShortcutsOptions {
  ready: Ref<boolean>
  loadError: Ref<string>
  previewOpen: Ref<boolean>
  locationDialogOpen: Ref<boolean>
  conflictOpen: Ref<boolean>
  selectedField: ComputedRef<DesignerField | null>
  deselect: () => void
  selectRelative: (delta: number) => void
  moveSelected: (delta: number) => void
  duplicateSelected: () => void
  removeSelected: () => void
}

// isEditingTarget 判断键盘事件是否来自文本输入控件，避免输入时触发设计器快捷键。
function isEditingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  const tag = target.tagName
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable
}

// useDesignerShortcuts 在 mounted 注册 window keydown 快捷键并在卸载时移除。
export function useDesignerShortcuts(options: UseDesignerShortcutsOptions) {
  function onKeydown(event: KeyboardEvent) {
    if (!options.ready.value || options.loadError.value) return
    if (isEditingTarget(event.target)) return
    if (options.previewOpen.value || options.locationDialogOpen.value || options.conflictOpen.value) {
      return
    }
    const field = options.selectedField.value
    const mod = event.ctrlKey || event.metaKey
    if (!field) {
      if (event.key === 'Escape') options.deselect()
      return
    }
    if (mod && event.key.toLowerCase() === 'd') {
      event.preventDefault()
      options.duplicateSelected()
      return
    }
    if (event.altKey && (event.key === 'ArrowUp' || event.key === 'ArrowLeft')) {
      event.preventDefault()
      options.moveSelected(-1)
      return
    }
    if (event.altKey && (event.key === 'ArrowDown' || event.key === 'ArrowRight')) {
      event.preventDefault()
      options.moveSelected(1)
      return
    }
    if (event.key === 'ArrowUp' || event.key === 'ArrowLeft') {
      event.preventDefault()
      options.selectRelative(-1)
      return
    }
    if (event.key === 'ArrowDown' || event.key === 'ArrowRight') {
      event.preventDefault()
      options.selectRelative(1)
      return
    }
    if (event.key === 'Delete') {
      event.preventDefault()
      options.removeSelected()
      return
    }
    if (event.key === 'Escape') {
      event.preventDefault()
      options.deselect()
    }
  }

  onMounted(() => {
    window.addEventListener('keydown', onKeydown)
  })

  onBeforeUnmount(() => {
    window.removeEventListener('keydown', onKeydown)
  })
}
