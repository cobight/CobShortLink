import { computed, ref, type Ref } from 'vue'
import type { FormSchemaRule } from '@/types'
import type { DesignerField } from '@/utils/formDesigner'
import {
  DEFAULT_HIDDEN_LOCATION_FIELD,
  DEFAULT_HIDDEN_LOCATION_PRECISION,
  DEFAULT_HIDDEN_LOCATION_TITLE,
  buildHiddenLocationRules,
  effectiveHiddenLocationField,
  parseHiddenLocationConfig,
  type HiddenLocationConfig,
} from '@/utils/formDesignerHiddenLocation'

// useHiddenLocationConfig 管理设计器隐藏定位字段的配置状态、弹窗开关与规则生成。
export function useHiddenLocationConfig(fields: Ref<DesignerField[]>) {
  const locationEnabled = ref(false)
  const locationField = ref(DEFAULT_HIDDEN_LOCATION_FIELD)
  const locationTitle = ref(DEFAULT_HIDDEN_LOCATION_TITLE)
  const locationInfo = ref('')
  const locationPrecision = ref(DEFAULT_HIDDEN_LOCATION_PRECISION)
  const locationAllowManual = ref(true)
  const extraHiddenLocationRules = ref<FormSchemaRule[]>([])
  const locationDialogOpen = ref(false)

  const hiddenConfig = computed<HiddenLocationConfig>(() => ({
    enabled: locationEnabled.value,
    field: locationField.value,
    title: locationTitle.value,
    info: locationInfo.value,
    precision: locationPrecision.value,
    allowManual: locationAllowManual.value,
    extras: extraHiddenLocationRules.value,
  }))

  const effectiveLocationField = computed(() =>
    effectiveHiddenLocationField(fields.value, locationField.value),
  )

  function openLocationDialog() {
    locationDialogOpen.value = true
  }

  // reset 将隐藏定位配置恢复为默认关闭状态。
  function reset() {
    const config = parseHiddenLocationConfig(null)
    locationEnabled.value = config.enabled
    locationField.value = config.field
    locationTitle.value = config.title
    locationInfo.value = config.info
    locationPrecision.value = config.precision
    locationAllowManual.value = config.allowManual
    extraHiddenLocationRules.value = config.extras
  }

  // applyFromSchema 从模板 schema 回填隐藏定位配置及额外保留规则。
  function applyFromSchema(schema?: { rules?: FormSchemaRule[] } | null) {
    const config = parseHiddenLocationConfig(schema)
    locationEnabled.value = config.enabled
    locationField.value = config.field
    locationTitle.value = config.title
    locationInfo.value = config.info
    locationPrecision.value = config.precision
    locationAllowManual.value = config.allowManual
    extraHiddenLocationRules.value = config.extras
  }

  // buildRules 依据当前配置与可见字段集合生成隐藏定位规则。
  function buildRules(visibleFields: Set<string>): FormSchemaRule[] {
    return buildHiddenLocationRules(hiddenConfig.value, visibleFields)
  }

  return {
    locationEnabled,
    locationField,
    locationTitle,
    locationInfo,
    locationPrecision,
    locationAllowManual,
    extraHiddenLocationRules,
    locationDialogOpen,
    hiddenConfig,
    effectiveLocationField,
    openLocationDialog,
    reset,
    applyFromSchema,
    buildRules,
  }
}
