# 技术选型与模块拆分

> 版本：v3.0　适用仓库：`cobight/CobShortLink`　形态：纯服务端 Go + Web，单 Go module，Vue3 前端构建后嵌入二进制，双端口，多用户 RBAC，多短链域名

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
| `adminAddr` | `:8080` | 登录、管理 SPA、`/api/v1/*`、`/_media/{public_id}`、探针 |
| `shortAddr` | `:8081` | `/{code}`，按 `Host` 匹配 `domains`；探针 |

两个监听独立 `http.Server` / mux / 中间件，共享 service 与 DB：

- 短链端口**没有任何**管理路由；短链域名被抓包也拿不到后台。
- 管理端口不提供 `/{code}` 跳转。
- 短链域名不写死：`domains` 表维护，`Host` 头路由，支持任意多个（受 Ingress 证书约束）。

**链接两类**：`redirect`（302 到任意 URL，含图片外链）、`image`（返回本地图片字节）。不做服务端抓取远程图片。

**失效与禁用**：链接被禁用、过期或图片丢失时，返回 `410 Gone`，内容按类型区分——`redirect` 返回「链接已消失」HTML 页，`image` 返回「图片已消失」占位图（`image/svg+xml`）。响应带 `Cache-Control: no-store`，避免重新启用后浏览器还显示旧状态。

**配置只读**：运行期**没有**修改系统配置的接口。端口、信任代理、国家策略、保留期等全部来自 `config.json` 与环境变量，改完重启生效；后台设置页只能查看生效值。

**关键约束**：

1. 单模块，容器只编译 `./cmd/server`。
2. 依赖 ≤ 6 个：sqlite、ip2region、x/image、x/crypto、go-qrcode。
3. 管理面与短链面端口物理隔离。
4. 所有管理接口默认需要登录 + 权限，新增接口必须显式声明权限。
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
│  bootstrap.Ensure：目录 → 默认配置 → 权限/超管种入 → 校验 → 迁移         │
└────────────────────────────────────────────────────────────────────────┘
```

- `auth` 是独立领域包：会话、密码、权限判断都在这里，`httpapi` 只挂中间件。
- `domain` 与 `shortlink` 分开：域名 CRUD 与 Host 路由不混进链接逻辑。
- 短链解析二级缓存：`domainID` → 域名（60s）、`domainID:code` → 链接（TTL）。

## 3. 技术选型

| 项 | 选择 | 理由 |
| --- | --- | --- |
| 语言 | Go 1.27 | 静态编译、单二进制 |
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
| 二维码 | `skip2/go-qrcode` | M4 |
| 前端 | Vue3 + TS + Vite + Element Plus + Pinia | 熟悉、组件全 |
| 前端托管 | `//go:embed all:web/dist` | 单二进制 |
| 镜像 | `alpine:3.20` + tzdata | 可排查，体积可控 |

**为什么用 DB 会话而不是 JWT**：单实例、要能"停用用户立即生效"、要能"改密踢掉其他会话"。DB 会话一条 `DELETE` 就够；JWT 还得维护黑名单。

### 3.1 依赖清单（≤ 6）

```text
modernc.org/sqlite
github.com/lionsoul2014/ip2region/binding/golang
golang.org/x/image
golang.org/x/crypto          # bcrypt
github.com/skip2/go-qrcode   # M4
```

## 4. 代码结构（单模块）

```text
cob-short-link/
├── cmd/server/main.go
├── Makefile
├── assets/ip2region_v4.xdb
├── defaults/config.json
├── deploy/
│   ├── docker/{Dockerfile,docker-entrypoint.sh}
│   ├── k8s/
│   ├── nginx/
│   └── docker-compose.yml
├── internal/
│   ├── bootstrap/bootstrap.go     # 目录/默认配置/种子/权限自检/迁移
│   ├── config/config.go
│   ├── model/{user,role,session,domain,link,media,visit,errors}.go
│   ├── store/{store.go,sqlite.go,migrations/*.sql}
│   ├── auth/
│   │   ├── service.go            # 登录/登出/改密/会话
│   │   ├── password.go           # bcrypt、策略、临时密码
│   │   ├── rbac.go               # 权限注册表、requirePerm/requireSuper
│   │   └── seed.go               # 内置角色 + 超管种入
│   ├── domain/{service.go,router.go,cache.go}
│   ├── shortlink/{service.go,code.go,url.go}
│   ├── geo/{locator.go,allowlist.go,countries.go}
│   ├── media/{service.go,inspect.go,thumb.go,storage.go}
│   ├── visit/{recorder.go,ip.go,retention.go}
│   ├── httpapi/{router.go,session.go,auth.go,users.go,roles.go,domains.go,links.go,media.go,visits.go,settings.go,spa.go}
│   └── redirect/{server.go,short.go}
├── web/src/
│   ├── views/{Login,ForcePassword,LinkList,LinkDetail,MediaLibrary,DomainList,VisitLog,Settings,UserList,RoleList}.vue
│   ├── components/{LinkFormDialog,MediaPicker,ImageDropZone,CountrySelect,DomainSelect,ModeTag,StatCards,PermCheckbox}.vue
│   ├── stores/{auth,settings,server}.ts
│   ├── router/index.ts            # meta.perm + 守卫
│   └── api/index.ts
└── docs/
```

分层规则：

1. 业务只写在 `auth`/`domain`/`shortlink`/`media`/`visit`，`httpapi` 与 `redirect` 只做适配。
2. `httpapi` 每个路由必须显式挂 `requirePerm(...)` 或 `requireSuper()`，评审卡这条；无权限声明的路由视为 bug。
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

约定：

- 时间 unix 秒；前端格式化。
- `username` 用 `COLLATE NOCASE`，`admin` 与 `Admin` 视为同一账号；创建时统一转小写。
- 用户不硬删除（`created_by` 要保留），只停用；停用后所有会话立即失效。
- `links` 唯一键是 `(domain_id, code)`，不是 `code`。
- `visits.domain_id` 冗余存一份，按域名统计不必 join。
- 删域名前必须无链接；默认域名只有在设置新默认后才能删。
- 删 media 前查引用；被引用拒绝。
- 迁移用 `embed` + `schema_migrations(version)`。

## 6. 接口清单

### 6.1 鉴权与会话

> 配置 `adminPath`（如 `/admin`）后，下列管理端路径实际都挂在 `/<adminPath>` 前缀下，例如 `/admin/auth/login`、`/admin/api/v1/links`、`/admin/_media/{public_id}`。nginx 只把该一级路径转发给管理端，其余路径交给短链服务。

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `POST` | `/auth/login` | 匿名 | `{username,password}` → 种 Cookie，返回 `{user,permissions}` |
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
| `POST` | `/roles` | `{code,name,description,permissions[]}` |
| `PATCH` | `/roles/{id}` | 内置角色只允许改 name/description，不允许改 code/permissions？—— 见下 |
| `DELETE` | `/roles/{id}` | 有用户引用或 `is_system=1` 时拒绝 |

约束（服务端强制，不只是 UI）：

- 不能改自己的角色/状态，不能停用最后一个超管。
- 内置角色 `super_admin` 不可删、不可改权限；`admin`/`operator`/`viewer` 可改权限但不能删（`is_system=1`）。
- 新用户默认 `must_change_password=1`。
- 不提供删除用户接口，只停用。
- `permissions` 必须来自注册表，出现未知 code 直接 400。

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
| `GET` | `/link-operations` | `link:audit` |
| `GET` | `/link-operations/{id}` | `link:audit` |
| `GET` | `/link-operations/{id}/csv` | `link:audit` |
| `POST` | `/link-operations/{id}/restore` | `link:restore` |
| `GET` | `/media` | `media:read`；仅当前账号关联的图片 |
| `POST` | `/media` | `media:write` |
| `DELETE` | `/media/{id}` | `media:delete`；仅逻辑删除当前账号关联 |
| `POST` | `/media/cleanup` | `media:delete` |
| `GET` | `/_media/{public_id}` | 匿名但不可枚举，仅 admin 端口 |
| `GET` | `/visits` | `visit:read` |
| `POST` | `/visits/clear` | `visit:delete` |
| `GET` | `/visits/export` | `visit:export` |
| `GET` | `/countries` | 登录即可 |
| `GET` | `/settings` | `settings:read`；**只读**，无 `PUT`，值来自配置文件与环境变量 |
| `GET` | `/server/status` | `settings:read` |

- `POST /links` 支持 `codeLength`（4-32，默认取配置 `codeLength`）与 `count`（1-100）。`count > 1` 时不能指定 `code`，整批链接与操作记录在同一事务内写入。
- 链接列表、详情、统计、二维码以及访问日志均按 `links.created_by` 隔离；没有创建链接的角色（如 viewer）列表为空。
- 批量创建合并为一条操作记录，明细保存在 `items`；CSV 导出使用创建时的快照，不受后续删除影响。
- 单条删除会保存完整快照。恢复时重新校验域名、图片和短码；短码已被占用或记录已恢复过会明确拒绝，不覆盖现有数据。

### 6.5 short 端口（:8081）

| 路由 | 行为 |
| --- | --- |
| `GET /{code}` | 按 `Host` 选域名 → 查 `(domain_id, code)`；通过则 302 / 图片字节；停用/过期 404；国家不符 404/403 |
| `HEAD /{code}` | 同上，不写 body |
| `GET /healthz` | 200 |
| `GET /readyz` | DB ping |
| 其他 | 404 |

- 未知 `Host`：默认 404；`allowUnknownHost=true` 时回退到默认域名（仅本地调试）。
- 短码大小写敏感；`Host` 大小写不敏感。
- 响应头与 302 语义同前：`ETag`、`Cache-Control: public, max-age=300`、`nosniff`。

## 7. 关键实现约定

### 7.1 短码

7 位 `[0-9a-zA-Z]`，同域名内冲突重试 5 次。自定义码 `^[0-9A-Za-z_-]{3,32}$`，撞保留字（`_media`、`healthz`、`readyz`、`api`、`assets`）拒绝。不同域名可用同一短码。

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
2. `MaxBytesReader` + `maxUploadMB`（1-100）限制总大小；multipart 只把 1MB 放内存，其余落临时文件并在请求结束时清理。
3. `DecodeConfig` 只收 png/jpeg/gif/webp，拒 SVG；像素 ≤ 50MP，单边 ≤ 12000，避免极端长条图撑爆缩略图内存。
4. 解码与缩略图生成串行执行；缩略图最长边 ≤ 2048。
5. 原子落盘 `<mediaDir>/YYYY/MM/DD/<uuid>.<ext>` + `<mediaDir>/thumbs/<uuid>.jpg`。
6. 写 `media` 行（`sha256` 唯一）与 `user_media` 关联：相同图片多个用户上传时 `media` 不新增，只补关联；同一用户重复上传不会重复建关联。
7. 管理端预览 `/_media/{public_id}?exp=...&sig=...`：HMAC-SHA256 签名绑定 public_id、原图/缩略图与过期时间，默认 1 小时；无签名或签名错误返回 404。公开面不暴露该路由。
8. 每个账号每小时最多成功上传 5 张（`uploadLimitPerHour`，0 为不限）；失败上传会归还配额。计数在进程内维护，重启后重置。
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
settings:read
```

- **没有 `settings:write`**：系统配置只能由部署时的 `config.json` / 环境变量决定，后台只读。任何角色（包括超管）都不能通过 API 修改运行期配置。
- 超管 = `role.code == "super_admin"`，绕过所有业务权限判断；`user:*`/`role:*` 不进入注册表，用户/角色接口用 `requireSuper()` 硬校验。
- 内置角色种子（幂等）：

| code | name | permissions |
| --- | --- | --- |
| `super_admin` | 超级管理员 | `["*"]` |
| `admin` | 管理员 | 除用户/角色外的全部业务权限，含 `link:delete`、`link:audit`、`link:restore`、`media:delete`、`domain:write`、`settings:read` |
| `operator` | 运营 | `link:read/write`、`media:read/write`、`visit:read`、`domain:read`。**无 `link:delete`、无 `media:delete`**，只能禁用链接 |
| `viewer` | 只读 | 所有 `:read` |

- 运营点"删除"在 UI 上不可见，直接调 `DELETE /links/{id}` 返回 403；禁用（`POST /links/{id}/status`）走 `link:write`，允许。

**超管种子（env only）**：

- 仅在 `users` 表为空时执行；已有用户则完全忽略 env，不覆盖任何账号。
- 读 `COB_SHORT_LINK_INIT_ADMIN_USERNAME`（默认 `admin`）与 `COB_SHORT_LINK_INIT_ADMIN_PASSWORD`（**必填**）。
- 密码必须满足策略；不满足或缺失 → **启动失败**（退出码 1），提示"请通过 Secret 注入 `COB_SHORT_LINK_INIT_ADMIN_PASSWORD`"，**不回退随机密码、不打印明文、不写入配置文件**。
- 默认不强制改密（env 已被视为部署方显式设置的密钥）；`COB_SHORT_LINK_INIT_ADMIN_FORCE_CHANGE=1` 可强制首次登录改密。

**登录流程**：

1. 校验用户名/密码（bcrypt），失败计数（IP 10 次/5 分钟，用户名 5 次/5 分钟）→ 429。
2. 生成 32 字节随机 token，`sha256` 存 `sessions`，明文只进 Cookie。
3. 更新 `last_login_at`；若 `must_change_password=1`，前端强制跳改密页。
4. 每次请求 `session` 中间件：查 `token_hash` → 校验 `expires_at` → 加载 user + role（停用/角色不存在即 401），刷新 `last_seen_at`（节流：每分钟最多写一次）。
5. 改密成功：删除该用户其他会话，保留当前会话。
6. 定时任务：每天清理过期会话。

**权限判断**：`requirePerm("link:write")` 读中间件注入的 `Principal`，超管直接通过；否则查 `permissions` 集合。无权限返 403（不是 404，便于排查）。

**菜单**：`/auth/me` 返回 `permissions`，前端 `router` 的 `meta.perm` 与侧边栏 `v-if` 都基于它；超管显示全部。菜单隐藏只是体验，**后端仍然逐接口校验**。

**密码策略**：≥10 位、≤72 字节（bcrypt 上限）、不能等于用户名；bcrypt cost 12；重置生成 16 位随机临时密码，仅回显一次。

### 7.7 多短链域名路由

```text
Host 头 → 去端口、小写 → domains 缓存（TTL 60s）
  ├─ 命中且 status=1 → domainID
  ├─ 命中但停用 → 404
  └─ 未命中 → allowUnknownHost ? 默认域名 : 404
→ 查 (domainID, code) 缓存 → DB
```

- 缓存 key：`domainID` → Domain、`domainID:code` → Link；域名增删改时主动失效。
- `link.shortURL = domain.base_url + "/" + code`，由后端拼，前端不拼。
- 同一 `code` 在不同域名互不影响；改域名 `host/base_url` 后所有短链立即指向新地址（DB 只存关系）。
- 域名列表页显示每个域名的链接数；默认域名有唯一索引保证只有一个。
- Ingress/nginx 每个短链域名一条规则，全部指向 `:8081`。

### 7.8 配置与优先级

```text
configVersion, adminAddr, shortAddr, adminPath,
sessionTTLHours(168), cookieSecure(默认按请求协议判断), loginMaxAttempts, loginWindowMinutes,
trustProxy, trustedProxies, clientIPHeaders,
redirectStatus, blockedStatus, defaultExpireDays, codeLength, allowUnknownHost,
visitRetentionDays, allowLAN, unknownCountryPolicy, defaultCountryAllow,
mediaDir, maxUploadMB, thumbWidth, uploadLimitPerHour, geoV4Path, geoV6Path, logLevel, logFormat
```

- `mediaSigningKey` 仅从环境变量 `COB_SHORT_LINK_MEDIA_SIGNING_KEY` 读取，不写入配置文件，也不出现在设置页；留空时启动随机生成。

优先级：**flag > `COB_SHORT_LINK_*` env > 文件 > 默认值**。运行期**只读**：没有任何接口能改这些值，改配置必须改文件/环境变量后重启。

- 首次启动相关 env：`COB_SHORT_LINK_INIT_ADMIN_USERNAME`（默认 `admin`）、`COB_SHORT_LINK_INIT_ADMIN_PASSWORD`（**必填**）、`COB_SHORT_LINK_INIT_ADMIN_FORCE_CHANGE`、`COB_SHORT_LINK_DEFAULT_DOMAIN`、`COB_SHORT_LINK_DEFAULT_DOMAIN_BASE_URL`。
- 会话相关：`COB_SHORT_LINK_SESSION_TTL_HOURS`、`COB_SHORT_LINK_COOKIE_SECURE`。
- 管理端路径：`COB_SHORT_LINK_ADMIN_PATH`（如 `/admin`，空值表示根路径；必须与 nginx 模板使用同一个值）。
- 配置文件**不含任何密码或密钥**；`INIT_ADMIN_PASSWORD` 只从环境变量读取，不写入文件、不打印。
- 配置写回仅用于"补缺失键"：临时文件 + fsync + rename。
- SQLite DSN 开 WAL / busy_timeout / foreign_keys，`SetMaxOpenConns(1)`。

### 7.9 启动引导（`bootstrap.Ensure`）

```text
/app
├── cob-short-link
├── defaults/{config.json, geo/ip2region_v4.xdb}
├── config/                 # 卷
└── data/                   # 卷：cob-short-link.db、pic/、geo/、tmp/
```

每次启动顺序执行，幂等：

1. 解析路径（flag > env > 默认）。
2. 建目录：`config/`、`data/`、`data/pic`、`data/geo`、`data/tmp`，模式 0755；**`config/` 不存在就自动创建**。
3. 配置文件：
   - 目标 `config/config.json` **不存在、0 字节或只有空白** → 从 `defaults/config.json` **复制模板**（复制而非软链，模板保持原样），经临时文件 + fsync + rename 落位，日志记录"已从模板初始化配置"。
   - `config/` 存在但不可写且文件缺失 → 退出码 1，提示检查卷挂载与 UID/GID。
   - 存在但 JSON 非法 → **不覆盖**，退出码 1，提示备份或 `COB_SHORT_LINK_RESET_CONFIG=1` 重建。
   - 存在且合法 → 与默认值深合并补缺失键（升级新增项自动出现），改前备份 `config.json.bak-<ts>`。
4. 写权限自检（`data/`、`pic/`），失败提示 UID/GID 与 `fsGroup`。
5. geo 库：缺失则从 `defaults/geo/` 复制；`VerifyFromFile` 失败则 `geoReady=false` 降级。
6. 打开 DB，跑迁移。
7. 种子：内置角色 upsert；`users` 为空时读取 `COB_SHORT_LINK_INIT_ADMIN_USERNAME/PASSWORD` 建超管（**密码必填**，缺失或弱密码直接退出）；域名表为空且 env 有默认域名时创建（角色/超管在 `auth/seed.go`，默认域名在 `domain`）。
8. 启动两个 listener。

`deploy/docker/docker-entrypoint.sh` 只做 `umask + exec`，`SIGTERM` 直达进程；关闭顺序：停两个 listener → flush 日志 → 关 DB → 关 geo。

### 7.10 失效链接的呈现（410）

禁用、过期、或图片记录丢失时，统一返回 **`410 Gone`**，按链接类型给不同内容：

| 类型 | `Content-Type` | 内容 |
| --- | --- | --- |
| `redirect` | `text/html; charset=utf-8` | 「链接已消失」页（过期则为「链接已过期」） |
| `image` | `image/svg+xml` | 「图片已消失」占位图（内嵌，可直接贴到 `<img>`） |

- 响应头 `Cache-Control: no-store`、`X-Content-Type-Options: nosniff`，避免重新启用后浏览器/代理仍显示旧状态。
- 页面与占位图**内嵌在二进制**（`//go:embed`），不依赖外部资源，也不含目标地址等敏感信息。
- 访问日志记 `result=disabled|expired`、`status_code=410`，仍可在后台排查。
- 未知短码仍是 `404`（不暴露"曾经存在"）；国家拦截按 `blockedStatus`（404/403）。


## 8. 构建与部署

### 8.1 本地

```bash
# 后端（本地可不验密码，但仍需给初始账号密码以完成种子）
COB_SHORT_LINK_INSECURE_NO_AUTH=1 \
COB_SHORT_LINK_INIT_ADMIN_PASSWORD=devpassword123 \
go run ./cmd/server --config ./dev/config.json --data-dir ./dev/data
# 前端（Vite 代理 /api、/_media 到 :8080）
cd web && npm run dev
```

`INSECURE_NO_AUTH` 仅本地开发：跳过登录校验并伪造超管身份，启动日志醒目警告，生产禁用。

### 8.2 镜像

多阶段：`node` 构建 `web/dist` → `golang` 编译 `./cmd/server` → `alpine` 运行；`CGO_ENABLED=0`、非 root、`EXPOSE 8080 8081`、两卷、entrypoint `exec`。

### 8.3 k3s

- `Service` 两个端口：`admin:8080`、`short:8081`。
- `Ingress`：管理域名 → 8080；每个短链域名 → 8081（一条 rule）。
- `replicas: 1` + `Recreate`；两个 PVC（config、data）；`fsGroup: 10001`；探针 `/healthz`、`/readyz`。
- 多域名 TLS 用 cert-manager，按 host 签证书。
- **首次启动必须注入** `COB_SHORT_LINK_INIT_ADMIN_USERNAME` / `COB_SHORT_LINK_INIT_ADMIN_PASSWORD`（来自 Secret）；缺失时 Pod 启动失败，日志给出明确提示。账号建成后 Secret 可保留或删除，后续启动不再读取。

### 8.4 nginx

- 管理域名：`proxy_pass :8080`，`client_max_body_size 12m`。
- 短链域名：每个 `server_name` 一条，`proxy_pass :8081`。
- 两边都必须透传 `Host`、`X-Real-IP`、`X-Forwarded-For`、`X-Forwarded-Proto`。
- 同域名部署时只把 `COB_SHORT_LINK_ADMIN_PATH`（如 `/admin`）下的一级路径交给管理端，其余路径全部交给短链服务；nginx 模板由 envsubst 渲染，应用与 nginx 必须使用同一个路径值。

## 9. 安全

| 面 | 措施 |
| --- | --- |
| 登录 | bcrypt cost 12；失败限流（IP+用户名）；不区分"用户不存在/密码错"的提示 |
| 会话 | 32 字节随机 token，存 hash；HttpOnly + Secure + SameSite=Lax；停用用户/改密即失效 |
| CSRF | 非 GET 要求 `X-Requested-With` + Origin 校验；不用 Cookie 做权限载体之外的事 |
| 越权 | 每个路由显式 `requirePerm`；用户/角色接口 `requireSuper`；服务端再校验"不能改自己/最后一个超管" |
| 端口隔离 | 短链端口无管理路由 |
| 上传 | 四格式、禁 SVG、10MB、50MP、随机文件名、目录不在静态根 |
| 预览 | `public_id` 不可枚举；仅 admin 端口 |
| 配置 | 运行期只读，无写接口；配置文件不含密钥；超管初始密码只从 env 读取、不打印、不落盘 |
| 敏感信息 | 密码哈希、token 明文、临时密码都不进日志/响应（临时密码仅创建时回显一次） |
| 暴力破解 | 登录限流 + 会话过期 + 密码策略 |

## 10. 风险与取舍

| 风险 | 影响 | 应对 |
| --- | --- | --- |
| 权限漏配 | 越权 | 路由必须显式声明；CI 里加"新增路由未声明权限"的静态检查（M4）；单测覆盖 403 |
| 超管锁死 | 无法管理 | 禁止停用/降级最后一个超管；`COB_SHORT_LINK_RESET_ADMIN_PASSWORD` 应急（M4） |
| 首次启动缺 env | 起不来 | 启动失败并给明确提示；部署时先建 Secret |
| 410 被缓存 | 重新启用后仍显示"已消失" | 响应 `Cache-Control: no-store`；文档提示 nginx/CDN 不要缓存 410 |
| 运营误删 | 链接/图片丢失 | 运营角色无 `link:delete`/`media:delete`；UI 隐藏；后端 403 兜底 |
| 配置被线上改动 | 行为漂移、无法审计 | 无写接口；只读页面展示生效值；改配置走 Git/ConfigMap + 重启 |
| 多域名配置错 | 短链指向错域名 | `base_url` 与 `host` 一致性校验；列表页展示实际短链；单测 |
| 未知 Host | 短链 404 | `allowUnknownHost` 可回退默认域名；启动日志打印已加载域名 |
| 域名被删 | 链接全挂 | 有链接禁止删除；删除前二次确认 + 输入域名 |
| IP 头缺失/伪造 | 记录失真 | 只信任可信网段；缺失记 `none` 不报错；直连忽略头 |
| 空卷/坏配置 | 起不来/配置被重置 | 空文件才初始化；坏 JSON 退出；补键前备份 |
| SQLite 单写者 | 不能水平扩 | 单副本 + Recreate；扩容换 MySQL |
| IP 归属误判 | 正常用户被拦 | 默认 404；日志可查；策略可调 |
| 会话表膨胀 | 磁盘 | 每日清理过期会话 |
| 图片盗链/磁盘 | 带宽、存储 | 10MB、去重、清理、统计；M5 签名/Referer |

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

14. 链接增删改查/搜索/分页/启停；重启数据仍在。
15. `redirect` 302 正确；`image` 返回 `200 image/*` + ETag + 304。
16. 禁用/过期：`redirect` 返回 `410` +「链接已消失」页；`image` 返回 `410` +「图片已消失」占位图；两者都带 `Cache-Control: no-store`，重新启用后立即恢复。
17. 上传/拖拽/粘贴、去重、缩略图、引用保护、未引用清理。
18. 国家白名单：境外 IP 被拦、日志 `blocked`、本机可访问、空白名单不查库。
19. 访问日志含 IP、IP 来源、国家、UA、Referer、域名、结果、返回码。

**部署与质量**

20. 空 `config/` + 空 `data/` 启动：自动创建 `config/`、从 `defaults/` 复制 `config.json`、建库、建 `pic/`。
21. 删配置自愈（重新复制模板）；坏 JSON 退出不覆盖；配置目录只读且缺文件时提示权限。
22. `docker compose up -d` 与 k8s apply 均通；两个端口、多个短链域名的 Ingress 都通；探针通过。
23. `SIGTERM` 优雅退出；镜像非 root；卷可写。
24. `gofmt -l`、`go vet ./...`、`go test ./...`、`npm run build` 全绿。
25. 关键单测：短码（按域名）、URL、两种响应、410 页/占位图与 no-store、IP 提取 7 类、白名单四态、上传、bootstrap（含模板复制）、权限矩阵（每角色×每接口的允许/拒绝）、Host 路由、会话过期。
