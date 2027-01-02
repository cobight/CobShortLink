import { computed, ref } from 'vue'
import {
  createDesignerField,
  duplicateDesignerField,
  type DesignerField,
  type PaletteItem,
} from '@/utils/formDesigner'

export interface UseDesignerFieldsOptions {
  scrollToField: (uid: string) => void
  openLocationDialog: () => void
  resetDrag: () => void
}

// useDesignerFields 管理设计器字段列表、选中态及字段增删改排序操作。
export function useDesignerFields(options: UseDesignerFieldsOptions) {
  const fields = ref<DesignerField[]>([])
  const selectedUid = ref('')

  const selectedField = computed<DesignerField | null>(
    () => fields.value.find((field) => field.uid === selectedUid.value) || null,
  )
  const selectedIndex = computed(() =>
    fields.value.findIndex((field) => field.uid === selectedUid.value),
  )

  // setFields 整体替换字段列表，并按字段标识或清空策略恢复选中态。
  function setFields(nextFields: DesignerField[], config: { preserveField?: string } = {}) {
    fields.value = nextFields
    if (config.preserveField) {
      const matched = nextFields.find((field) => field.field === config.preserveField)
      selectedUid.value = matched ? matched.uid : ''
    } else {
      selectedUid.value = ''
    }
  }

  function addField(item: PaletteItem, index?: number) {
    if (item.special === 'hidden_location') {
      options.openLocationDialog()
      return
    }
    const field = createDesignerField(item, fields.value)
    const insertAt =
      index === undefined || index < 0 || index > fields.value.length
        ? fields.value.length
        : index
    fields.value.splice(insertAt, 0, field)
    selectedUid.value = field.uid
    options.resetDrag()
    options.scrollToField(field.uid)
  }

  function onPaletteClick(item: PaletteItem) {
    if (item.special === 'hidden_location') {
      options.openLocationDialog()
      return
    }
    addField(item)
  }

  function selectField(uid: string) {
    selectedUid.value = uid
  }

  function deselect() {
    selectedUid.value = ''
  }

  function selectRelative(delta: number) {
    if (!fields.value.length) return
    let index = selectedIndex.value
    if (index < 0) index = delta > 0 ? 0 : fields.value.length - 1
    else index = Math.max(0, Math.min(fields.value.length - 1, index + delta))
    const target = fields.value[index]
    if (target) {
      selectedUid.value = target.uid
      options.scrollToField(target.uid)
    }
  }

  function moveFieldByIndex(uid: string, delta: number) {
    const index = fields.value.findIndex((field) => field.uid === uid)
    if (index < 0) return
    const target = index + delta
    if (target < 0 || target >= fields.value.length) return
    const [item] = fields.value.splice(index, 1)
    fields.value.splice(target, 0, item)
    selectedUid.value = item.uid
    options.scrollToField(item.uid)
  }

  function moveSelected(delta: number) {
    if (!selectedUid.value) return
    moveFieldByIndex(selectedUid.value, delta)
  }

  function moveFieldByUid(uid: string, insertIndex: number) {
    const from = fields.value.findIndex((field) => field.uid === uid)
    if (from < 0) return
    let target = Math.max(0, Math.min(fields.value.length, insertIndex))
    if (target > from) target -= 1
    if (target === from) return
    const [item] = fields.value.splice(from, 1)
    target = Math.max(0, Math.min(fields.value.length, target))
    fields.value.splice(target, 0, item)
    selectedUid.value = item.uid
    options.scrollToField(item.uid)
  }

  function duplicateSelected() {
    const field = selectedField.value
    if (!field) return
    const index = selectedIndex.value
    if (index < 0) return
    const copy = duplicateDesignerField(field, fields.value)
    fields.value.splice(index + 1, 0, copy)
    selectedUid.value = copy.uid
    options.scrollToField(copy.uid)
  }

  function removeField(uid: string) {
    const index = fields.value.findIndex((field) => field.uid === uid)
    if (index < 0) return
    fields.value.splice(index, 1)
    if (selectedUid.value === uid) {
      const next = fields.value[index] || fields.value[index - 1]
      selectedUid.value = next ? next.uid : ''
    }
  }

  function removeSelected() {
    if (!selectedUid.value) return
    removeField(selectedUid.value)
  }

  return {
    fields,
    selectedUid,
    selectedField,
    selectedIndex,
    setFields,
    addField,
    onPaletteClick,
    selectField,
    deselect,
    selectRelative,
    moveFieldByIndex,
    moveSelected,
    moveFieldByUid,
    duplicateSelected,
    removeField,
    removeSelected,
  }
}
