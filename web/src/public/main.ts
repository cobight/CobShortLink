import { createApp } from 'vue'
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
import 'vant/lib/index.css'
import '@/styles/formThemes.css'
import '@/styles/formFields.css'
import './public.css'
import { ensureAppVersion } from '@/utils/appVersion'
import PublicForm from './PublicForm.vue'

void ensureAppVersion()
const app = createApp(PublicForm)

// @form-create/vant 渲染动态规则时依赖全局注册的 Vant 组件。
const vantComponents = [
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
for (const component of vantComponents) {
  app.use(component)
}
app.use(formCreateMobile)

app.mount('#app')
