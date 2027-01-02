# 技术选型与模块拆分

> 适用仓库：`cobight/CobShortLink`　形态：纯服务端 Go + Web，单 Go module，Vue3 前端构建后嵌入二进制，双端口，多用户 RBAC，多短链域名。本文档以当前 `main` 分支代码为准，依赖/镜像具体版本见 `go.mod`、`web/package.json` 与 `deploy/docker/Dockerfile`。

## 1. 运行形态与边界

只跑在服务器上（Docker / k3s），没有桌面端。

```text
                    ┌───────────────────────────────┐
 admin.s.example.com│ nginx/Ingress ─► :8080        │ 管理 SPA + API
                    │                               │
 s1.example.com ───►│             ─► :8081          │ 按 Host 选域名
 s2.example.com ───►│                               │
                    └───────────────────────────────┘
```

| 监听 | 默认 | 提供内容 |
| --- | --- | --- |
| `adminAddr` | `:8080` | 登录、管理 SPA、公开填表页 `/form/*`、`/api/v1/*`、`/_media/{publicID}`（含 `/thumb` 缩略图）、探针 |
| `shortAddr` | `:8081` | `GET/HEAD /{code}`，按 `Host` 匹配 `domains`；探针 |

两个监听独立 `http.Server` / mux / 中间件，共享 service 与 DB：

- 短链端口**没有任何**管理路由；短链域名被抓包也拿不到后台。
- 管理端口不提供 `/{code}` 跳转；公开填表页固定挂在管理端口根路径 `/form/{publicId}`（不带 `adminPath` 前缀），与后台 SPA 共用入口页但按路径独立加载公开端代码。
- 短链域名不写死：`domains` 表维护，`Host` 头路由，支持任意多个（受 Ingress 证书约束）。

**链接两类**：`redirect`（302 到任意 URL，含图片外链）、`image`（返回本地图片字节）。不做服务端抓取远程图片。

**失效与禁用**：链接被禁用、过期或图片丢失时，返回 `410 Gone`，内容按类型区分——`redirect` 返回「链接已消失」HTML 页，`image` 返回「图片已消失」占位图（`image/svg+xml`）。响应带 `Cache-Control: no-store`，避免重新启用后浏览器还显示旧状态。

**配置只读**：运行期**没有**修改系统配置的接口。端口、信任代理、国家策略、保留期等全部来自 `config.json` 与环境变量，改完重启生效；后台设置页只能查看生效值。

**关键约束**：

1. 单模块，容器只编译 `./cmd/server`。
2. 直接 Go 依赖保持精简：sqlite、ip2region、x/image、x/crypto、go-qrcode（精确版本见 `go.mod`）。
3. 管理面与短链面端口物理隔离。
4. 所有管理接口默认需要登录 + 权限，新增接口必须显式声明权限（`scripts/check-permissions.sh` 在 CI 中静态检查）。
5. 访问日志一等公民：IP 取不到也正常响应。
6. 部署即代码：`config/`、`data/` 两卷，空卷自举。

## 2. 总体架构

```text
┌──────────────────────────── CobShortLink 进程 ─────────────────────────────┐
│                                                                        │
│  ┌─────────────────────────────┐   ┌─────────────────────────────┐     │
│  │ admin :8080                 │   │ short :8081                 │     │
│  │  recover / accesslog /      │   │  recover / accesslog /      │     │
│  │  realIP / session / csrf    │   │  realIP / hostRouter        │     │
│  │  /             → SPA        │   │  /{code} → 302 / image      │     │
│  │  /auth/*        → 登录/登出  │   │  /healthz /readyz           │     │
│  │  /api/v1/*      → httpapi   │   │                             │     │
│  │  /_media/{pid}  → 预览       │   │                             │     │
│  └──────────────┬──────────────┘   └──────────────┬──────────────┘     │
│                 └──────────────┬──────────────────┘                    │
│                                ▼                                       │
│      ┌──────────────────────────────────────────────────┐              │
│      │ auth.Service（会话/密码/权限）                     │              │
│      │ shortlink.Service  domain.Service                 │              │
│      │ media.Service      visit.Recorder                 │              │
│      └───────────┬──────────────────────┬───────────────┘              │
│           ┌──────▼─────┐         ┌──────▼──────┐                       │
│           │ Store      │         │ Geo         │                       │
│           │ SQLite     │         │ ip2region   │                       │
│           └────────────┘         └─────────────┘                       │
│                                                                        │
│  main：load config → bootstrap.Ensure（目录/配置/geo）→ store.Open 迁移  │
│        → auth.Seed（角色/超管）→ 默认域名种子 → 服务与监听器             │
└────────────────────────────────────────────────────────────────────────┘
```

- `auth` 是独立领域包：会话、密码、权限判断都在这里，`httpapi` 只挂中间件。
- `domain` 与 `shortlink` 分开：域名 CRUD 与 Host 路由不混进链接逻辑。
- 短链解析二级缓存：`domainID` → 域名（60s）、`domainID:code` → 链接（5 分钟）；域名/链接写操作会清空对应缓存。

## 3. 技术选型

| 项 | 选择 | 理由 |
| --- | --- | --- |
| 语言 | Go 1.27（见 `go.mod`） | 静态编译、单二进制 |
| HTTP | 标准库 `net/http` | `GET /{code}` + `ServeContent`（ETag/Range）够用 |
| 存储 | SQLite `modernc.org/sqlite` | 纯 Go 无 CGO |
| 数据访问 | `database/sql` + 手写 SQL + embed 迁移 | 表不多，ORM 是负担 |
| 缓存 | 进程内 LRU + TTL | 单进程，Redis 过度设计 |
| 配置 | JSON + `COB_SHORT_LINK_*` env | 容器注入密钥，文件走挂载 |
| 日志 | `log/slog`（text/json） | 采集友好 |
| 密码 | `golang.org/x/crypto/bcrypt`（cost 12） | 标准做法，自带盐 |
| 会话 | 随机 32 字节 token，DB 存 SHA-256，HttpOnly Cookie | 可撤销、无 JWT 密钥轮换问题 |
| IP 库 | `ip2region`（`service` 包，BufferCache） | 离线、微秒级、自带 ISO 码 |
| 图片 | `golang.org/x/image`（webp + draw） | 官方扩展 |
| 二维码 | `skip2/go-qrcode` | 链接二维码 PNG 生成与下载已实现 |
| 前端 | Vue3 + TypeScript + Vite + Element Plus + Pinia + Vue Router 5；表单设计器自建移动端手机壳与属性面板（Vant H5 风格字段预览，不再加载 `@form-create/designer`）；完整预览与公开移动端填表页共用 `vant` + `@form-create/vant`（公开页独立懒加载入口，不加载管理端依赖）；主题共用 `src/styles/formThemes.css` CSS 变量 | 熟悉、组件全；版本见 `web/package.json` |
| 前端托管 | `//go:embed all:web/dist` | 单二进制（`web/dist` 随仓库提交） |
| 镜像 | 多阶段构建，Alpine 运行镜像 + tzdata（版本见 `deploy/docker/Dockerfile`） | 可排查，体积可控 |

**为什么用 DB 会话而不是 JWT**：单实例、要能"停用用户立即生效"、要能"改密踢掉其他会话"。DB 会话一条 `DELETE` 就够；JWT 还得维护黑名单。

### 3.1 依赖清单

直接依赖（精确版本见 `go.mod`；间接依赖由 `go.sum` 锁定）：

```text
modernc.org/sqlite
github.com/lionsoul2014/ip2region/binding/golang
golang.org/x/image
golang.org/x/crypto
github.com/skip2/go-qrcode
github.com/xuri/excelize/v2
```

前端依赖与历史设计器说明：表单设计器已改为自建移动端手机壳与属性面板，运行时不再加载 `@form-create/designer`/`@form-create/element-ui`；为保持锁文件与审计基线暂保留这两个历史依赖。`@form-create/designer` 未启用的富文本组件会传递引入存在高危公告且无修复版本的 `wangeditor`，`web/package.json` 的 `overrides` 仍将其替换为本地最小桩包 `web/vendor/component-wangeditor-stub`，并升级传递依赖 `glob`、`editorconfig`、`minimatch`，以满足 `npm audit --omit=dev --audit-level=high`。

## 4. 代码结构（单模块）

```text
cob-short-link/
├── cmd/server/{main.go,middleware.go,middleware_test.go}
├── Makefile
├── assets/{assets.go,ip2region_v4.xdb,NOTICE}
├── defaults/{defaults.go,config.json}
├── deploy/
│   ├── docker/{Dockerfile,docker-entrypoint.sh}
│   ├── k8s/deployment.yaml
│   ├── nginx/cob-short-link.conf
│   └── docker-compose.yml
├── internal/
│   ├── apicrypt/{protocol.go,server.go,apicrypt_test.go}  # settings 接口 ECDH P-256 + HKDF + AES-256-GCM 应用层加密
│   ├── bootstrap/{bootstrap.go,bootstrap_test.go}  # 目录/配置模板/geo 释放
│   ├── buildinfo/{buildinfo.go,buildinfo_test.go}  # 版本规范化、资产摘要与 buildId
│   ├── config/{config.go,config_test.go}  # 配置解析、必填环境变量汇总校验
│   ├── datacrypt/{datacrypt.go,datacrypt_test.go}  # AES-256-GCM、主密钥解析、AAD、密钥环轮换
│   ├── model/{user,role,session,domain,link,linkop,media,visit,form,errors}.go
│   ├── store/
│   │   ├── {store.go,crypto.go,clock.go,domains.go,links.go,linkops.go,media.go,forms.go,form_notifications.go,settings.go,sessions.go,users.go,visits.go}
│   │   ├── {forms_store_test.go,form_notifications_test.go,store_test.go,migration_test.go,encrypt_test.go}
│   │   └── migrations/001_rbac.sql ... 012_form_submission_lifecycle.sql
│   ├── auth/
│   │   ├── service.go            # 登录/登出/改密/会话
│   │   ├── password.go           # bcrypt、策略、临时密码
│   │   ├── rbac.go               # 权限注册表、内置角色
│   │   └── seed.go               # 内置角色 + 超管种入
│   ├── domain/{service.go,router.go,cache.go}
│   ├── form/{schema.go,submission.go,submission_lifecycle.go,summary.go,publicurl.go,token.go,service.go,wecom.go,notification.go,export.go,schema_test.go,submission_test.go,submission_lifecycle_test.go,wecom_test.go,notification_test.go,export_test.go,service_test.go}
│   ├── shortlink/{service.go,code.go,url.go,service_test.go,shortlink_test.go}
│   ├── geo/{locator.go,allowlist.go,countries.go,geo_test.go}
│   ├── media/{service.go,inspect.go,thumb.go,limiter.go,media_test.go,user_media_test.go}
│   ├── visit/{recorder.go,ip.go,retention.go,ip_test.go}
│   ├── httpapi/{router.go,session.go,auth.go,respond.go,users.go,roles.go,domains.go,links.go,linkops.go,media.go,visits.go,settings.go,spa.go,forms.go,form_notifications.go,public_url.go,qrcode.go,form_public.go,form_security.go}
│   ├── httpapi/{integration_test.go,session_test.go,linkops_test.go,link_isolation_test.go,media_security_test.go,spa_test.go,form_admin_test.go,form_p4_test.go,form_public_test.go,form_security_test.go,form_notifications_test.go,public_form_spa_test.go}
│   └── redirect/{server.go,gone.html,gone-image.svg}
├── web/src/
│   ├── main.ts                 # 按 /form/* 与 /admin 等路径懒加载公开端或管理端入口
│   ├── admin/main.ts           # Element Plus / Pinia / 管理路由
│   ├── public/{main.ts,PublicForm.vue,LocationPanel.vue,formEngine.ts,location.ts,public.css}
│   ├── views/{Login,ForcePassword,Forbidden,LinkList,LinkDetail,OperationLog,MediaLibrary,DomainList,VisitLog,FormTemplateList,FormDesigner,FormList,FormSubmissionList,Settings,UserList,RoleList}.vue
│   ├── components/{LinkFormDialog,FormCreateDialog,FormEditDialog,FormNotificationDialog,MediaPicker,ImageDropZone,CountrySelect,DomainSelect,ModeTag,StatCards,PermCheckbox,ServerStatusCard,UpdateNotice,PhoneFrame,MobileFormPreview,FormTemplatePreview}.vue
│   ├── components/form-designer/{DesignerHeader,FieldPalette,DesignerPhoneCanvas,DesignerFieldCard,DesignerFieldPreview,TemplateSettingsPanel,FieldPropertyPanel,HiddenLocationDialog,VersionConflictDialog,PreviewDialog}.vue  # 表单设计器子组件
│   ├── composables/{useDesignerDocument,useDesignerSaveConflict,useDesignerFields,useFieldDragSort,useHiddenLocationConfig,useDesignerShortcuts,useUnsavedGuard}.ts  # 表单设计器组合式逻辑
│   ├── layouts/AppLayout.vue
│   ├── stores/{auth,server}.ts
│   ├── router/index.ts            # meta.perm / meta.public + 守卫
│   ├── api/{index,settings,forms,publicForms}.ts
│   ├── utils/{apiCrypto,formSchema,formDesigner,formDesignerHiddenLocation,formDesignerSchema,formThemes,templateConflict,mobileRenderer,form,format,appVersion,appUpdate,chunkRecovery}.ts  # apiCrypto 仅对三个 settings 接口透明加解密
│   ├── styles/formThemes.css       # 6 套表单主题 --form-*/--van-* 变量
│   ├── styles/formFields.css       # 公开页与设计器预览共享字段卡片/间距（.cob-form-fields）
│   ├── {App.vue,styles.css,types.ts,env.d.ts}
│   └── ...
├── scripts/{check-permissions.sh,smoke.sh,dev.ps1}
├── .github/workflows/{ci.yml,build-and-push-image.yml}
└── docs/
```

分层规则：

1. 业务只写在 `auth`/`domain`/`shortlink`/`media`/`visit`/`geo`，`httpapi` 与 `redirect` 只做适配。
2. `httpapi` 每个 `/api/v1` 路由必须显式挂 `requirePerm(...)`、`requireSuper(...)` 或 `loginRequired(...)`，评审卡这条；无权限声明的路由视为 bug。
3. `redirect` 的 mux 不允许出现 `/api`、`/auth`、`/_media`。
4. `bootstrap` 不 import 领域包（种子逻辑放 `auth/seed.go`，由 main 调用）。

## 5. 数据模型

```sql
-- 001_rbac.sql
CREATE TABLE IF NOT EXISTS roles (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  code        TEXT    NOT NULL UNIQUE,          -- 'super_admin' | 自定义
  name        TEXT    NOT NULL,
  description TEXT    NOT NULL DEFAULT '',
  permissions TEXT    NOT NULL DEFAULT '[]',    -- JSON 数组，业务权限 code
  is_system   INTEGER NOT NULL DEFAULT 0,       -- 内置角色不可删/改 code
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
  id                   INTEGER PRIMARY KEY AUTOINCREMENT,
  username             TEXT    NOT NULL UNIQUE COLLATE NOCASE,
  password_hash        TEXT    NOT NULL,
  display_name         TEXT    NOT NULL DEFAULT '',
  role_id              INTEGER NOT NULL REFERENCES roles(id),
  status               INTEGER NOT NULL DEFAULT 1,   -- 1 启用 / 0 停用
  must_change_password INTEGER NOT NULL DEFAULT 0,
  last_login_at        INTEGER,
  created_by           INTEGER REFERENCES users(id),
  created_at           INTEGER NOT NULL,
  updated_at           INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_users_role ON users(role_id);

CREATE TABLE IF NOT EXISTS sessions (
  token_hash   TEXT    PRIMARY KEY,            -- sha256(token)，不存明文
  user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  ip           TEXT    NOT NULL DEFAULT '',
  ua           TEXT    NOT NULL DEFAULT '',
  created_at   INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL,
  expires_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_exp  ON sessions(expires_at);
```

```sql
-- 002_domains.sql
CREATE TABLE IF NOT EXISTS domains (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  host       TEXT    NOT NULL UNIQUE COLLATE NOCASE,  -- s1.example.com
  base_url   TEXT    NOT NULL,                        -- https://s1.example.com
  name       TEXT    NOT NULL DEFAULT '',
  status     INTEGER NOT NULL DEFAULT 1,
  is_default INTEGER NOT NULL DEFAULT 0,
  created_by INTEGER REFERENCES users(id),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_domains_default ON domains(is_default) WHERE is_default = 1;
```

```sql
-- 003_media.sql
CREATE TABLE IF NOT EXISTS media (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  public_id   TEXT    NOT NULL UNIQUE,     -- 随机 base62，预览 URL 用
  rel_path    TEXT    NOT NULL UNIQUE,
  thumb_path  TEXT    NOT NULL DEFAULT '',
  mime        TEXT    NOT NULL,
  width       INTEGER NOT NULL,
  height      INTEGER NOT NULL,
  size_bytes  INTEGER NOT NULL,
  sha256      TEXT    NOT NULL,
  created_by  INTEGER REFERENCES users(id),
  created_at  INTEGER NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_media_sha ON media(sha256);
```

```sql
-- 004_links.sql
CREATE TABLE IF NOT EXISTS links (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  domain_id     INTEGER NOT NULL REFERENCES domains(id),
  code          TEXT    NOT NULL,
  mode          TEXT    NOT NULL DEFAULT 'redirect'
                CHECK (mode IN ('redirect','image')),
  target_url    TEXT    NOT NULL DEFAULT '',
  media_id      INTEGER REFERENCES media(id),
  title         TEXT    NOT NULL DEFAULT '',
  status        INTEGER NOT NULL DEFAULT 1,
  expires_at    INTEGER,
  country_allow TEXT    NOT NULL DEFAULT '',
  hit_count     INTEGER NOT NULL DEFAULT 0,
  last_hit_at   INTEGER,
  created_by    INTEGER REFERENCES users(id),
  updated_by    INTEGER REFERENCES users(id),
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL,
  UNIQUE (domain_id, code),                 -- 同一短码可在不同域名重复
  CHECK (
    (mode='redirect' AND target_url <> '' AND media_id IS NULL) OR
    (mode='image'    AND media_id IS NOT NULL)
  )
);
CREATE INDEX IF NOT EXISTS idx_links_domain  ON links(domain_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_links_status  ON links(status);
CREATE INDEX IF NOT EXISTS idx_links_media   ON links(media_id);
```

```sql
-- 005_visits.sql
CREATE TABLE IF NOT EXISTS visits (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  link_id      INTEGER NOT NULL REFERENCES links(id) ON DELETE CASCADE,
  domain_id    INTEGER NOT NULL,
  visited_at   INTEGER NOT NULL,
  result       TEXT    NOT NULL,   -- hit | blocked | disabled | expired | error
  status_code  INTEGER NOT NULL,
  ip           TEXT    NOT NULL DEFAULT '',
  ip_source    TEXT    NOT NULL DEFAULT '',
  country      TEXT    NOT NULL DEFAULT '',
  country_code TEXT    NOT NULL DEFAULT '',
  ua           TEXT    NOT NULL DEFAULT '',
  referer      TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_visits_link_time   ON visits(link_id, visited_at DESC);
CREATE INDEX IF NOT EXISTS idx_visits_domain_time ON visits(domain_id, visited_at DESC);
CREATE INDEX IF NOT EXISTS idx_visits_time        ON visits(visited_at DESC);
CREATE INDEX IF NOT EXISTS idx_visits_ip          ON visits(ip);
CREATE INDEX IF NOT EXISTS idx_visits_country     ON visits(country_code);
```

```sql
-- 006_link_operations.sql
-- 链接增删改操作记录；link_id/domain_id 不加外键，删除后审计记录仍保留
CREATE TABLE IF NOT EXISTS link_operations (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  batch_id      TEXT    NOT NULL DEFAULT '',
  action        TEXT    NOT NULL CHECK (action IN ('create','update','delete','restore')),
  actor_id      INTEGER REFERENCES users(id),
  actor_name    TEXT    NOT NULL DEFAULT '',
  link_id       INTEGER,
  domain_id     INTEGER NOT NULL DEFAULT 0,
  domain_host   TEXT    NOT NULL DEFAULT '',
  code          TEXT    NOT NULL DEFAULT '',
  mode          TEXT    NOT NULL DEFAULT '',
  title         TEXT    NOT NULL DEFAULT '',
  target_url    TEXT    NOT NULL DEFAULT '',
  status        INTEGER NOT NULL DEFAULT 0,
  item_count    INTEGER NOT NULL DEFAULT 1,
  items_json    TEXT    NOT NULL DEFAULT '[]',
  before_json   TEXT    NOT NULL DEFAULT '',
  after_json    TEXT    NOT NULL DEFAULT '',
  source_id     INTEGER,
  restored_at   INTEGER,
  restore_op_id INTEGER,
  created_at    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_link_ops_created ON link_operations(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_link_ops_action  ON link_operations(action, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_link_ops_batch   ON link_operations(batch_id);
CREATE INDEX IF NOT EXISTS idx_link_ops_actor   ON link_operations(actor_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_link_ops_link    ON link_operations(link_id);
-- 同时对已有内置 admin 角色补齐 link:audit / link:restore 权限

-- 007_user_media.sql
CREATE TABLE IF NOT EXISTS user_media (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id    INTEGER NOT NULL REFERENCES users(id),
  media_id   INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  deleted_at INTEGER,
  UNIQUE (user_id, media_id)
);
CREATE INDEX IF NOT EXISTS idx_user_media_user  ON user_media(user_id, deleted_at, id DESC);
CREATE INDEX IF NOT EXISTS idx_user_media_media ON user_media(media_id, deleted_at);
-- 并用 media.created_by 回填历史 user_media 关联

-- 008_forms.sql
-- 表单模板、表单实例、提交记录；fields_json/schema_json 保存包装结构：
-- {"version":1,"rules":[...],"settings":{...}}（form-create 规则 JSON）
CREATE TABLE IF NOT EXISTS form_templates (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  fields_json TEXT NOT NULL DEFAULT '{"version":1,"rules":[],"settings":{}}',
  status INTEGER NOT NULL DEFAULT 1,
  created_by INTEGER REFERENCES users(id),
  updated_by INTEGER REFERENCES users(id),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS forms (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  template_id INTEGER REFERENCES form_templates(id) ON DELETE SET NULL,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  public_id TEXT NOT NULL UNIQUE,
  fields_json TEXT NOT NULL DEFAULT '{"version":1,"rules":[],"settings":{}}',
  version INTEGER NOT NULL DEFAULT 1,
  status INTEGER NOT NULL DEFAULT 0,
  password_hash TEXT NOT NULL DEFAULT '',
  password_version INTEGER NOT NULL DEFAULT 1,
  allow_edit INTEGER NOT NULL DEFAULT 1,
  domain_id INTEGER REFERENCES domains(id) ON DELETE SET NULL,
  link_id INTEGER REFERENCES links(id) ON DELETE SET NULL,
  created_by INTEGER REFERENCES users(id),
  updated_by INTEGER REFERENCES users(id),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS form_submissions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  form_id INTEGER NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
  form_version INTEGER NOT NULL DEFAULT 1,
  schema_json TEXT NOT NULL DEFAULT '{"version":1,"rules":[],"settings":{}}',
  data_json TEXT NOT NULL DEFAULT '{}',
  edit_token_hash TEXT NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1,
  ip TEXT NOT NULL DEFAULT '',
  ua TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
-- 索引：form_templates(status, updated_at)、forms(status, updated_at)/template_id/created_by、
-- form_submissions(form_id, created_at DESC)/(form_id, updated_at DESC)
-- 迁移末尾为已有 admin/operator/viewer 内置角色补充表单权限

-- 009_form_notifications.sql
-- 每个表单最多一份企业微信机器人通知配置；敏感 URL/Secret 存库但不通过普通 JSON 输出。
CREATE TABLE IF NOT EXISTS form_notifications (
  form_id INTEGER PRIMARY KEY REFERENCES forms(id) ON DELETE CASCADE,
  enabled INTEGER NOT NULL DEFAULT 0,
  wecom_webhook_url TEXT NOT NULL DEFAULT '',
  wecom_secret TEXT NOT NULL DEFAULT '',
  notify_on_create INTEGER NOT NULL DEFAULT 1,
  mask_sensitive INTEGER NOT NULL DEFAULT 1,
  hide_location INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
-- 每条新增提交最多一条发送记录（submission_id UNIQUE），失败与手动重试复用并累加 attempts。
CREATE TABLE IF NOT EXISTS form_notification_deliveries (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  form_id INTEGER NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
  submission_id INTEGER NOT NULL UNIQUE REFERENCES form_submissions(id) ON DELETE CASCADE,
  status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','success','failed')),
  attempts INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  response_code INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_form_notification_deliveries_form
  ON form_notification_deliveries(form_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_form_notification_deliveries_status
  ON form_notification_deliveries(status, updated_at DESC);

-- 010_form_template_versions.sql
-- form_templates 增加当前版本号；版本历史保存每个版本的完整快照，删除模板时级联清理。
ALTER TABLE form_templates ADD COLUMN version INTEGER NOT NULL DEFAULT 1;
CREATE TABLE IF NOT EXISTS form_template_versions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  template_id INTEGER NOT NULL REFERENCES form_templates(id) ON DELETE CASCADE,
  version INTEGER NOT NULL,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  fields_json TEXT NOT NULL DEFAULT '{"version":1,"rules":[],"settings":{}}',
  settings_json TEXT NOT NULL DEFAULT '{}',
  status INTEGER NOT NULL DEFAULT 1,
  change_note TEXT NOT NULL DEFAULT '',
  created_by INTEGER REFERENCES users(id),
  created_at INTEGER NOT NULL,
  UNIQUE(template_id, version)
);
CREATE INDEX IF NOT EXISTS idx_form_template_versions_template
  ON form_template_versions(template_id, version DESC);
-- 迁移回填：为每个已有模板写入 v1 快照（change_note='初始版本'，created_by=COALESCE(created_by, updated_by)）
```

约定：

- 时间 unix 秒；前端格式化。
- `username` 用 `COLLATE NOCASE`，`admin` 与 `Admin` 视为同一账号；创建时统一转小写。
- 用户不硬删除（`created_by` 要保留），只停用；停用后所有会话立即失效。
- `links` 唯一键是 `(domain_id, code)`，不是 `code`。
- `visits.domain_id` 冗余存一份，按域名统计不必 join。
- 删域名前必须无链接；默认域名只有在设置新默认后才能删。
- 图片资源全局按 SHA-256 去重（`media.sha256` 唯一）；用户与图片的可见关系在 `user_media`，删除当前账号图片只把 `user_media.deleted_at` 置位（逻辑删除），不删 `media` 行和文件；`cleanup` 只物理删除既无有效用户关联也未被任何链接引用的媒体及其文件；被链接引用的媒体不可清理。
- 链接操作记录（`link_operations`）保存创建/修改/删除/恢复快照；批量创建合并为一条记录，`items_json` 保存明细；只有单条删除可恢复。
- 表单以 `forms.fields_json` 保存 form-create 规则包装 JSON（`version`/`rules`/`settings`）；创建表单时从模板深拷贝快照，提交时在 `form_submissions.schema_json` 再保存一份结构快照。编辑凭证只存 SHA-256 哈希，密码使用 bcrypt 哈希与 `password_version` 失效版本。
- `form_notifications` 按表单唯一保存通知配置（Webhook/Secret 属敏感配置，管理接口只返回 `hasWebhook`/`webhookMasked`/`hasSecret`）；`form_notification_deliveries` 按提交唯一记录发送状态、尝试次数、脱敏后的最后错误与 HTTP 响应码，提交逻辑删除时保留发送记录，仅删除表单（或底层提交行被物理删除）时级联清理。
- 模板版本：`form_templates.version` 为当前版本号；`form_template_versions` 保存每个版本的完整快照（`unique(template_id, version)` + `(template_id, version DESC)` 索引，`fields_json` 与模板列保持相同包装结构，`settings_json` 为 settings 对象副本），`created_by` 记录本次保存/恢复操作人，`change_note` 为版本说明（可空），删除模板时级联清理历史。创建模板写入 v1（未填说明时记为“初始版本”）；PATCH 仅在 `name/description/fields_json/settings_json/status` 实质变化时递增版本并插入快照，无变化不递增也不建版本（响应 `changed=false`）；恢复历史版本总是追加一个新版本（默认说明“恢复自 vN”，可传 `note`），旧版本全部保留，不影响已创建表单的字段快照。乐观锁：更新 PATCH、恢复 POST 请求体与删除 DELETE query 必须携带 `baseVersion`（正整数），存储层在 SQLite 事务内先校验 `baseVersion == 当前 version`，再以 `WHERE id = ? AND version = ?` 条件更新/删除并检查影响行数；同一 `baseVersion` 并发写只有一个成功，其余返回 409 `template_version_conflict`，冲突时回滚事务、模板内容/版本号与历史快照均不改变、不产生跳号或重复快照。
- 全局集成配置与位置门禁（011 迁移）：`app_settings` 为单行表（`CHECK (id = 1)`，启动迁移写入空默认行），保存高德 Web 端 JS API Key / 安全密钥与 S3 桶配置（endpoint/region/bucket/accessKeyId/secretAccessKey/pathPrefix/publicBaseUrl）及 `updated_by`/`updated_at`；`forms.geofence_revision` 在每次表单更新时递增，用于旧位置凭证失效；`form_submissions.location_verification_json` 保存通过位置门禁时的 GCJ-02 坐标、精度、距中心距离、验证/过期时间。`settings:write` 权限仅内置 `admin`/`super_admin` 拥有（迁移为已有内置 admin 补齐，operator/viewer 与自定义角色不变）。
- 提交记录生命周期与操作日志（012 迁移）：`form_submissions` 新增 `deleted_at INTEGER NOT NULL DEFAULT 0`、`deleted_by INTEGER REFERENCES users(id) ON DELETE SET NULL`、`source TEXT NOT NULL DEFAULT 'public'`（`public`/`manual`）、`created_by INTEGER REFERENCES users(id) ON DELETE SET NULL`，并增加 `(form_id, deleted_at, created_at DESC)` 索引；旧提交默认 `deleted_at=0`、`source=public`、创建人/删除人为空且不补写日志。`form_submission_logs` 保存 `form_id`、`submission_id`、`action`（`create/update/delete/restore`）、`actor_type`（`admin/public`）、`actor_id`、`actor_name`、`summary`、`detail_json`、`created_at`，索引 `(submission_id, created_at, id)` 与 `(form_id, created_at, id)`，外键随表单与提交行删除级联清理（逻辑删除不删行因此日志保留）。其中 `actor_name`/`summary`/`detail_json` 纳入加密列清单；修改日志 `detail.changed` 记录字段 `field/label/before/after`，手机号/身份证值脱敏。
- 迁移使用 `embed` + `schema_migrations(version INTEGER PRIMARY KEY, name TEXT, applied_at INTEGER)`，服务启动时按版本差升序执行；每个迁移在独立事务中执行并记录版本，失败回滚且版本不前进。旧版以迁移文件名为 `version` 的 `schema_migrations` 会自动无损转换为整数版本表；已有业务表但无版本表的旧库会按序幂等执行并补齐版本记录。当前已有 `001_rbac` ~ `012_form_submission_lifecycle`。**不要修改已执行的历史迁移，新增迁移按序号追加**；迁移内可用 `UPDATE roles` 为已有内置角色补充权限。

## 6. 接口清单

### 6.1 鉴权与会话

> 配置 `adminPath`（如 `/admin`）后，下列管理端路径实际都挂在 `/<adminPath>` 前缀下，例如 `/admin/auth/login`、`/admin/api/v1/links`、`/admin/_media/{public_id}`；公开填表页 `/form/*` 与探针是例外，固定为根路径。nginx 把 `/<adminPath>/` 与 `/form/` 转发给管理端，其余路径交给短链服务。

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `POST` | `/auth/login` | 匿名 | `{username,password}` → 种 Cookie，返回 `{user,permissions,mustChangePassword}` |
| `POST` | `/auth/logout` | 登录 | 删除当前会话 |
| `GET` | `/auth/me` | 登录 | 当前用户 + 权限 + `mustChangePassword` |
| `POST` | `/auth/password` | 登录 | `{oldPassword,newPassword}`；成功后踢掉其他会话 |

- Cookie：`cob_short_link_sid`，`HttpOnly`、`SameSite=Lax`、`Path` 默认为 `/`，配置 `adminPath` 时为该一级路径、`Max-Age=sessionTTL`；`Secure` 按请求协议自动判断（直连 TLS 或可信代理的 `X-Forwarded-Proto: https`），也可用 `COB_SHORT_LINK_COOKIE_SECURE` 显式覆盖。
- CSRF：所有非 GET 请求要求 `X-Requested-With: fetch`，并校验 `Origin`（缺省时用 `Referer`）与当前请求同源；信任代理时采用 `X-Forwarded-Proto` / `X-Forwarded-Host`。跨站表单无法带自定义头，天然挡住。
- `must_change_password=1` 时，除 `me`/`password`/`logout` 外一律 `403 {code:"password_change_required"}`。

### 6.2 用户与角色（仅超管）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/users` | 分页、`keyword`、`roleId`、`status` |
| `POST` | `/users` | `{username,displayName,roleId,password?}`；不传密码则生成临时密码并回显一次 |
| `PATCH` | `/users/{id}` | 改显示名、角色、状态 |
| `POST` | `/users/{id}/reset-password` | 生成临时密码回显一次，置 `must_change_password=1` |
| `GET` | `/roles` | 角色列表 + 可用权限注册表 |
| `POST` | `/roles` | `{code,name,description,permissions[]}`；code 为 2-32 位小写字母、数字或下划线且以字母开头 |
| `PATCH` | `/roles/{id}` | 可改 name/description/permissions；角色 code 创建后不可改；`super_admin` 不可改权限 |
| `DELETE` | `/roles/{id}` | 有用户引用或 `is_system=1` 时拒绝 |

约束（服务端强制，不只是 UI）：

- 不能改自己的角色/状态，不能停用最后一个超管。
- 内置角色 `super_admin` 不可删、不可改权限；`admin`/`operator`/`viewer` 属于系统角色（`is_system=1`）不可删除，但允许在角色管理中修改名称/说明/权限（`super_admin` 权限固定为通配）。
- 新用户默认 `must_change_password=1`。
- 不提供删除用户接口，只停用。
- `permissions` 必须来自注册表，出现未知 code 直接 400；通配符 `*` 仅限内置超级管理员。

### 6.3 域名

| 方法 | 路径 | 权限 |
| --- | --- | --- |
| `GET` | `/domains` | `domain:read` |
| `POST` | `/domains` | `domain:write` |
| `PATCH` | `/domains/{id}` | `domain:write` |
| `DELETE` | `/domains/{id}` | `domain:write` |
| `POST` | `/domains/{id}/default` | `domain:write` |

- 校验：`host` 小写、不含 scheme/路径/端口；`base_url` 必须是 `http(s)://` 且 host 与 `host` 一致。
- 不支持 IDN（非 ASCII 域名）——明确报错，避免 punycode 与证书不一致。
- 删除前检查链接数；默认域名需先转移默认标记。

### 6.4 链接 / 媒体 / 日志 / 设置

| 方法 | 路径 | 权限 |
| --- | --- | --- |
| `GET` | `/links` | `link:read` |
| `POST` | `/links` | `link:write` |
| `GET` | `/links/{id}` | `link:read` |
| `PATCH` | `/links/{id}` | `link:write` |
| `DELETE` | `/links/{id}` | `link:delete` |
| `POST` | `/links/{id}/status` | `link:write` |
| `GET` | `/links/check?domainId=&code=` | `link:read` |
| `GET` | `/links/{id}/stats` | `link:read` |
| `GET` | `/links/{id}/qrcode?size=512` | `link:read`；仅链接创建人；返回二维码 PNG，size 限制 128-1024 |
| `GET` | `/link-operations` | `link:audit` |
| `GET` | `/link-operations/{id}` | `link:audit` |
| `GET` | `/link-operations/{id}/csv` | `link:audit`；仅创建类操作可导出 |
| `POST` | `/link-operations/{id}/restore` | `link:restore`；仅单条删除记录可恢复 |
| `GET` | `/media` | `media:read`；仅当前账号关联的图片 |
| `POST` | `/media` | `media:write`；按账号每小时限流（默认 5 张），成功后返回签名预览地址 |
| `DELETE` | `/media/{id}` | `media:delete`；仅逻辑删除当前账号关联 |
| `POST` | `/media/cleanup` | `media:delete` |
| `GET` | `/_media/{publicID}` | 匿名但不可枚举，仅 admin 端口；需 `exp`/`sig` 签名 |
| `GET` | `/_media/{publicID}/thumb` | 同上，返回 JPEG 缩略图 |
| `GET` | `/visits` | `visit:read`；按当前账号创建的链接隔离 |
| `POST` | `/visits/clear` | `visit:delete`；仅清空当前账号可见链接的访问日志 |
| `GET` | `/visits/export` | `visit:export`；CSV 导出，带 BOM 与防公式注入转义 |
| `GET` | `/countries` | 登录即可 |
| `GET` | `/ping` | 匿名探针与版本接口；返回 `{status,time,version,buildId}`，`Cache-Control: no-store`；权限脚本按 ping 探针白名单放行 |
| `GET` | `/settings` | `settings:read`；**运行期配置只读**，无 `PUT`，值来自配置文件与环境变量 |
| `GET` | `/crypto/params` | 匿名 `a.public(...)` 公开只读（权限脚本白名单）；返回 `{version:1,keyId,algorithm:"P-256",publicKey}`，`publicKey` 为无填充 base64url 的 65 字节未压缩点，`Cache-Control: no-store`；服务端进程生命周期临时密钥对（重启更换） |
| `GET` | `/settings/runtime` | `settings:read`；**强制应用层加密**：GET 需请求头 `X-Crypto-Key-Id`/`X-Crypto-Client-Pub`，缺头返回 400 `crypto_required`；旧 keyId 返回明文 409 `crypto_key_mismatch`（含当前 keyId）；响应加密信封 `{v:1,nonce,data}` + `X-Content-Encrypted: v1` + `no-store`；解密后返回全局集成配置的非敏感掩码视图（高德 Key/安全密钥、S3 Access Key/Secret 只返回是否已配置与掩码，不返回明文） |
| `PUT` | `/settings/runtime` | `settings:write`（内置仅 admin/super_admin）；**强制应用层加密**：请求体必须为信封 `{v,keyId,clientPub,requestId,ts,nonce,data}`（AAD 绑定 `method/path/keyId/requestId/ts`，±300s + requestId 防重放；明文返回 400 `crypto_required`，重放 409 `crypto_replay`，过期 400 `crypto_expired`，篡改/解密失败 400 `crypto_invalid`）；解密后保存高德 Key/安全密钥与 S3 桶配置，业务/权限错误响应同样加密返回并保留状态码；非敏感字段用指针区分省略（保持原值）与空字符串（清除），敏感字段留空不覆盖已保存明文并支持 `clear*` 显式清除；校验长度、http/https URL（endpoint 可带路径，publicBaseUrl 不带路径/query/fragment）、S3 任一字段非空时 Endpoint/Region/Bucket/Access Key ID/Secret Access Key 必须齐全（整组留空合法）；返回加密后的更新掩码视图 |
| `GET` | `/settings/amap` | 登录且拥有 `form:write` 或 `form:template:write` 或 `settings:write`；**强制应用层加密**（同 GET runtime 请求头与响应信封）；解密后返回 `{configured,jsApiKey,securityJsCode,jsApiVersion}` 明文供管理端地图选点弹窗动态加载高德 JS API 2.0；只读/未登录 403/401（加密响应）；两者未同时配置时返回 `configured:false` 与空字符串；明文不写日志 |
| `GET` | `/server/status` | `settings:read`；返回规范化版本、构建标识 `buildId`、构建时间、运行时长、DB/geo 就绪状态等 |

- `POST /links` 支持 `codeLength`（4-32，默认取配置 `codeLength`）与 `count`（1-100）。`count > 1` 时不能指定 `code`，整批链接与操作记录在同一事务内写入。
- 链接列表、详情、统计、二维码及修改/删除/启停操作均按 `links.created_by` 隔离：每个账号只能看到/操作自己创建的链接（管理员也受此限制）；没有创建链接的角色（如 viewer）列表为空。访问日志同样按关联链接的 `created_by` 过滤。
- 链接操作记录（`link-operations`）是全局审计视图，不按创建人隔离，仅持有 `link:audit` 的角色（内置仅管理员/超管）可查看；恢复操作需要 `link:restore`，恢复后的链接 `created_by` 记为执行恢复的当前账号。
- 批量创建合并为一条操作记录，明细保存在 `items`；CSV 导出使用创建时的快照，不受后续删除影响。
- 单条删除会保存完整快照。恢复时重新校验域名、图片和短码；短码已被占用、原记录已恢复过或来源不属于当前账号时会明确拒绝，不覆盖现有数据。
- 媒体预览签名使用 HMAC-SHA256 绑定 `publicID`、是否缩略图与过期时间；默认 1 小时有效，签名错误/过期按 404 处理。上传配额按进程内维护，重启后重置；只有成功上传才消耗配额，失败会归还。

### 6.5 short 端口（:8081）

| 路由 | 行为 |
| --- | --- |
| `GET /{code}` | 按 `Host` 选域名 → 查 `(domain_id, code)`；通过则 302 / 图片字节；停用/过期/图片丢失返回 `410 Gone`；未知短码 404；国家/地区不符返回 `blockedStatus`（默认 404，可配 403） |
| `HEAD /{code}` | 同上，不写 body |
| `GET /healthz` | 200 |
| `GET /readyz` | DB ping，失败 503 |
| 非 GET/HEAD 请求 | 405 Method Not Allowed |
| 其他未知路径 | 404 |

- 未知 `Host`：默认 404；`allowUnknownHost=true` 时回退到默认域名（仅本地调试）。
- 短码大小写敏感；`Host` 大小写不敏感。
- 302/图片响应头：`ETag`（图片）、`Cache-Control: public, max-age=300`、`X-Content-Type-Options: nosniff`；410 响应带 `Cache-Control: no-store`。
- 国家/地区拦截为 2xx 之外错误响应时带 `Cache-Control: no-store` 和 `nosniff`，访问日志记录 `blocked`、对应状态码、国家信息。

### 6.6 表单管理接口（`/api/v1`，需登录与权限）

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/form-templates` | `form:template:read` | 分页、`keyword`、`status`；返回 `items/total/page/pageSize`，模板含当前 `version` |
| `POST` | `/form-templates` | `form:template:write` | `{name,description,schema,status?,changeNote?}`；`schema` 为 `{version,rules,settings}`，创建无需 `baseVersion`，创建 v1 并生成 v1 快照（未传 `changeNote` 记“初始版本”），返回 `{template}` |
| `GET` | `/form-templates/{id}` | `form:template:read` | 模板详情（含 `version`、`schema.rules/settings`） |
| `PATCH` | `/form-templates/{id}` | `form:template:write` | 支持局部更新 name/description/schema/status 与 `changeNote?`（≤200 字符），请求体必填 `baseVersion`（正整数）；仅实质内容变化时 `version+1` 并生成快照，返回 `{template, changed}`（无变化且 `baseVersion` 正确时 `changed=false` 且版本不变）；缺失/非法 `baseVersion` 400，版本不匹配 409 `template_version_conflict` |
| `DELETE` | `/form-templates/{id}?baseVersion=N` | `form:template:write` | 必填查询参数 `baseVersion`（正整数，缺失/非法 400）；未被表单引用且版本匹配才可删除，版本不匹配返回 409 `template_version_conflict` 且模板与历史保留；被引用返回 409 `in_use`；删除时级联清理版本历史 |
| `GET` | `/form-templates/{id}/versions` | `form:template:read` | 版本历史摘要（按 `version DESC`）：`items[]` 含 `version/changeNote/createdBy/createdByName/createdAt/fieldCount/current`，另返回 `total/currentVersion` |
| `GET` | `/form-templates/{id}/versions/{version}` | `form:template:read` | 指定版本完整快照：`name/description/schema(rules/settings)/status/changeNote/createdBy/createdByName/createdAt`；版本不存在 404 |
| `POST` | `/form-templates/{id}/versions/{version}/restore` | `form:template:write` | 请求体必填 `baseVersion`（正整数，缺失/非法 400），可选 `{note}` ≤200 字符；版本匹配时恢复历史版本内容并追加新版本（`version+1`，默认说明“恢复自 vN”；即使内容相同也生成新版本记录恢复审计），旧历史全部保留，不影响已创建表单；版本不匹配返回 409 `template_version_conflict` 且不生成新版本；返回 `{template}`；版本不存在 404 |
| `GET` | `/forms` | `form:read` | 分页、`keyword`、`status`、`templateId`；返回 `publicUrl`、`hasPassword`、`passwordEnabled`、`linkId`、`shortUrl`、`domain` 等展示字段 |
| `POST` | `/forms` | `form:write`；`createShortLink` 时额外需 `link:write` | 支持 `templateId`（深拷贝模板规则快照）或自定义 `schema`；`password` 可选（bcrypt，不回显）；可选 `createShortLink:true` + `domainId` 创建指向公开页的跳转短链，回写 `link_id/domain_id` 并写短链创建操作日志，短链创建/回写失败回滚表单；返回 `{form}`（不含 `passwordHash`） |
| `GET` | `/forms/{id}` | `form:read` | 表单详情（`schema`、`publicId`、`hasPassword`、`passwordEnabled`、`publicUrl`、`linkId`、`shortUrl`、`domain`、`passwordVersion` 等） |
| `GET` | `/forms/{id}/qrcode?size=512` | `form:read` | 返回表单二维码 PNG，`size` 限制 128-1024（默认 512）；优先编码有效关联短链（`status=1` 且 `mode=redirect` 且 `shortUrl` 非空），否则编码公开页地址；与链接二维码共享 PNG helper；表单停用后仍可生成，删除后 404 |
| `PATCH` | `/forms/{id}` | `form:write` | 局部更新 name/description/schema/status/allowEdit/domainId/linkId；规则实际变化时 `version+1`；每次更新递增 `geofence_revision` 使旧位置验证凭证失效；`schema.settings.geofence` 非法返回 400；返回展示字段 |
| `DELETE` | `/forms/{id}` | `form:write` | 删除表单并级联删除提交记录与关联短链（短链删除会写操作日志，短链已不存在则忽略）；停用表单只影响公开访问（公开页 410，短链保留） |
| `PUT` | `/forms/{id}/password` | `form:write` | `{password}` 设置/修改密码（6-72 字节），`password_version+1`；响应不含密码/哈希 |
| `DELETE` | `/forms/{id}/password` | `form:write` | 清除密码，`password_version+1`；旧访问 Cookie 失效 |
| `GET` | `/forms/{id}/notification` | `form:write` | 返回脱敏后的企业微信通知配置：`enabled`、`hasWebhook`、`webhookMasked`、`hasSecret`、`maskSensitive`、`hideLocation`、`notifyOnCreate`、`updatedAt`；不含完整 Webhook/Secret |
| `PUT` | `/forms/{id}/notification` | `form:write` | `{enabled, webhookUrl?, secret?, clearWebhook?, clearSecret?, maskSensitive?, hideLocation?}`；`webhookUrl`/`secret` 为空保持原值，显式清除标记才清空；Webhook 仅允许 `https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...`（key 6-256 位 `[A-Za-z0-9_-]`，URL ≤512 字节），启用时必须有 Webhook；返回脱敏配置 |
| `POST` | `/forms/{id}/notification/test` | `form:write` | 使用已保存配置同步发送测试 Markdown 消息（允许未启用但已配置 Webhook 时测试）；返回 `{ok,message?,error?,responseCode?}`，失败原因脱敏且不泄露 URL/Secret |
| `GET` | `/forms/{id}/submissions` | `form:submission:read` | 分页、`keyword`、`status`（`active` 默认仅未删除 / `deleted` 仅已删除 / `all` 全部，非法 400）、`from`、`to`；字段数据在 `items[].data`，返回 `source`/`createdBy`/`createdByName`/`deletedAt`/`deletedBy`/`deletedByName` 等字段，不返回 `editTokenHash`；关键字搜索在解密后的当前状态内过滤，总数与分页一致 |
| `POST` | `/forms/{id}/submissions` | `form:write` + **表单创建者** | 手动录入：请求体 `{data, notify?}`（`notify` 默认 false），仅 `forms.created_by == 当前用户` 可操作（非创建者含管理员/超管均 403，创建人为空无人可操作）；按表单当前字段规则完整校验并保存当前 schema 快照/版本，写入 `source=manual`、`created_by`、IP/UA 与 `create` 日志（actor=管理员用户名，summary“手动录入”）；`notify=true` 且表单企微通知启用时异步入队（false 不触发不建发送记录）；成功 201 返回 `{submission}` 不泄露编辑凭证/密码 |
| `GET` | `/forms/{id}/submissions/export.xlsx` | `form:submission:read` | 支持 `status=active/deleted/all`（默认 `active`，非法 400）按状态过滤导出（不分页）为流式 XLSX：固定列 `提交时间/最后更新时间/修改次数` + 当前字段顺序列 + 历史快照已删除字段（标注“（历史）”）；按每条提交 schema 快照映射选项/开关/多选/定位，时间按 Asia/Shanghai，文本防公式注入；空记录仅表头；`Content-Disposition` 使用 `filename*=UTF-8''` 中文文件名；viewer 403，运营/管理员可用 |
| `GET` | `/forms/{id}/submissions/{sid}` | `form:submission:read` | 提交详情（含 schema 快照/data/revision/IP/UA/来源/删除信息，启用 geofence 表单含 `locationVerification` 验证坐标/精度/距离/时间），不返回 `editTokenHash`；已逻辑删除记录仍可查；附带 `notification` 发送记录（未触发通知时为 `null`） |
| `GET` | `/forms/{id}/submissions/{sid}/logs` | `form:submission:read` | 返回提交记录全部操作日志（按 `created_at, id` 正序，`{items,total,order:"asc"}`），含 `action`、`actorType`、`actorName`、`summary`、`detail`（修改前后值已脱敏）、`createdAt`；已删除记录可查；旧数据无日志返回空数组；提交不存在 404 |
| `DELETE` | `/forms/{id}/submissions/{sid}` | `form:submission:delete` | 逻辑删除提交记录（设置 `deleted_at/deleted_by`，不物理删行与通知记录），写 `delete` 日志、不触发通知；已删除再次删除返回 409；删除后公开 GET/PATCH 即使持原 editToken 也返回 404，管理端详情/日志仍可查；操作者无权时 403（不额外限制创建者） |
| `POST` | `/forms/{id}/submissions/{sid}/restore` | `form:write` + **表单创建者** | 恢复已逻辑删除记录：仅 `forms.created_by == 当前用户` 可操作（非创建者含管理员/超管均 403），未删除记录返回 409 明确提示；清空 `deleted_at/deleted_by` 并写 `restore` 日志，返回 `{submission}`；恢复后公开接口按原 editToken/schema 规则恢复可用 |
| `POST` | `/forms/{id}/submissions/{sid}/notification/retry` | `form:write` | 对失败通知记录同步重试一次并复用同一记录 `attempts+1`；已成功/进行中、表单停用、提交已逻辑删除、通知未启用或未找到记录返回清晰错误（404/400） |

- 模板版本权限：版本列表/详情沿用 `form:template:read`（viewer/operator/admin/super_admin 可读，未登录 401）；创建/更新/恢复/删除需 `form:template:write`（内置角色中仅 admin/super_admin 拥有，operator/viewer 更新、删除、恢复均返回 403）；恢复操作记录当前操作人为新版本 `created_by`。
- 模板乐观锁 409 错误结构：统一返回 HTTP 409 `{"error":"模板已被其他操作更新，请刷新后重试","code":"template_version_conflict","current":{"templateId":1,"currentVersion":2,"updatedBy":1,"updatedByName":"操作人显示名","updatedAt":1767000000,"changeNote":"版本说明"}}`；`updatedByName` 取 `display_name` 回退 `username`，`changeNote` 取当前版本快照说明，不含密码、会话、token 等敏感信息。PATCH/DELETE/恢复在事务内校验 `baseVersion` 失败或作用行数为 0 时返回该结构；冲突不修改模板、不写入版本历史、不跳号，删除冲突保留模板与历史，恢复冲突不生成新版本；无冲突但内容无变化保持 `changed=false`（仍要求 `baseVersion` 匹配）。删除被表单引用时仍返回 409 `in_use`（版本匹配后检查）。
- 表单公开页地址：`publicBaseURL + /form/{publicId}`（`publicBaseURL` 可含路径前缀，自动去尾斜杠）；`publicBaseURL` 留空时使用请求 `scheme + Host` 推断，`trustProxy=true` 时采用 `X-Forwarded-Proto` / `X-Forwarded-Host`，非法 Host（含 `/`、`\`、空白）拒绝推断。
- `POST /forms` 生成短链时复用 `shortlink.Service.Create`：必须提供 `domainId` 且域名存在（由短链服务校验），以表单名称作为短链标题，目标地址为公开页地址；若 `linkId` 同时传入或无法确定公开基础地址则返回 400。失败回滚刚创建的表单，不留下半完成表单或短链日志。
- 表单二维码内容优先使用有效关联短链；若短链已停用、删除或非跳转类型，则回退公开页地址。管理端列表/详情/创建/更新/密码接口响应都不泄露密码哈希；创建短链权限在 `form:write` 基础上额外校验 `link:write`。
- 隐藏定位字段（`type=hidden_location`）为非必填字段，schema 白名单新增 `props.allowManual`（布尔，默认 true），`props.precision`（0-10 整数，默认 6 位小数，与 `validateProps` 一致）；`validate` 中 `required:true` 被拒绝。提交对象允许 `source=browser/manual`（必须同时带合法 `lat`/`lng`）与降级来源 `denied/unavailable/timeout/unsupported`（可不带坐标且绝不接受编造坐标）；经纬度按字段精度四舍五入，`accuracy` 保留 2 位小数、限制 0-1000000，`capturedAt` 为整数秒。
- 表单主题通过 `settings.theme` 持久化，schema 白名单仅允许 `^[a-z][a-z0-9_-]{0,31}$`；模板创建表单时复制完整 settings 快照；旧模板无 `theme` 时前端回退默认蓝主题。公开 GET 在密码未解锁时额外返回非敏感 `theme` 字段供密码页保持主题一致，仍绝不返回 `rules`/`schema`/完整 `settings`。
- 企业微信通知：仅管理端 `form:write` 可读写配置/测试/手动重试；发送配置与运行时均校验 Webhook `https + qyapi.weixin.qq.com + /cgi-bin/webhook/send + 单个合法 key`，HTTP 客户端禁止重定向防 SSRF。公开新增提交成功后在 `form.Service.CreateSubmission` 内检查启用配置并创建唯一 `pending` 发送记录，非阻塞入有界队列（2 worker、容量 128）；worker 使用最长 10 秒超时的 HTTP 请求、最多 3 次总尝试（初始 + 2 次指数退避）并逐次累计 attempts，成功/失败写回记录；修改提交不会调用通知，停用/删除表单不发送（已删除时发送记录随外键级联清理）；服务优雅关闭时关闭队列并等待已入队任务处理完成。加签按官方算法 `HMAC-SHA256(key=secret, msg=timestamp+"\n"+secret)` 后 Base64 并 URL 编码追加 `timestamp`/`sign`；无 Secret 不加签。错误与 `last_error` 统一清除 URL、key、secret 并限长 300/500 字符。Markdown 摘要包含表单名、提交时间与按快照顺序的字段 label/value：选项映射文字标签、多选用“、”连接、开关自定义文案或 是/否、定位使用与前端一致的“纬度/经度/±精度米/来源”或降级状态；`mask_sensitive=true` 时手机号保留前 3 后 4（`138****8000`）、身份证保留前 3 后 4 中间星号；`hide_location=true` 时完全省略定位字段；超过企微 4096 字节时按 UTF-8 安全截断并追加“请登录 CobShortLink 后台查看完整提交记录”；不包含公开链接、editToken 或密码。测试消息不写发送记录。
- 提交记录生命周期与日志：`internal/form/submission_lifecycle.go` 实现手动录入/恢复/日志与修改摘要；手动录入与恢复强制校验表单创建者（`created_by` 为空无人可操作），删除不改动 `form:submission:delete` 权限矩阵；修改日志通过比较规范化前后数据记录 `detail.changed`（规则顺序 + 额外字段排序），手机号/身份证使用与通知一致的脱敏函数；公开提交创建/修改与删除/恢复/再删除/再恢复均在同一事务内与业务写入一并落日志，保证顺序与完整性。
- 提交记录 XLSX 导出：`BuildSubmissionsWorkbook`/`BuildSubmissionsWorkbookWithStatus` 在领域层用 `excelize/v2` StreamWriter 生成（列宽在首行前设置），默认仅导出 `active` 正常记录，支持 `deleted`/`all` 状态；表头固定三列 + 当前 `form.Schema.Rules` 字段顺序列（含隐藏定位），再扫描所选记录快照追加当前已不存在的历史字段并标注“（历史）”；行按提交 `created_at ASC, id ASC` 输出，时间固定按 Asia/Shanghai（UTC+8）格式化 `YYYY-MM-DD HH:MM:SS`；每个字段优先用该提交快照规则格式化（选项文字、多选“、”连接、开关文案或是否、定位/降级），缺失字段留空；所有文本单元以 `= + - @`、制表符、回车或控制字符开头时前置单引号 `'` 防 Excel 公式注入；`Content-Disposition` 同时给出 ASCII 回退 `filename="form-{id}-submissions.xlsx"` 与 `filename*=UTF-8''<url.PathEscape(文件名)>`，文件名格式 `{表单名称}-提交记录-{yyyyMMdd-HHmmss}.xlsx`（名称中的路径/非法字符替换为下划线并限 80 字符）。位置验证信息在管理端提交详情展示，本期 XLSX 列保持不变以免影响现有导出格式。
- 位置范围限制（`settings.geofence`）：表单设置 JSON 新增白名单字段 `settings.geofence`，结构 `{enabled:boolean, centerLat, centerLng, centerName?, centerAddress?, radiusMeters, maxAccuracyMeters}`；中心坐标为 GCJ-02。`enabled=true` 时必填合法 `centerLat`（-90~90）/`centerLng`（-180~180）/`radiusMeters`（10-100000），`maxAccuracyMeters`（10-2000，缺省默认 100）；`centerName` ≤200 字符、`centerAddress` ≤500 字符；`enabled=false` 时也校验已提供的字段；未知字段/类型或范围非法返回 400 `invalid_argument`。旧表单无 geofence 默认关闭；模板创建表单深拷贝 settings 时透传 geofence 与主题等现有 settings。管理端表单编辑弹框提供开关、中心点名称/地址与经纬度、半径、最大精度与「地图选点」弹窗：弹窗打开时才按需读取 `/api/v1/settings/amap` 并动态加载高德 JS API 2.0（脚本加载前设置 `window._AMapSecurityConfig.securityJsCode`，需在高德控制台为该 Web 端 Key 配置域名白名单），支持地名/POI 搜索（AutoComplete/PlaceSearch）、地图点选与标记拖动、圆形半径预览、使用浏览器当前位置（WGS84→GCJ-02 转换）以及未配置 Key 时提示前往系统设置并回退手动输入 GCJ-02 经纬度。
- 坐标转换与距离：`internal/geo/coord.go` 提供标准 `WGS84ToGCJ02`、`GCJ02ToWGS84`（迭代反算）与 `HaversineMeters`（地球半径 6371000 米）；前端 `src/utils/geo.ts` 使用同一算法实现 `wgs84ToGcj02`/`gcj02ToWgs84`/`haversineMeters`。境外坐标不做 GCJ-02 偏移；后端位置验证将浏览器上传的 WGS84 经纬度转为 GCJ-02 后与表单中心点计算球面距离。
- 表单客户端限制（`settings.clientRestriction`）：表单设置 JSON 新增白名单字段，结构 `{enabled:boolean, allowed:["weixin","douyin"]}`；`allowed` 仅允许 `weixin`/`douyin` 且去重（保持首次出现顺序），`enabled=true` 时 `allowed` 必须非空，未知字段/类型错误或非法客户端返回 400 `invalid_argument`；关闭、缺省及旧表单/旧模板默认不限制。模板创建/更新与表单创建/更新/详情完整透传并回显，模板创建表单深拷贝 settings 时复制该配置，表单 PATCH 沿用现有 schema 比较与 `version+1` 逻辑（相同规则不重复递增）。UA 识别大小写不敏感：微信内置浏览器匹配 `MicroMessenger`；抖音内置浏览器匹配 `aweme`（如 `aweme_`）、`ToutiaoMicroApp`、`BytedanceWebview`、`douyin`；普通浏览器/空 UA 不匹配。管理端「编辑表单」弹框新增「客户端限制」卡片（拆分为 `web/src/components/ClientRestrictionCard.vue`，状态规范化/写回逻辑复用 `web/src/utils/clientRestriction.ts`；开关与微信/抖音复选；关闭或启用但未勾选任何客户端时按不限制保存 `enabled:false, allowed:[]`），并说明仅对扫码打开公开表单页面的浏览器 User-Agent 生效。管理端接口示例：`PATCH /forms/{id}` 请求 `schema.settings.clientRestriction={enabled:true,allowed:["weixin","douyin"]}`。

### 6.7 公开表单接口（匿名，显式 `a.public(...)` 包装）

公开路由位于 `/api/v1/public/forms/` 下，**不加载 Session、不要求登录/权限**，仍经过 `withAdminPath` 与全局 CSRF/同源校验（前端使用 `fetch` 携带 `X-Requested-With: fetch`）；`/api/v1/public/forms/` 是 `scripts/check-permissions.sh` 唯一允许的 `a.public` 路径白名单。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/public/forms/{publicId}` | 停用 410（`form_unavailable`）、未知/已删除 404；客户端限制启用且 User-Agent 不匹配时最先返回 403 `client_restricted`（`allowedClients`、`allowedLabels`、可选 `theme`，不返回任何字段/设置/门禁信息）。通过后始终返回 `publicId/name/title/description/passwordRequired`，配置了主题时额外返回非敏感 `theme`。门禁顺序：先密码（未验证只返回 `passwordRequired:true`/提示/主题，不返回规则与完整 settings）→ 再位置（启用 geofence 且无有效定位凭证时返回 `locationRequired:true`、非敏感 `location:{centerName,centerAddress,radiusMeters,maxAccuracyMeters}` 与主题，不返回 `rules/settings/schema/version/allowEdit/formVersion/schemaVersion`，也不返回中心精确坐标）→ 最后返回 `version/formVersion/schemaVersion/allowEdit/rules/settings/schema` 与 `locationRequired:false` |
| `POST` | `/public/forms/{publicId}/verify-password` | `{password}`；bcrypt 校验；按 IP+表单统计失败，达到上限返回 429 `rate_limited`；错误返回 401 `invalid_credentials`；成功下发 `cob_form_access` Cookie（HttpOnly、SameSite=Lax、按请求协议 Secure、Path 包含 adminPath 与 publicId、有效期 `formAccessTTLMinutes`）；Cookie 使用 HMAC-SHA256 签名，绑定 publicId、`password_version`、过期时间 |
| `POST` | `/public/forms/{publicId}/verify-location` | 匿名公开路由（`a.public`，保留 CSRF/同源与 no-store）；有密码表单需先有有效访问 Cookie（否则 403 `form_password_required`）；表单未启用 geofence 返回 400。请求体 `{latitude,longitude,accuracy,capturedAt?}`（浏览器 WGS84，纬度 -90~90、经度 -180~180、accuracy>0）；缺失/非法返回 400 `invalid_argument`；按 IP+表单限流（每分钟 12 次尝试）超限 429 `rate_limited`；`accuracy > maxAccuracyMeters` 返回 422 `location_accuracy_too_low`（error `data` 仅含 `accuracyMeters/maxAccuracyMeters`）；服务端 WGS84→GCJ-02 后 haversine 距离 `> radiusMeters` 返回 422 `location_out_of_range`（`data` 仅含 `distanceMeters/radiusMeters`，不泄露中心精确坐标）；成功签发 `cob_form_location` Cookie（HttpOnly、SameSite=Lax、按协议 Secure、Path 含 adminPath 与 publicId、30 分钟有效），HMAC 签名绑定 publicId + geofence 配置与 `geofence_revision` 指纹 + 过期时间，并返回 `{ok,verified,locationRequired:false,distanceMeters,radiusMeters,accuracyMeters,maxAccuracyMeters,verifiedAt,expiresAt,centerName}`；配置变更或重存表单（`geofence_revision` 递增）后旧凭证自动失效；停用/删除表单返回 410/404 |
| `POST` | `/public/forms/{publicId}/submissions` | 请求体 `{data:{...}}`（最大 256KB）；有密码时必须带有效访问 Cookie（否则 403 `form_password_required`）；启用 geofence 时必须带有效 `cob_form_location` 凭证（缺失/过期/配置变更返回 403 `location_verification_required`）；提交记录保存 `locationVerification`（GCJ-02 验证坐标、精度、距离、验证与过期时间）供后台审计，公开响应不暴露该审计字段；按 IP+表单提交限流；成功 201 返回 `{submission, editToken}`（`editToken` 仅本次明文返回，DB 存 SHA-256 哈希） |
| `GET` | `/public/forms/{publicId}/submissions/{sid}` | 需请求头 `X-Edit-Token`；有密码表单同时要求有效访问 Cookie；错误/缺失 token 或跨表单访问 404；返回 schema 快照、data、revision、createdAt/updatedAt |
| `PATCH` | `/public/forms/{publicId}/submissions/{sid}` | 需 `X-Edit-Token`；有密码表单需有效访问 Cookie；启用 geofence 时同样必须带有效位置验证凭证（否则 403 `location_verification_required`，前端保留草稿引导重新验证）；表单启用且 `allow_edit=1` 才允许；按提交时的 schema 快照校验数据；`revision+1`、更新验证信息与 `updated_at`；停用/删除返回 410/404 |

- 公开接口响应统一 `Cache-Control: no-store`；日志只记录方法/路径/状态/IP，不记录请求体、密码或表单 PII。
- 公开接口客户端限制：所有 `/api/v1/public/forms/{publicId}*` 路由（GET 表单、verify-password、verify-location、submissions 创建、提交记录 GET/PATCH）在加载表单并确认启用后，都会在密码/位置验证与其他业务校验之前执行客户端限制校验；未启用直接放行。启用且请求 `User-Agent` 不匹配任一 `allowed` 客户端时统一返回 403 `{"error":"请在微信或抖音中打开该表单","code":"client_restricted","allowedClients":["weixin","douyin"],"data":{"allowedClients":["weixin","douyin"],"allowedLabels":["微信","抖音"],"theme":"可选表单主题"}}`，不返回 `rules/settings/schema`、字段定义或任何提交数据。不存在/已删除表单仍先返回 404，停用表单仍返回 410（不泄露配置）；`client_restricted` 优先于密码/位置门禁（不会先返回 `form_password_required`/`location_verification_required`）。
- 公开页客户端受限提示：`web/src/public/PublicForm.vue` 识别 403 `client_restricted` 后切换到独立组件 `web/src/public/ClientRestrictedNotice.vue`（错误解析/标题生成复用 `web/src/utils/clientRestriction.ts`，复用 Vant 卡片、表单主题 CSS 变量、安全区与 375px 适配），按 `allowedLabels` 显示「请在微信中打开」/「请在抖音中打开」/「请在微信或抖音中打开」并提示在对应客户端扫码打开；不渲染任何表单字段、密码输入或定位入口，也不发起提交。微信/抖音内置浏览器 UA 下仍按原密码、定位、填写、提交、修改流程正常使用。
- 客户端限制安全边界：UA 由浏览器上报，可被伪造或篡改（包括桌面浏览器开发者工具自定义 UA），因此客户端限制只用于正常用户的使用范围限制与客户端体验门槛，不是强安全认证，不能替代密码、位置门禁或服务端权限控制。
- 密码表单修改密码后 `password_version` 变化，旧 Cookie 立即失效；旧的 edit token 仍绑定提交记录，但再次访问/修改前需用新密码重新验证 Cookie。
- 公开表单 Cookie 签名密钥：优先 `COB_SHORT_LINK_FORM_SIGNING_KEY`，其次复用 `COB_SHORT_LINK_MEDIA_SIGNING_KEY`，都未配置时启动随机生成（重启后旧 Cookie 失效，需要重新输入表单密码）。
- 公开移动端填表页路径为管理端域名根路径 `/form/{publicId}`（不带 `adminPath` 前缀），由 Go 管理端口 SPA fallback 提供；页面资源与公开 API 仍按管理端前缀加载。前端按路径选择独立公开入口（`src/public/main.ts`，加载 Vant + `@form-create/vant`），不加载 Element Plus、表单设计器或后台路由/鉴权代码；`meta.public` 页面不要求登录或管理权限，`meta.guestOnly` 仅用于登录页的已登录跳转。公开页主题通过 `document.documentElement` 的 `data-form-theme` 与 `--form-*`/`--van-*` CSS 变量应用到整页及 teleport 弹层/toast，卸载时移除属性。
- 表单公开链接、关联短链目标与二维码内容由 `publicBaseURL`（或请求推断地址）生成；公开页对外地址与实际填写的 Host 不一致时应在部署配置中固定 `COB_SHORT_LINK_PUBLIC_BASE_URL`。
- 公开填表页字段布局与设计器手机预览共用 `src/styles/formFields.css`（容器 class `.cob-form-fields`，间距挂在 `@form-create/vant` 的 `.fc-form-col` 上，桌面 14px、≤760px 12px；字段卡片统一圆角/内边距/错误提示间距，公开页移动端标签 14px、输入 16px），仅作用于该命名空间，不影响后台其他页面。
- 位置范围门禁与安全边界：公开页仅使用标准浏览器 `navigator.geolocation`（不接微信 JS-SDK），需要 HTTPS（localhost 开发例外）；拒绝授权/超时/不支持/非安全上下文均给出可重试中文提示且不展示表单字段，无法通过隐藏定位字段手动填坐标绕过门禁（隐藏定位字段采集继续工作，与门禁定位互不替代）。服务端签发的位置凭证使用与表单访问令牌相同的 HMAC 密钥但独立用途域 `form-location-v1|`，Cookie `cob_form_location` 与密码 Cookie 独立；修改密码不一定影响位置凭证，改变 geofence 配置或重存表单会递增 `geofence_revision` 使旧凭证失效。**安全边界**：网页/浏览器定位由客户端上报，无法从技术上防止恶意用户伪造 GPS 坐标或直接伪造 HTTP 请求；该门禁用于正常填写者的位置范围约束与审计记录，不等同于可信硬件定位或强身份认证。公开页填写过程中若提交返回 `location_verification_required`，前端提示凭证过期并保留已填草稿（PRG 同页状态），重新验证成功后自动恢复表单内容；修改填写的同一流程也适用。

## 7. 关键实现约定

### 7.1 短码

- 自动生成长度取配置 `codeLength`（默认 7，可配 4-32），字符集 `[0-9a-zA-Z]`；批量创建时可在请求中指定 `codeLength`（4-32）。
- 自定义码必须匹配 `^[0-9A-Za-z_-]{3,32}$`，且不能命中保留字：`_media`、`healthz`、`readyz`、`api`、`assets`、`auth`、`favicon.ico`、`robots.txt`；也不能与 `adminPath`（去掉 `/` 后，不区分大小写）相同。
- 同域名内冲突会重试（外层最多 3 轮，每轮生成最多尝试 10 次）；不同域名可用同一短码。

### 7.2 目标 URL

只允许 `http`/`https`；host 非空；≤2048；拒绝 `javascript:`/`data:`/`file:`/`vbscript:`。

### 7.3 客户端 IP 提取

```text
1. remote = host(RemoteAddr)，去端口/去 []
2. remote 不在 trustedProxies 且未开 trustAll → 忽略头
3. 依次读 clientIPHeaders（默认 X-Real-IP、X-Forwarded-For）
   取第一个值 → 按 "," 取最左段 → trim/去端口/::ffff: 归一 → ParseAddr
4. 全失败 → remote；remote 也空 → ("", "none")
```

- 默认信任：回环 + 私网 + `fc00::/7` + `fe80::/10`（k3s `10.42/16` 已覆盖）。
- 只信任第一跳代理，不无限回溯。
- **空 IP 不报错**：`ip_source="none"`，照常响应，`slog.Warn` 每分钟最多 1 条。
- 空 IP 跳过 geo；配了白名单则走 `unknownCountryPolicy`。

### 7.4 国家/地区白名单

```text
LAN（私网/回环） → allowLAN ? 放行 : 拒绝（不参与白名单）
ip2region 命中     → country=中国, code=CN
未知/库未加载/空IP → unknownCountryPolicy（默认 deny，仅白名单非空时生效）
```

- 白名单空 = 不限；仍会在地址库可用时查询并记录国家，便于访问日志展示。
- 港澳台是 `HK`/`MO`/`TW`；UI 预设：仅中国大陆 / 大中华区 / 自定义。
- 被拦默认 404，可配 403；记 `blocked` + 国家。
- 内网 IP 记录为“局域网 / LAN”，不参与国家白名单匹配。

### 7.5 图片

1. 仅 `media:write` 可上传；处理器内再校验一次权限，并要求 CSRF 标记与同源 Origin。
2. `MaxBytesReader` + `maxUploadMB`（默认 10，可配 1-100）限制总大小；multipart 只把 1MB 放内存，其余落临时文件并在请求结束时清理。
3. `DecodeConfig` 只收 png/jpeg/gif/webp，拒 SVG；像素 ≤ 5000 万、单边 ≤ 12000，避免极端长条图撑爆缩略图内存。
4. 解码与缩略图生成串行执行；缩略图按 `thumbWidth`（默认 480，可配 16-2048）等比缩放且最长边 ≤ 2048，输出 JPEG（质量 85）。
5. 原子落盘 `<mediaDir>/YYYY/MM/DD/<16位随机base62>.<ext>` + `<mediaDir>/thumbs/<id>.jpg`。
6. 写 `media` 行（`sha256` 唯一）与 `user_media` 关联：相同图片多个用户上传时 `media` 不新增，只补关联；同一用户重复上传不会重复建关联。
7. 管理端预览 `/_media/{publicID}?exp=...&sig=...` 与缩略图 `/_media/{publicID}/thumb`：HMAC-SHA256 签名绑定 `publicID`、原图/缩略图与过期时间，默认 1 小时；无签名或签名错误返回 404。公开面不暴露该路由。
8. 每个账号每小时最多成功上传 `uploadLimitPerHour` 张（默认 5，0 为不限）；失败上传会归还配额。计数在进程内维护，重启后重置。
9. `GET /api/v1/media` 只列当前账号有效关联的图片；图片选择器同样只显示自己的图片。
10. `DELETE /api/v1/media/{id}` 只把 `user_media.deleted_at` 置为当前时间，不删除 `media` 行和文件；已引用该图的短链继续正常访问。
11. `cleanup` 只物理删除既无有效用户关联、也未被链接引用的图片及其文件。

### 7.6 账号、角色与权限

**权限注册表**（唯一真源，前后端都从 `/auth/me` 与 `/roles` 拿）：

```text
link:read    link:write    link:delete    link:audit    link:restore
media:read   media:write   media:delete
visit:read   visit:export  visit:delete
domain:read  domain:write
settings:read  settings:write
form:template:read  form:template:write
form:read           form:write
form:submission:read  form:submission:delete
```

- `settings:write` 仅允许修改数据库中的单一全局集成配置（`GET/PUT /api/v1/settings/runtime`，高德 Key/安全密钥与 S3 桶配置）；运行期配置（端口、代理、国家策略、保留期等）仍**没有写接口**，只能由部署时的 `config.json` / 环境变量决定，任何角色都不能通过 API 修改运行期配置。内置角色中仅 `super_admin`/`admin` 拥有 `settings:write`，`operator`/`viewer` 不可写。
- `GET /api/v1/settings/amap` 仅向拥有 `form:write`、`form:template:write` 或 `settings:write` 的已登录用户返回高德 Key/安全密钥明文，用于管理端地图选点动态加载；只读角色与未登录用户被拒绝。
- 超管 = `role.code == "super_admin"`，绕过所有业务权限判断；`user:*`/`role:*` 不进入注册表，用户/角色接口用 `requireSuper()` 硬校验。
- 内置角色种子（幂等）：

| code | name | permissions |
| --- | --- | --- |
| `super_admin` | 超级管理员 | `["*"]` |
| `admin` | 管理员 | 除用户/角色外的全部业务权限，含 `link:delete`、`link:audit`、`link:restore`、`media:delete`、`domain:write`、`settings:read`、`settings:write` 及全部 `form:*` 权限 |
| `operator` | 运营 | `link:read/write`、`media:read/write`、`visit:read`、`domain:read`、`form:template:read`、`form:read`、`form:write`、`form:submission:read`。**无 `link:delete`、无 `media:delete`、无 `link:audit`/`link:restore`、无 `form:template:write`、无 `form:submission:delete`**，只能禁用链接 |
| `viewer` | 只读 | `link:read`、`media:read`、`visit:read`、`domain:read`、`form:template:read`、`form:read`；**无 `link:audit`/`link:restore`、无 `settings:read`、无 `form:write`、无 `form:submission:read`/`delete`** |

> 表单模块已完成 P1A/P1B 后端（表/迁移/权限/规则与提交校验/store/领域服务、管理端 API 与公开填表 API）、P2 管理端页面（模板列表、移动端手机壳表单设计器、表单管理列表、提交记录）、P3 公开移动端填表页 `/form/{publicId}`（Vant 4 + `@form-create/vant`）、P4 表单短链/二维码联动、`publicBaseURL` 与完整表单管理交互、P5 隐藏定位字段配置/浏览器定位采集/降级对象/手动经纬度降级、6 套表单主题（设计器手机壳、完整预览与公开页统一样式），以及按表单配置的企业微信机器人通知（009 迁移）、提交记录流式 XLSX 导出和模板版本历史/版本说明/历史预览与恢复（010 迁移）。

- 运营点"删除"在 UI 上不可见，直接调 `DELETE /links/{id}` 返回 403；禁用（`POST /links/{id}/status`）走 `link:write`，允许。

**超管种子（env only）**：

- 启动校验阶段要求 `COB_SHORT_LINK_INIT_ADMIN_USERNAME`（3-32 位字母/数字/下划线/点/连字符，规范化为小写）与 `COB_SHORT_LINK_INIT_ADMIN_PASSWORD` 每次启动都存在且合法，不再默认回退 `admin`；即使管理员已存在也仍需提供但不重置已有密码。
- 仅在 `users` 表为空时执行创建；已有用户时忽略 env 中的密码，不覆盖任何账号。
- 密码必须满足策略；不满足或缺失 → **启动失败**（退出码 1），并汇总提示具体缺失/非法项，**不回退随机密码、不打印明文、不写入配置文件**。
- 默认不强制改密（env 已被视为部署方显式设置的密钥）；`COB_SHORT_LINK_INIT_ADMIN_FORCE_CHANGE=1` 可强制首次登录改密。

**登录流程**：

1. 校验用户名/密码（bcrypt），失败计数按 IP 与用户名两个 key 分别累计，达到 `loginMaxAttempts`（默认 5 次）/`loginWindowMinutes`（默认 5 分钟）→ 429。
2. 生成 32 字节随机 token，`sha256` 存 `sessions`，明文只进 Cookie。
3. 更新 `last_login_at`；若 `must_change_password=1`，前端强制跳改密页。
4. 每次请求 `session` 中间件：查 `token_hash` → 校验 `expires_at` → 加载 user + role（停用/角色不存在即 401），刷新 `last_seen_at`（节流：每分钟最多写一次）。
5. 改密成功：删除该用户其他会话，保留当前会话。
6. 定时任务：每天清理过期会话。

**权限判断**：`requirePerm("link:write")` 读中间件注入的 `Principal`，超管直接通过；否则查 `permissions` 集合。无权限返 403（不是 404，便于排查）。

**菜单**：`/auth/me` 返回 `permissions`，前端 `router` 的 `meta.perm` 与侧边栏 `v-if` 都基于它；超管显示全部。菜单隐藏只是体验，**后端仍然逐接口校验**。

**表单页面路由与权限**：

| 路由 | 页面 | 路由 `meta.perm` |
| --- | --- | --- |
| `/forms/templates` | 表单模板列表 | `form:template:read` |
| `/forms/templates/new` | 新建表单模板 | `form:template:write` |
| `/forms/templates/:id/design` | 表单模板设计器（懒加载） | `form:template:write` |
| `/forms` | 表单管理列表 | `form:read` |
| `/forms/:id/submissions` | 表单提交记录 | `form:submission:read` |
| `/form/:publicId` | 公开移动端填表页（根路径、无管理端布局） | 无（公开，`meta.public`） |

- 侧边栏一级「表单」目录包含「表单模板」「表单管理」，按权限过滤子项；无 `form:template:write` 时模板列表不显示新建、设计、删除入口，直接访问设计器路由由路由守卫跳转 `/403`。
- 设计器加载/保存后端 `{version,rules,settings}`，规则经前端白名单清洗后提交；顶部显示当前模板版本（“当前 vN”），保存按钮附近提供选填「版本说明」输入（≤200 字符，随创建/更新提交），保存成功清空说明并提示新版本号，无实质变化时提示“没有变化，未生成新版本”；设计器加载模板时记录 `baseVersion=version`，保存 PATCH 带 `baseVersion`，成功更新为新版本号；遇到 409 `template_version_conflict` 不丢失本地草稿也不覆盖，弹出冲突对话框显示「模板已被 {操作人} 于 {时间} 保存为 v{currentVersion}（{版本说明}）」，提供「加载最新版本」（二次确认放弃本地修改后重新拉取模板并重置规则/设置/名称/版本说明、baseVersion 与脏状态）、「将我的修改另存为新模板」（可编辑名称默认原名-副本，基于当前草稿创建新模板，changeNote 默认“基于 vN 另存”，成功后跳转新模板设计页 baseVersion=1）与「取消」（关闭弹窗继续编辑本地草稿，保留旧 baseVersion，再次保存仍提示冲突）；普通后端错误仍按原方式提示，保存中防重复提交；输出布局为左侧组件面板（单行/多行/数字/手机号/身份证/邮箱/日期/时间/下拉/单选/多选/开关/隐藏定位共 13 项，可拖拽到手机壳指定位置或点击添加到末尾）+ 中部约 375px 手机外形壳（状态栏/顶部条/圆角边框/Home 条/主题背景，Vant H5 风格实时渲染字段，选中高亮，支持拖拽排序、字段工具栏复制/删除/上移/下移，以及方向键切换、Alt+方向键移动、Ctrl/Cmd+D 复制、Delete 删除、Esc 取消选中）+ 右侧属性面板（未选中时编辑提交按钮文案、提交成功提示、主题与隐藏定位，选中时编辑标签、字段标识 field/name、说明、占位符、必填与提示、选项与禁用/方向、长度、数字范围与小数位、预设校验、正则与提示、开关文案、字段宽度）；完整预览通过 `MobileFormPreview.vue` 复用公开页 `buildVantRules`/校验逻辑，以大手机框展示表单、校验提示与预览结果页且不提交真实数据；保存失败、规范化警告、路由未保存确认与 `beforeunload` 提示均保留；旧模板规则（含 `name`、额外 props、组合 validate、style、禁用选项与额外隐藏定位字段）加载回显并在保存时尽量原样保留。
- 设计器提供表单级「隐藏定位字段（hidden_location）」开关（默认关闭并带说明文字），可通过顶部按钮、组件面板隐藏定位项、手机壳提示条或右侧表单设置打开配置弹框，设置字段标题、字段说明、经纬度小数位（0-10，默认 6）和定位失败时是否允许手动填写；保存时注入 `hidden_location` 规则并计入字段数，加载时回显，预览中以说明条展示隐藏字段而不交给表单组件渲染；字段标识默认 `location`，与普通字段冲突时自动避让并保留旧模板的额外隐藏定位规则。
- 表单主题实现：`src/utils/formThemes.ts` 定义 6 套主题（默认蓝 `blue`、樱花粉 `sakura`、暗黑 `dark`、简约白 `white`、薄荷绿 `mint`、暖橙 `orange`）与未知值回退 `blue`；`src/styles/formThemes.css` 按 `[data-form-theme]` 定义 `--form-*` 设计变量并映射到 Vant `--van-*` 变量。设计器仅在手机壳/预览容器局部设置 `data-form-theme`，公开页同时在根元素与 `document.documentElement` 设置以覆盖弹层/toast，管理后台其他页面不套用主题；设计器位于 `/forms/templates/new` 与 `/forms/templates/:id/design`，窄屏（≤860px）隐藏侧边栏避免挤压与横向溢出。
- 表单模板列表在模板启用且具备 `form:write` 时提供「创建表单」入口（跳转 `/forms?createTemplateId=` 并自动打开新建对话框）；表单列表「新建表单」对话框加载启用模板、展示字段数与描述，支持名称/描述/允许修改/可选访问密码/可选生成跳转短链并选择域名（需 `link:write` + `domain:read`），创建成功直接打开链接与二维码弹窗。
- 模板列表「查看」弹框为宽屏左右分栏布局（`width: min(1120px, 94vw)`，高度约 `84vh` 且不超过 840px）：左侧固定窄栏展示模板元信息（名称、状态标签、描述、当前版本 vN、主题、字段数、引用数、更新时间、创建时间）与只读预览说明；右侧为主内容区（占据主要宽高与高度，内容区独立滚动），顶部为「手机预览（默认）」「规则 JSON」「历史版本」三个选项卡。默认「手机预览」通过可复用的 `FormTemplatePreview.vue`（接收 rules/settings/version/name/description，手机高度可由 `--template-phone-frame-height` 覆盖）在固定 9:16 手机外形壳（状态栏、顶部条、圆角、Home 条与安全区；桌面高度随弹框自适应，1000px 视口约 640×360，900px 视口约 606×341）内复用 `MobileFormPreview.vue` 的公开页 Vant 渲染器与 `settings.theme`（经 `normalizeFormTheme` 回退默认蓝），预览舞台背景随当前快照主题变化且左上角显示“当前版本 vN/历史版本 vN”标签；支持手机屏内独立滚动、不提交真实数据，隐藏定位字段以说明条展示，空字段模板显示友好空态；「规则 JSON」以等宽字体格式化展示 `version/rules/settings` 并支持一键复制与成功提示；「历史版本」以时间线倒序列出 vN、时间、操作人、版本说明、字段数与当前版本标记，每条支持「预览」切换到手机预览/规则 JSON 展示该历史快照并联动左侧标签，右侧顶部显示“正在预览历史版本 vN”明显横幅提示与一键“回到当前版本”，具备 `form:template:write` 时可对非当前版本「恢复到此版本」（二次确认后携带当前 `baseVersion` 调用恢复接口，成功后刷新模板、列表与历史并提示，失败展示后端错误）；列表删除模板与恢复历史版本均携带当前 `baseVersion`，遇 409 `template_version_conflict` 不静默覆盖，先刷新列表与正在查看的模板详情/历史版本数据，再弹出冲突提示显示最新版本、操作人与时间，用户可基于最新数据重试；窄屏（≤900px，含 375px 视口）改为上下堆叠并优先展示右侧手机预览选项卡、元信息面板在下方，弹窗主体可滚动且无横向溢出，兼容深浅色及多套表单主题。查看弹框只读操作不改变列表搜索/筛选/分页与 `form:template:write` 权限控制。
- 表单管理列表按 `form:write` 控制新建/编辑/通知/启停/密码/删除，按 `form:submission:read` 显示提交记录与导出入口；操作列保留「查看」「提交记录」「编辑」，「更多」下拉收纳二维码与链接、导出 XLSX、企微通知、设/改密码、启停与删除；提供编辑元数据与设置（`FormEditDialog` 可跳转企业微信通知）、停用确认（提示公开页 410、短链保留）、删除确认（提示级联删除提交记录与关联短链）、密码设置/清除弹窗（仅显示已设置/未设置状态，不回显明文），以及链接与二维码弹窗（短链/公开页地址复制、512 预览、1024 PNG 下载；无短链时提示并使用公开页地址）。
- 企业微信通知配置界面（`FormNotificationDialog.vue`，由列表操作「更多 → 企微通知」、详情页脚与编辑弹窗入口打开）：`GET` 加载配置后展示启用开关、已保存 Webhook 掩码与「清除已保存的 Webhook」、Webhook 新值输入（留空保持原值）、加签 Secret（不回显，仅显示是否已配置与清除）、敏感字段脱敏开关、隐藏定位开关；保存调用 `PUT`，测试调用 `POST /notification/test` 并展示成功/失败原因；错误直接展示后端清晰校验文案。表单列表与提交记录页工具栏的「导出 XLSX」通过 `download()` 带 Cookie 拉取 XLSX blob，解析 `filename*` UTF-8 文件名并处理 loading/错误提示。
- 提交记录页按提交快照 schema 生成动态表头与详情字段顺序，选项字段映射 label、开关显示是/否或自定义文案、`hidden_location` 显示经纬度/±精度/来源或降级状态/未采集占位，展示 revision 与更新时间、来源（公开填写/手动录入，手动展示录入人）、状态（已删除红色标签 + 删除人/删除时间）并按 `form:submission:delete` 控制正常行删除；筛选区提供记录状态下拉（正常记录默认/已删除/全部记录）与日期范围，与关键字可组合，筛选/翻页/搜索/导出均携带当前 `status`；顶部「手动录入」按钮仅在当前用户是表单创建者（`form.createdBy === auth.user.id`）且具备 `form:write` 时显示，打开 `ManualSubmissionDialog.vue` 按当前 schema 动态渲染 13 类字段、复用 `formEngine` 校验与 `buildSubmissionData`，隐藏定位支持手动经纬度或留空，「触发企微通知」默认不勾选；已删除行仅创建者且具备 `form:write` 时显示「恢复」；操作列「操作日志」打开 `SubmissionLogDrawer.vue` 时间线（动作标签/操作人/操作类型/时间/摘要/字段前后值），已删除记录也可查看；详情展示企业微信通知状态标签（待发送/已发送/发送失败）、尝试次数、响应码、更新时间与失败原因，失败且具备 `form:write` 时提供「重试发送」按钮，无记录时说明仅新增提交触发通知；删除/恢复后刷新列表与已打开日志抽屉，错误直接展示后端 403/400/404/409 明确文案。
- 公开页使用独立公开 API helper（不触发管理端 401 跳登录），支持密码验证、前端校验、提交 loading、结果汇总、编辑凭证 localStorage 恢复及 403/404/410/429 提示。
- 隐藏定位采集（`src/public/location.ts`、`LocationPanel.vue`）：仅在 `window.isSecureContext` 为真（HTTPS 或 localhost/127.0.0.1）且存在 `navigator.geolocation` 时调用 `getCurrentPosition`（`enableHighAccuracy:false`、`timeout:9000ms`、`maximumAge:60000ms`，另加 10 秒兜底；成功写 WGS84 经纬度、round 后 accuracy、`capturedAt` 秒与 `source=browser`）；非安全上下文/不支持映射 `unsupported`，拒绝映射 `denied`，超时映射 `timeout`，其它错误映射 `unavailable`，失败对象不带坐标且不阻塞提交。首次表单交互或提交时触发采集（提交按钮防重复并等待在途采集），字段按规则 `precision` 舍入。
- 手动降级：`props.allowManual` 为 true（默认）时面板展示「手动填写经纬度」入口，定位失败/拒绝/超时/不支持会自动展开；使用 Vant `Field type="number" inputmode="decimal"` 避免键盘遮挡，校验纬度 -90~90、经度 -180~180 与数字格式，两项均空表示不手动填写，填写后提交 `source=manual` 并覆盖浏览器结果；`allowManual=false` 时失败只记录降级状态。修改记录时保留原定位值（手动来源回填输入框），可点击「重新获取定位」或在允许时手动覆盖，按 PATCH 校验；重新采集失败且已有有效坐标时保留原定位并提示。结果汇总与后台统一显示 `纬度 lat, 经度 lng（±accuracy 米）` 与来源标签，或降级状态/未采集。

**密码策略**：≥10 位、≤72 字节（bcrypt 上限）、不能等于用户名；bcrypt cost 12；重置生成 16 位随机临时密码，仅回显一次。

### 7.7 多短链域名路由

```text
Host 头 → 去端口、小写 → domains 缓存（TTL 60s）
  ├─ 命中且 status=1 → domainID
  ├─ 命中但停用 → 404
  └─ 未命中 → allowUnknownHost ? 默认域名 : 404
→ 查 (domainID, code) 缓存 → DB
```

- 缓存 key：`domainID` → Domain（TTL 60s）、`domainID:code` → Link（TTL 5 分钟）；域名/链接增删改时主动清空对应缓存。
- `link.shortURL = domain.base_url + "/" + code`，由后端拼，前端不拼。
- 同一 `code` 在不同域名互不影响；改域名 `host/base_url` 后所有短链立即指向新地址（DB 只存关系）。
- 域名列表页显示每个域名的链接数；默认域名有唯一索引保证只有一个。
- nginx/Ingress 每个短链域名一条 server/rule，全部指向 `:8081`（`deploy/nginx` 模板含通配 server 与 `s1.example.com` 示例）。

### 7.8 配置与优先级

配置文件结构见 `defaults/config.json` 与 `internal/config/config.go`（`Config` 结构体）。配置项、默认值与环境变量映射：

| 配置项（JSON） | 默认值 | 环境变量 | 说明/校验 |
| --- | --- | --- | --- |
| `configVersion` | `1` | — | 配置模板版本 |
| `schemaVersion` | `0` | — | 已应用的数据库 SQL 迁移版本号（启动时按数据库 `schema_migrations` 与内嵌迁移最大编号对齐/升级并自动写回，最大为当前内嵌迁移号如 012 即 12；非负整数，详见 [`data-encryption.md`](./data-encryption.md) 第 8 节） |
| `adminAddr` | `:8080` | `COB_SHORT_LINK_ADMIN_ADDR` | 管理端监听地址；flag `--admin-addr` |
| `shortAddr` | `:8081` | `COB_SHORT_LINK_SHORT_ADDR` | 短链端监听地址；flag `--short-addr` |
| `adminPath` | `/admin` | `COB_SHORT_LINK_ADMIN_PATH` | 管理端一级路径（必填、非空、以 `/` 开头、不含空白；单级路径，禁止 `/` 与 `api/auth/assets/_media/healthz/readyz/favicon.ico/form` 等保留路径，显式空值拒绝启动）；flag `--admin-path` |
| `publicBaseURL` | `""` | `COB_SHORT_LINK_PUBLIC_BASE_URL` | 表单公开访问基础地址（http/https 绝对地址，可含路径前缀并自动去尾斜杠；拒绝空白、用户信息、query、fragment）；留空时按请求 `scheme + Host` 推断（`trustProxy` 开启时读取转发头）；用于生成公开页链接、表单短链目标与二维码内容 |
| `sessionTTLHours` | `168` | `COB_SHORT_LINK_SESSION_TTL_HOURS` | 会话有效期（小时），必须 > 0 |
| `cookieSecure` | 未设置 | `COB_SHORT_LINK_COOKIE_SECURE` | 显式强制会话 Cookie 带 Secure；未设置时按请求协议（TLS 或可信代理 `X-Forwarded-Proto`）自动判断 |
| `loginMaxAttempts` | `5` | `COB_SHORT_LINK_LOGIN_MAX_ATTEMPTS` | 登录失败上限（IP 与用户名分别计数） |
| `loginWindowMinutes` | `5` | `COB_SHORT_LINK_LOGIN_WINDOW_MINUTES` | 登录失败统计窗口（分钟） |
| `trustProxy` | `true` | `COB_SHORT_LINK_TRUST_PROXY` | 是否信任代理头 |
| `trustedProxies` | 回环/私网/`fc00::/7`/`fe80::/10` | `COB_SHORT_LINK_TRUSTED_PROXIES` | 逗号分隔 CIDR 列表；覆盖默认值 |
| `clientIPHeaders` | `X-Real-IP`, `X-Forwarded-For` | `COB_SHORT_LINK_CLIENT_IP_HEADERS` | 逗号分隔 IP 头优先级 |
| `redirectStatus` | `302` | `COB_SHORT_LINK_REDIRECT_STATUS` | 短链跳转状态码 |
| `blockedStatus` | `404` | `COB_SHORT_LINK_BLOCKED_STATUS` | 国家/地区拦截返回码（404/403） |
| `defaultExpireDays` | `0`（永久） | `COB_SHORT_LINK_DEFAULT_EXPIRE_DAYS` | 未显式设置有效期时的默认天数 |
| `codeLength` | `7` | `COB_SHORT_LINK_CODE_LENGTH` | 自动短码长度，4-32 |
| `allowUnknownHost` | `false` | `COB_SHORT_LINK_ALLOW_UNKNOWN_HOST` | 未知 Host 是否回退默认域名（仅本地调试） |
| `visitRetentionDays` | `90` | `COB_SHORT_LINK_VISIT_RETENTION_DAYS` | 访问日志保留天数 |
| `allowLAN` | `true` | `COB_SHORT_LINK_ALLOW_LAN` | 内网/回环 IP 是否放行 |
| `unknownCountryPolicy` | `deny` | `COB_SHORT_LINK_UNKNOWN_COUNTRY_POLICY` | 未知国家策略：`allow` 或 `deny` |
| `defaultCountryAllow` | `""` | `COB_SHORT_LINK_DEFAULT_COUNTRY_ALLOW` | 默认国家白名单（逗号分隔） |
| `mediaDir` | `pic` | `COB_SHORT_LINK_MEDIA_DIR` | 媒体目录（相对 `dataDir` 或绝对路径） |
| `maxUploadMB` | `10` | `COB_SHORT_LINK_MAX_UPLOAD_MB` | 单张上传大小上限（MB），1-100 |
| `thumbWidth` | `480` | `COB_SHORT_LINK_THUMB_WIDTH` | 缩略图目标宽度（px），16-2048；最长边同时受 2048 限制 |
| `uploadLimitPerHour` | `5` | `COB_SHORT_LINK_UPLOAD_LIMIT_PER_HOUR` | 每账号每小时上传上限，0 为不限，0-1000 |
| `mediaSigningKey` | 未配置 | `COB_SHORT_LINK_MEDIA_SIGNING_KEY` | 仅环境变量；至少 16 位；不写入配置文件、不出现在设置页；留空时启动随机生成（重启后旧预览 URL 失效） |
| `formSigningKey` | 未配置 | `COB_SHORT_LINK_FORM_SIGNING_KEY` | 仅环境变量；至少 16 位；公开表单访问 Cookie 的 HMAC 签名密钥；未配置时复用 `mediaSigningKey`，都未配置时启动随机生成并日志告警（重启后旧表单访问 Cookie 失效） |
| `masterKey` | 未配置（缺失时用环境变量或自动生成并写回 config.json） | `COB_SHORT_LINK_MASTER_KEY`（仅配置缺失/为空时生效） | 字段加密 AES-256-GCM 主密钥，32 字节 base64 或 64 位 hex（`openssl rand -base64 32`）；**config.json 已有非空值始终为准**，环境变量无论如何变化都绝不覆盖/不改写配置，不一致时启动日志打印不含明文的 warning 并忽略环境变量；仅当配置缺失/为空时：优先校验并使用环境变量并写回 config.json，否则用 `crypto/rand` 自动生成 32 字节标准 base64 并写回（启动阶段打开数据库前，保留其它字段/尽量 0600，日志提示备份但不打印密钥）；写回后配置成为权威；显式非法生效密钥拒绝启动，写回失败报错阻止启动；不进入日志/设置页响应；丢失或替换后已加密数据不可恢复 |
| `masterKeyPrevious` | 未配置 | `COB_SHORT_LINK_MASTER_KEY_PREVIOUS` | 可选旧主密钥，config.json 支持字符串（逗号分隔）或字符串数组并优先于环境变量（不一致打印 warning 忽略 env、不改写配置）；仅配置缺失时用环境变量（逗号分隔）补充（主密钥缺失/为空写回配置时一并写入，否则仅本次生效）；用于启动时解密旧密文并轮换为当前密钥；生效值格式非法拒绝启动；重置配置时保留 |
| `formAccessTTLMinutes` | `120` | `COB_SHORT_LINK_FORM_ACCESS_TTL_MINUTES` | 表单密码验证后访问 Cookie 有效期（分钟），1-1440 |
| `formVerifyMaxAttempts` | `10` | `COB_SHORT_LINK_FORM_VERIFY_MAX_ATTEMPTS` | 公开表单密码校验失败上限（按 IP+表单），1-1000 |
| `formVerifyWindowMinutes` | `5` | `COB_SHORT_LINK_FORM_VERIFY_WINDOW_MINUTES` | 密码校验失败统计窗口（分钟），1-1440 |
| `formSubmitMaxAttempts` | `30` | `COB_SHORT_LINK_FORM_SUBMIT_MAX_ATTEMPTS` | 公开表单提交限流上限（按 IP+表单），1-10000 |
| `formSubmitWindowMinutes` | `1` | `COB_SHORT_LINK_FORM_SUBMIT_WINDOW_MINUTES` | 公开表单提交限流窗口（分钟），1-1440 |
| `geoV4Path` | `geo/ip2region_v4.xdb` | `COB_SHORT_LINK_GEO_V4_PATH` | IPv4 地址库路径（相对 `dataDir` 或绝对路径） |
| `geoV6Path` | `""` | `COB_SHORT_LINK_GEO_V6_PATH` | IPv6 地址库路径（默认未配置） |
| `logLevel` | `info` | `COB_SHORT_LINK_LOG_LEVEL` | `debug`/`info`/`warn`/`error`；flag `--log-level` |
| `logFormat` | `text` | `COB_SHORT_LINK_LOG_FORMAT` | `text` 或 `json`；flag `--log-format` |
| `configPath`（运行期） | `config/config.json` | `COB_SHORT_LINK_CONFIG` | 配置文件路径；flag `--config` |
| `dataDir`（运行期） | `data` | `COB_SHORT_LINK_DATA_DIR` | 数据目录；flag `--data-dir` |

其他启动/运行时环境变量：

- 字段加密主密钥：config.json 的 `masterKey` 优先且权威；`COB_SHORT_LINK_MASTER_KEY`（可选，32 字节 base64/64 位 hex）仅在配置缺失/为空时生效并写回配置（配置已有值时不同只打印 warning 并忽略、绝不改写配置）；都缺失则自动生成并写回 config.json（路径需可写持久化并妥善备份）。`masterKeyPrevious` 同样配置优先，`COB_SHORT_LINK_MASTER_KEY_PREVIOUS`（可选旧密钥逗号分隔）仅在配置缺失时补充（不一致告警忽略）。生效值非法拒绝启动；详见 [`data-encryption.md`](./data-encryption.md)。
- 首次启动与种子：`COB_SHORT_LINK_INIT_ADMIN_USERNAME`（**每次启动必填**，如 `admin`）、`COB_SHORT_LINK_INIT_ADMIN_PASSWORD`（**每次启动必填**，不写入文件、不打印；已有管理员不重置密码）、`COB_SHORT_LINK_INIT_ADMIN_FORCE_CHANGE`、`COB_SHORT_LINK_DEFAULT_DOMAIN`、`COB_SHORT_LINK_DEFAULT_DOMAIN_BASE_URL`。
- 配置自愈：`COB_SHORT_LINK_RESET_CONFIG=1` 时启动前把已有配置备份为 `config.json.reset-<ts>` 并从模板重建，同时保留原 `masterKey`、`masterKeyPrevious` 与 `schemaVersion`。
- 仅本地开发：`COB_SHORT_LINK_INSECURE_NO_AUTH=1` 跳过登录并伪造超管身份，启动日志警告，生产禁用。
- 优先级：**命令行 flag > `COB_SHORT_LINK_*` 环境变量 > 配置文件 > 内置默认值**。
- 运行期**只读**：没有任何接口能修改这些值；设置页只展示生效值；修改必须改配置文件/环境变量后重启。
- 配置文件不保存密码，但会保存自动生成的字段加密主密钥 `masterKey`（可选 `masterKeyPrevious`）与迁移版本 `schemaVersion`；配置写回仅用于补齐缺失键（改前备份 `config.json.bak-<ts>`）、初始化/重建、自动生成主密钥、对齐或升级 `schemaVersion`，均为临时文件 + fsync + rename 原子写入并尽量限制权限 0600。
- SQLite DSN 开启 WAL / busy_timeout / foreign_keys / synchronous(NORMAL) / `secure_delete(ON)`，`SetMaxOpenConns(1)`。

### 7.9 启动引导

```text
/app
├── cob-short-link            # 内嵌 config 模板与 geo 库（defaults、assets 包）
├── docker-entrypoint.sh      # 仅 umask + exec
├── config/                   # 卷：config.json（不存在时从内嵌模板生成）
└── data/                     # 卷：cob-short-link.db、pic/（mediaDir）、geo/、tmp/
```

启动顺序（`cmd/server/main.go`，每步幂等，失败即退出码 1）：

1. `config.Load`：先解析配置文件路径与数据目录（flag/env），读取 JSON（缺失时用内置默认值继续，随后由 bootstrap 落盘），应用环境变量与 flag，校验并规范化配置；**汇总校验必填项**（初始超管 `COB_SHORT_LINK_INIT_ADMIN_USERNAME`、`COB_SHORT_LINK_INIT_ADMIN_PASSWORD` 格式与密码策略、非空合法的 `COB_SHORT_LINK_ADMIN_PATH`；主密钥不再必填环境变量：config.json 已有非空主密钥时始终以配置为准（环境变量不同仅告警忽略），配置缺失/为空时才使用环境变量或自动生成；生效的主密钥/旧密钥非法时拒绝启动；`schemaVersion` 不能为负），缺失主密钥时构建密钥环延后到 bootstrap 生成后进行。
2. `bootstrap.Ensure(cfg, log)`（**不打开 DB、不种入角色**）：
   - 创建目录：配置目录、`data/`、`data/<mediaDir>`（默认 `pic`）、`data/geo/`、`data/tmp/`，权限 0755；目录不可创建/不可写时报错并提示卷挂载与 UID/GID。
   - 配置初始化：`COB_SHORT_LINK_RESET_CONFIG=1` 时先把旧配置重命名为 `config.json.reset-<ts>`，重建时保留原 `masterKey`、`masterKeyPrevious` 与 `schemaVersion`；`config/config.json` 不存在、0 字节或只有空白 → 从 `defaults.ConfigJSON()` 复制（经临时文件 + fsync + rename）；存在但 JSON 非法 → **拒绝启动、不覆盖**；存在且合法 → 与内嵌模板做键补齐（缺失键从模板复制并备份为 `config.json.bak-<ts>`，保留已有主密钥与 schemaVersion）。
   - 主密钥就绪：config.json 已有非空 `masterKey` 时始终以配置为准（环境变量不同打印不含明文的 warning 并忽略，不改写配置）；配置缺失/为空时优先使用环境变量 `COB_SHORT_LINK_MASTER_KEY`（非法拒绝启动），否则自动生成（`datacrypt.GenerateMasterKey`，`crypto/rand` 32 字节标准 base64），并在打开数据库前原子写回实际 `config.json` 持久化并提示备份（不打印密钥，保留其它字段/尽量 0600）；写回失败明确报错阻止启动。`masterKeyPrevious` 同样配置优先、缺失时环境变量补充，不一致打印 warning 忽略。随后构建字段加密密钥环。
   - 写权限自检：`data/`、`data/<mediaDir>`、`data/tmp/`。
   - geo 库：目标路径不存在且内嵌 `assets/ip2region_v4.xdb` 非空 → 原子释放；随后校验库文件，损坏时仅告警，运行时 geo 降级为 `geoReady=false`。
3. `store.OpenWithKeyringVersioned(cfg.DBPath(), cfg.Keyring, opts)`：创建/打开 SQLite，启用 WAL/`secure_delete(ON)` 等 PRAGMA，`SetMaxOpenConns(1)`；按 `config.json` 的 `schemaVersion` 与数据库 `schema_migrations` 最大已应用版本及内嵌迁移最大编号（自动解析，当前 011/11）驱动迁移：旧库缺失/落后版本自动对齐写回且不重跑、全新库按序 001..latest、按版本差升级、配置高于数据库或超过 latest 报错拒绝启动、每个迁移独立事务成功提交后回调原子写回 `schemaVersion`、失败回滚且版本停在已完成前序最大号（详见 [`data-encryption.md`](./data-encryption.md) 第 8 节）；随后执行应用层字段加密迁移 `migrateFieldEncryption`：在事务内加密旧明文、用当前密钥重加密旧 keyId 密文、遇到无法解密的密文拒绝启动；发生写入后执行 `wal_checkpoint(TRUNCATE)`、`VACUUM`、再次 checkpoint 清理残旧明文，重复启动幂等跳过。
4. `auth.Seed`：内置角色按 code 仅在不存在时插入；每次启动都校验 `COB_SHORT_LINK_INIT_ADMIN_USERNAME/PASSWORD` 存在且合法（密码满足策略；不打印明文），仅 `users` 表为空时创建超管，已有管理员不重置密码。
5. `domain.SeedDefault`：`domains` 表为空且配置了 `COB_SHORT_LINK_DEFAULT_DOMAIN` 时创建默认短链域名。
6. 初始化 `geo`、`auth.Service`、`shortlink.Service`、`media.Service`、`visit` 提取/批量记录/保留期清理。
7. 启动 admin `:8080` 与 short `:8081` 两个 listener；访问日志中间件记录请求摘要（不记录 Cookie/密码/请求体），安全头中间件统一下发。

`deploy/docker/docker-entrypoint.sh` 只做 `umask 022 + exec`，`SIGTERM` 直达进程；收到 `SIGINT/SIGTERM` 后并行关闭两个 listener（15 秒超时），等待处理完成，取消后台任务并关闭 recorder/DB/geo。

### 7.10 失效链接的呈现（410）

禁用、过期、或图片记录丢失时，统一返回 **`410 Gone`**，按链接类型给不同内容：

| 类型 | `Content-Type` | 内容 |
| --- | --- | --- |
| `redirect` | `text/html; charset=utf-8` | 「链接已消失」页（过期则为「链接已过期」） |
| `image` | `image/svg+xml` | 「图片已消失」占位图（内嵌，可直接贴到 `<img>`） |

- 响应头 `Cache-Control: no-store`、`X-Content-Type-Options: nosniff`，避免重新启用后浏览器/代理仍显示旧状态。
- 页面与占位图**内嵌在二进制**（`//go:embed`），不依赖外部资源，也不含目标地址等敏感信息。
- 访问日志记 `result=disabled|expired|error`、`status_code=410`，仍可在后台排查。
- 未知短码仍是 `404`（不暴露"曾经存在"）；国家拦截按 `blockedStatus`（404/403）。

### 7.11 版本标识、缓存与自动更新

- 构建元数据：`cmd/server/main.go` 的 `main.version`、`main.commit`、`main.buildTime` 由 `-ldflags -X` 注入；`internal/buildinfo.Resolve` 规范化展示版本（`v1.2.3` 保留；`1.2.3` 等语义化版本自动补 `v`；`dev`、`ci`、`local`、短提交 SHA 保持原样），并在未注入 commit/buildTime 时尝试读取 Go VCS 构建信息；同时遍历内嵌 `web/dist` 计算资产摘要，最终对 `版本 + commit + buildTime + assetHash` 取 SHA-256 前 16 位作为 `buildId`。因此同一 tag 重新构建不同 commit、不同构建时间或不同前端资产都会得到不同 `buildId`。
- 服务端暴露：`GET /api/v1/ping`（匿名，`Cache-Control: no-store`）返回 `{status,time,version,buildId}`；`GET /api/v1/server/status` 额外返回 `buildId`、`buildTime`。`internal/httpapi/spa.go` 在入口页注入 `window.__COB_SHORT_LINK_VERSION__`、`window.__COB_SHORT_LINK_BUILD_ID__`（与 `__COB_SHORT_LINK_BASE_PATH__` 同一脚本），生产首屏无需额外请求；管理端 `utils/appVersion.ts` 在缺少注入时回退请求 `/api/v1/ping`。侧边栏页脚、登录页页脚、系统状态卡与公开填表页品牌徽标均显示规范化版本，无法获取时显示 `dev`。
- 缓存策略：入口页（`/admin/`、`/admin/index.html` 直接访问、任意 history 回退页与 `/form/*`）统一 `Cache-Control: no-store`、`Pragma: no-cache`、`Expires: 0`；`assets/` 哈希资源 `Cache-Control: public, max-age=31536000, immutable`；缺失的旧哈希资源返回 404 + `Cache-Control: no-store`；网站图标 `web/public/favicon.ico`（ICO 含 16/32/48/64 多尺寸，由 `scripts/gen-favicon.go` 生成）随前端构建复制到 `dist/favicon.ico`，内嵌服务端后返回 `Content-Type: image/x-icon` 与 `Cache-Control: public, max-age=86400`，根路径 `/favicon.ico` 与 `${adminPath}/favicon.ico` 均可访问。入口页 `<link rel="icon">` 经 Vite `base: './'` 产物变为 `./favicon.ico`，结合注入的 `<base>` 在管理端前缀下解析为 `${adminPath}/favicon.ico`；根路径 `/favicon.ico` 直接访问由 `withAdminPath` 放行并交给内嵌 SPA 静态文件。nginx 管理端与 `/form/` 转发显式 `proxy_cache off` 并透传上游缓存头。
- 自动更新（仅管理端）：`utils/appUpdate.ts` 启动后立即检测，之后每 60 秒、窗口 `focus`、页面 `visibilitychange` 变为可见、路由切换时请求 `/api/v1/ping`（带时间戳且 `cache: no-store`）。`buildId` 变化时 `components/UpdateNotice.vue` 显示固定右下角「发现新版本 vX，点击刷新」提示并可一键 `location.reload()`；若当前不在表单设计器路由、无登记的未保存编辑（`FormDesigner` 通过 `setUnsavedWork` 登记）、无可见 Element Plus 弹窗/消息框且输入框未聚焦，4 秒后自动刷新一次；自动刷新通过 `sessionStorage` 记录目标 `buildId`，同一目标每个会话只自动刷新一次防循环；含未保存编辑或弹窗时只保留提示，由用户手动刷新。公开填表页不启动更新检测，不自动刷新打断填写。
- chunk 加载失败兜底：`utils/chunkRecovery.ts` 监听 `vite:preloadError` 并拦截路由 `router.onError` 的动态导入失败；15 秒冷却内只自动刷新一次，入口动态加载 `.catch` 在冷却拦截或非 chunk 错误时显示失败占位文案。公开页仅在入口加载阶段复用该机制恢复，不参与版本轮询。

## 8. 构建与部署

### 8.1 本地

```bash
# 后端（初始超管用户名/密码与管理端路径为必填；主密钥默认自动生成并写入 config.json，也可用 COB_SHORT_LINK_MASTER_KEY 覆盖）
COB_SHORT_LINK_INIT_ADMIN_USERNAME=admin \
COB_SHORT_LINK_INIT_ADMIN_PASSWORD=devpassword123 \
COB_SHORT_LINK_ADMIN_PATH=/admin \
COB_SHORT_LINK_INSECURE_NO_AUTH=1 \
go run ./cmd/server --config ./dev/config.json --data-dir ./dev/data
# 前端（Vite 开发服务器默认 5173，代理 /api、/auth、/_media 到 :8080 并改写 Origin）
cd web && npm install && npm run dev
```

Go/Node 版本要求见 `go.mod` 与 `web/package.json`（`engines`）。`INSECURE_NO_AUTH` 仅本地开发：跳过登录校验并伪造超管身份，启动日志醒目警告，生产禁用。也可用 `make dev`、`make build`、`make check`、`make test`。

Windows 本机推荐 `scripts/dev.ps1`（PowerShell 7 `pwsh`，执行策略受限时可加 `-ExecutionPolicy Bypass`）：

- `-Mode app`（默认）：检查 `go`/`node`/`npm`；`-RebuildWeb` 或缺少 `web/dist/index.html` 时自动 `npm ci`（仅缺 `node_modules`）/`npm run build`，否则复用已有 dist；主密钥默认交给应用自动生成并写入 `dev/config.json`（`dev/config.json` 已有 `masterKey` 时始终以配置为准，环境变量不同仅告警忽略；配置缺失/为空时采用环境变量或自动生成并写回；若 `dev/config.json` 缺失 `masterKey` 且旧 `dev/.master-key` 存在，脚本会预先导入旧密钥到 `dev/config.json` 以兼容旧数据）；设置 `COB_SHORT_LINK_INIT_ADMIN_USERNAME/PASSWORD`、`COB_SHORT_LINK_PUBLIC_BASE_URL`（默认 `http://127.0.0.1:8080`）与 `COB_SHORT_LINK_ADMIN_PATH`（默认 `/web`），用 `go run -ldflags "-X main.version=<Version>" ./cmd/server --config ./dev/config.json --data-dir ./dev/data --admin-addr :8080 --short-addr :8081 --log-level debug` 前台运行；默认版本参数 `local`；`-NoOpen` 不自动打开浏览器，否则等待 `/healthz` 就绪后打开管理端地址；`dev/`（含 `config.json` 主密钥与本地数据库）自动生成并被 `.gitignore` 忽略，**不要提交**。
- `-Mode dev`：后台通过 `Start-Process` 启动同一 Go 服务（标准输出/错误重定向到系统临时目录 `cob-short-link-dev-logs/`，避免污染仓库），等待 `/healthz` 后在前台 `web/` 执行 `npm run dev`，并按 `-AdminAddr` 设置 `VITE_API_TARGET` 供 Vite 代理 `/api`、`/auth`、`/_media`；输出管理端 `http://localhost:5173/`；退出或 Ctrl+C 时在 `finally` 中用 `taskkill /T /F` 终止 Go 进程树并恢复环境变量。
- 其余参数：`-Version`、`-AdminUser`（默认 `admin`）、`-AdminPassword`（默认 `devpassword123`）、`-AdminAddr`（默认 `:8080`）、`-ShortAddr`（默认 `:8081`）、`-PublicBaseUrl`、`-AdminPath`、`-NoOpen`；本地数据清理直接删除 `dev/` 目录。

### 8.2 镜像

`deploy/docker/Dockerfile` 为多阶段构建（具体基础镜像版本见文件）：

- `web` 阶段：基于 Node 构建 `web/dist`（先 `npm ci`，再 `npm run build`）；
- `build` 阶段：基于 Go 编译 `./cmd/server`，`CGO_ENABLED=0`，通过 `-ldflags -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildTime=${BUILD_TIME}` 注入构建信息，支持 `TARGETOS`/`TARGETARCH`；发布工作流把来源 tag（如 `v1.2.3`）传给 `VERSION`（应用展示版本保留 `v` 前缀；镜像 tag 去掉 `v` 为 `1.2.3`，OCI version 标签使用 `v1.2.3`）、把 `HEAD` 提交传给 `COMMIT`、UTC 时间传给 `BUILD_TIME`；CI 单二进制把 `${GITHUB_SHA::7}` 传给 `VERSION` 并注入完整 commit 与构建时间；`deploy/docker-compose.yml` 本地构建使用 `VERSION=local`；
- 运行阶段：Alpine + ca-certificates/tzdata，创建 UID/GID `10001` 非 root 用户，包含 `docker-entrypoint.sh`（仅 `umask + exec`），声明 `EXPOSE 8080 8081` 与 `/app/config`、`/app/data` 两卷；默认环境变量设置 `COB_SHORT_LINK_ADMIN_PATH=/admin`、`COB_SHORT_LINK_LOG_FORMAT=json`、数据/配置路径等；内置 `HEALTHCHECK`。

### 8.3 k3s / Kubernetes

`deploy/k8s/deployment.yaml` 包含 Namespace、Secret（`cob-short-link-init-admin`）、ConfigMap（`cob-short-link-config`，含 `COB_SHORT_LINK_ADMIN_PATH` 与 `COB_SHORT_LINK_UPLOAD_LIMIT_PER_HOUR`）、Deployment 与 Service：

- `replicas: 1` + `strategy: Recreate`；`securityContext` 非 root（`runAsUser/runAsGroup/fsGroup: 10001`）。
- 存储为宿主机 `hostPath`：`/data/cob-short-link/config` 与 `/data/cob-short-link/data`（`DirectoryOrCreate`），由 `initContainers` 以 root 创建并 `chown -R 10001:10001`；**不是 PVC**。多节点集群需配合 `nodeSelector`/`affinity` 固定 Pod，或改用 local PV。
- 容器 `envFrom` 引用 ConfigMap 与 Secret（`secretRef.optional: false`）；每次启动必须提供初始超管用户名/密码（已有管理员不重置密码），示例密码为公开占位值部署前须替换。字段加密主密钥默认不在 Secret 中提供：首次启动自动生成并写入 hostPath 持久化的 `/data/cob-short-link/config/config.json`（`masterKey`，目录已由 initContainer chown 给 10001 可写），请离线备份该文件；如确需环境变量提供主密钥可在 Secret 中取消 `COB_SHORT_LINK_MASTER_KEY` 注释（仅在配置缺失 `masterKey` 时生效并写回；配置已有值时不同会告警忽略、绝不改写）。
- 探针：`startupProbe`（`/healthz`，2s×30）、`readinessProbe`（`/readyz`，5s 后每 10s）、`livenessProbe`（`/healthz`，10s 后每 20s），均在 admin 端口。
- `Service` 为 `ClusterIP`，暴露 `admin:8080`、`short:8081`。**清单不包含 Ingress/PVC**；示例镜像版本见 `deployment.yaml`。如需外部 HTTPS 暴露，请自行配置 Ingress/Gateway，并保留原始 `Host` 与 `X-Forwarded-Proto`（CSRF 同源校验和 Secure Cookie 依赖它们）；除管理端前缀外，根路径 `/form/`（公开填表页）也需指向 `admin:8080`，短链域名规则指向 `short:8081`。

### 8.4 nginx

`deploy/nginx/cob-short-link.conf` 是 `envsubst` 模板（compose 用 nginx 官方镜像启动时渲染），所需变量：`COB_SHORT_LINK_ADMIN_PATH`、`COB_SHORT_LINK_ADMIN_UPSTREAM`、`COB_SHORT_LINK_SHORT_UPSTREAM`。

- 第一个 `server`（`listen 80`、`server_name _`）：
  - `location = ${COB_SHORT_LINK_ADMIN_PATH}` 308 重定向到带尾斜杠的路径；
  - `location ^~ ${COB_SHORT_LINK_ADMIN_PATH}/` 转发到管理端 `:8080`（SPA、API、`/_media`），保留原始路径并显式 `proxy_cache off`，透传 Go 的入口 `no-store` 与 `/assets/` 一年 `immutable` 缓存头；
  - `location ^~ /form/` 转发到管理端 `:8080`，用于公开填表页 `/form/{publicId}`（不带 `adminPath` 前缀），同样 `proxy_cache off`；
  - `location = /favicon.ico` 精确匹配根路径网站图标，转发到管理端 `:8080` 内嵌的静态文件，避免被当作短链短码落到 `:8081`；
  - 其余 `location /` 转发到短链端 `:8081`，并关闭代理缓存（`proxy_cache off`）。
- 模板还包含 `server_name s1.example.com` 的短链域名示例 `server`，`/` 直接转发到 `:8081`。
- `client_max_body_size 12m`；所有 `location` 透传 `Host`、`X-Real-IP`、`X-Forwarded-For`、`X-Forwarded-Proto`。
- 应用与 nginx 必须使用同一个 `COB_SHORT_LINK_ADMIN_PATH` 值；Go 服务收到带前缀请求后去掉前缀再交给内部 mux，并据此注入 SPA 的 `<base>`、API 基础路径和 Cookie `Path`；探针 `/healthz`、`/readyz`、根路径网站图标 `/favicon.ico` 与公开填表页 `/form/*` 允许直接访问根路径，其中 `/form/*` 的页面静态资源与公开 API 仍走管理端前缀。

## 9. 安全

| 面 | 措施 |
| --- | --- |
| 登录 | bcrypt cost 12；失败限流（IP+用户名）；不区分"用户不存在/密码错"的提示 |
| 会话 | 32 字节随机 token，存 hash；HttpOnly + Secure + SameSite=Lax；停用用户/改密即失效 |
| CSRF | 非 GET 要求 `X-Requested-With` + Origin 校验；不用 Cookie 做权限载体之外的事 |
| 越权 | 每个路由显式 `requirePerm`；用户/角色接口 `requireSuper`；服务端再校验"不能改自己/最后一个超管" |
| 端口隔离 | 短链端口无管理路由 |
| 上传 | 仅 PNG/JPEG/GIF/WebP、禁 SVG、默认 10MB（可配 1-100）、≤50MP 且单边 ≤12000、随机文件名、目录不在静态根 |
| 上传配额 | 每账号每小时默认 5 张（可配 0-1000，0 不限），失败归还配额；计数进程内、重启重置 |
| 预览 | `publicID` 不可枚举；仅 admin 端口；HMAC 签名 + 过期时间；缩略图独立签名 |
| 响应头 | 全局 `X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: no-referrer`、`Permissions-Policy: camera=(), microphone=(), geolocation=(self), payment=()`（仅允许同源公开填表页使用定位，其余敏感能力禁用） |
| 配置 | 运行期只读，无写接口；配置文件不含密钥；超管初始密码只从 env 读取、不打印、不落盘 |
| 敏感信息 | 密码哈希、token 明文、临时密码都不进日志/响应（临时密码仅创建时回显一次） |
| 暴力破解 | 登录限流（IP 与用户名分别计数）+ 会话过期 + 密码策略 |
| 操作审计 | 链接新增/修改/删除（含批量）写入 `link_operations` 快照，恢复前重新校验且不覆盖现有数据 |
| 公开表单 | 可选密码 bcrypt 校验；HMAC 签名 HttpOnly/SameSite=Lax 访问 Cookie（按协议 Secure，绑定 publicId/password_version/过期时间）；未验证密码不返回规则；启用 geofence 时先密码后位置验证，位置凭证独立 Cookie `cob_form_location`（HMAC 绑定 publicId + geofence 配置/revision 指纹 + 30 分钟过期），提交/修改强制校验，服务端 WGS84→GCJ-02 + haversine 校验半径与精度且不返回中心精确坐标；网页定位无法防伪造，仅作正常填写者范围约束与审计；密码校验/位置验证/提交按 IP+表单限流；提交请求体 ≤256KB 且响应 `no-store`；编辑需 `X-Edit-Token`（DB 仅存哈希） |
| 全局集成配置 | 单一全局配置存 DB `app_settings`；接口只返回掩码/是否已配置，绝不返回明文；`PUT` 需 `settings:write`（仅内置 admin/super_admin），空 secret 不覆盖已保存明文、支持显式清除；高德明文仅 `GET /api/v1/settings/amap` 向可写表单/模板/设置角色返回且不写日志；S3 本期仅保存/校验/掩码（供后续表单文件上传使用），不做文件上传字段 |
| 公开表单隐私 | 管理端/公开端响应不返回 `passwordHash`/`passwordVersion`（公开端）/`editTokenHash`；访问日志不记录请求体、密码或表单 PII；隐藏定位字段按规则校验 `precision` 范围、WGS84 经纬度范围与 `accuracy` 上限，降级来源可不带坐标且不编造坐标，`Permissions-Policy: geolocation=(self)` 仅放行同源 |
| 企业微信通知 | Webhook/Secret 属敏感配置：GET 配置只返回 `hasWebhook`/`webhookMasked`（key 仅尾 4 位）/`hasSecret`，PUT 空值保持原值、显式标记才清除；Webhook 仅允许 `https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...` 且在保存与发送前双重校验，禁止 HTTP 重定向，HTTP 错误与发送记录 `last_error` 统一脱敏 URL/key/secret，不写完整 URL/Secret 到日志；Markdown 不包含公开链接、editToken 或密码，默认脱敏手机号/身份证并支持隐藏定位；测试/重试仅 `form:write` 可用 |
| XLSX 导出 | 需 `form:submission:read`（viewer 无此权限）；按 `status=active/deleted/all`（默认 active）读取提交快照映射字段，不包含 IP/UA/凭证等未导出字段（默认仅固定时间/修订列与表单字段值）；文本单元防 `= + - @` 公式注入，响应 `no-store` 且仅导出当前表单提交记录 |

## 10. 风险与取舍

| 风险 | 影响 | 应对 |
| --- | --- | --- |
| 权限漏配 | 越权 | 路由必须显式声明；`scripts/check-permissions.sh` 在 CI 中静态检查新增 `/api/v1` 路由是否声明权限；单测覆盖 403 |
| 超管锁死 | 无法管理 | 禁止停用/降级最后一个超管；当前未实现 `RESET_ADMIN_PASSWORD` 应急变量，恢复需通过数据库/部署侧人工处理 |
| 首次启动缺 env | 起不来 | 启动失败并给明确提示；部署时先建 Secret |
| 410 被缓存 | 重新启用后仍显示"已消失" | 响应 `Cache-Control: no-store`；nginx 短链代理关闭缓存，CDN 不应缓存 410 |
| 运营误删 | 链接/图片丢失 | 运营角色无 `link:delete`/`media:delete`；UI 隐藏；后端 403 兜底；删除走操作记录快照可尝试恢复 |
| 配置被线上改动 | 行为漂移、无法审计 | 无写接口；只读页面展示生效值；改配置走 Git/ConfigMap + 重启 |
| 多域名配置错 | 短链指向错域名 | `base_url` 与 `host` 一致性校验；列表页展示实际短链；单测 |
| 未知 Host | 短链 404 | `allowUnknownHost` 可回退默认域名；启动日志打印已加载域名 |
| 域名被删 | 链接全挂 | 有链接禁止删除；删除前二次确认 + 输入域名 |
| IP 头缺失/伪造 | 记录失真 | 只信任可信网段；缺失记 `none` 不报错；直连忽略头 |
| 空卷/坏配置 | 起不来/配置被重置 | 空文件才初始化；坏 JSON 退出；补键前备份；`RESET_CONFIG=1` 显式重建 |
| SQLite 单写者 | 不能水平扩 | 单副本 + Recreate；扩容换 MySQL |
| IP 归属误判 | 正常用户被拦 | 默认 404；日志可查；策略可调 |
| 会话表膨胀 | 磁盘 | 每日清理过期会话 |
| 图片盗链/磁盘 | 带宽、存储 | 默认 10MB 上限、SHA-256 去重、上传限额、清理、统计；媒体预览已加 HMAC 签名，短链图片防盗链 Referer 白名单仍在后续可选范围 |
| 媒体预览签名密钥未配置 | 重启后旧预览 URL 失效 | 生产通过 `COB_SHORT_LINK_MEDIA_SIGNING_KEY` 注入固定密钥（≥16 位） |

## 11. v1 完成定义（DoD）

**账号与权限**

1. 首次启动种入 4 个内置角色；超管账号密码来自 `COB_SHORT_LINK_INIT_ADMIN_*`，缺失或弱密码时进程直接退出并给明确提示，日志不打印密码。
2. 被重置密码后强制改密；改密后旧密码失效、其他会话被踢。env 初始密码默认不强制改密（可用 `FORCE_CHANGE=1` 打开）。
3. 超管可创建用户、改角色、停用、重置密码；被停用用户立即 401。
4. 无法停用/降级最后一个超管；无法改自己的角色。
5. 非超管访问 `/users`、`/roles` 返回 403，且菜单不显示。
6. 运营角色看不到"设置/用户/角色"菜单，直接调对应 API 也是 403；`DELETE /links/{id}` 也是 403，只能禁用。
7. 只读角色所有写接口 403。
8. 登录失败 5 次后同一用户名被限流；错误提示不泄露账号是否存在。
9. 系统设置只有 `GET /settings`；`PUT /settings` 不存在（404/405），任何角色都改不了运行期配置。

**多域名**

10. 新增两个短链域名后，同一 `code` 在两个域名下可分别建链，互不冲突。
11. 访问 `s1/abc` 与 `s2/abc` 得到各自的目标。
12. 停用域名后其短链 404；默认域名唯一；有链接的域名不能删。
13. 链接表单必须选域名，列表可按域名筛选，复制的是对应域名短链。

**核心功能**

14. 链接增删改查/搜索/分页/启停/批量创建；重启数据仍在；批量创建单次可指定 1-100 条与 4-32 位短码长度。
15. `redirect` 按 `redirectStatus`（默认 302）跳转；`image` 返回 `200 image/*` + ETag + 304/Range。
16. 禁用/过期：`redirect` 返回 `410` +「链接已消失/已过期」页；`image` 返回 `410` +「图片已消失/已过期」占位图；两者都带 `Cache-Control: no-store`，重新启用后立即恢复；未知短码 404。
17. 上传/拖拽/粘贴、四格式校验（禁 SVG）、去重、缩略图、账号隔离、每小时限额、签名预览、未引用清理。
18. 国家白名单：境外 IP 被拦、日志 `blocked`、本机可访问、空白名单不查库。
19. 访问日志含 IP、IP 来源、国家、UA、Referer、域名、结果、返回码，支持筛选、单链统计、CSV 导出、清空与保留期清理。
20. 操作记录：链接新增/修改/删除/恢复写入 `link_operations`，批量创建可导出 CSV，单条删除可恢复（不覆盖现有数据）。
21. 二维码：有权限且属于当前账号的链接可生成 PNG（size 128-1024），前端支持查看与下载。

**部署与质量**

22. 空 `config/` + 空 `data/` 启动：自动创建 `config/`、从内嵌 `defaults/config.json` 复制、释放内嵌 geo 库、建库、建 `mediaDir`（默认 `pic/`）。
23. 删配置自愈（重新复制模板）；坏 JSON 退出不覆盖；配置目录只读且缺文件时提示权限；`RESET_CONFIG=1` 可显式备份重建。
24. `docker compose up -d` 与 k8s apply 均通（k8s 样例使用 hostPath，不含 Ingress/PVC，自行配置 Ingress/Gateway 暴露多域名）；探针通过。
25. `SIGTERM` 优雅退出；镜像非 root；卷可写。
26. `gofmt -l`、`go vet ./...`、`go test ./...`、`bash scripts/check-permissions.sh`、`npm run build` 全绿；CI 另跑 `go test -race ./...`、govulncheck、`npm audit --omit=dev --audit-level=high`。
27. 关键单测：短码（按域名/保留字）、URL、两种响应、410 页/占位图与 no-store、IP 提取 7 类、白名单四态、上传/签名/配额、bootstrap（含模板复制与坏 JSON）、权限矩阵（每角色×每接口的允许/拒绝）、操作记录与恢复、链接/日志隔离、Host 路由、会话过期。
