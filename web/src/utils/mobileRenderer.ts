import type { App } from 'vue'
import {
  Button,
  Cell,
  Checkbox,
  CheckboxGroup,
  Col,
  DatePicker,
  Field,
  Form,
  Icon,
  Loading,
  Picker,
  PickerGroup,
  Popup,
  Radio,
  RadioGroup,
  Row,
  Switch,
  TimePicker,
} from 'vant'
import formCreateMobile from '@form-create/vant'

const INSTALLED_FLAG = '__cobShortLinkMobileRendererInstalled'

// ensureMobileRenderer 在管理端懒加载设计器/预览时按需注册 Vant 与 @form-create/vant，
// 公开填表页仍由 public/main.ts 自行注册，互不影响。
export function ensureMobileRenderer(app: App | undefined | null) {
  if (!app || (app as any)[INSTALLED_FLAG]) return
  ;(app as any)[INSTALLED_FLAG] = true
  const components = [
    Button,
    Cell,
    Checkbox,
    CheckboxGroup,
    Col,
    DatePicker,
    Field,
    Form,
    Icon,
    Loading,
    Picker,
    PickerGroup,
    Popup,
    Radio,
    RadioGroup,
    Row,
    Switch,
    TimePicker,
  ]
  for (const component of components) {
    app.use(component as any)
  }
  app.use(formCreateMobile as any)
}
