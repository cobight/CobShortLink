# 敏感数据加密方案（事项 35）

本文档说明 CobShortLink 的应用层字段加密设计、主密钥管理、启动必填校验、旧数据加密迁移与清理、密钥轮换流程、加密范围与明文边界，以及检索与部署注意事项。

## 1. 目标与总体设计

- 加密算法：**AES-256-GCM**，每条密文使用 `crypto/rand` 生成的随机 12 字节 nonce。
- 密文格式：`enc:v1:<keyId>:<base64(nonce|ciphertext|tag)>`
  - `v1` 为密文格式版本；
  - `keyId` 为主密钥 SHA-256 摘要前 8 字节的十六进制短标识（16 个字符），仅用于识别解密密钥，不泄露密钥本身；
  - payload 为 `12 字节 nonce || GCM 密文 || 16 字节 tag` 的标准 base64。
- AAD（附加认证数据）：固定绑定 `表名:列名:记录ID`，例如 `forms:name:12`、`form_notifications:wecom_secret:3`、`app_settings:s3_secret_access_key:1`。
  - 密文被搬移到其它列、其它记录或其它表时认证失败，不会被解密成错误数据；
  - 删除或清空字段保持空字符串 `""`（不生成无意义密文）。
- 加解密边界放在 **store 层**：业务服务、HTTP API、JSON 响应、XLSX 导出、企业微信通知、版本比较/冲突检测、密码校验等全部继续使用解密后的领域模型，外部接口行为保持不变。
- 空主密钥或非法主密钥时**即使数据库尚未包含加密数据也拒绝启动**。

实现位置：

- `internal/datacrypt/`：AES-GCM 加解密、主密钥格式解析、keyId、AAD 绑定、密钥环与 `Reencrypt`。
- `internal/config/`：启动必填环境变量解析、汇总校验与规范化。
- `internal/store/crypto.go`：加密列清单、字段加解密、启动加密迁移、密钥轮换与 WAL/VACUUM 清理。
- `internal/store/*.go`：各表读写时透明加解密，列表关键字搜索改为应用层解密过滤。
- `internal/auth/seed.go`：初始超级管理员环境变量校验与幂等创建（已有管理员不重置密码）。

## 2. 主密钥与启动必填校验

### 2.1 主密钥环境变量

| 环境变量 | 必填 | 说明 |
| --- | --- | --- |
| `COB_SHORT_LINK_MASTER_KEY` | 是 | 当前主密钥。接受标准 base64（解码后必须为 32 字节，兼容去填充写法）或 64 位 hex（大小写均可） |
| `COB_SHORT_LINK_MASTER_KEY_PREVIOUS` | 否 | 旧主密钥，多个以英文逗号分隔；用于解密旧密文并在启动时轮换为当前主密钥 |

生成方式：

```bash
# base64（推荐，32 字节）
openssl rand -base64 32

# 或 64 位 hex
openssl rand -hex 32
```

主密钥只从环境变量读取，不写入 `config.json`，不进入日志与 `/api/v1/settings` 响应，错误提示不会回显密钥内容。

### 2.2 启动必填项清单

在监听端口前，`config.Load` 会汇总所有必填与格式问题并一次性输出，任一项不满足即退出（退出码 1）：

1. `COB_SHORT_LINK_MASTER_KEY`：缺失、空值、非法 base64/hex、解码后长度不是 32 字节均拒绝启动。
2. `COB_SHORT_LINK_MASTER_KEY_PREVIOUS`（若配置）：任意一个旧密钥格式非法即拒绝启动；未配置时忽略。
3. `COB_SHORT_LINK_INIT_ADMIN_USERNAME`：**每次启动必填**，规范化小写后需为 3-32 位字母、数字、下划线、点或连字符；不再默认回退 `admin`。
4. `COB_SHORT_LINK_INIT_ADMIN_PASSWORD`：**每次启动必填**，沿用现有密码策略（至少 10 位、不超过 72 字节、不能与用户名相同）。
   - 首次空库启动时用于创建超级管理员；
   - 管理员已存在时仍要求这两个环境变量存在且合法，但**不会重置已有管理员密码**（保持幂等语义）。
5. `COB_SHORT_LINK_ADMIN_PATH`：**必须非空**，必须以 `/` 开头且为单级路径（仅允许字母、数字、`.`, `_`, `~`, `-`），不允许空白、不允许保留路径（`api`、`auth`、`assets`、`_media`、`healthz`、`readyz`、`favicon.ico`、`form`），不允许 `/` 或尾随多余路径。内置默认值与 `defaults/config.json` 默认值为 `/admin`；显式空值（环境变量或配置文件中的 `adminPath: ""`）会报错而不会悄悄回退默认值。

错误示例（汇总形式）：

```text
启动前配置校验失败:
- 缺少必填环境变量 COB_SHORT_LINK_MASTER_KEY（AES-256-GCM 主密钥：32 字节 base64 或 64 位 hex，可用 openssl rand -base64 32 生成）
- 缺少必填环境变量 COB_SHORT_LINK_INIT_ADMIN_USERNAME（初始超级管理员用户名）
- 缺少必填环境变量 COB_SHORT_LINK_INIT_ADMIN_PASSWORD（初始超级管理员密码）
- COB_SHORT_LINK_ADMIN_PATH 非法: adminPath 不能为空，请设置如 /admin 的管理端一级路径
```

```text
COB_SHORT_LINK_MASTER_KEY 非法: 主密钥解码后长度必须为 32 字节，实际为 16 字节
```

```text
COB_SHORT_LINK_INIT_ADMIN_PASSWORD 不符合密码策略: 密码至少需要 10 位
```

```text
COB_SHORT_LINK_ADMIN_PATH 非法: adminPath 必须以 / 开头，例如 /admin
```

### 2.3 本地开发

- `scripts/dev.ps1`：保留 `-AdminPath` 默认 `/web`；若进程环境未设置 `COB_SHORT_LINK_MASTER_KEY`，脚本会读取或自动生成 `dev/.master-key`（已被 `.gitignore` 的 `/dev/` 忽略，**不要提交**），并设置初始超管用户名/密码与 `adminPath`，`pwsh -File scripts/dev.ps1` 可直接启动。
- `make dev`：同样会读取或生成 `dev/.master-key`，并补充初始超管与 `adminPath` 本地默认值。
- 手动 `go run ./cmd/server` 时需要自行导出四项必填环境变量（见 README「本地运行」）。

## 3. 加密列清单与明文边界

所有敏感业务负载列在写入 SQLite 前加密，读取时在 store 层解密。以下为完整清单（`internal/store/crypto.go` 中 `encryptedColumnSpecs`）：

| 表 | 加密列 | 保留明文字段（索引/排序/关联/分页所需） |
| --- | --- | --- |
| `app_settings` | `amap_js_api_key`、`amap_security_js_code`、`s3_endpoint`、`s3_region`、`s3_bucket`、`s3_access_key_id`、`s3_secret_access_key`、`s3_path_prefix`、`s3_public_base_url` | `id`、`updated_by`、`updated_at` |
| `form_templates` | `name`、`description`、`fields_json`（其中包含内嵌 `settings` 包装） | `id`、`status`、`version`、`created_by`、`updated_by`、`created_at`、`updated_at` |
| `form_template_versions` | `name`、`description`、`fields_json`、`settings_json`、`change_note` | `id`、`template_id`、`version`、`status`、`created_by`、`created_at` |
| `forms` | `name`、`description`、`fields_json`、`password_hash`（bcrypt 哈希再加密） | `id`、`template_id`、`public_id`、`version`、`status`、`password_version`、`allow_edit`、`geofence_revision`、`domain_id`、`link_id`、`created_by`、`updated_by`、`created_at`、`updated_at` |
| `form_submissions` | `schema_json`、`data_json`、`ip`、`ua`、`location_verification_json` | `id`、`form_id`、`form_version`、`edit_token_hash`（已是随机凭证的 SHA-256 摘要）、`revision`、`created_at`、`updated_at` |
| `form_notifications` | `wecom_webhook_url`、`wecom_secret` | `form_id`、`enabled`、`notify_on_create`、`mask_sensitive`、`hide_location`、`created_at`、`updated_at` |
| `form_notification_deliveries` | `last_error` | `id`、`form_id`、`submission_id`、`status`、`attempts`、`response_code`、`created_at`、`updated_at` |

说明：

- `form_templates` 当前表结构没有独立 `settings_json` 列，设置项保存在 `fields_json` 的 `settings` 字段内，已随 `fields_json` 加密；`form_template_versions` 有独立的 `settings_json` 列并已加密。
- `edit_token_hash` 是编辑凭证的 SHA-256 摘要（不是明文凭证或业务负载），保留明文用于编辑凭证校验。
- 其它非表单模块（`users` 密码仍为 bcrypt 哈希、`sessions` 仅存 token 哈希、`domains`、`links`、`visits`、`media`、`link_operations` 等）不在本次加密范围。需要特别说明：创建表单关联短链时，短链服务会以表单名称作为短链标题，因此 `links.title` 与 `link_operations.title` / `items_json` / `before_json` / `after_json` 会保存该表单名称；这些属于短链模块的展示/审计与恢复数据，本期保持明文（短链列表搜索、恢复审计依赖这些字段）。如对表单名称有更高保密要求，请避免为表单自动生成短链或后续单独评估短链表加密。
- 业务外部表现不变：API/JSON 响应、XLSX 导出、企业微信通知 Markdown、模板版本恢复、乐观锁 409 冲突信息中的 `changeNote` 均使用解密后的值。

## 4. 旧数据加密迁移与清理

启动顺序：

1. `config.Load` 完成必填项校验并构建密钥环（失败直接退出，不打开数据库）。
2. `bootstrap.Ensure` 准备目录、配置模板与 geo 文件。
3. `store.OpenWithKeyring` 打开 SQLite（开启 `secure_delete=ON`、WAL、外键等 PRAGMA），执行内嵌 schema 迁移（001~011，历史迁移不修改）。
4. **schema 迁移后**执行应用层字段加密迁移 `migrateFieldEncryption`：
   - 在单个事务内扫描上述 7 张表的全部加密列；
   - 空值跳过；
   - 非 `enc:` 前缀的旧明文 → 用当前主密钥加密重写；
   - `enc:v1:` 密文 → 先用当前/旧密钥校验并解密：
     - 使用当前密钥且校验通过：跳过（幂等，避免二次加密）；
     - 使用旧密钥（`COB_SHORT_LINK_MASTER_KEY_PREVIOUS`）且解密成功：用当前主密钥重新加密重写（密钥轮换）；
     - 密文损坏、格式非法、keyId 未知或密钥不匹配：**回滚并拒绝启动**，错误明确提示表/列/记录 ID，不会把密文当明文处理或覆盖；
   - 任一更新失败整体回滚。
5. 若本次迁移/轮换发生了写入：执行 `PRAGMA secure_delete = ON`、`PRAGMA wal_checkpoint(TRUNCATE)`、`VACUUM`、再次 `wal_checkpoint(TRUNCATE)`，清理 SQLite 空闲页、旧页面与 WAL 中的旧明文残留。
   - 幂等：重复启动且全部已是当前密钥密文时不写入、不触发 VACUUM。
6. 执行 `auth.Seed`、启动服务。

说明与限制：

- 读取路径对非 `enc:` 前缀的历史明文保留兼容读取（便于升级窗口或测试直接写入的旧数据），但正常启动迁移后所有业务写入均为当前主密钥密文。
- `VACUUM`/`secure_delete` 只能清理当前数据库文件与 WAL 中的旧明文页；**历史备份、磁盘快照、外部日志或已经导出的文件不在清理范围内**。升级前产生的明文备份建议在确认升级成功后安全销毁。
- 本方案是应用层字段加密而非 SQLite 全库加密；数据库文件权限尽量保持仅服务用户可读（`0600`），生产环境仍建议结合磁盘/卷加密。

## 5. 密钥轮换流程

1. 生成新主密钥：`openssl rand -base64 32`（或 64 位 hex）。
2. 设置环境变量后启动一次服务：
   - `COB_SHORT_LINK_MASTER_KEY=<新密钥>`
   - `COB_SHORT_LINK_MASTER_KEY_PREVIOUS=<旧密钥>`（若经过多次轮换，可用逗号分隔列出所有仍可能存在的旧密钥）
3. 启动时完成加密迁移：所有旧 keyId 密文以新密钥重新加密，无法解密的记录会使启动失败（此时回退环境变量即可，不要删除旧密钥）；写入后自动执行 WAL checkpoint 与 VACUUM。
4. 确认服务启动成功、关键页面/表单/提交/版本/全局配置读取正常后，从环境变量/Secret 中移除 `COB_SHORT_LINK_MASTER_KEY_PREVIOUS` 并再次重启；之后仅使用新密钥即可解密。
5. 妥善离线备份新密钥并更新密钥管理系统；确认无回滚需求后再安全处置旧密钥备份。

注意：

- **主密钥丢失不可恢复**：数据库中的表单模板、版本、表单、提交记录、通知配置与全局配置均无法解密。请把主密钥保存在受控的密码管理器/KMS/Secret 中并做离线备份，不要提交到 Git 或写入镜像。
- 轮换前先备份数据库文件与旧主密钥；轮换后旧密文被重写且文件页被清理，旧主密钥不再能解密新密文。
- 未配置 `COB_SHORT_LINK_MASTER_KEY_PREVIOUS` 却使用了一把与数据库不匹配的密钥时，启动会因无法解密而失败并给出明确提示。

## 6. 搜索、分页与功能保持

名称/描述/字段 JSON/提交数据/IP/UA 等列加密后无法再对密文做 SQL `LIKE`，因此以下列表关键字搜索改为应用层解密过滤：

- 表单模板列表：状态仍由 SQL 过滤；有关键字时按 `updated_at DESC, id DESC` 取出候选模板，解密后匹配 `name` / `description`（大小写不敏感的子串匹配），再按原 `page/pageSize` 分页并返回准确 `total`。无关键字时仍走 SQL 分页，仅在需要时解密当前页。
- 表单列表：状态、`templateId` 仍由 SQL 过滤；有关键字时解密后匹配 `name` / `description` / `public_id`，应用层分页；无关键字时 SQL 分页。
- 提交记录列表：`formId`、`from`/`to` 时间范围仍由 SQL 过滤；有关键字时解密后匹配提交数据 JSON（重新序列化后的键值内容）、`ip`、`ua`，应用层分页；无关键字时 SQL 分页。导出接口仍一次读取全部记录并解密后写 XLSX。
- 版本历史、模板/表单字段变更检测、无变化检测、409 冲突中的最新 `changeNote`、表单密码校验、企业微信通知内容与发送记录均在解密后的值上比较/使用。
- 性能取舍：正确性优先；无关键字列表不会整表解密，仅解密当前页；关键字搜索会读取并解密满足 SQL 明文字段筛选的候选行后再分页。

## 7. 高德 Key 与 S3 密钥静态保护说明

- 高德 JS API Key、安全密钥 `securityJsCode`、S3 Endpoint/Access Key/Secret Key 等全部配置值在 SQLite `app_settings` 中为 `enc:v1` 密文，静态数据库文件或备份拷贝无法直接读出明文。
- 高德 JS API 属于**前端可见凭据**：地图功能要求浏览器加载 Key 与 `securityJsCode`（通过 `GET /api/v1/settings/amap` 仅向拥有 `form:write` / `form:template:write` / `settings:write` 的登录用户返回明文，前端写入 `window._AMapSecurityConfig` 并加载高德 JS SDK）。因此静态加密不等于隐藏 Key；仍需在高德控制台配置域名白名单、最小化权限并限制后台账号权限，通过 HTTPS 提供管理端。
- S3 Access Key/Secret 只在后端保存与校验，接口只返回掩码或是否已配置，明文不写日志、不返回给前端。
- 企业微信 Webhook URL/加签 Secret 同样加密保存，接口仅返回掩码；发送失败记录的 `last_error` 也加密保存，并在写入前统一脱敏。

## 8. 测试覆盖

- `internal/datacrypt`：密钥格式解析（base64/hex/非法/长度）、随机 nonce、密文格式、往返、错误密钥、篡改、AAD 不匹配、旧密钥解密与重加密、环境变量解析。
- `internal/config`：必填环境变量缺失/非法/弱密码/空 `adminPath` 等拒绝与汇总提示、默认值 `/admin`、配置/环境变量/flag 优先级、配置文件显式空 `adminPath` 拒绝。
- `internal/auth`：初始超管环境变量必填、首次创建、已有管理员不重置密码但变量仍必填。
- `internal/store`：008~011 明文旧库启动升级后所有加密列为 `enc:v1` 密文、文件与 WAL 字节不含测试明文标记、搜索/版本恢复可用、重复启动幂等不二次加密、旧密钥轮换与清理、损坏密文/错误密钥/AAD 搬移拒绝启动且不覆盖、缺失主密钥拒绝打开、旧明文兼容读取。
- `internal/httpapi`：加密落库后模板/表单/提交关键字搜索、XLSX 导出、密码校验、通知配置、全局配置与解密读取正常；原有全部 Go 测试、gofmt、go vet、govulncheck、权限检查与前端构建保持通过。
