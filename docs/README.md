# CobShortLink 文档

纯服务端短链系统：Go + Web，单模块，前后端同仓，部署在 k3s 或 Docker。

- **两个端口**：一个管理域名（后台），一个短链域名入口（可承载多个短链域名）。
- **多用户 + 角色权限**：无注册，超管创建用户、分配角色，菜单与接口都按权限裁剪。

| 文档 | 内容 | 读者 |
| --- | --- | --- |
| [tech-stack-and-modules.md](./tech-stack-and-modules.md) | 技术选型、双端口架构、权限模型、多域名路由、数据模型、接口、部署 | 全员 |
| [data-encryption.md](./data-encryption.md) | 敏感数据 AES-256-GCM 应用层加密、主密钥 config.json 优先/缺失自动生成或环境变量提供并写回/轮换与不一致告警、启动校验、旧数据迁移与 VACUUM 清理、schemaVersion 版本驱动 SQL 迁移、加密列与明文边界、敏感 settings 接口应用层传输加密（ECDH P-256 + HKDF-SHA256 + AES-256-GCM） | 全员 |
| [roadmap.md](./roadmap.md) | 里程碑、任务拆解清单（可直接派给子 bot）、验收标准 | 技术组长 / 子 bot |

## 一句话定位

一个容器里跑两个 HTTP 监听：`admin` 端口给管理后台（域名 A），`short` 端口按 `Host` 分发到多个短链域名（域名 B、C…）。链接可跳转（含图片外链）或直接返回本地已上传图片；每条链接可配置**仅放行指定国家/地区**，并记录每一次访问的来源 IP。

## 端口与域名

| 监听 | 默认端口 | 域名示例 | 提供内容 |
| --- | --- | --- | --- |
| `adminAddr` | `:8080` | `admin.s.example.com` | 管理 SPA、`/api/v1/*`、图片预览、探针 |
| `shortAddr` | `:8081` | `s1.example.com`、`s2.example.com`… | `/{code}`、探针；按 `Host` 选择域名 |

短链域名不写死，存在 `domains` 表里，可随时增删；`short` 端口靠 `Host` 头路由。两个端口各有独立 mux：短链端口没有任何管理路由。

## 角色与菜单

角色由超管创建，权限是细粒度 code 的集合；**用户/角色管理只对超管开放**，不能通过角色授予。

| 菜单 | 权限 | 超管 | 管理员 | 运营 | 只读 |
| --- | --- | :-: | :-: | :-: | :-: |
| 链接 | `link:read` / `link:write` / `link:delete` | ✅ | ✅ | 读+写、**不可删** | 只读 |
| 操作记录 | `link:audit` / `link:restore` | ✅ | ✅ | — | — |
| 媒体库 | `media:read` / `media:write` / `media:delete` | ✅ | ✅ | 读+写、**不可删** | 只读 |
| 访问日志 | `visit:read` / `visit:export` / `visit:delete` | ✅ | ✅ | 只读（无导出/清空） | 只读（无导出/清空） |
| 短链域名 | `domain:read` / `domain:write` | ✅ | ✅ | 只读 | 只读 |
| 表单 | `form:template:read` / `form:template:write` / `form:read` / `form:write` / `form:submission:read` / `form:submission:delete` | ✅ | ✅ | 模板只读、表单读写、可看提交、不可删提交/模板 | 模板与表单只读，不可看提交 |
| 系统设置 | `settings:read` / `settings:write`（运行期配置只读；`settings:write` 仅可改全局集成配置：高德 Key/安全密钥与 S3 桶配置） | ✅ 读写 | 读写 | — | — |
| 用户管理 | 仅超管 | ✅ | — | — | — |
| 角色管理 | 仅超管 | ✅ | — | — | — |

> 上表是四套**内置角色**的默认权限，超管可新建角色、勾选任意业务权限；用户/角色菜单永远只有超管可见。
>
> 链接列表、详情、统计、二维码、修改/删除及访问日志按 `links.created_by` 隔离：每个账号只看到/操作自己创建的链接及其访问记录，没有创建链接的账号（如只读角色）列表为空。链接操作记录是全局审计视图，仅持有 `link:audit`/`link:restore` 的角色（内置仅管理员/超管）可访问，恢复后的链接归当前操作者。媒体库按账号关联隔离，但相同图片全局按 SHA-256 去重存储；媒体预览 URL 需要 HMAC 签名与过期时间。
>
> 运行期配置（端口、域名策略、信任代理、保留期等）**没有写接口**，一律由部署时的 `config.json` 与环境变量决定，改完重启生效。系统设置页另提供单一「全局集成配置」：高德 Web 端 JS API Key / 安全密钥（供管理端表单地图选点按需动态加载，高德 JS API 2.0 需要安全密钥并需在高德控制台配置域名白名单）与 S3 桶配置（endpoint、region、bucket、Access Key ID、Secret Access Key、路径前缀、公开访问域名；本期只保存/校验/掩码回显，供后续表单文件上传使用，不做文件上传字段）。接口 `GET/PUT /api/v1/settings/runtime` 与 `GET /api/v1/settings/amap`，敏感值只返回是否已配置/掩码、不返回明文、不写日志；写需 `settings:write`（内置仅 admin/super_admin）。这三个 settings 接口强制应用层加密（P-256 ECDH + HKDF-SHA256 + AES-256-GCM），公钥通过匿名 `GET /api/v1/crypto/params` 获取，前端透明加解密；请求/响应体只出现密文信封，明文调用返回 `crypto_required`，密钥轮换/重启返回 `crypto_key_mismatch` 并由前端自动重取参数重试一次；详见 [data-encryption.md](./data-encryption.md) 第 9 节。

管理端表单页面路由与所需权限：

| 路由 | 页面 | 所需权限 |
| --- | --- | --- |
| `/forms/templates` | 表单模板列表（查看弹框为左右分栏：左侧模板元信息，右侧「手机预览/规则 JSON/历史版本」选项卡，含 9:16 固定比例大手机预览、历史快照预览/恢复，窄屏上下堆叠；删除确认、进入设计、从启用模板创建表单） | `form:template:read`；新建/设计/删除/恢复历史版本需 `form:template:write`；从模板创建表单需 `form:write` |
| `/forms/templates/new` | 新建表单模板 | `form:template:write` |
| `/forms/templates/:id/design` | 表单模板设计器（懒加载，显示当前版本并支持保存时填写版本说明） | `form:template:write` |
| `/forms` | 表单管理列表（新建/编辑/启停/密码/二维码与链接/删除） | `form:read`；写操作需 `form:write`；生成短链需额外 `link:write`（域名下拉需 `domain:read`）；提交记录入口需 `form:submission:read` |
| `/forms/:id/submissions` | 表单提交记录（按提交 schema 动态列/详情、定位坐标/精度与降级状态、企微通知状态与重试、导出 XLSX；手动录入弹窗/状态筛选/已删除标记/操作日志抽屉） | `form:submission:read`；删除记录需 `form:submission:delete`；手动录入与恢复需 `form:write` 且当前用户是该表单创建者（`forms.created_by` 为空则无人可操作）；通知配置/重试需 `form:write` |
| `/form/:publicId` | 公开移动端填表页（结果/修改为同页状态，刷新凭 localStorage editToken 恢复） | 无需登录、不加载管理端布局；路径不带 `adminPath` 前缀 |

没有 `form:template:write` 权限时，模板列表隐藏新建、设计、删除入口，直接访问设计器路由由前端守卫跳转到 `/403`；页面显隐只是体验，后端接口仍逐请求校验权限。公开填表页不需要登录或权限，页面资源与公开 API 仍走管理端前缀；nginx 需将 `/form/` 转发到管理端。

## 范围基线（v1）

**账号与权限**

- ✅ 用户名 + 密码登录，Session（HttpOnly Cookie），退出登录
- ✅ 无注册入口；首次启动种入内置角色，超管账号密码来自 `COB_SHORT_LINK_INIT_ADMIN_*` 环境变量
- ✅ 超管创建/停用用户、重置密码、分配角色
- ✅ 角色 CRUD、权限勾选、内置角色不可删
- ✅ 接口级 `requirePerm`、菜单与路由按权限渲染
- ✅ 被重置密码后强制改密
- ✅ 登录失败限流、会话过期清理

**链接与域名**

- ✅ 多短链域名：新增/停用/设默认/删除（有链接时禁止）
- ✅ 同一短码可在不同域名下重复
- ✅ 创建/编辑/启停/删除/搜索/分页，按域名筛选
- ✅ 批量创建：可指定短码长度（4-32 位）与数量（单次 1-100 条），批量结果可一键复制
- ✅ 操作记录：记录链接新增/修改/删除，批量创建可导出 CSV，单条删除可尝试恢复
- ✅ 链接列表、详情、统计、二维码与访问日志按创建人隔离
- ✅ 两种类型：`redirect`（含图片外链）、`image`（本地图片）
- ✅ 国家/地区白名单（如仅 `CN`）
- ✅ 禁用/过期返回 `410` +「链接已消失」页；图片链接返回「图片已消失」占位图，且不被浏览器缓存
- ✅ 二维码生成与 PNG 下载（链接列表弹窗）
- ✅ 运营可禁用链接但**不可删除**；删除只对管理员/超管开放

**表单（P1A + P1B 后端 + P2 管理端页面 + P3 公开移动端填表页 + P4 短链/二维码与管理端交互 + P5 隐藏定位 + 移动端设计器与表单主题 + 企微通知与 XLSX 导出）**

- ✅ 表单模板/表单/提交记录表与 008 迁移（fields_json 存 form-create 规则包装 JSON）；009 迁移新增表单企业微信通知配置表与唯一提交发送记录表（ON DELETE CASCADE）；010 迁移为模板增加当前 `version` 并新增 `form_template_versions` 版本快照表（唯一 `(template_id, version)`、删除模板级联清理、旧模板自动回填 v1 快照）；011 迁移新增全局集成配置单行表 `app_settings`、表单 `geofence_revision` 与提交 `location_verification_json` 审计字段，并为内置 admin 角色补齐 `settings:write`；012 迁移为 `form_submissions` 增加逻辑删除/来源/创建人字段（`deleted_at/deleted_by/source/created_by`）并新增 `form_submission_logs` 操作日志表（加密操作人/摘要/明细，随表单/提交外键级联清理，旧提交默认未删除且不补写日志）
- ✅ 全局集成配置（011）：系统设置页可编辑卡片（按 `settings:write`，其余只读掩码）；`GET/PUT /api/v1/settings/runtime` 全局掩码视图/保存（高德 JS API Key + 安全密钥 securityJsCode；S3 endpoint/region/bucket/Access Key ID/Secret Access Key/pathPrefix/publicBaseUrl，可选；空 secret 不覆盖、显式清除标记，S3 任一字段非空时核心五项齐全，整组留空合法）；`GET /api/v1/settings/amap` 仅登录且 `form:write`/`form:template:write`/`settings:write` 返回高德明文且不写日志
- ✅ 敏感 settings 接口应用层加密（事项 40）：仅 `GET/PUT /api/v1/settings/runtime` 与 `GET /api/v1/settings/amap` 启用；服务端进程启动生成临时 P-256 密钥对，匿名 `GET /api/v1/crypto/params` 返回公钥/密钥标识；客户端临时 ECDH + HKDF-SHA256 按方向派生请求/响应 AES-256-GCM 密钥；GET 走请求头、PUT 走加密信封（AAD 绑定 method/path/keyId/requestId/ts，±300s 时间窗 + requestId 防重放）；拒绝明文 `crypto_required`，旧密钥 `409 crypto_key_mismatch` 明文小 JSON 触发前端自动重取参数重试一次；响应统一加密信封 `X-Content-Encrypted: v1` + `no-store`，首页/设置页地图弹窗 UI 正常展示与保存，wire 请求/响应无明文敏感字段；前端 WebCrypto 透明层（`web/src/utils/apiCrypto.ts` + `api/index.ts`）支持密钥缓存/自动重试/解密失败提示；权限脚本新增 `/api/v1/crypto/params` 显式 `a.public(...)` 白名单；安全边界：仍需 HTTPS 防中间人，XSS/浏览器 DevTools 可获取页面内明文
- ✅ 位置范围限制（geofence）：表单设置 `settings.geofence = {enabled, centerLat, centerLng, centerName/centerAddress, radiusMeters(10-100000), maxAccuracyMeters(10-2000, 默认100)}`，中心坐标 GCJ-02，后端白名单校验、模板快照透传、旧表单默认关闭；管理端表单编辑弹框含开关、中心点/半径/精度与「地图选点」弹窗（仅打开时动态加载高德 JS API 2.0，正确设置 `window._AMapSecurityConfig`，支持 AutoComplete/PlaceSearch 搜索、地图点选/拖动标记、圆形范围预览、当前位置 WGS84→GCJ-02、未配置 Key 提示去系统设置并保留手动经纬度兜底）
- ✅ 公开位置门禁：门禁顺序 密码 → 位置验证 → 字段规则；`GET /public/forms/{publicId}` 未验证位置时返回 `locationRequired:true` 与非敏感中心名称/半径/最大精度/主题（不返回 `rules/settings` 与中心精确坐标）；`POST /public/forms/{publicId}/verify-location` 按 IP+表单限流（12 次/分钟），服务端 WGS84→GCJ-02 后 haversine 校验精度（`accuracy <= maxAccuracyMeters`）与距离（`distance <= radiusMeters`），失败返回明确 `code`（`location_accuracy_too_low` 422、`location_out_of_range` 422、`rate_limited` 429、`form_password_required` 403 等）且不泄露中心精确坐标；成功签发 30 分钟有效 HMAC 定位凭证 Cookie `cob_form_location`（HttpOnly/SameSite=Lax/按协议 Secure，绑定 publicId + geofence 配置/`geofence_revision` 指纹），配置变更或重存表单自动失效；提交与修改强制校验凭证（缺失/过期/变更 403 `location_verification_required`），隐藏定位字段手动填坐标不能绕过，提交记录保存 `locationVerification`（GCJ-02 坐标/精度/距离/时间）并在管理端提交详情展示；公开页仅标准浏览器 Geolocation（HTTPS 必需，localhost 例外），拒绝/超时/不支持/非安全上下文给出明确可重试提示且不展示表单；填写中凭证失效时保留草稿并引导重新验证后恢复。安全边界：网页定位无法防伪造，仅作范围约束与审计
- ✅ 表单客户端限制（事项 41）：`settings.clientRestriction = {enabled, allowed:["weixin"|"douyin"]}` 白名单校验、去重、启用时 allowed 非空、关闭/旧表单默认不限制，模板与表单 CRUD/详情回显和模板快照透传；管理端编辑表单弹框新增客户端限制开关与微信/抖音复选；公开所有接口在密码/位置门禁之前按 User-Agent 强制校验（微信 `MicroMessenger`；抖音 `aweme`/`ToutiaoMicroApp`/`BytedanceWebview`/`douyin`，大小写不敏感），不匹配返回 403 `client_restricted` 且不泄露字段规则/设置/提交数据，停用/删除/不存在保持 410/404；公开页渲染同主题 Vant 受限提示页「请在微信或抖音中打开」。安全边界：UA 可伪造，仅作用使用范围限制/体验门槛，不是强安全认证
- ✅ 坐标与距离：`internal/geo/coord.go` 与 `web/src/utils/geo.ts` 实现标准 WGS84↔GCJ-02 转换与 haversine（境外不偏移）；单测覆盖已知点、边界、反算与距离
- ✅ 整数版本迁移表与启动时按版本差顺序执行；旧库迁移表升级/无版本表基线化/失败回滚
- ✅ 表单权限注册与内置角色补齐；form-create 规则白名单校验、提交数据与隐藏定位校验（`precision` 0-10 默认 6、`allowManual` 布尔默认 true；定位字段非必填）；`settings.theme` 只接受 `^[a-z][a-z0-9_-]{0,31}$`，模板创建表单时完整复制 settings 快照
- ✅ 表单模板/表单/提交 store CRUD、分页、模板快照、密码设置/清除、编辑凭证与领域服务
- ✅ 管理端表单/模板/提交 API 与密码接口；公开表单读取、密码校验 Cookie、提交与 edit token 查询/修改 API
- ✅ 公开接口显式 `a.public(...)` 包装、CSRF/同源校验、IP+表单限流、请求体限制与 no-store
- ✅ 模板版本历史：创建写 v1 快照，PATCH 仅实质内容变化时递增版本并记录版本说明（`changeNote`，≤200 字符）与操作人，无变化不建版本（`changed=false`）；版本列表/详情只读接口按 `form:template:read`，恢复接口按 `form:template:write` 且总是追加新版本（默认说明“恢复自 vN”，可传自定义 `note`），旧历史全部保留且不影响已创建表单；模板查看弹框提供「历史版本」时间线、历史快照手机预览/规则 JSON 预览与顶部“正在预览历史版本”提示及回到当前版本，设计器显示“当前 vN”并在保存按钮附近提供选填「版本说明」输入
- ✅ 模板编辑并发冲突防护（乐观锁 + 409 冲突弹窗）：模板创建 `POST` 无需 `baseVersion`；更新 `PATCH /form-templates/{id}`、恢复 `POST /form-templates/{id}/versions/{version}/restore` 请求体必填 `baseVersion`，删除 `DELETE /form-templates/{id}?baseVersion=N` 必填查询参数，缺失或非正整数返回 400；校验在 SQLite 事务内原子完成（条件更新/删除 `WHERE id=? AND version=?` 并检查影响行数），两个并发写同一 `baseVersion` 仅一个成功、版本号不跳号且不产生重复快照，冲突不修改模板也不写入版本历史；冲突返回 409 `{error,code:"template_version_conflict",current:{templateId,currentVersion,updatedBy,updatedByName,updatedAt,changeNote}}`；设计器保存带 `baseVersion`，409 保留本地草稿并弹出冲突对话框，支持二次确认后「加载最新版本」重置编辑器、「将我的修改另存为新模板」（名称可编辑默认原名-副本，创建新模板并跳转设计页，原模板保持最新版）与「取消」继续编辑；模板列表删除与历史版本恢复带当前 `baseVersion`，冲突时提示最新操作人/时间/版本并刷新列表、详情与历史后重试
- ✅ 管理端「表单」菜单与路由：模板列表、懒加载移动端表单设计器（375px 手机外形壳、左侧组件拖拽/点击添加、手机壳内选中高亮与拖拽排序、工具栏与快捷键复制/删除/上移/下移、右侧属性面板、隐藏定位配置、大手机框完整预览、未保存离开提示、旧模板规则与设置兼容、当前版本显示与版本说明输入）、表单管理列表、提交记录页
- ✅ 表单主题：6 套（默认蓝、樱花粉、暗黑、简约白、薄荷绿、暖橙）保存到 `settings.theme`；设计器手机壳/预览与公开页（背景、卡片、输入框、标签、按钮、选项选中态、密码页、结果页/修改页、定位与手动输入、弹窗/toast）统一应用，管理后台其他页面不受影响；公开页密码未解锁时仅返回非敏感 `theme`，旧模板缺省回退默认蓝
- ✅ 公开移动端填表页 `/form/{publicId}`：独立懒加载入口（Vant 4 + `@form-create/vant`，不加载 Element Plus/设计器/后台代码）、密码保护、前后端字段校验、提交结果汇总、修改与 localStorage editToken 刷新恢复、404/410/403/429 提示、settings 文案与表单主题
- ✅ 隐藏定位采集（P5）：设计器可配置字段标题/说明/经纬度小数位/失败时是否允许手动填写（默认关闭）；公开页在 HTTPS/localhost 安全上下文按用户交互或提交触发 `navigator.geolocation.getCurrentPosition`（9 秒超时、60 秒 maximumAge、WGS84）；拒绝/超时/不可用/不支持/非安全上下文不阻塞提交，只记录 `denied/timeout/unavailable/unsupported` 降级对象（不编造坐标）；微信或定位失败时可按配置展示 Vant 数字输入手动填写经纬度（-90~90 / -180~180，按精度四舍五入，不填也可提交）；修改记录保留原定位、可重新采集或手动覆盖；结果汇总/后台列表详情显示经纬度与 ±精度米或降级状态
- ✅ 配置 `publicBaseURL` / `COB_SHORT_LINK_PUBLIC_BASE_URL`：生成表单公开链接、短链目标与二维码内容；留空按请求 scheme+Host 推断并遵循 `trustProxy`
- ✅ 创建表单支持 `createShortLink` + `domainId`：复用短链服务创建跳转短链、写操作日志并回写 `link_id/domain_id`，失败回滚表单；删除表单级联删除关联短链与提交记录；停用表单保留短链但公开页返回 410
- ✅ 表单管理端完整交互：从启用模板创建表单（展示字段数/描述、可选密码/短链与域名）、编辑元数据/设置、启停、删除确认、密码设置/清除（只显状态不回显）、二维码与链接弹窗（复制、下载 1024 PNG，无短链时回退公开页地址）
- ✅ 表单二维码接口 `GET /api/v1/forms/{id}/qrcode?size=`（`form:read`，PNG 128-1024 默认 512，与链接二维码共享 helper）；表单列表/详情返回 `publicUrl`、`passwordEnabled`、`linkId`、`shortUrl`、`domain` 等展示字段且不泄露密码哈希
- ✅ 提交记录页按提交 schema 动态表头与详情、展示 revision/更新时间、定位字段坐标/精度/降级状态/未采集占位，按 `form:submission:delete` 控制删除
- ✅ 提交记录手动录入、逻辑删除/恢复、状态筛选与操作日志（事项 47，012 迁移）：`POST /api/v1/forms/{id}/submissions` 手动录入（`form:write` + 表单创建者强制校验，`{data, notify?}`，按当前 schema 校验并写当前版本快照，`source=manual`/`created_by`，`notify` 默认 false 且仅勾选并启用通知时异步入队，写 create 日志）；`DELETE /api/v1/forms/{id}/submissions/{sid}` 改为逻辑删除（权限仍为 `form:submission:delete`，重复删除 409，写 delete 日志、不触发通知，公开 GET/PATCH 返回 404，管理端详情仍可查）；`POST /api/v1/forms/{id}/submissions/{sid}/restore` 仅表单创建者可恢复（未删除返回 409，写 restore 日志，恢复后公开接口按原 editToken/schema 恢复可用）；`GET /api/v1/forms/{id}/submissions/{sid}/logs`（`form:submission:read`，`created_at,id` 正序，含动作/操作者类型与名称/时间/摘要与脱敏前后值，已删除可查、旧数据空数组）；列表与导出支持 `status=active|deleted|all`（默认 active，非法 400，关键字在解密后的当前状态内过滤，分页/总数一致）；前端拆分 `ManualSubmissionDialog.vue`（动态 13 类字段、隐藏定位手动经纬度可留空、默认不勾选企微通知）与 `SubmissionLogDrawer.vue`（时间线/字段变更），仅创建者显示手动录入与恢复按钮，列表已删除行显示红色标签/删除人/删除时间并适配筛选、分页、搜索与导出
- ✅ 企业微信机器人通知（009 迁移）：表单级配置启用/Webhook URL/加签 Secret/敏感字段脱敏/隐藏定位，管理接口只返回掩码或是否已配置，空值保持原值并支持显式清除；公开新增提交成功后异步入有界队列发送（Markdown 摘要、官方加签算法、选项/多选/开关/定位映射、手机号与身份证脱敏、定位隐藏、超 4096 字节安全截断），失败自动最多 3 次带退避重试并写发送记录；支持测试消息、提交详情展示发送状态/次数/失败原因与手动重试（复用同一记录 attempts+1），修改提交、停用/删除表单不触发；Webhook 保存/发送双重校验仅允许企微机器人域名与路径、禁止重定向，错误信息脱敏
- ✅ 提交记录 XLSX 导出：`GET /api/v1/forms/{id}/submissions/export.xlsx`（`form:submission:read`，viewer 拒绝、运营/管理员可用），支持 `status=active|deleted|all`（默认仅正常记录，非法 400），使用 excelize StreamWriter 导出所选状态全部提交不分页；固定表头（提交时间/最后更新时间/修改次数）+ 当前字段顺序列，历史快照已删除字段追加到末尾并标注（历史）；按各自 schema 快照映射选项文字/开关/多选/定位，时间使用 Asia/Shanghai，文本防公式注入；空记录仅表头；中文文件名通过 `filename*` UTF-8 输出；表单列表操作与提交记录页工具栏提供导出入口

**图片与日志**

- ✅ 上传（选择/拖拽/粘贴）、校验、去重、缩略图、落盘到指定目录
- ✅ 仅 PNG/JPEG/GIF/WebP，禁 SVG；像素 ≤ 5000 万、单边 ≤ 12000；默认单张上限 10MB、每账号每小时最多 5 张（均可配置）
- ✅ 历史图片复用、未引用清理；每账号只看自己的图片，删除为解除账号关联（逻辑删除）
- ✅ 媒体预览 URL 带 HMAC 签名与过期时间（默认 1 小时有效）
- ✅ 访问记录：时间、IP、IP 来源、国家、UA、Referer、结果、返回码、所属域名
- ✅ 单链统计、国家分布、全局日志筛选、CSV 导出、清空、保留期清理

**部署**

- ✅ Docker / k3s，单副本；k3s 样例使用 hostPath 与 initContainer，不含 Ingress/PVC，需自行按域名暴露
- ✅ 挂载 `config/` 与 `data/`，空卷自动初始化
- ✅ `config/` 目录缺失自动创建；`config.json` 缺失/为空时从 `defaults/config.json` 复制模板；缺键自动备份补全，坏 JSON 拒绝启动
- ✅ 超管初始账号密码**只从环境变量注入**，不落配置文件；初始超管用户名/密码与非空 `COB_SHORT_LINK_ADMIN_PATH`（默认 `/admin`）为启动必填项，缺失/非法时汇总错误并拒绝启动；已有管理员时不会重置密码。字段加密主密钥不再强制环境变量：`config.json` 已有非空 `masterKey` 时始终以配置为准，环境变量不同只打印 warning 并忽略、绝不改写配置；仅当配置缺失/为空时采用 `COB_SHORT_LINK_MASTER_KEY`（校验并写回配置）或自动生成 32 字节随机密钥并原子写入 `config.json`（保留其它字段/0600/日志提示备份但不打印密钥）；`masterKeyPrevious` 同样配置优先、缺失时环境变量补充（不一致告警忽略）；重置配置时保留主密钥与 schemaVersion
- ✅ 敏感数据静态加密（事项 35）：AES-256-GCM 应用层加密表单模板/版本/表单/提交/提交操作日志（`actor_name`/`summary`/`detail_json`）/企微通知配置与发送记录/全局 `app_settings` 配置值；旧库启动自动加密迁移并 VACUUM/checkpoint 清理残留，支持 `masterKeyPrevious`/`COB_SHORT_LINK_MASTER_KEY_PREVIOUS` 密钥轮换，无法解密密文安全失败拒绝启动；详见 [data-encryption.md](./data-encryption.md)
- ✅ `config.json` 增加 `schemaVersion`（已应用 SQL 迁移版本）；启动由内嵌迁移最大编号与数据库 `schema_migrations` 驱动：旧库对齐不重跑、全新库按序执行、按版本差升级、失败回滚且版本不前进、版本不一致拒绝启动；新增迁移只需追加 `internal/store/migrations/NNN_*.sql`
- ✅ 启动引导（entrypoint 语义）内聚在 Go 里，可测、幂等；SQLite 迁移随启动自动执行
- ✅ 管理面 Session 鉴权 + CSRF 防护；安全响应头（nosniff、X-Frame-Options、Referrer-Policy、Permissions-Policy：`geolocation=(self)` 仅允许同源公开填表页定位，`camera/microphone/payment` 仍禁用）
- ✅ 版本标识与展示：tag 构建注入真实版本（如 `v1.2.3`，自动补全/保留 `v` 前缀）、main 分支短 SHA、本地 `dev`；结合提交、构建时间与内嵌前端资产摘要生成 `buildId`，`/api/v1/ping` 与 `/api/v1/server/status` 暴露版本与构建标识，SPA 入口注入全局变量；侧边栏、登录页、系统状态卡、公开页版本徽标统一动态显示，去除硬编码 `v1`
- ✅ 自动更新与缓存：SPA 入口（含直接访问 `index.html`）`no-store` + `Pragma: no-cache` + `Expires: 0`，哈希资源一年 `immutable`，缺失旧 chunk 404 `no-store`，nginx 管理端与 `/form/` 显式 `proxy_cache off`；管理端启动后每 60 秒、窗口聚焦、页面可见与路由切换检查新版本，展示「发现新版本，点击刷新」，无编辑/弹窗/输入焦点时自动刷新，设计器等未保存场景只提示不强制刷新；`vite:preloadError` 与路由 chunk 加载失败自动刷新一次并有冷却，公开填表页不自动刷新
- ✅ Windows 本地开发脚本 `scripts/dev.ps1`：app 模式复用/自动构建 `web/dist` 并前台运行 Go 服务，dev 模式后台 Go + 前台 Vite（`/api`、`/auth`、`/_media` 代理），支持 `-RebuildWeb`、`-Version`、账号/端口/公开地址参数与 `-NoOpen`，默认 `-AdminPath /web` 并自动设置初始超管与 `adminPath` 必填变量；主密钥默认由应用自动生成写入 `dev/config.json`（配置已有 `masterKey` 时优先，环境变量不同仅告警忽略；缺失时兼容导入旧 `dev/.master-key` 或采用环境变量并写回）；自动生成并忽略 `dev/` 本地数据，退出时清理 Go 进程树
- ✅ CI 覆盖 gofmt、go vet、go test -race、govulncheck、权限路由检查、前端审计/类型检查/构建、二进制与 Docker 构建

**不做**

- ❌ 桌面端 / 本地单机形态
- ❌ 后台修改系统配置（配置即代码，改文件/环境变量后重启）
- ❌ 多副本（SQLite 单写者）
- ❌ 开放注册、第三方登录、邮件找回密码
- ❌ 远程图片抓取、图片编辑/水印
- ❌ Redis / MySQL 集群部署

> 定位是"最小可用 + 单机服务端"。扩展点留在 `internal/` 的接口层。
