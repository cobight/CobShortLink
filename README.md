# CobShortLink

纯服务端短链系统：**Go + Vue3 + Web**，单 Go module，单二进制，双端口，多用户 RBAC，多短链域名。

- **管理端**：`:8080` 提供管理 SPA、`/api/v1/*`、图片预览与探针。
- **短链端**：`:8081` 只提供 `/{code}` 与探针，按 `Host` 头路由到多个短链域名。
- **无注册**：超管创建用户、分配角色；用户/角色管理只对超管开放。
- **配置只读**：端口、信任代理、国家策略、保留期等全部来自 `config.json` 与环境变量，后台只读展示。

详细设计见 [`docs/README.md`](./docs/README.md)、[`docs/tech-stack-and-modules.md`](./docs/tech-stack-and-modules.md)、[`docs/roadmap.md`](./docs/roadmap.md)。

## 功能

- 用户名 + 密码登录，DB 会话（HttpOnly Cookie），改密/停用立即踢会话
- 细粒度权限：`link:*` / `media:*` / `visit:*` / `domain:*` / `settings:read`
- 内置四套角色：超级管理员、管理员、运营、只读；支持自定义角色
- 多短链域名：增删改、启停、设默认；同一短码可在不同域名下重复
- 链接与访问日志按创建人隔离：每个账号只查询自己创建的链接及其访问记录
- 链接类型：`redirect`（302 任意 http/https 地址）与 `image`（本地图片）
- 批量创建：可指定短码长度（4-32 位）与数量（单次最多 100 条），批量结果可一键复制
- 操作记录：记录链接新增/修改/删除，批量创建可导出 CSV，单条删除可尝试恢复
- 国家/地区白名单（ip2region 离线库，内网/未知国家策略可配）
- 访问日志：时间、IP、IP 来源、国家、UA、Referer、结果、返回码、域名
- 媒体库：拖拽/粘贴上传、SHA-256 全局去重、缩略图、引用保护、未引用清理；每账号只看自己的图片，每账号每小时最多 5 张，预览 URL 带签名
- 失效语义：禁用/过期返回 `410` +「链接已消失 / 图片已消失」占位内容，`Cache-Control: no-store`
- 图片响应支持 `ETag` / `304` / Range
- 二维码、CSV 导出、只读设置页
- Docker / docker compose / k8s / nginx 样例，空卷自举

## 技术栈

| 层 | 选型 |
| --- | --- |
| 后端 | Go 1.27、标准库 `net/http`、`log/slog` |
| 存储 | SQLite（`modernc.org/sqlite`，纯 Go 无 CGO）+ 手写 SQL + embed 迁移 |
| 认证 | bcrypt cost 12、随机会话 token（DB 存 SHA-256） |
| 地理 | `ip2region` 离线 IPv4 库 |
| 图片 | `golang.org/x/image`（PNG/JPEG/GIF/WebP + 缩略图） |
| 二维码 | `skip2/go-qrcode` |
| 前端 | Vue 3.5、TypeScript 5.9、Vite 8、Element Plus 2.14、Pinia 4、Vue Router 4 |
| 部署 | 多阶段 Dockerfile、alpine 运行镜像、k3s/Docker |

## 快速开始

### 环境

- Go **1.27+**
- Node **22.18+ 或 24.11+**（Vite 8 与 vue-router 5 的依赖要求）
- 首次启动必须注入初始超管密码（不会写入配置文件）

### 本地运行

```bash
# 1. 构建前端（产物会被 //go:embed 打进二进制）
cd web
npm ci
npm run build
cd ..

# 2. 启动后端
export COB_SHORT_LINK_INIT_ADMIN_PASSWORD='devpassword123'
go run ./cmd/server \
  --config ./dev/config.json \
  --data-dir ./dev/data \
  --admin-addr :8080 \
  --short-addr :8081
```

打开 <http://localhost:8080>，使用 `admin / devpassword123` 登录。

也可以使用 Makefile：

```bash
make build          # 前端 + 单二进制 -> bin/cob-short-link
make test           # go test ./...
make check          # gofmt + go vet + go test + 前端类型检查/构建
COB_SHORT_LINK_INIT_ADMIN_PASSWORD=devpassword123 make dev
```

### 前端联调

```bash
cd web
npm install
npm run dev
```

Vite 默认 `http://localhost:5173`，会把 `/api`、`/auth`、`/_media` 代理到 `http://localhost:8080`，并改写 Origin 通过 CSRF 同源校验。

## 配置

优先级：**命令行 flag > `COB_SHORT_LINK_*` 环境变量 > `config/config.json` > 内置默认值**。

首次启动时：

1. 自动创建 `config/`、`data/`、`data/pic`、`data/geo`、`data/tmp`
2. `config/config.json` 缺失、0 字节或只有空白 → 从内置模板复制
3. 配置缺少新增键 → 备份为 `config.json.bak-<ts>` 后补全
4. 坏 JSON → 拒绝启动，不覆盖；需要重建时设置 `COB_SHORT_LINK_RESET_CONFIG=1`
5. 释放内置 ip2region 库到 `data/geo/`；库损坏则降级到 `unknownCountryPolicy`

常用环境变量：

| 变量 | 说明 |
| --- | --- |
| `COB_SHORT_LINK_INIT_ADMIN_USERNAME` | 初始超管用户名，默认 `admin` |
| `COB_SHORT_LINK_INIT_ADMIN_PASSWORD` | **首次启动必填**，不落盘、不打印 |
| `COB_SHORT_LINK_INIT_ADMIN_FORCE_CHANGE` | `1` 时首次登录强制改密 |
| `COB_SHORT_LINK_ADMIN_ADDR` / `COB_SHORT_LINK_SHORT_ADDR` | 两个监听地址 |
| `COB_SHORT_LINK_ADMIN_PATH` | 管理端一级路径前缀，如 `/admin`；为空表示挂在根路径 |
| `COB_SHORT_LINK_DEFAULT_DOMAIN` / `_BASE_URL` | 空域名表时创建默认短链域名 |
| `COB_SHORT_LINK_DATA_DIR` / `COB_SHORT_LINK_CONFIG` | 数据目录 / 配置文件路径 |
| `COB_SHORT_LINK_UPLOAD_LIMIT_PER_HOUR` | 每个账号每小时上传上限，默认 `5`，`0` 为不限 |
| `COB_SHORT_LINK_MEDIA_SIGNING_KEY` | 媒体预览 URL 签名密钥，至少 16 位；留空则每次启动随机生成 |
| `COB_SHORT_LINK_LOG_FORMAT` | `text` 或 `json` |
| `COB_SHORT_LINK_INSECURE_NO_AUTH` | 仅本地开发：跳过登录并伪造超管，生产禁用 |

完整配置项见 [`defaults/config.json`](./defaults/config.json) 与文档第 7.8 节。

> 系统**没有**写配置接口：`PUT /api/v1/settings` 不存在，任何角色都不能从后台修改运行期配置。

## 部署

### Docker

```bash
docker build -f deploy/docker/Dockerfile -t cob-short-link:latest .

docker run -d --name cob-short-link \
  -p 8080:8080 -p 8081:8081 \
  -e COB_SHORT_LINK_INIT_ADMIN_PASSWORD='CHANGE_ME' \
  -v "$PWD/config:/app/config" \
  -v "$PWD/data:/app/data" \
  cob-short-link:latest
```

`CHANGE_ME` 故意不满足密码策略；请替换为强密码，否则服务会拒绝启动。

镜像默认 `COB_SHORT_LINK_ADMIN_PATH=/admin`，管理端访问 `http://localhost:8080/admin/`；显式设置为空可恢复根路径模式。

### 预构建镜像

推送带 `v` 前缀的标签（例如 `v1.2.3`）时，GitHub Actions 会自动构建 `linux/amd64` / `linux/arm64` 镜像并推送到 GitHub Packages，镜像版本自动去掉 `v` 前缀：

```bash
git tag v1.2.3
git push origin v1.2.3

docker pull ghcr.io/cobight/cob-short-link:1.2.3
```

也可以在 Actions 页面手动触发 `Build and Push Image`，输入带 `v` 前缀的标签。若包不可见，可在 GitHub 的 Package settings 中调整可见性。

### docker compose

```bash
cd deploy
cp .env.example .env 2>/dev/null || true
# 先编辑 deploy/.env，把 COB_SHORT_LINK_INIT_ADMIN_PASSWORD 换成强密码
# COB_SHORT_LINK_ADMIN_PATH 默认 /admin，应用与 nginx 会共用该值
docker compose up -d --build
```

启动后通过 `http://localhost/admin/` 访问管理端，其余路径均为短链服务。

### k3s / Kubernetes

```bash
# 先在 deployment.yaml 中替换 Secret 的占位密码，或改用 External Secrets
kubectl apply -f deploy/k8s/deployment.yaml
```

要点：单副本 + `Recreate`、hostPath 目录 `/data/cob-short-link/config` 与 `/data/cob-short-link/data`、initContainer 修正目录属主为 `10001:10001`、`fsGroup: 10001`、Service 默认 `ClusterIP`、探针 `/healthz` / `/readyz`。示例 Deployment 使用 GHCR 镜像 `ghcr.io/cobight/cob-short-link:0.0.12`，未包含 Ingress。管理端一级路径在 ConfigMap 的 `COB_SHORT_LINK_ADMIN_PATH` 中配置（默认 `/admin`）。

hostPath 与节点绑定：单节点可直接使用；多节点集群需要配合 `nodeSelector`/`affinity` 固定 Pod，或改用 local PV。升级、迁移节点前请备份 `/data/cob-short-link`。

本地访问：

```bash
kubectl -n cob-short-link port-forward svc/cob-short-link 8080:8080 8081:8081
```

管理端地址：`http://localhost:8080/admin`；短链端口为 `8081`。

如果使用自己的 Ingress/Gateway 暴露 HTTPS，需要自行添加路由，并保留原始 `Host` 与 `X-Forwarded-Proto` 头：CSRF 同源校验和 Secure Cookie 会按它们自动判断，无需再配置固定域名。首次初始化仍可通过 `COB_SHORT_LINK_DEFAULT_DOMAIN` / `_BASE_URL` 种入默认短链域名。Data、Config、日志路径已由镜像默认值提供，无需重复设置。创建第一个短链域名可以在后台完成，不必通过环境变量种入。若 GHCR 包是私有的，还需为 Pod 配置 `imagePullSecrets`。

### nginx 与管理端一级路径

[`deploy/nginx/cob-short-link.conf`](./deploy/nginx/cob-short-link.conf) 是 envsubst 模板，由 nginx 官方镜像在容器启动时渲染。核心规则：

- 只有 `${COB_SHORT_LINK_ADMIN_PATH}/…`（默认 `/admin`）转发到管理端 `:8080`，包括 SPA、API、`/_media` 预览
- 其余所有一级路径都转发到短链服务 `:8081`
- 管理端保留原始路径，Go 服务按 `COB_SHORT_LINK_ADMIN_PATH` 去掉前缀后处理，并把 SPA 的 base、API、媒体预览统一挂到该前缀下
- SPA 入口 `index.html` 返回 `Cache-Control: no-store`，带哈希的 `assets/*` 长期缓存；发版后旧页面加载已删除的 chunk 会自动刷新一次，反向代理/CDN 不应缓存入口 HTML
- 代理会透传 `Host` / `X-Real-IP` / `X-Forwarded-For` / `X-Forwarded-Proto`

`docker compose` 会把同一个 `COB_SHORT_LINK_ADMIN_PATH` 同时注入应用与 nginx，因此只需在 `.env` 中设置一次：

```dotenv
COB_SHORT_LINK_ADMIN_PATH=/admin
```

直接运行 Go 容器时，也设置相同变量；不设置则保持原来的根路径模式。管理端路径变化后旧书签需要改为新地址，Session Cookie 的 `Path` 也会自动收窄到该前缀。

## 项目结构

```text
.
├── cmd/server/              # main、优雅关闭、访问日志中间件
├── internal/
│   ├── auth/                # 登录、会话、密码、RBAC、种子
│   ├── bootstrap/           # 空卷自举、配置模板、geo 释放
│   ├── config/              # flag/env/json/默认值
│   ├── domain/              # 域名 CRUD + Host 路由 + TTL 缓存
│   ├── geo/                 # ip2region、LAN 判定、白名单
│   ├── httpapi/             # 管理端路由、CSRF、权限中间件、SPA
│   ├── media/               # 上传、去重、缩略图、存储
│   ├── model/               # 领域模型与错误
│   ├── redirect/            # 短链端（无任何管理路由）
│   ├── shortlink/           # 短码、URL、CRUD、解析缓存
│   ├── store/               # SQLite + embed 迁移
│   └── visit/               # IP 提取、批量记录、保留期
├── web/                     # Vue3 + TS + Vite 管理 SPA（dist 内嵌）
├── defaults/config.json     # 配置模板（embed）
├── assets/                  # ip2region_v4.xdb（embed）
├── deploy/                  # compose / k8s / nginx
├── scripts/                 # 权限检查、冒烟脚本
└── .github/workflows/ci.yml # CI：gofmt/vet/test/前端构建/二进制/Docker
```

## 测试与 CI

```bash
go test ./...                 # 单元 + HTTP 集成测试
go vet ./...
cd web && npm run build       # vue-tsc 类型检查 + 生产构建
bash scripts/check-permissions.sh
bash scripts/smoke.sh         # 对已启动实例做端到端冒烟
```

CI（`.github/workflows/ci.yml`）在 push / PR 上执行：

1. `gofmt -l` 检查
2. `go vet ./...`
3. `go test -race ./...`
4. 路由权限声明检查
5. 前端 `npm ci && npm run build`
6. 编译单二进制并上传 artifact
7. Docker 多阶段构建（不推送）

## 安全基线

- bcrypt cost 12；登录按 IP + 用户名限流；错误提示不区分账号是否存在
- 会话 token 32 字节随机，DB 只存 SHA-256；HttpOnly + SameSite=Lax；HTTPS 请求自动加 Secure
- 非 GET 请求校验 `X-Requested-With: fetch` 与同源 Origin/Referer
- 每个管理路由显式权限声明；用户/角色接口硬校验超管
- 短链端口物理隔离，无 `/api`、`/auth`、`/_media`
- 上传仅 PNG/JPEG/GIF/WebP，禁 SVG，单张 10MB / 5000 万像素，随机文件名；每个账号每小时最多 5 张
- 媒体预览 `/_media/{publicID}` 必须携带 HMAC 签名与过期时间，默认 1 小时有效
- 失效链接 `410` + `no-store`；未知短码 `404`
- 初始超管密码只从环境变量读取，不写入文件、不打印日志

## License

见 [LICENSE](./LICENSE)。
