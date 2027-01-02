# 里程碑与任务清单（状态看板）

> 任务粒度按"一个子 bot 能独立完成、能自测、不跨人冲突"切分。每个任务都带产物和验收条件，禁止"顺手重构"。
> 状态说明：✅ 已实现并有代码/文档对应；◐ 部分实现；⬜ 尚未实现或仅为后续计划。本文档以当前 `main` 代码为准，历史设计细节以 `docs/tech-stack-and-modules.md` 为准。

## 里程碑总览

| 阶段 | 目标 | 出口条件 | 状态 |
| --- | --- | --- | --- |
| M0 骨架 | 两个端口能起来，前端能联调 | 页面能打开，`/api/v1/ping` 通 | ✅ 已完成 |
| M1 账号与权限 | 登录、超管建号、角色菜单 | 四套内置角色行为正确，越权被 403 | ✅ 已完成 |
| M2 核心业务 | 多域名 + 链接 + 图片 + 日志 | 两个域名各出一条短链，图片能上传出图 | ✅ 已完成（另含操作记录/二维码/签名预览） |
| M3 可部署 | Docker / k3s 一键起 | 空卷自举，探针通过；k8s 样例为 hostPath 无 Ingress | ✅ 已完成（Ingress 由部署方自行配置） |
| M4 打磨 | 日常好用 | 二维码、权限审计、质量门禁已完成；部分迁移/兼容项未实现 | ◐ 部分完成 |
| M5 可选 | 形态扩展 | MySQL / 签名防盗链 / 图片加工 / SSO | ⬜ 未排期 |

**顺序理由**：权限先行。M1 把会话与 `requirePerm` 打穿后，M2 每个业务接口天然带权限声明，避免全部写完再回头补、补漏一个就是越权。

依赖：`M0 → M1 → M2（T2.1/T2.2 并行 → T2.3/T2.4/T2.5/T2.6/T2.7 → T2.8/T2.9 → T2.10 → 前端 T2.11~T2.16 可并行）→ M3 → M4`。原估算 M1 约 4.5 人日，M2 约 11 人日。

---

## M0 骨架（1.5 人日）

| ID | 任务 | 产物 | 验收 |
| --- | --- | --- | --- |
| T0.1 | `go mod init`；`cmd/server`、`internal/*`、`web/` 骨架；`internal/config` 支持 flag + `COB_SHORT_LINK_*` env + JSON + 默认值；`log/slog`（text/json）；启动 `MkdirAll` 基础目录 | `go.mod`、`cmd/server/main.go`、`internal/config` | `go run ./cmd/server` 起两个端口，`/healthz` 各 200；配置优先级单测通过 |
| T0.2 | `web/` 建 Vue3+TS+Vite+Element Plus+Pinia+Router（history）；`api/index.ts` 封装 fetch（凭证、错误、401/403 钩子）；Vite 代理 `/api`、`/auth`、`/_media` 到 `:8080` 并改写 Origin 以通过 CSRF | `web/` 工程 | `npm run dev` 打开页面，调通 `/api/v1/ping`（需 `npm ci`） |
| T0.3 | `//go:embed all:web/dist` 托管 SPA + history fallback + 管理端前缀注入；`Makefile`（目标：`web`/`build`/`test`/`check`/`dev`/`docker`/`clean`）；`.gitignore`、`.dockerignore` | `web/web.go`、SPA handler、Makefile | `make build` 出单二进制；刷新子路由不 404；`make check` 含前端构建 |
| T0.4 | ip2region：`ip2region_v4.xdb` 放在 `assets/`，由 `assets` 包 embed；首次启动由 `bootstrap.ensureGeo` 释放到 `data/geo/`；附 `assets/NOTICE`；依赖版本锁定在 `go.mod` | `assets/{assets.go,ip2region_v4.xdb,NOTICE}`、`internal/bootstrap/bootstrap.go` | 首次启动释放成功且 `xdb.Verify` 通过；二次启动不重复释放；库损坏仅告警并降级 |

## M1 账号与权限（约 4.5 人日）

| ID | 任务 | 依赖 | 产物 | 验收 |
| --- | --- | --- | --- | --- |
| T1.1 | `store`：`roles`/`users`/`sessions` 三表迁移与查询（按用户名、按 role、按 token hash、过期清理）；`username COLLATE NOCASE` | T0.1 | `internal/store`、`001_rbac.sql` | 单测：唯一用户名大小写不敏感；按 hash 查会话；过期会话清理；角色被引用时删除受限 |
| T1.2 | `auth/password.go`：bcrypt cost 12、密码策略（≥10、≤72、≠用户名）、16 位临时密码生成、校验 | T1.1 | `password.go` | 单测：长短密码、超 72 字节、等于用户名；两次 hash 不同但都能校验；临时密码字符集正确 |
| T1.3 | `auth/service.go`：登录/登出/改密/`me`；32 字节 token + sha256 存储；`expires_at`、`last_seen_at` 节流；改密踢其他会话；每天清理过期会话 | T1.1, T1.2 | `service.go` | 单测：正确/错误密码；停用用户登录失败；改密后旧会话失效；最后活跃时间每分钟最多写一次；过期会话 401 |
| T1.4 | `auth/rbac.go`：权限注册表、`Principal`、`requirePerm`/`requireSuper`、超管绕过、403 统一结构 | T1.1 | `rbac.go` | 单测矩阵：每个内置角色 × 每个权限的允许/拒绝；超管全通过；未知权限 code 被注册表拒绝 |
| T1.5 | `auth/seed.go`：4 个内置角色幂等 upsert；`users` 为空时用 `COB_SHORT_LINK_INIT_ADMIN_USERNAME/PASSWORD` 建超管；密码缺失/弱密码直接返回错误（main 退出），不打印、不落盘；`must_change_password` 由 `COB_SHORT_LINK_INIT_ADMIN_FORCE_CHANGE` 控制 | T1.3, T1.4 | `seed.go` | 单测：重复启动不重复插入；已有用户时忽略 env 不覆盖；缺 env 返回可识别错误；弱密码拒绝；日志无明文密码；内置角色权限符合文档 |
| T1.6 | `httpapi` 鉴权层：Cookie 下发/清除（HttpOnly/Secure/SameSite）、CSRF（`X-Requested-With` + Origin 校验）、登录限流（IP/用户名）、`password_change_required` 拦截 | T1.3, T1.4 | `session.go`、`auth.go` | 集成测试：登录种 Cookie；无/错 Origin 的写请求 403；错 5 次后 429；强制改密时其他接口 403 |
| T1.7 | 用户 API：列表/创建/改资料改角色改状态/重置密码；守卫（不能改自己角色、不能停用最后一个超管、不能删用户） | T1.6 | `users.go` | 单测/集成：创建后 `must_change_password=1`；重置密码只回显一次；停用后该用户请求 401；最后一个超管不可停用/降级 |
| T1.8 | 角色 API：列表（含权限注册表）/创建/改/删；内置角色保护；权限 code 校验 | T1.6 | `roles.go` | 单测：未知权限 400；`super_admin` 不可改权限/删除；被用户引用的角色不可删；自定义角色生效到该角色用户；注册表中没有 `settings:write`，任何角色都授不出去 |
| T1.9 | 前端登录页 + 强制改密页 + `auth` store + 请求拦截（401 跳登录、403 toast、`password_change_required` 跳改密） | T1.6 | `Login.vue`、`ForcePassword.vue`、`stores/auth.ts` | 错密码提示不区分原因；登录后保持会话；改密成功后回主页 |
| T1.10 | 前端布局与菜单：侧边栏按 `permissions` 渲染、路由 `meta.perm` 守卫、超管全显、无权限路由重定向 | T1.9 | `AppLayout.vue`、`router/index.ts` | 四套角色登录看到不同菜单；手输无权限 URL 被拦到 403 页 |
| T1.11 | 用户管理页：表格、搜索、创建（角色下拉、密码可空）、编辑、停用、重置密码弹窗（临时密码只显示一次并可复制） | T1.7 | `UserList.vue` | 非超管访问 403 且菜单不显示；最后一个超管操作按钮禁用并说明原因 |
| T1.12 | 角色管理页：列表、权限分组勾选（注册表中没有系统设置写权限）、角色名称/说明/权限编辑、引用数展示、删除保护；`super_admin` 权限固定，`admin`/`operator`/`viewer` 为系统角色不可删、code 不可改但可改名称/说明/权限 | T1.8 | `RoleList.vue`、`PermCheckbox.vue` | 勾选保存后该角色用户重新登录权限变化；`super_admin` 不可改权限；系统角色不可删；删除被引用角色报错可读；页面无"修改系统设置"选项 |

**M1 出口验收（手工，8 分钟）**

1. 不配 `COB_SHORT_LINK_INIT_ADMIN_PASSWORD` 启动 → 进程退出并提示注入 Secret；配置后启动成功，日志不出现明文密码；
2. 超管登录（env 密码，默认不强制改密），建"运营小张"、"看板小李"；
3. 小张登录：能建/改/禁用链接，看不到设置/用户/角色；`DELETE /links/{id}` 得 403；
4. 小李登录：只能看列表，新建按钮不可见，直接 POST 得 403；
5. 超管停用小张 → 小张下一次操作 401 回登录；
6. 超管重置小李密码，临时密码只显示一次，小李登录后被要求改密；
7. 尝试停用自己/最后一个超管，被拒且提示原因；
8. 任何角色调 `PUT /api/v1/settings` 都是 404/405，设置页只有只读展示。

## M2 核心业务（约 11 人日）

### 域名与存储

| ID | 任务 | 依赖 | 产物 | 验收 |
| --- | --- | --- | --- | --- |
| T2.1 | `store`：`domains`/`media`/`links`/`visits` 迁移 + 查询；`(domain_id, code)` 唯一；`is_default` 部分唯一索引；域名链接计数 | T1.1 | 4 个迁移 + store 方法 | 单测：同码不同域名可建；同域名重复拒绝；两个默认域名插入失败；删有链接域名被拒；统计计数正确 |
| T2.2 | `shortlink/code.go` + `url.go`：短码生成/校验/保留字、URL 校验、`countryAllow` 归一 | T0.1 | 两个文件 | 单测：字符集/长度、冲突重试、非法码、保留字、`javascript:`/超长/无 host、白名单归一 |
| T2.3 | `shortlink/service.go`：CRUD/启停/`CheckCode(domainId,code)`/`GetLinkStats`；`domain_id` 必填；`shortURL` 用域名 `base_url` 拼接；审计字段 | T2.1, T2.2 | `service.go` | 单测：mode 一致性；换码查重按域名；`shortURL` 用对应域名而非固定值；创建人/修改人落库；统计含 `blocked`、Top 国家、按域名过滤 |
| T2.4 | `domain`：CRUD、`host/base_url` 一致性校验、默认域名切换（事务内互斥）、Host 缓存（60s）与写后失效、未知 Host 策略 | T2.1 | `service.go`、`router.go`、`cache.go` | 单测：`base_url` host 不匹配拒绝；非 ASCII 拒绝；切换默认后旧默认清 0；停用域名路由 404；缓存写后立即失效 |
| T2.5 | `geo`：初始化/关闭、五段解析 + 四段回退、内网判定、国家表、`ListCountryOptions` | T0.4 | `locator.go`、`allowlist.go`、`countries.go` | 单测：`中国|…|CN`、四段回退、`127.0.0.1`/`10.x`/`::1`→`LAN`、库缺失降级、白名单四态 |
| T2.6 | `media`：`Import`（去重/DecodeConfig/拒 SVG/像素与单边上限/原子写/缩略图）、`public_id`、按账号 `user_media` 关联与逻辑删除、每小时上传限流、签名预览 URL、`CleanupOrphan` | T2.1 | `service.go`、`inspect.go`、`thumb.go`、`limiter.go` | 单测：超可配上限；SVG/文本/损坏；同图复用不增文件；四格式缩略图；配额归还；逻辑删除不影响已引用链接；清理只删无用户关联且未被引用的资源 |

### IP、记录与响应

| ID | 任务 | 依赖 | 产物 | 验收 |
| --- | --- | --- | --- | --- |
| T2.7 | `visit/ip.go`：可信网段、头优先级、XFF 最左段、IPv6 归一、空值降级、限流 warn | T0.1 | `ip.go` | 7 类输入表单测；不可信来源忽略头；`source` 正确 |
| T2.8 | `visit/recorder.go` + `retention.go`：缓冲 + 200ms/100 条批量写、队列满降级、flush、保留期清理 | T2.1 | 两个文件 | 单测：批量条数、关闭不丢、队列满不阻塞、分批清理、`none` 正常入库 |
| T2.9 | `redirect`：独立 mux；Host 选域名；`GET/HEAD /{code}`；302；image `ServeContent`（ETag/304/Range）；国家拦截；**禁用/过期/图片丢失 → 410 +「链接已消失/已过期」页或「图片已消失/已过期」SVG 占位图（内嵌、`no-store`）**；404/403 响应；探针；优雅关闭 | T2.3, T2.4, T2.5, T2.6, T2.7, T2.8 | `internal/redirect/{server.go,gone.html,gone-image.svg}` | 集成：两域名同码各自跳转；未知 Host 404；停用域名 404；ETag/304；410 的 `Content-Type` 与 `no-store` 正确；重新启用后立即恢复；国家拦截码正确；mux 无管理路由 |
| T2.10 | `httpapi` 业务路由：domains/links/media/visits/**只读 settings**/countries 全部端点，逐路由挂权限；SPA fallback；`/_media/{public_id}` | T2.3, T2.4, T2.5, T2.6, T2.9 | `router.go`、各 handler | 集成：每角色×每接口的 200/403 矩阵；上传 multipart；`/_media` 匿名可读且不可枚举；`/api/*` 未匹配返回 JSON 404；`PUT /settings` 不存在 |

### 前端

| ID | 任务 | 依赖 | 产物 | 验收 |
| --- | --- | --- | --- | --- |
| T2.11 | 域名管理页：列表（host/baseURL/链接数/默认/状态）、新增/编辑/停用、设默认、删除（二次确认输入域名） | T2.10 | `DomainList.vue`、`DomainSelect.vue` | 有链接的域名删除按钮禁用并显示数量；设默认后唯一标记正确；非 `domain:write` 只读 |
| T2.12 | 链接列表：表格（域名+短码、类型、目标/缩略图、国家、状态、访问量、最近）、搜索、域名/状态/模式筛选、分页、复制、二维码弹窗、启停、删除（无 `link:delete` 时隐藏） | T2.10 | `LinkList.vue`、`ModeTag.vue` | 复制的是该链接所属域名短链；二维码可查看/下载 PNG；运营看不到删除按钮、能禁用；筛选组合正确；空态/加载/错误齐全 |
| T2.13 | 链接表单：域名选择、类型切换（跳转/本地图片）、URL 校验、短码即时校验（带 domainId）、图片选择/上传、国家白名单、有效期 | T2.10 | `LinkFormDialog.vue`、`CountrySelect.vue` | 切图片类型隐藏 URL 且 media 必填；重复码提示限定在该域名；国家回显正确 |
| T2.14 | 媒体库 + 选择器：拖拽/选择/粘贴、进度、缩略图网格、大图预览、按账号隔离展示、删除仅解除当前账号关联、上传配额错误提示 | T2.10 | `MediaLibrary.vue`、`MediaPicker.vue`、`ImageDropZone.vue` | 拖入即上传并预览；相同图片复用；仅显示当前账号图片；删除不破坏已被其他账号/链接引用的图片；懒加载不卡 |
| T2.15 | 访问日志 + 单链详情：筛选（域名/链接/IP/国家/时间）、统计卡、国家分布、清空、CSV 导出 | T2.10 | `VisitLog.vue`、`LinkDetail.vue`、`StatCards.vue` | 域名列正确；`none` 显示"未知"；清空二次确认；CSV 带 BOM 可用 Excel 打开且防公式注入；日志按创建人隔离 |
| T2.16 | 设置页 + 状态卡：**只读**展示两个端口/域名、信任代理、拦截码、保留天数、上传上限、图片目录、IP 库状态、未知 Host 策略，并注明"修改请改 config.json / 环境变量后重启" | T2.10 | `Settings.vue`、`ServerStatusCard.vue` | 页面无编辑/保存按钮；`PUT /settings` 404；`geoReady=false` 明确提示；无 `settings:read` 不可见 |

**M2 出口验收（手工，12 分钟）**

1. 建 `s1.test`、`s2.test` 两个域名（本地 hosts + 端口映射）；
2. 同一短码 `abc` 分别建到 `https://a.example` 和 `https://b.example`；
3. `curl -H "Host: s1.test" :8081/abc` 与 `s2.test` 得到不同 Location；
4. 上传 png 建 image 链接，访问 `image/*` + ETag + 304；
5. 域名列表显示链接数，有链接的域名删不掉；停用 `s2` 后其短链 404；
6. 禁用 `abc`：`redirect` 得到 410 +「链接已消失」页；image 链接得到 410 +「图片已消失」SVG；两者 `Cache-Control: no-store`；重新启用后立刻恢复 302/图片；
7. `abc` 配 `CN`，境外 IP 被拦，日志 `blocked` + 域名正确；
8. 只读账号看日志、不能删；运营能建链、能禁用、无删除按钮，直接 DELETE 得 403；
9. 重启后数据、图片、日志、域名都在。

## M3 可部署（约 3 人日）

| ID | 任务 | 依赖 | 产物 | 验收 |
| --- | --- | --- | --- | --- |
| T3.1 | `bootstrap`：**`config/` 缺失自动创建；`config.json` 缺失/0 字节/空白时从内嵌 `defaults/config.json` 复制模板**；合法时按键补齐缺失键（备份 `config.json.bak-<ts>`）；坏 JSON 拒绝启动；`RESET_CONFIG` 显式备份重建；写权限自检；释放并校验内嵌 geo 库；**不负责 DB 打开/迁移/种子**（这些由 `main` 调用 `store.Open` 与 `auth.Seed`） | T1.5, T2.1 | `bootstrap/bootstrap.go`、`defaults/`、`assets/` | 单测：空卷（无 config 目录）自动建并复制模板；删文件后重启自愈；0 字节当空；坏 JSON 退出不覆盖；新增键补全并备份；重复执行幂等 |
| T3.2 | `deploy/docker/Dockerfile` + entrypoint + 非 root + 双端口 + `.dockerignore`；镜像内嵌 `defaults/config.json` 与 geo 库；默认 `COB_SHORT_LINK_ADMIN_PATH=/admin` | T0.3 | `deploy/docker/{Dockerfile,docker-entrypoint.sh}` | 构建成功；空卷启动自举；`SIGTERM` 优雅退出；镜像内无明文密钥 |
| T3.3 | k8s：Deployment（单副本/Recreate/非 root/fsGroup 10001）、hostPath 卷（config/data）+ initContainer chown、Service 双端口、startup/readiness/liveness 探针、资源限制、Secret（`optional: false`，必填主密钥与初始超管账号）+ ConfigMap（adminPath/uploadLimit）注入；样例不含 Ingress/PVC | T3.2 | `deploy/k8s/deployment.yaml` | `kubectl apply` 后 Ready（需提供包含主密钥与初始超管账号的 Secret）；两个端口可访问；删 Pod 数据仍在；外部 Ingress/Gateway 由部署方自行添加 |
| T3.4 | nginx envsubst 模板（`server_name _` 按 adminPath 前缀分流 + `s1.example.com` 短链示例 server）+ compose（应用 8080/8081 + nginx 80）+ `trustedProxies` 说明 | T3.2 | `deploy/nginx/cob-short-link.conf`、`deploy/docker-compose.yml` | 按样例起 nginx，`/admin/` 进管理端、其余进短链端；日志 `ip_source=header:X-Real-IP`；410 不被缓存 |
| T3.5 | 冒烟脚本：探针、登录、创建域名与链接、302、禁用 410 + `no-store`、`PUT /api/v1/settings` 404/405、清理资源；空卷/坏配置/缺 env/权限矩阵等由 Go 测试与 CI 覆盖 | T3.3 | `scripts/smoke.sh` + Go 测试 | 干净环境对已启动实例一条命令跑完，失败可定位 |
| T3.6 | 优雅关闭与日志：两个 listener 并行 Shutdown（15s 超时）、取消后台任务、flush recorder、关闭会话/DB/geo；`log/slog` text/json + request id 中间件 | T2.9, T2.10 | `cmd/server/{main.go,middleware.go}` | `kill -TERM` 无截断、无丢日志；JSON 日志含 request_id |

## M4 打磨（部分完成）

| ID | 状态 | 任务 | 实际产物/说明 | 验收/现状 |
| --- | :-: | --- | --- | --- |
| T4.1 | ✅ | 二维码：链接列表生成、展示、下载 | `GET /api/v1/links/{id}/qrcode?size=128-1024`（PNG）+ `LinkList.vue` 二维码弹窗（下载 1024 PNG）；按创建人隔离 | 二维码可扫/可下载；错误或无权访问 403/404 |
| T4.2 | ◐ | CSV：**仅**创建类操作记录可导出 CSV（`/api/v1/link-operations/{id}/csv`，BOM + 防公式注入）；通用链接导入导出/逐行报错策略**尚未实现** | 前端 `OperationLog.vue` 下载；访问日志另支持 CSV 导出 | 创建类操作记录 CSV 可下载；链接导入导出未实现，后续另立任务 |
| T4.3 | ⬜ | 图片目录迁移（复制/校验/切换/回滚） | 未实现 | — |
| T4.4 | ⬜ | IP 库热更新 | 未实现（当前为启动时释放/校验） | — |
| T4.5 | ⬜ | 兼容性：`/{code}.{ext}`、EXIF Orientation 纠正 | 未实现 | — |
| T4.6 | ◐ | 权限审计与应急：路由权限静态检查已完成（`scripts/check-permissions.sh` 接入 CI）；`COB_SHORT_LINK_RESET_ADMIN_PASSWORD` 应急重置**未实现** | 脚本 + CI；应急重置未实现 | 新增未声明 `/api/v1` 路由 CI 失败；管理员锁死当前无环境变量应急入口 |
| T4.7 | ✅ | 质量门禁：`make check`（gofmt + vet + test + 前端构建）与 CI（含 `go test -race`、govulncheck、npm audit、权限检查、二进制/Docker） | `Makefile`、`.github/workflows/ci.yml`；权限矩阵测试与冒烟已补充 | 本地/CI 一条命令全绿；PR 自动触发 |

## M5 可选（不排期）

| ID | 任务 | 说明 |
| --- | --- | --- |
| T5.1 | MySQL / Redis | 换 store/缓存，解除单副本限制 |
| T5.2 | 签名防盗链 | 图片短链 HMAC + Referer 白名单 |
| T5.3 | 图片加工 | 裁剪、缩放参数、webp/avif、水印 |
| T5.4 | 审计日志 | 谁改了哪条链接/用户/角色，独立表 + 页面 |
| T5.5 | SSO / OIDC | 接公司统一登录，本地密码作为兜底 |

---

## 子 bot 交付约定

0. **状态维护**：完成任务时同步更新本文件对应行的状态与产物/验收，避免「已完成但仍标未做」或引用不存在的文件；文档描述以当前代码为准。
1. **一任务一分支**：`feat/T1.4-rbac-middleware`，完成后提 PR，PR 描述贴验收清单勾选结果。
2. **提交信息**：`feat(auth): 增加 requirePerm 中间件`，scope 用目录名。
3. **权限纪律**：`httpapi` 新增路由必须挂 `requirePerm`/`requireSuper`；无声明视为 bug，PR 直接打回。
4. **不越界**：任务外的重构、依赖升级、目录调整另开任务；必须改动时在 PR 说明。
5. **必须自测**：`internal/` 改动附单测；UI 改动贴截图或录屏；权限改动必须附"允许 + 拒绝"两条用例。
6. **接口先行**：T1.4/T1.6/T2.3/T2.10 的签名一旦合并，改动需通知前端任务负责人。
7. **错误文案中文**：给用户看的 `error` 一律中文、不含堆栈；登录失败不区分"用户不存在/密码错"。
8. **安全默认值**：`unknownCountryPolicy=deny`、禁 SVG、10MB 上限、缺 `COB_SHORT_LINK_INIT_ADMIN_PASSWORD` 拒绝启动、Cookie `HttpOnly+Secure+SameSite=Lax`；任何放宽必须显式配置且在 UI/日志可见。
9. **配置只读**：不要给系统配置加写接口；设置页只做展示，改动走 `config.json` / env + 重启。
10. **端口纪律**：新路由先想清楚属于 `:8080` 还是 `:8081`；短链端口禁止加管理能力。
