import { ref, type Ref } from 'vue'
import {
  FIELD_PALETTE,
  type DesignerField,
  type PaletteItem,
} from '@/utils/formDesigner'

export interface DesignerDragState {
  kind: 'palette' | 'field'
  key?: string
  uid?: string
}

export interface UseFieldDragSortOptions {
  fields: Ref<DesignerField[]>
  addField: (item: PaletteItem, index?: number) => void
  moveFieldByUid: (uid: string, insertIndex: number) => void
}

// useFieldDragSort 维护设计器拖拽状态机与落点索引计算，完整保留中点判定与排序语义。
export function useFieldDragSort(options: UseFieldDragSortOptions) {
  const dragState = ref<DesignerDragState | null>(null)
  const dropIndex = ref<number | null>(null)

  function resetDrag() {
    dragState.value = null
    dropIndex.value = null
  }

  function onPaletteDragStart(event: DragEvent, item: PaletteItem) {
    dragState.value = { kind: 'palette', key: item.key }
    if (event.dataTransfer) {
      event.dataTransfer.effectAllowed = 'copy'
      event.dataTransfer.setData('text/plain', `palette:${item.key}`)
    }
  }

  function onFieldDragStart(event: DragEvent, field: DesignerField) {
    // 拖拽开始时不改变选中态，避免工具栏插入导致布局跳动而中断拖拽。
    dragState.value = { kind: 'field', uid: field.uid }
    if (event.dataTransfer) {
      event.dataTransfer.effectAllowed = 'move'
      event.dataTransfer.setData('text/plain', `field:${field.uid}`)
    }
  }

  function setDropIndex(index: number) {
    if (!dragState.value) return
    dropIndex.value = index
  }

  function onShellDragOver(event: DragEvent) {
    if (!dragState.value) return
    event.preventDefault()
    if (event.dataTransfer) {
      event.dataTransfer.dropEffect = dragState.value.kind === 'palette' ? 'copy' : 'move'
    }
    dropIndex.value = options.fields.value.length
  }

  function onFieldDragOver(event: DragEvent, index: number) {
    if (!dragState.value) return
    event.preventDefault()
    event.stopPropagation()
    if (event.dataTransfer) {
      event.dataTransfer.dropEffect = dragState.value.kind === 'palette' ? 'copy' : 'move'
    }
    const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
    dropIndex.value = event.clientY < rect.top + rect.height / 2 ? index : index + 1
  }

  function onDropAt(index: number) {
    const state = dragState.value
    if (!state) return
    if (state.kind === 'palette') {
      const item = FIELD_PALETTE.find((entry) => entry.key === state.key)
      if (item) options.addField(item, index)
    } else if (state.uid) {
      options.moveFieldByUid(state.uid, index)
    }
    resetDrag()
  }

  function onSlotDrop(event: DragEvent, index: number) {
    event.preventDefault()
    event.stopPropagation()
    onDropAt(index)
  }

  function onFieldDrop(event: DragEvent, index: number) {
    event.preventDefault()
    event.stopPropagation()
    onDropAt(dropIndex.value === null ? index : dropIndex.value)
  }

  function onShellDrop(event: DragEvent) {
    event.preventDefault()
    onDropAt(dropIndex.value === null ? options.fields.value.length : dropIndex.value)
  }

  return {
    dragState,
    dropIndex,
    resetDrag,
    onPaletteDragStart,
    onFieldDragStart,
    setDropIndex,
    onShellDragOver,
    onFieldDragOver,
    onDropAt,
    onSlotDrop,
    onFieldDrop,
    onShellDrop,
  }
}
