# AGENTS.md — CobShortLink 项目规则

本文件是自动化代理与人类贡献者共同遵守的项目规则。修改代码、配置、文档或部署文件时，必须同时遵守本文件。

## 1. 语言与注释规范（强制）

- **所有代码注释必须使用中文**，包括 Go、TypeScript、Vue、Shell、SQL、YAML、Dockerfile、nginx 配置等。
- Go 导出标识符的文档注释必须以标识符本身开头，例如：
  ```go
  // HashPassword 使用 bcrypt 对明文密码进行哈希。
  func HashPassword(password string) (string, error) { ... }
  ```
- 注释中的技术专有名词、函数名、变量名、协议名、URL、错误码可以保留英文。
- 以下工具指令必须保持原始英文形式，不要翻译：
  - `//go:embed`
  - `#!/usr/bin/env bash`、`#!/bin/sh`
  - `# syntax=docker/dockerfile:1`
  - `/// <reference types="vite/client" />`
- 新增或修改代码时，必须检查是否引入了英文注释；代码评审将中文注释作为必检项。
- 面向用户的错误文案、日志说明、文档、提交信息统一使用中文。

## 2. 项目命名

- 展示名：**CobShortLink**
- Go module：`github.com/cobight/CobShortLink`
- 二进制、镜像、容器、k8s 资源：`cob-short-link`
- 环境变量前缀：`COB_SHORT_LINK_`
- Cookie：`cob_short_link_sid`
- SQLite：`data/cob-short-link.db`
- 前端包名：`cob-short-link-web`

不要重新引入 `halfbeak` 或其他历史名称。

## 3. 架构与端口纪律

- 单 Go module，容器只编译 `./cmd/server`。
- 管理端 `:8080`：管理 SPA、公开表单 SPA `/form/*`（根路径，不带 `adminPath` 前缀）、`/api/v1/*`、`/auth/*`、`/_media/*`、探针。
- 短链端 `:8081`：只允许 `GET/HEAD /{code}`、`/healthz`、`/readyz`。
- 短链端禁止出现 `/api`、`/auth`、`/_media` 等管理路由。
- 业务逻辑放在 `internal/auth`、`domain`、`shortlink`、`media`、`visit`、`form`；`httpapi` 与 `redirect` 只做适配。
- `bootstrap` 不导入领域包，种子逻辑放在 `auth/seed.go`，由 `main` 调用。

## 4. 权限与安全

- 每个 `/api/v1` 管理路由必须显式声明 `requirePerm(...)`、`requireSuper()` 或 `loginRequired()`；匿名路由仅限登录、探针、`ping`、不可枚举的媒体预览，以及必须显式使用 `a.public(...)` 包装的 `/api/v1/public/forms/` 公开表单接口与 `/api/v1/crypto/params` 公开加密参数接口（不加载 Session，仍经过全局 CSRF 与同源校验；权限脚本需保留对应白名单）。
- 敏感 settings 接口（`GET/PUT /api/v1/settings/runtime`、`GET /api/v1/settings/amap`）必须经 `a.encrypted(...)` 应用层加密中间件（P-256 ECDH + HKDF-SHA256 + AES-256-GCM），拒绝明文请求并返回 `crypto_required`；其它接口保持原行为。协议细节见 `docs/data-encryption.md` 第 9 节。
- 用户、角色管理接口只允许超级管理员访问，不能通过角色授予。
- 新增写接口必须考虑 CSRF、同源校验、参数校验与权限校验。
- 密码只允许 bcrypt 哈希；禁止在日志、响应、配置文件中出现明文密码、Session token 或临时密码。
- 初始超管密码只能来自环境变量/Secret；缺失或弱密码必须拒绝启动。
- 上传仅允许 PNG/JPEG/GIF/WebP，禁止 SVG；保持大小、像素、路径与 MIME 校验。
- 链接目标只允许 `http`/`https`；禁止 `javascript:`、`data:`、`file:`、`vbscript:`。
- 失效链接统一返回 `410` 与 `Cache-Control: no-store`；未知短码返回 `404`。
- 系统配置运行期只读，禁止新增修改运行期配置的接口。
- 不要提交 `.env`、真实密码、Session、数据库、上传图片或任何密钥到 Git。

## 5. 质量门禁

提交前至少执行：

```bash
gofmt -w .
go vet ./...
go test ./...
bash scripts/check-permissions.sh
cd web && npm run build
```

- Go 代码必须通过 `gofmt`、`go vet`、`go test ./...`。
- 前端必须通过 `vue-tsc` 类型检查与生产构建。
- 权限相关改动必须同时覆盖“允许”和“拒绝”两类测试。
- 修改安全相关代码后，运行 `govulncheck ./...`；前端生产依赖运行 `npm audit --omit=dev`。
- CI 必须保持 `.github/workflows/ci.yml` 全绿。

## 6. 依赖与配置

- 依赖优先选择最新稳定版，并锁定版本；升级依赖单独提交。
- 直接 Go 依赖保持精简；不要为了小功能引入大型框架。
- 配置优先级：命令行 flag > `COB_SHORT_LINK_*` 环境变量 > `config/config.json` > 内置默认值。
- 新增配置项必须同时更新：
  - `internal/config/config.go`
  - `defaults/config.json`
  - README 或相关文档
- 迁移使用 `internal/store/migrations/*.sql`，不要修改已执行的历史迁移；新增迁移按序号追加。

## 7. 提交与交付

- 提交信息使用中文，遵循 `feat(auth): 增加权限中间件`、`fix(media): 修复路径校验` 这类格式。
- 一个提交只做一件事；不要顺手重构无关模块。
- 修改接口、权限或数据模型时，同步更新前端、测试与文档。
- 交付前说明已验证的命令、测试结果与残余风险。
