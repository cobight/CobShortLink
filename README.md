# CobShortLink

纯服务端短链系统：**Go + Vue3 + Web**，单 Go module，单二进制，双端口，多用户 RBAC，多短链域名。

- **管理端**：`:8080` 提供管理 SPA、`/api/v1/*`、图片预览与探针。
- **短链端**：`:8081` 只提供 `/{code}` 与探针，按 `Host` 头路由到多个短链域名。
- **无注册**：超管创建用户、分配角色；用户/角色管理只对超管开放。
- **运行期配置只读**：端口、信任代理、国家策略、保留期等全部来自 `config.json` 与环境变量，后台只读展示；系统设置页另提供可编辑的「全局集成配置」（高德 JS API Key/安全密钥与 S3 桶配置，存数据库、重启保留、敏感值仅掩码回显）。
- **敏感数据静态加密**：表单模板/版本/表单/提交记录/提交操作日志/企微通知配置与发送记录/全局配置等业务负载字段使用 AES-256-GCM 应用层加密落库；主密钥以 `config.json` 的 `masterKey` 为准（首次缺失时自动生成或由 `COB_SHORT_LINK_MASTER_KEY` 提供并写回；配置已有值时环境变量不同只告警忽略），支持旧库启动自动加密迁移、旧密钥轮换与 VACUUM 残旧清理，请妥善备份 `config.json`，详见 [`docs/data-encryption.md`](./docs/data-encryption.md)。
- **敏感 settings 接口传输加密**：仅 `GET/PUT /api/v1/settings/runtime` 与 `GET /api/v1/settings/amap` 强制应用层加密（临时 P-256 ECDH + HKDF-SHA256 派生请求/响应 AES-256-GCM 密钥），公钥经匿名 `GET /api/v1/crypto/params` 获取；请求/响应体仅出现密文信封，明文请求返回 `crypto_required`，旧 `keyId` 返回 `crypto_key_mismatch` 并由前端自动重取参数重试一次；浏览器需 WebCrypto（HTTPS 或 localhost），仍需 HTTPS 防中间人，XSS/DevTools 仍可获取页面内明文；详见 [`docs/data-encryption.md`](./docs/data-encryption.md) 第 9 节。
- **配置版本驱动的 SQL 迁移**：`config.json` 的 `schemaVersion` 记录已应用的数据库 SQL 迁移版本，启动时与内嵌迁移最大版本及 `schema_migrations` 对齐后按版本差执行，详见 [`docs/data-encryption.md`](./docs/data-encryption.md) 第 8 节。

详细设计见 [`docs/README.md`](./docs/README.md)、[`docs/tech-stack-and-modules.md`](./docs/tech-stack-and-modules.md)、[`docs/data-encryption.md`](./docs/data-encryption.md)、[`docs/roadmap.md`](./docs/roadmap.md)。

## 功能

- 用户名 + 密码登录，DB 会话（HttpOnly Cookie），改密/停用立即踢会话
- 细粒度权限：`link:read/write/delete/audit/restore`、`media:read/write/delete`、`visit:read/export/delete`、`domain:read/write`、`settings:read/write`、`form:template:read/write`、`form:read/write`、`form:submission:read/delete`（`settings:write` 仅内置 admin/super_admin 拥有）
- 内置四套角色：超级管理员、管理员、运营、只读；支持自定义角色
- 多短链域名：增删改、启停、设默认；同一短码可在不同域名下重复
- 链接与访问日志按创建人隔离：每个账号只查询自己创建的链接及其访问记录
- 链接类型：`redirect`（302 任意 http/https 地址）与 `image`（本地图片）
- 批量创建：可指定短码长度（4-32 位）与数量（单次最多 100 条），批量结果可一键复制
- 操作记录：记录链接新增/修改/删除，批量创建可导出 CSV，单条删除可尝试恢复
- 国家/地区白名单（ip2region 离线库，内网/未知国家策略可配）
- 访问日志：时间、IP、IP 来源、国家、UA、Referer、结果、返回码、域名
- 媒体库：拖拽/粘贴上传、SHA-256 全局去重、缩略图、引用保护、未引用清理；每账号只看自己的图片，上传按账号每小时限流（默认 5 张，可配置），预览 URL 带签名
- 失效语义：禁用/过期返回 `410` +「链接已消失 / 图片已消失」占位内容，`Cache-Control: no-store`
- 图片响应支持 `ETag` / `304` / Range
- 二维码（API 与链接列表弹窗，支持 PNG 下载）、访问日志 CSV 导出、操作记录 CSV 导出、只读设置页
- 表单：管理端提供表单模板列表（可直接从启用模板创建表单；查看弹框采用宽屏左右分栏，左侧展示模板元信息，右侧为「手机预览/规则 JSON/历史版本」选项卡，9:16 手机预览居中放大，可预览历史快照并恢复历史版本，窄屏优先手机预览上下堆叠）、手机外形壳拖动式移动端表单设计器（左侧 13 项组件可拖拽到手机壳指定位置或点击添加到末尾；手机壳内 Vant H5 风格实时渲染字段，选中高亮，支持拖拽排序与工具栏/快捷键复制、删除、上移、下移；右侧属性面板编辑标签、字段标识、占位符、必填、选项、长度/数字范围、预设校验、正则、开关文案与宽度；顶部显示“当前 vN”，保存按钮附近提供选填版本说明，大手机框完整预览、未保存离开提示、旧模板规则与设置兼容回显）、模板版本历史（创建写 v1，实质内容变化才递增版本并记录版本说明与保存人，无变化不建版本；PATCH/删除/恢复均校验 `baseVersion` 乐观锁，冲突返回 409 `template_version_conflict` 与最新版本信息，设计器弹出冲突对话框支持加载最新版本、另存为新模板或取消继续编辑，列表删除/恢复冲突时提示并刷新最新数据；恢复历史版本总是生成新版本并保留全部旧历史，不影响已创建表单；版本列表/详情需 `form:template:read`，恢复需 `form:template:write`）、完整表单管理（新建并可选密码/短链、编辑元数据与设置、启停、密码设置/清除、二维码与链接弹窗、删除确认）和按提交 schema 动态展示的提交记录页面（路由与权限见文档）；公开移动端填表页位于管理端域名根路径 `/form/{publicId}`（不带 `adminPath` 前缀，Vant 4 + `@form-create/vant` 渲染同一份规则，密码保护、提交/修改、结果汇总与本地 editToken 恢复；独立入口不加载 Element Plus/设计器/后台代码）；后端提供模板/表单/提交管理与公开访问 API（规则白名单校验、可选密码与签名 Cookie、公开提交限流、edit token 修改记录）、表单公开访问基础地址 `publicBaseURL`（留空按请求协议与 Host 推断，支持 `trustProxy` 转发头）、创建表单时可选生成跳转短链以及表单二维码 PNG；停用表单公开页返回 410 且保留短链，删除表单级联清理提交记录与关联短链；隐藏定位字段支持设计器配置与公开页采集/手动降级（见下一条）
- 表单主题：设计器顶部下拉与右侧面板可快速切换 6 套主题（默认蓝、樱花粉、暗黑、简约白、薄荷绿、暖橙），保存到 `settings.theme`（后端白名单校验 `^[a-z][a-z0-9_-]{0,31}$`，模板创建表单时复制 settings 快照，旧模板缺省回退默认蓝）；主题通过 `src/styles/formThemes.css` 的 `--form-*` 与 `--van-*` CSS 变量同时作用于设计器手机壳、完整预览与公开填表页（背景、卡片、输入框、标签、按钮、选项选中态、密码页、结果页/修改页、定位与手动输入、弹窗/toast），管理后台其他页面不套用表单主题；公开页与完整预览的字段卡片/间距共用 `src/styles/formFields.css`（`.cob-form-fields`，桌面 14px、窄屏 12px 垂直间距）；设计器手机壳、完整预览弹窗与模板查看弹框共用 `src/styles/phonePreview.css` 手机外框，统一固定 9:16 比例、屏内内容独立滚动并按容器/视口高度自适应缩放；模板查看弹框右侧手机预览可通过 `--template-phone-frame-height` 在宽屏下放大显示并保持 9:16
- 隐藏定位（P5）：设计器可开关配置隐藏定位字段（字段标题/说明、经纬度小数位 0-10 默认 6、定位失败时是否允许手动填写）；公开页仅在 HTTPS/localhost 安全上下文请求浏览器 WGS84 定位，定位失败/拒绝/超时/不支持不阻塞提交，按 `source=denied/timeout/unavailable/unsupported` 记录降级对象；允许时提供 Vant 数字输入手动填写经纬度（纬度 -90~90、经度 -180~180、按字段精度四舍五入），不填也可提交；修改记录支持保留原定位、重新采集或手动覆盖；结果页与后台列表/详情展示纬度、经度、±精度米或降级状态
- 企业微信通知与 XLSX 导出：按表单配置企业微信机器人通知（新增提交异步推送不阻塞响应，支持加签 Secret、手机号/身份证脱敏、隐藏定位、测试消息、失败自动退避重试与发送记录、手动重试；Webhook 仅允许 `https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...`，管理接口只返回掩码/是否已配置，错误与日志不泄露 URL/Secret；修改提交、停用/删除表单不触发；每条提交仅一条发送记录，重试复用并累加 attempts）；提交记录支持流式导出 XLSX（`form:submission:read`，全部记录不分页，按提交 schema 快照映射选项/开关/多选/定位，当前字段按表单顺序、历史字段追加并标注，公式注入防护，中文文件名 `filename*`），表单列表与提交记录页提供导出入口，表单管理操作与提交详情提供通知配置/状态/重试
- 提交记录手动录入、逻辑删除/恢复、状态筛选与操作日志（事项 47，012 迁移）：`form_submissions` 新增 `deleted_at`（默认 0）/`deleted_by`/`source`（`public`/`manual`）/`created_by`，新增 `form_submission_logs` 操作日志表（`action=create/update/delete/restore`、`actor_type=admin/public`、`actor_id`、加密的 `actor_name/summary/detail_json`、`created_at`，按 `submission_id, created_at, id` 索引，随表单/提交外键级联清理；旧提交默认未删除且不补写日志）。手动录入 `POST /api/v1/forms/{id}/submissions`（`form:write` + 必须是该表单创建者 `forms.created_by == 当前用户`，创建人为空时无人可操作；请求体 `{data, notify?}`；按表单当前字段规则与 schema 完整校验并保存当前版本快照，写入 `source=manual`/`created_by`，写 `create` 日志；`notify` 默认 false，仅在勾选且该表单企微通知启用时异步发送、false 不建发送记录；响应不泄露编辑凭证哈希/密码）。逻辑删除沿用 `DELETE /api/v1/forms/{id}/submissions/{sid}`（`form:submission:delete` 权限不变，仍不限制创建者；重复删除返回 409；写 `delete` 日志、不触发通知；删除后公开 GET/PATCH 即使持原 editToken 也返回 404，管理端详情仍可查）。恢复 `POST /api/v1/forms/{id}/submissions/{sid}/restore`（`form:write` + 必须是表单创建者；仅已删除记录可恢复，未删除返回 409；清空删除字段并写 `restore` 日志，恢复后公开接口按原 editToken/schema 行为恢复）。日志 `GET /api/v1/forms/{id}/submissions/{sid}/logs`（`form:submission:read`；按 `created_at,id` 正序返回，含动作/操作者类型与名称/时间/摘要与字段变更前后值，手机号/身份证脱敏；公开创建/修改操作者为「公开填写」，已删除记录也可查，旧数据返回空数组）。列表 `GET /api/v1/forms/{id}/submissions` 与导出 `GET /api/v1/forms/{id}/submissions/export.xlsx` 支持 `status=active|deleted|all`（默认 `active`，非法 400；关键字搜索在解密后的对应状态内过滤，分页/总数一致，导出按状态过滤）。管理端提交记录页新增仅创建者可见的「手动录入」弹窗（动态渲染全部 13 类字段、含隐藏定位手动经纬度可留空、默认不勾选「触发企微通知」）、状态筛选下拉/日期范围筛选、已删除红色标记与删除人/删除时间、创建者专属「恢复」按钮与「操作日志」时间线抽屉（拆分 `ManualSubmissionDialog.vue` / `SubmissionLogDrawer.vue`），导出按钮跟随当前状态筛选
- 全局集成配置与位置范围限制（011 迁移）：系统设置页新增「全局集成配置」卡片（`settings:write` 可编辑，其余只读掩码），单一全局配置存数据库 `app_settings` 并重启保留：高德 Web 端 JS API Key + 安全密钥 `securityJsCode`（高德 JS API 2.0 需要安全密钥，并在高德控制台配置域名白名单）与 S3 桶配置（endpoint、region、bucket、Access Key ID、Secret Access Key、路径前缀、公开访问域名；本期仅保存/校验/掩码回显，供后续表单文件上传使用，不启用文件上传字段）。API：`GET/PUT /api/v1/settings/runtime`（只读需 `settings:read`，写需 `settings:write`；敏感值只返回是否已配置/掩码，绝不返回明文；空 secret 不覆盖已保存明文，支持 `clear*` 显式清除；S3 填写任一字段时核心五项必须齐全、整组留空合法）、`GET /api/v1/settings/amap`（登录且 `form:write`/`form:template:write`/`settings:write` 可读高德明文供地图弹窗加载，不写日志）。表单位置门禁：`settings.geofence = {enabled, centerLat, centerLng, centerName/centerAddress, radiusMeters(10-100000), maxAccuracyMeters(10-2000)}`（中心坐标为 GCJ-02，后端白名单校验，模板快照透传，旧表单默认关闭）；管理端表单编辑弹框支持开关、中心点信息/经纬度、半径、最大精度与「地图选点」弹窗（按需加载高德 JS API 2.0、AutoComplete/PlaceSearch 搜索、点选/拖动标记、半径圆圈预览、浏览器当前位置 WGS84→GCJ-02 转换、未配置 Key 提示去系统设置并保留手动输入兜底）。公开页门禁顺序为密码 → 位置验证 → 字段规则：`GET /api/v1/public/forms/{publicId}` 在未通过位置验证时只返回 `locationRequired:true` 与非敏感中心名称/半径/最大精度/主题（不泄露 `rules/settings` 与中心精确坐标）；`POST /api/v1/public/forms/{publicId}/verify-location` 接收浏览器 WGS84 `latitude/longitude/accuracy`，按 IP+表单限流（12 次/分钟），服务端 WGS84→GCJ-02 后用 haversine 校验 `accuracy <= maxAccuracyMeters` 与 `distance <= radiusMeters`，失败返回明确 `code`（`location_accuracy_too_low`、`location_out_of_range`、`rate_limited`、`form_password_required` 等），成功签发 30 分钟有效 HMAC 定位凭证 Cookie `cob_form_location`（HttpOnly/SameSite=Lax/按协议 Secure，绑定 publicId + geofence 配置与 `geofence_revision` 指纹），配置变更或重存表单自动失效；提交与修改强制校验凭证（缺失/过期/变更返回 403 `location_verification_required`，隐藏定位字段手动填坐标不能绕过），并通过验证的坐标/精度/距离/时间记录在提交记录 `locationVerification` 供管理端提交详情审计（XLSX 列保持不变）。公开页仅用标准浏览器 Geolocation（不接微信 JS-SDK，需 HTTPS，localhost 开发例外），拒绝/超时/不支持/非安全上下文均有可重试提示且不展示字段；提交提示凭证失效时保留已填草稿并引导重新验证后恢复。安全边界：网页定位由客户端上报，无法从技术上防止伪造坐标或直接伪造请求，门禁用于正常填写者范围约束与审计记录
- 表单客户端限制：表单 settings 新增白名单字段 `settings.clientRestriction = {enabled: boolean, allowed: ["weixin","douyin"]}`（仅允许 `weixin`/`douyin`，自动去重；`enabled=true` 时 `allowed` 不能为空；关闭、缺省或旧表单/旧模板默认不限制；模板创建表单快照与表单创建/更新/详情回显均支持）；管理端「编辑表单」弹框新增「客户端限制」区域（开关 + 微信（weixin）/ 抖音（douyin）复选与说明，关闭或未勾选任何客户端按不限制保存，复用现有表单 PATCH 与 schema 版本逻辑）。公开表单所有接口（`GET /api/v1/public/forms/{publicId}`、`verify-password`、`verify-location`、`submissions` 创建、提交记录 `GET/PATCH`）在业务与密码/位置门禁之前统一校验该表单客户端限制：未启用放行，启用且请求 User-Agent 不匹配任一允许客户端时返回 403 JSON `{error, code:"client_restricted", allowedClients:[...], data:{allowedClients, allowedLabels, theme?}}`，不返回 `rules/settings/schema`、字段定义或提交数据；停用/删除/不存在仍分别按 410/404 语义处理。UA 识别大小写不敏感：微信匹配 `MicroMessenger`；抖音匹配 `aweme`、`ToutiaoMicroApp`、`BytedanceWebview`、`douyin`（真实抖音 UA 常含 `aweme_` 或 `BytedanceWebview`）；普通 Chrome/空 UA 不匹配。公开页 Vant 移动端在收到 `client_restricted` 时渲染与表单主题一致的专用受限提示页（按 allowed 显示「请在微信/抖音中打开」，保留安全区与 375px 适配，不显示字段/密码/定位入口且不发起提交），在微信/抖音内置浏览器中按原流程正常进入。**安全边界**：UA 由客户端上报、可被伪造，客户端限制仅作为正常用户的使用范围与体验门槛，不是强安全认证。
- 运行版本与自动更新：服务端构建时注入 `version`/`commit`/`buildTime` 并计算内嵌前端资产摘要，形成 `buildId`（版本、提交、构建时间或前端资产任一变化都会改变）；`/api/v1/ping` 与 `/api/v1/server/status` 返回规范化版本与 `buildId`，SPA 入口页注入版本/构建标识全局变量，侧边栏、登录页、系统状态卡、公开填表页动态展示版本（tag 构建显示 `v1.2.3`，main 分支构建显示短 SHA，本地默认 `dev`）；管理端定时/聚焦/可见性/路由切换检查新版本并展示「发现新版本，点击刷新」提示，无未保存编辑/弹窗/输入焦点时延迟自动刷新，设计器等未保存场景只提示并在刷新后加载新版本；Vite chunk 加载失败自动刷新一次并有冷却防循环；公开填表页不自动刷新打断填写
- Docker / docker compose / k8s / nginx 样例，空卷自举

## 技术栈

| 层 | 选型 |
| --- | --- |
| 后端 | Go 1.27（精确版本见 `go.mod`）、标准库 `net/http`、`log/slog` |
| 存储 | SQLite（`modernc.org/sqlite`，纯 Go 无 CGO）+ 手写 SQL + embed 迁移 |
| 认证 | bcrypt cost 12、随机会话 token（DB 存 SHA-256） |
| 地理 | `ip2region` 离线 IPv4 库 |
| 图片 | `golang.org/x/image`（PNG/JPEG/GIF/WebP + 缩略图） |
| 二维码 | `skip2/go-qrcode` |
| 前端 | Vue 3、TypeScript、Vite、Element Plus、Pinia、Vue Router 5；表单设计器使用自建移动端手机壳与属性面板（Vant H5 风格字段预览），页面按 `components/form-designer` 子组件与 `composables` 组合式逻辑拆分、纯函数集中在 `utils/formDesigner*`，完整预览与公开移动端填表页共用 `vant` + `@form-create/vant`（公开页独立懒加载），主题共用 `src/styles/formThemes.css` CSS 变量（依赖版本以 `web/package.json` 与 `web/package-lock.json` 为准） |
| 部署 | 多阶段 Dockerfile（Node 构建 → Go 编译 → Alpine 运行，具体版本见 `deploy/docker/Dockerfile`）、k3s/Docker |

## 快速开始

### 环境

- Go **1.27+**（见 `go.mod`）
- Node **22.18+ 或 24.11+**（见 `web/package.json` 的 `engines`，CI 使用 Node 24）
- 启动必填环境变量：初始超管用户名 `COB_SHORT_LINK_INIT_ADMIN_USERNAME`、初始超管密码 `COB_SHORT_LINK_INIT_ADMIN_PASSWORD` 与 `COB_SHORT_LINK_ADMIN_PATH`（非空，默认 `/admin`）；字段加密主密钥 `COB_SHORT_LINK_MASTER_KEY` 不再必须由环境变量提供：`config.json` 已有非空 `masterKey` 时始终以配置为准（环境变量不同只告警并忽略），仅当配置缺失/为空时才使用环境变量（并写回 `config.json`）或自动生成写入 `config.json`

### 本地运行

```bash
# 1. 构建前端（产物会被 //go:embed 打进二进制）
cd web
npm ci
npm run build
cd ..

# 2. 启动后端（首次启动会自动生成主密钥并写入 config.json；请妥善备份 config.json，丢失后已加密数据无法恢复）
export COB_SHORT_LINK_INIT_ADMIN_USERNAME='admin'
export COB_SHORT_LINK_INIT_ADMIN_PASSWORD='devpassword123'
export COB_SHORT_LINK_ADMIN_PATH='/admin'
# 可选：仅在 config.json 缺失/为空 masterKey 时由环境变量提供并写回；已有配置时不同值只告警忽略
# export COB_SHORT_LINK_MASTER_KEY="$(openssl rand -base64 32)"
go run ./cmd/server \
  --config ./dev/config.json \
  --data-dir ./dev/data \
  --admin-addr :8080 \
  --short-addr :8081
```

启动日志会提示已在 `config.json` 生成主密钥，请妥善备份（日志不会打印密钥）。打开 <http://localhost:8080/admin/>，使用 `admin / devpassword123` 登录。若已有旧 `dev/config.json` 中 `adminPath` 为空，需要改为 `/admin` 或通过 `--admin-path /admin` 指定。

也可以使用 Makefile（`make dev` 默认让主密钥自动生成并写入 `dev/config.json`，兼容旧 `dev/.master-key` 作为环境变量提供）：

```bash
make build          # 前端 + 单二进制 -> bin/cob-short-link
make test           # go test ./...
make check          # gofmt + go vet + go test + 前端类型检查/构建
COB_SHORT_LINK_INIT_ADMIN_USERNAME=admin COB_SHORT_LINK_INIT_ADMIN_PASSWORD=devpassword123 make dev
```

### Windows PowerShell 一键启动（推荐）

本机 Windows 可直接使用 `scripts/dev.ps1`（优先 PowerShell 7 `pwsh`；若执行策略限制脚本，可加 `-ExecutionPolicy Bypass`）：

```powershell
# app 模式（默认）：复用/自动构建 web/dist，前台启动 Go 服务
pwsh -ExecutionPolicy Bypass -File .\scripts\dev.ps1
# 不自动打开浏览器，强制重建前端资源，指定页面版本
pwsh -ExecutionPolicy Bypass -File .\scripts\dev.ps1 -Mode app -NoOpen -RebuildWeb -Version v1.2.3

# dev 模式：后台启动 Go 服务（:8080/:8081）+ 前台 Vite 开发服务器（:5173，代理 /api、/auth、/_media 到 :8080）
pwsh -ExecutionPolicy Bypass -File .\scripts\dev.ps1 -Mode dev
```

- 默认地址：app 模式 `http://localhost:8080/web/`（脚本 `-AdminPath` 默认 `/web`），dev 模式 `http://localhost:5173/`；默认初始账号 `admin / devpassword123`（仅首次空库创建超管时使用）。
- 首次运行自动由 Go 服务生成 `dev/config.json` 与 `dev/data`（SQLite、媒体、geo 等本地数据），主密钥默认自动生成并写入 `dev/config.json` 的 `masterKey`（若配置已有 `masterKey` 则始终以配置为准，环境变量不同仅告警忽略；仅在配置缺失/为空时使用环境变量 `COB_SHORT_LINK_MASTER_KEY` 并写回配置）；若 `dev/config.json` 缺失 `masterKey` 且旧 `dev/.master-key` 存在，脚本会导入旧密钥以兼容已有加密数据；`dev/` 已在 `.gitignore` 中忽略，请勿提交，清理本地数据可执行 `Remove-Item -Recurse -Force .\dev`。
- 常用参数：`-Mode app|dev`、`-RebuildWeb`（强制构建前端：缺少 `web/node_modules` 时先 `npm ci`，再 `npm run build`）、`-Version`（写入 `-ldflags "-X main.version=..."`，默认 `local`，页面动态显示）、`-AdminUser`/`-AdminPassword`、`-AdminAddr`（默认 `:8080`）、`-ShortAddr`（默认 `:8081`）、`-PublicBaseUrl`（默认 `http://127.0.0.1:8080`，用于公开表单链接/二维码）、`-AdminPath`（默认 `/web`，必须非空且以 `/` 开头；传 `/admin` 时管理端挂到该前缀）、`-NoOpen`（不自动打开浏览器）。
- app 模式默认复用已有 `web/dist`（不存在时自动构建）；dev 模式确保已有 `web/dist` 供 Go 启动并自动安装缺失的 `web/node_modules`；后台 Go 日志写入系统临时目录 `cob-short-link-dev-logs/go-server.err.log`，不污染仓库；退出时（含 Ctrl+C）会终止 Go 子进程树避免端口占用，Vite 代理目标会按 `-AdminAddr` 自动注入 `VITE_API_TARGET`。

### 前端联调

```bash
cd web
npm install
npm run dev
```

Vite 默认 `http://localhost:5173`，会把 `/api`、`/auth`、`/_media` 代理到 `http://localhost:8080`，并改写 Origin 通过 CSRF 同源校验。`scripts/dev.ps1 -Mode dev` 已自动完成 Go 后端 + Vite 的联动启动与退出清理。

## 配置

优先级：**命令行 flag > `COB_SHORT_LINK_*` 环境变量 > `config/config.json` > 内置默认值**。

启动与首次初始化流程：

1. `config.Load` 读取 `config.json` 与环境变量并校验：初始超管用户名/密码必填、`adminPath` 必须非空合法；字段加密主密钥不再要求环境变量；生效的主密钥/旧密钥（`config.json` 优先，缺失时取环境变量）格式非法时拒绝启动，配置已有主密钥时环境变量不同只告警忽略
2. 自动创建 `config/`、`data/`、数据目录下 `mediaDir`（默认 `data/pic`）、`data/geo`、`data/tmp`
3. `config/config.json` 缺失、0 字节或只有空白 → 从内置模板复制 `defaults/config.json`；配置缺少新增键 → 备份为 `config.json.bak-<ts>` 后补全（保留已有 `masterKey`/`masterKeyPrevious`/`schemaVersion`）
4. 主密钥来源规则：**`config.json` 已有非空 `masterKey` 时绝对以配置为准**，环境变量 `COB_SHORT_LINK_MASTER_KEY` 无论如何变化都不会覆盖或改写配置；若环境变量设置了且与配置值不一致，启动控制台打印 warning 说明已忽略环境变量并使用 `config.json` 的值（不打印密钥明文）。仅当 `config.json` 缺失/为空时：若设置了环境变量则校验后使用并原子写回 `config.json` 持久化；否则在打开数据库前自动生成 32 字节随机主密钥（标准 base64，等价 `openssl rand -base64 32`，不依赖 openssl）并原子写回实际 `config.json`（保留其它字段、尽量 0600），日志提示「已在 config.json 生成主密钥，请妥善备份」但不打印密钥；写回后后续同样以 `config.json` 为准。写回失败明确报错阻止启动。`masterKeyPrevious` 同样以配置为准，环境变量仅在配置缺失时补充，不一致打印 warning 并忽略。**请妥善备份 `config.json`（含 `masterKey`），丢失或替换主密钥将导致已有密文无法解密且不可恢复**
5. 坏 JSON → 拒绝启动，不覆盖；需要重建时设置 `COB_SHORT_LINK_RESET_CONFIG=1`（旧配置先备份为 `config.json.reset-<ts>`，重建时保留原 `masterKey`、`masterKeyPrevious` 与 `schemaVersion`）
6. 从内嵌的 `assets/ip2region_v4.xdb` 释放到 `data/geo/`；库损坏则降级到 `unknownCountryPolicy`
7. 打开 SQLite，按 `config.json` 的 `schemaVersion` 与数据库 `schema_migrations` 版本差执行内嵌 SQL 迁移（每个迁移独立事务并写回 `schemaVersion`，详见下文）；随后执行应用层字段加密迁移（旧明文/旧密钥密文重写为当前主密钥密文，有写入时 checkpoint 并 VACUUM 清理残留）；首次启动种入内置角色与初始超管
8. 监听端口前完成上述校验；任一必填缺项或非法值统一汇总报错并拒绝启动

### config.json 字段与 schemaVersion 迁移

- `schemaVersion`（整数，默认/模板为 `0`，含义是**已应用的数据库 SQL 迁移版本号**，最大为当前内嵌迁移最大编号如 `011` 即 `11`）由启动迁移流程自动维护，无需手工修改；系统设置页「数据库迁移版本」只读展示。`config.json` 可选字段：`masterKey`（当前主密钥，缺失自动生成写回）、`masterKeyPrevious`（旧主密钥，字符串逗号分隔或字符串数组）。
- 启动迁移流程：`latest` 由 `internal/store/migrations/*.sql` 文件名自动解析（不写死）；旧库已有 `schema_migrations` 记录而旧配置缺失 `schemaVersion`（0）时自动对齐到数据库已应用最大版本并写回，不重跑旧迁移（尤其含 `ALTER TABLE` 的 010/011）；配置版本低于数据库实际时同样对齐；配置版本高于数据库实际、高于 `latest` 或数据库版本高于 `latest` 时报错拒绝启动；版本相等且无待执行迁移时幂等不重复执行、不改写配置。
- 升级场景（如配置/数据库均为 9、程序 `latest=11`）只按序执行版本号大于 9 的 `010`、`011` 并写回 `11`；任一迁移失败时该迁移事务回滚且不记录版本，`config.json` 版本停留在已完成前序最大号，修复后重启继续。
- 以后新增迁移只需在 `internal/store/migrations/` 按序号追加 `NNN_说明.sql` 文件（版本号唯一递增、不修改历史迁移、避免事务外语句），`latest` 自动变化，启动按 `config.schemaVersion` 与 `latest` 差执行；不要手工改高 `schemaVersion` 跳过迁移。详细规则见 [`docs/data-encryption.md`](./docs/data-encryption.md) 第 8 节。

常用环境变量（完整映射见 `docs/tech-stack-and-modules.md` 第 7.8 节与 [`defaults/config.json`](./defaults/config.json)）：

| 变量 | 说明 |
| --- | --- |
| `COB_SHORT_LINK_MASTER_KEY` | **可选（仅配置缺失/为空时生效）**：字段加密主密钥，32 字节 base64 或 64 位 hex（`openssl rand -base64 32`）；`config.json` 已有非空 `masterKey` 时始终以配置为准，环境变量不同只打印 warning 并忽略、不改写配置；仅当配置缺失/为空时校验并使用并写回 `config.json`（此时非法格式拒绝启动）；都缺失则自动生成并写回 `config.json`。**丢失后已加密数据不可恢复，请离线备份 `config.json`/主密钥** |
| `COB_SHORT_LINK_MASTER_KEY_PREVIOUS` | 可选：旧主密钥（多个逗号分隔），`config.json` 已有 `masterKeyPrevious` 时以配置为准（env 不同打印 warning 并忽略），仅在配置缺失时补充（可随主密钥写回配置），用于启动时解密旧密文并轮换为当前密钥；轮换完成后可移除 |
| `COB_SHORT_LINK_INIT_ADMIN_USERNAME` | **必填**：初始超管用户名（3-32 位字母/数字/下划线/点/连字符），如 `admin` |
| `COB_SHORT_LINK_INIT_ADMIN_PASSWORD` | **必填**：初始超管密码（至少 10 位，不落盘、不打印）；管理员已存在时仍必须存在且合法，但不会重置已有密码 |
| `COB_SHORT_LINK_INIT_ADMIN_FORCE_CHANGE` | `1` 时首次登录强制改密 |
| `COB_SHORT_LINK_ADMIN_ADDR` / `COB_SHORT_LINK_SHORT_ADDR` | 两个监听地址 |
| `COB_SHORT_LINK_ADMIN_PATH` | 管理端一级路径前缀（必填、非空、以 `/` 开头、不能为保留路径），默认 `/admin`；显式空值/空白/非法路径拒绝启动 |
| `COB_SHORT_LINK_PUBLIC_BASE_URL` | 表单公开访问基础地址（如 `https://admin.example.com`，可带部署路径前缀并自动去掉尾斜杠）；仅支持 http/https 绝对地址，拒绝空白、用户信息、查询参数与片段；留空时按请求协议与 Host 推断（`trustProxy` 开启时采用 `X-Forwarded-Proto` / `X-Forwarded-Host`）。用于生成公开页地址、表单短链目标与二维码内容 |
| `COB_SHORT_LINK_DEFAULT_DOMAIN` / `COB_SHORT_LINK_DEFAULT_DOMAIN_BASE_URL` | 空域名表时创建默认短链域名 |
| `COB_SHORT_LINK_DATA_DIR` / `COB_SHORT_LINK_CONFIG` | 数据目录 / 配置文件路径 |
| `COB_SHORT_LINK_SESSION_TTL_HOURS` | 会话有效期（小时），默认 168 |
| `COB_SHORT_LINK_COOKIE_SECURE` | 显式强制会话 Cookie 带 Secure；不设置时按请求协议自动判断 |
| `COB_SHORT_LINK_LOGIN_MAX_ATTEMPTS` / `COB_SHORT_LINK_LOGIN_WINDOW_MINUTES` | 登录失败上限与时间窗口，默认 5 次 / 5 分钟 |
| `COB_SHORT_LINK_TRUST_PROXY` / `COB_SHORT_LINK_TRUSTED_PROXIES` / `COB_SHORT_LINK_CLIENT_IP_HEADERS` | 代理信任与客户端 IP 头配置 |
| `COB_SHORT_LINK_REDIRECT_STATUS` / `COB_SHORT_LINK_BLOCKED_STATUS` | 短链跳转码 / 国家拦截返回码，默认 302 / 404 |
| `COB_SHORT_LINK_DEFAULT_EXPIRE_DAYS` / `COB_SHORT_LINK_CODE_LENGTH` / `COB_SHORT_LINK_ALLOW_UNKNOWN_HOST` | 默认有效期（0 永久）/ 短码长度 / 未知 Host 回退 |
| `COB_SHORT_LINK_VISIT_RETENTION_DAYS` / `COB_SHORT_LINK_ALLOW_LAN` / `COB_SHORT_LINK_UNKNOWN_COUNTRY_POLICY` / `COB_SHORT_LINK_DEFAULT_COUNTRY_ALLOW` | 访问日志保留期与地理策略 |
| `COB_SHORT_LINK_MEDIA_DIR` / `COB_SHORT_LINK_MAX_UPLOAD_MB` / `COB_SHORT_LINK_THUMB_WIDTH` / `COB_SHORT_LINK_UPLOAD_LIMIT_PER_HOUR` | 媒体目录、单张大小上限（MB）、缩略图宽度、每小时上传上限（默认 5，0 不限） |
| `COB_SHORT_LINK_MEDIA_SIGNING_KEY` | 媒体预览 URL 签名密钥，至少 16 位；留空则每次启动随机生成，重启后旧预览 URL 失效 |
| `COB_SHORT_LINK_FORM_SIGNING_KEY` | 公开表单访问 Cookie 的 HMAC 密钥，至少 16 位；留空时复用 `COB_SHORT_LINK_MEDIA_SIGNING_KEY`，两者都未配置则每次启动随机生成（重启后旧表单访问 Cookie 失效，需要重新输入表单密码） |
| `COB_SHORT_LINK_FORM_ACCESS_TTL_MINUTES` | 公开表单密码验证通过后的访问 Cookie 有效期（分钟），默认 `120` |
| `COB_SHORT_LINK_FORM_VERIFY_MAX_ATTEMPTS` / `COB_SHORT_LINK_FORM_VERIFY_WINDOW_MINUTES` | 公开表单密码校验失败限流：默认 `10` 次 / `5` 分钟 |
| `COB_SHORT_LINK_FORM_SUBMIT_MAX_ATTEMPTS` / `COB_SHORT_LINK_FORM_SUBMIT_WINDOW_MINUTES` | 公开表单提交限流（按 IP+表单）：默认 `30` 次 / `1` 分钟 |
| `COB_SHORT_LINK_GEO_V4_PATH` / `COB_SHORT_LINK_GEO_V6_PATH` | IP 地址库相对数据目录的路径 |
| `COB_SHORT_LINK_LOG_LEVEL` / `COB_SHORT_LINK_LOG_FORMAT` | 日志级别（debug/info/warn/error）与格式（`text` / `json`） |
| `COB_SHORT_LINK_INSECURE_NO_AUTH` | 仅本地开发：跳过登录并伪造超管，生产禁用 |
| `COB_SHORT_LINK_RESET_CONFIG` | `1` 时启动前备份并重置配置文件模板（保留原 `masterKey`、`masterKeyPrevious` 与 `schemaVersion`） |

完整配置项见 [`defaults/config.json`](./defaults/config.json) 与文档第 7.8 节。

> 运行期配置**没有**写接口：`PUT /api/v1/settings` 不存在，任何角色都不能从后台修改端口、信任代理、国家策略等运行期配置。系统设置页的「全局集成配置」（高德 Key/安全密钥、S3 桶）通过 `PUT /api/v1/settings/runtime` 保存到数据库，需 `settings:write`（仅内置超级管理员/管理员），敏感值仅返回掩码/是否已配置，明文不写日志；高德 Key 与安全密钥请在配置后于高德控制台为该 Web 端 Key 设置域名白名单，高德 JS API 2.0 需要同时填写安全密钥 `securityJsCode`。上述三个 settings 接口（`GET/PUT /api/v1/settings/runtime`、`GET /api/v1/settings/amap`）强制应用层加密，前端通过 `GET /api/v1/crypto/params` 自动协商并透明加解密，wire 上只出现密文信封；明文直接调用返回 `crypto_required`，服务重启/旧密钥返回 `409 crypto_key_mismatch` 后前端自动重取参数重试一次。

## 部署

### Docker

```bash
docker build -f deploy/docker/Dockerfile -t cob-short-link:latest .

docker run -d --name cob-short-link \
  -p 8080:8080 -p 8081:8081 \
  -e COB_SHORT_LINK_INIT_ADMIN_USERNAME='admin' \
  -e COB_SHORT_LINK_INIT_ADMIN_PASSWORD='CHANGE_ME' \
  -e COB_SHORT_LINK_ADMIN_PATH='/admin' \
  -v "$PWD/config:/app/config" \
  -v "$PWD/data:/app/data" \
  cob-short-link:latest
```

首次启动会自动生成主密钥并写入挂载的 `config/config.json` 的 `masterKey`（`/app/config` 卷必须可写且持久化，建议权限 0600）；日志会提示请妥善备份，但不打印密钥。主密钥丢失或 `config.json` 被替换后，数据库中的表单/提交/通知/全局配置密文将无法解密，请离线备份 `config.json` 与 `data/`。也可额外加 `-e COB_SHORT_LINK_MASTER_KEY='<32 字节 base64 或 64 位 hex>'`，但它仅在 `config.json` 缺失/为空时生效并写回配置；配置已有 `masterKey` 时环境变量不同只会告警并忽略、不改写配置。`CHANGE_ME` 故意不满足密码策略，请替换为强密码。

镜像默认 `COB_SHORT_LINK_ADMIN_PATH=/admin`，管理端访问 `http://localhost:8080/admin/`；`adminPath` 不可为空，显式空值或保留路径会拒绝启动。

### 预构建镜像

推送带 `v` 前缀的标签（例如 `v1.2.3`）时，GitHub Actions 会自动构建 `linux/amd64` / `linux/arm64` 镜像并推送到 GitHub Packages，镜像 tag 自动去掉 `v` 前缀；容器内应用展示版本保留来源标签 `v1.2.3`（同时注入提交 SHA 与构建时间，供自动更新检测 `buildId` 使用）：

```bash
git tag v1.2.3
git push origin v1.2.3

docker pull ghcr.io/cobight/cob-short-link:1.2.3
```

发布工作流为 `.github/workflows/build-and-push-image.yml`；也可以在 Actions 页面手动触发 `Build and Push Image`，输入带 `v` 前缀的标签。若配置了 Kuboard 相关 Secrets/Variables，推送镜像后会调用 Kuboard CD 更新 Deployment 镜像标签；未配置 `KUBOARD_CD_URL` 时自动跳过。若包不可见，可在 GitHub 的 Package settings 中调整可见性。CI 的 main 分支单二进制构建使用短提交 SHA 作为展示版本（如 `f6e5722`），`docker compose` 本地构建使用 `VERSION=local`，未注入时默认 `dev`；也可自行用 `-ldflags "-X main.version=v1.2.3 -X main.commit=<sha> -X main.buildTime=<rfc3339>"` 构建。

### docker compose

```bash
cd deploy
# 仓库未提供 .env.example；请新建 deploy/.env（或导出环境变量），至少设置：
#   COB_SHORT_LINK_INIT_ADMIN_USERNAME=admin
#   COB_SHORT_LINK_INIT_ADMIN_PASSWORD=<强密码>
#   COB_SHORT_LINK_ADMIN_PATH=/admin
# 主密钥默认不设置：首次启动自动生成并写入挂载的 ./config/config.json（config 卷需可写持久化，请备份该文件）。
# 可选：COB_SHORT_LINK_MASTER_KEY=<openssl rand -base64 32>（仅 config.json 缺失 masterKey 时生效并写回；已有配置时不同值告警忽略）
# 轮换主密钥请修改 config.json 的 masterKey 与 masterKeyPrevious（配置已有 masterKey 时环境变量不会覆盖）
docker compose up -d --build
```

`deploy/docker-compose.yml` 会同时启动应用（映射 `8080`/`8081`）和 nginx（映射 `80`）；通过 nginx 的 `http://localhost/admin/` 访问管理端，管理端域名下的 `/form/{publicId}` 由 nginx 转发到管理端提供公开填表页，其余路径由 nginx 转发到短链服务。`.env` 与 `config/config.json`（含主密钥）都不应提交到 Git，请妥善备份 `config/config.json` 与 `data/`。

### k3s / Kubernetes

```bash
# 先在 deployment.yaml 中替换 Secret 的占位密码，或改用 External Secrets
kubectl apply -f deploy/k8s/deployment.yaml
```

要点：单副本 + `Recreate`、hostPath 目录 `/data/cob-short-link/config` 与 `/data/cob-short-link/data`、initContainer 修正目录属主为 `10001:10001`、`fsGroup: 10001`、Service 默认 `ClusterIP`、探针 `/healthz` / `/readyz`（含 startup/readiness/liveness）。示例 Deployment 的镜像版本见 `deploy/k8s/deployment.yaml`，未包含 Ingress/PVC；Secret 通过 `secretRef` 注入且**必须存在**（`optional: false`）：每次启动都要求初始超管用户名/密码存在且合法（已有管理员时不会重置密码），示例中的密码为公开占位值，部署前须通过 External Secrets / sealed-secrets 替换为强密码。字段加密主密钥默认不在 Secret 中提供：首次启动自动生成并写入 hostPath 持久化的 `/data/cob-short-link/config/config.json`（`masterKey`，`/data/cob-short-link/config` 需对 10001 可写持久化），请妥善备份该文件，丢失后已加密数据不可恢复；如确需集群 Secret 注入，可取消 `deployment.yaml` 中 `COB_SHORT_LINK_MASTER_KEY` 注释；环境变量仅在 `config.json` 缺失 `masterKey` 时生效并写回，配置已有值时不同会告警并忽略、不改写配置文件。管理端一级路径在 ConfigMap 的 `COB_SHORT_LINK_ADMIN_PATH` 中配置（必填，默认 `/admin`）。

hostPath 与节点绑定：单节点可直接使用；多节点集群需要配合 `nodeSelector`/`affinity` 固定 Pod，或改用 local PV。升级、迁移节点前请备份 `/data/cob-short-link`。

本地访问：

```bash
kubectl -n cob-short-link port-forward svc/cob-short-link 8080:8080 8081:8081
```

管理端地址：`http://localhost:8080/admin`；短链端口为 `8081`。

如果使用自己的 Ingress/Gateway 暴露 HTTPS，需要自行添加路由，并保留原始 `Host` 与 `X-Forwarded-Proto` 头：CSRF 同源校验、Secure Cookie 与表单公开链接会按它们自动判断，无需再配置固定域名；如对外公开地址与请求 Host 不一致（例如多层代理改写了 Host），请设置 `COB_SHORT_LINK_PUBLIC_BASE_URL` 为实际公开地址，避免生成的表单链接/短链目标错误。除管理端前缀外，还需把根路径 `/form/`（公开填表页）转发到管理端端口。首次初始化仍可通过 `COB_SHORT_LINK_DEFAULT_DOMAIN` / `_BASE_URL` 种入默认短链域名。Data、Config、日志路径已由镜像默认值提供，无需重复设置。创建第一个短链域名可以在后台完成，不必通过环境变量种入。若 GHCR 包是私有的，还需为 Pod 配置 `imagePullSecrets`。

### nginx 与管理端一级路径

[`deploy/nginx/cob-short-link.conf`](./deploy/nginx/cob-short-link.conf) 是 envsubst 模板，由 nginx 官方镜像在容器启动时渲染。核心规则：

- `${COB_SHORT_LINK_ADMIN_PATH}/…`（默认 `/admin`）转发到管理端 `:8080`，包括管理 SPA、API、`/_media` 预览；`/form/` 公开填表页（`/form/{publicId}`）与根路径 `/favicon.ico` 网站图标也转发到管理端 `:8080`；模板另含 `s1.example.com` 的短链域名示例 server 块
- 其余所有一级路径都转发到短链服务 `:8081`
- 管理端保留原始路径，Go 服务按 `COB_SHORT_LINK_ADMIN_PATH` 去掉前缀后处理，并把 SPA 的 base、API、媒体预览统一挂到该前缀下；公开页 `/form/*` 不带管理端前缀，页面资源与公开 API 仍由管理端前缀提供；根路径 `/favicon.ico` 由 `withAdminPath` 放行并直接返回内嵌图标
- 入口页声明 `<link rel="icon" type="image/x-icon" href="/favicon.ico">`，Vite 以 `base: './'` 构建后产物为 `./favicon.ico`，在管理端前缀下按 `<base>` 解析为 `${adminPath}/favicon.ico`；构建产物 `web/dist/favicon.ico` 随二进制内嵌，返回 `image/x-icon` 并缓存一天
- SPA 入口（含 `/admin/`、`/admin/index.html`、任意 history 回退页与 `/form/*`）统一返回 `Cache-Control: no-store`、`Pragma: no-cache`、`Expires: 0`，带内容哈希的 `assets/*` 返回 `Cache-Control: public, max-age=31536000, immutable`（缺失的旧 chunk 返回 404 + `no-store`）；nginx 管理端与 `/form/` 转发均显式 `proxy_cache off` 并透传后端缓存头，避免旧入口 HTML 或被删 chunk 被代理/浏览器长期缓存
- 管理端检测到新版本时展示「发现新版本，点击刷新」提示，一键刷新加载最新入口；无未保存编辑/弹窗/输入焦点时约 4 秒后自动刷新，表单设计器等场景只提示不强制刷新；发版后旧页面加载已删除 chunk 会按 15 秒冷却自动刷新一次防循环，公开填表页不参与自动刷新
- 代理会透传 `Host` / `X-Real-IP` / `X-Forwarded-For` / `X-Forwarded-Proto`

`docker compose` 会把同一个 `COB_SHORT_LINK_ADMIN_PATH` 同时注入应用与 nginx，因此只需在 `.env` 中设置一次：

```dotenv
COB_SHORT_LINK_ADMIN_PATH=/admin
```

直接运行 Go 容器时，也设置相同变量；`COB_SHORT_LINK_ADMIN_PATH` 必须非空（默认 `/admin`），显式空值或非法路径会拒绝启动。管理端路径变化后旧书签需要改为新地址，Session Cookie 的 `Path` 也会自动收窄到该前缀。

## 项目结构

```text
.
├── cmd/server/              # main、优雅关闭、访问日志/安全响应头中间件
├── internal/
│   ├── apicrypt/            # settings 接口应用层加密（ECDH P-256 + HKDF + AES-256-GCM）
│   ├── auth/                # 登录、会话、密码、RBAC、种子
│   ├── bootstrap/           # 空卷自举、配置模板、geo 释放
│   ├── config/              # flag/env/json/默认值与启动必填校验
│   ├── datacrypt/           # AES-256-GCM 字段加密、密钥解析/轮换、AAD 绑定
│   ├── domain/              # 域名 CRUD + Host 路由 + TTL 缓存
│   ├── geo/                 # ip2region、LAN 判定、白名单
│   ├── httpapi/             # 管理端路由、CSRF、权限中间件、SPA
│   ├── media/               # 上传、去重、缩略图、上传限流
│   ├── model/               # 领域模型与错误
│   ├── redirect/            # 短链端（无任何管理路由）
│   ├── shortlink/           # 短码、URL、CRUD、解析缓存、操作记录
│   ├── settings/            # 全局集成配置校验、保存与掩码视图
│   ├── store/               # SQLite + embed 迁移（001~011）
│   └── visit/               # IP 提取、批量记录、保留期
├── web/                     # Vue3 + TS + Vite 管理 SPA（dist 内嵌，dist 已入库）
├── defaults/                # config.json 配置模板与 embed 包
├── assets/                  # ip2region_v4.xdb、NOTICE 与 embed 包
├── deploy/                  # docker / docker-compose.yml / k8s / nginx
├── scripts/                 # 权限检查、冒烟脚本、PowerShell 本地启动脚本（dev.ps1）
└── .github/workflows/       # ci.yml（PR/push 校验）与 build-and-push-image.yml（标签发布）
```

## 测试与 CI

```bash
go test ./...                 # 单元 + HTTP 集成测试
go vet ./...
cd web && npm run build       # vue-tsc 类型检查 + 生产构建
bash scripts/check-permissions.sh
bash scripts/smoke.sh         # 对已启动实例做端到端冒烟
```

CI（`.github/workflows/ci.yml`）在 push（`main`/`master`）、PR 及手动触发上执行：

1. `gofmt -l` 检查
2. `go vet ./...`
3. `go test -race ./...`
4. `go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...` 漏洞扫描
5. `bash scripts/check-permissions.sh` 路由权限声明检查
6. 前端 `npm ci --no-audit --no-fund`、`npm audit --omit=dev --audit-level=high`、`npm run build`（vue-tsc + Vite）
7. 编译单二进制并上传 artifact
8. Docker 多阶段构建（不推送）

标签发布与可选 Kuboard CD 由 `.github/workflows/build-and-push-image.yml` 负责，不在 CI 工作流内。

## 安全基线

- bcrypt cost 12；登录按 IP + 用户名限流；错误提示不区分账号是否存在
- 会话 token 32 字节随机，DB 只存 SHA-256；HttpOnly + SameSite=Lax；HTTPS 请求自动加 Secure
- 非 GET 请求校验 `X-Requested-With: fetch` 与同源 Origin/Referer
- 每个管理路由显式权限声明；用户/角色接口硬校验超管
- 短链端口物理隔离，无 `/api`、`/auth`、`/_media`
- 上传仅 PNG/JPEG/GIF/WebP，禁 SVG，随机文件名；默认单张上限 10MB（`maxUploadMB` 可配 1-100）、像素 ≤ 5000 万且单边 ≤ 12000；默认每账号每小时最多 5 张（`uploadLimitPerHour` 可配，0 不限）
- 媒体预览 `/_media/{publicID}`（含 `/thumb`）必须携带 HMAC 签名与过期时间，默认 1 小时有效；未配置 `COB_SHORT_LINK_MEDIA_SIGNING_KEY` 时每次启动随机生成
- 失效链接 `410` + `no-store`；未知短码 `404`
- 公开表单：可选密码 bcrypt 校验 + HMAC 签名 HttpOnly/Lax Cookie（按协议 Secure）、按 IP+表单限流、未验证密码不返回字段规则、请求体大小限制、提交/修改响应 `no-store`；表单管理响应不泄露密码哈希，表单二维码/短链按权限校验
- 表单短链与二维码：勾选生成短链需 `form:write` + `link:write`，复用短链创建规则并写操作日志，失败自动回滚表单；删除表单级联删除关联短链与提交记录，停用表单保留短链但公开页返回 410；二维码 PNG 尺寸 128-1024（默认 512）需 `form:read`，优先编码有效短链，否则回退公开页地址
- 提交记录生命周期与日志：手动录入与恢复在路由 `form:write` 基础上强制校验当前登录用户是表单创建者（`forms.created_by` 为空则无人可操作），非创建者的管理员/超管/同角色用户均 403；删除沿用 `form:submission:delete`（不额外限制创建者）；列表/详情/日志/导出按 `form:submission:read`；旧数据无日志返回空数组；操作日志负载列（`actor_name`/`summary`/`detail_json`）静态加密，修改日志对手机号/身份证脱敏，手动录入默认不触发通知且通知仅在启用配置时异步入队
- 企业微信通知与导出：通知配置/测试/重试需 `form:write`，提交详情/导出需 `form:submission:read`；Webhook 保存与发送双重校验目标域名/路径/key，禁止重定向，HTTP 错误信息脱敏，配置只返回掩码或是否已配置；异步发送使用有界队列与超时/退避，服务关闭时排空队列，每条新提交只建一条发送记录且修改提交不触发；XLSX 导出使用 excelize StreamWriter 并防公式注入
- 模板版本历史与乐观锁：版本列表/详情按 `form:template:read` 校验（未登录 401），创建/更新/恢复按 `form:template:write` 校验（运营/只读恢复 403）；恢复总是追加新版本并保留全部旧快照，创建/恢复不影响已创建表单的独立字段快照；版本说明长度限制 200 字符并做输入校验；更新 PATCH 与恢复请求体必填 `baseVersion`、删除通过 `?baseVersion=` 必填（缺失/非正整数 400），事务内以 `WHERE id=? AND version=?` 原子校验，冲突返回 409 `template_version_conflict` 与 `current`（`templateId/currentVersion/updatedBy/updatedByName/updatedAt/changeNote`，无敏感字段），冲突不修改模板、不写入版本历史、不跳号；无变化且 `baseVersion` 正确仍返回 `changed=false` 不建版本
- 全局集成配置、位置门禁与传输加密：`GET /api/v1/settings/runtime` 需 `settings:read`，`PUT` 需 `settings:write`（内置仅 admin/super_admin）；响应只返回敏感值的掩码/是否已配置，空 secret 不覆盖已保存明文、清除需显式标记；高德明文仅 `GET /api/v1/settings/amap` 向拥有 `form:write`/`form:template:write`/`settings:write` 的登录用户返回且不写日志；S3 配置本期只存不用于上传。三个 settings 接口经 `a.encrypted(...)` 强制应用层加密（临时 P-256 ECDH + HKDF-SHA256 请求/响应方向 AES-256-GCM；GET 请求头 `X-Crypto-Key-Id`/`X-Crypto-Client-Pub`，PUT 加密信封含 `v/keyId/clientPub/requestId/ts/nonce/data`，AAD 绑定 `method/path/keyId/requestId/ts`，±300s 时间窗 + 内存防重放；响应信封 `{v:1,nonce,data}` + `X-Content-Encrypted: v1` + `no-store`）；明文请求返回 400 `crypto_required`，旧 `keyId` 返回明文 409 `crypto_key_mismatch`（含当前 keyId）由前端自动重取 `/api/v1/crypto/params` 重试一次；`/api/v1/crypto/params` 匿名 `a.public(...)` 只读且 `no-store`（权限脚本白名单）；服务端临时密钥仅内存、不落盘不写日志；仍需 HTTPS 防中间人，XSS/DevTools 可读取页面内明文。位置验证 Cookie `cob_form_location` 为 HMAC 签名 HttpOnly/SameSite=Lax/按协议 Secure、30 分钟有效，伪造成本与表单访问 Cookie 相同；配置变更/重存表单递增 `geofence_revision` 自动失效；verify-location 按 IP+表单限流，服务端用 WGS84→GCJ-02 + haversine 校验半径/精度且不返回中心精确坐标。网页定位无法防止客户端伪造坐标或直接伪造请求，仅作为正常填写者的范围约束与审计手段
- 响应安全头：`X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: no-referrer`、`Permissions-Policy: camera=(), microphone=(), geolocation=(self), payment=()`（仅允许同源页面使用定位，其余敏感能力保持禁用）
- 初始超管密码只从环境变量读取，不写入文件、不打印日志；初始超管用户名/密码与 `adminPath` 为启动必填项，缺失/非法统一汇总拒绝启动。字段加密主密钥以 `config.json` 为准（已有非空值绝不因环境变量改写；环境变量不同打印不含明文的 warning 并忽略），配置缺失/为空时采用环境变量或自动生成并原子写入 `config.json`（权限尽量 0600），日志提示备份但不打印密钥；生效主密钥非法时拒绝启动
- 敏感数据静态加密：AES-256-GCM（随机 12 字节 nonce，密文格式 `enc:v1:<keyId>:<base64(nonce|ciphertext|tag)>`，AAD 绑定 `表名:列名:记录ID`）；加密覆盖表单模板/模板版本/表单/提交记录/提交操作日志（`actor_name`/`summary`/`detail_json`）/企微通知配置与发送记录/全局 `app_settings` 配置值；主密钥以 `config.json` 的 `masterKey` 为准（已有非空值绝不因环境变量改写；环境变量不同打印不含明文的 warning 并忽略），仅配置缺失/为空时采用 `COB_SHORT_LINK_MASTER_KEY` 或自动生成 32 字节随机 base64 并写回配置；支持 `masterKeyPrevious`/`COB_SHORT_LINK_MASTER_KEY_PREVIOUS`（同样配置优先、缺失时补充）轮换；旧库启动自动加密迁移，无法解密的密文拒绝启动；迁移/轮换写入后执行 `secure_delete=ON`、`wal_checkpoint(TRUNCATE)` 与 `VACUUM` 清除旧明文页；搜索改为应用层解密过滤；详见 [`docs/data-encryption.md`](./docs/data-encryption.md)

## License

见 [LICENSE](./LICENSE)。
