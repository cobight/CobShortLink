import { computed, ref, type ComputedRef, type Ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { formApi } from '@/api/forms'
import type { FormTemplateConflictCurrent } from '@/types'
import { errorText } from '@/utils/format'
import {
  parseTemplateConflict,
  templateConflictMessage,
} from '@/utils/templateConflict'
import { validateDesignerFields, type DesignerField } from '@/utils/formDesigner'
import { buildTemplatePayload, mergeSaveAsNote } from '@/utils/formDesignerSchema'
import type { UseDesignerDocumentReturn } from '@/composables/useDesignerDocument'

export interface UseDesignerSaveConflictOptions {
  document: UseDesignerDocumentReturn
  fields: Ref<DesignerField[]>
  selectedField: ComputedRef<DesignerField | null>
  markSaved: () => void
}

// useDesignerSaveConflict 管理模板保存、409 版本冲突处理、加载最新版本与另存新模板。
export function useDesignerSaveConflict(options: UseDesignerSaveConflictOptions) {
  const document = options.document
  const router = useRouter()

  const conflictOpen = ref(false)
  const conflictCurrent = ref<FormTemplateConflictCurrent | null>(null)
  const conflictActing = ref(false)
  const conflictText = computed(() =>
    conflictCurrent.value ? templateConflictMessage(conflictCurrent.value) : '',
  )

  // resetConflict 重置冲突弹窗与冲突快照，供切换模板重新加载时调用。
  function resetConflict() {
    conflictOpen.value = false
    conflictCurrent.value = null
  }

  // cancelConflict 关闭冲突对话框并继续编辑本地草稿，旧 baseVersion 保持不变。
  function cancelConflict() {
    conflictOpen.value = false
  }

  async function save() {
    if (document.saving.value || conflictActing.value) return
    document.error.value = ''
    document.warningText.value = ''
    if (!document.name.value.trim()) {
      document.setError('模板名称不能为空')
      return
    }
    const fieldError = validateDesignerFields(options.fields.value)
    if (fieldError) {
      document.setError(fieldError)
      return
    }
    let normalized
    try {
      normalized = document.buildNormalizedSchema()
    } catch (e) {
      document.setError(errorText(e, '表单规则校验失败'))
      return
    }
    document.warningText.value = normalized.warnings.join('；')
    document.saving.value = true
    try {
      const note = document.changeNote.value.trim()
      const payload = buildTemplatePayload(document.documentState.value, normalized.schema, {
        changeNote: note,
      })
      if (document.isEdit.value) {
        if (!document.entityId.value) throw new Error('模板 ID 不合法')
        const preserveField = options.selectedField.value?.field
        const res = await formApi.updateTemplate(document.entityId.value, {
          ...payload,
          baseVersion: document.baseVersion.value,
        })
        document.applyTemplateResult(res.template, { preserveField })
        options.markSaved()
        document.changeNote.value = ''
        if (res.changed === false) {
          ElMessage.info('模板内容没有变化，未生成新版本')
        } else {
          ElMessage.success(`模板已保存为 v${res.template.version}`)
        }
      } else {
        const res = await formApi.createTemplate(payload)
        document.applyTemplateResult(res.template)
        options.markSaved()
        document.changeNote.value = ''
        ElMessage.success(`模板已创建为 v${res.template.version}`)
        await router.replace(`/forms/templates/${res.template.id}/design`)
      }
      if (normalized.warnings.length) ElMessage.warning('部分不受支持的校验规则已忽略')
    } catch (e) {
      const current = parseTemplateConflict(e)
      if (current) {
        // 409 冲突：保留本地草稿与旧 baseVersion，弹窗让用户选择加载最新、另存为新模板或取消。
        conflictCurrent.value = current
        conflictOpen.value = true
      } else {
        document.setError(errorText(e, '保存表单模板失败'))
      }
    } finally {
      document.saving.value = false
    }
  }

  // loadLatestVersion 二次确认后放弃本地修改，重新拉取服务端最新模板并重置编辑器状态。
  async function loadLatestVersion() {
    if (conflictActing.value) return
    try {
      await ElMessageBox.confirm(
        '加载最新版本将放弃你当前未保存的本地修改，确定继续吗？',
        '放弃本地修改',
        { type: 'warning', confirmButtonText: '放弃并加载最新', cancelButtonText: '取消' },
      )
    } catch {
      return
    }
    conflictActing.value = true
    try {
      conflictOpen.value = false
      await document.loadTemplate()
      conflictCurrent.value = null
      ElMessage.success(`已加载最新版本 v${document.baseVersion.value}`)
    } finally {
      conflictActing.value = false
    }
  }

  // saveAsNewTemplate 将当前本地草稿另存为一个新模板，原模板保持他人的最新版本。
  async function saveAsNewTemplate() {
    if (conflictActing.value) return
    const sourceVersion = document.baseVersion.value
    const suggestion = `${document.name.value.trim() || '未命名模板'}-副本`
    let newName = ''
    try {
      const result = await ElMessageBox.prompt(
        '请输入新模板名称，将基于当前本地草稿创建一个新模板，原模板保持不变。',
        '另存为新模板',
        {
          confirmButtonText: '另存为',
          cancelButtonText: '取消',
          inputValue: suggestion,
          inputPlaceholder: '请输入模板名称',
          inputValidator: (value: string) => {
            const text = (value || '').trim()
            if (!text) return '模板名称不能为空'
            if (Array.from(text).length > 100) return '模板名称不能超过 100 字符'
            return true
          },
        },
      )
      newName = String(result.value || '').trim()
    } catch {
      return
    }
    if (!newName) return
    let normalized
    try {
      normalized = document.buildNormalizedSchema()
    } catch (e) {
      document.setError(errorText(e, '表单规则校验失败'))
      return
    }
    conflictActing.value = true
    try {
      const localNote = document.changeNote.value.trim()
      const note = mergeSaveAsNote(localNote, sourceVersion)
      const res = await formApi.createTemplate(
        buildTemplatePayload(document.documentState.value, normalized.schema, {
          name: newName,
          changeNote: note,
        }),
      )
      conflictOpen.value = false
      conflictCurrent.value = null
      document.applyTemplateResult(res.template)
      options.markSaved()
      document.changeNote.value = ''
      if (normalized.warnings.length) {
        ElMessage.warning('部分不受支持的校验规则已忽略')
      }
      ElMessage.success(`已另存为新模板 v${res.template.version}`)
      if (document.entityId.value !== res.template.id) {
        await router.replace(`/forms/templates/${res.template.id}/design`)
      }
    } catch (e) {
      if (!parseTemplateConflict(e)) {
        document.setError(errorText(e, '另存为新模板失败'))
      }
    } finally {
      conflictActing.value = false
    }
  }

  return {
    conflictOpen,
    conflictCurrent,
    conflictActing,
    conflictText,
    resetConflict,
    cancelConflict,
    save,
    loadLatestVersion,
    saveAsNewTemplate,
  }
}
