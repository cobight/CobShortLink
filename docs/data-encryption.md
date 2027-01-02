# 敏感数据加密方案（事项 35）

本文档说明 CobShortLink 的应用层字段加密设计、主密钥管理（以 `config.json` 为准，缺失时由环境变量提供或自动生成并写回，环境变量不一致仅告警忽略）、启动校验、旧数据加密迁移与清理、密钥轮换流程、加密范围与明文边界，以及检索与部署注意事项。`config.json` 的 `schemaVersion` 字段与启动期 SQL 迁移版本驱动流程见第 8 节。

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
- 显式配置的主密钥非法时**即使数据库尚未包含加密数据也拒绝启动**；显式主密钥（环境变量或 `config.json`）与 `config.json` 中旧密钥均缺失时，启动阶段自动生成 32 字节随机主密钥并写回 `config.json`。
- 丢失或替换已保存的主密钥将导致既有密文不可解密（安全失败并拒绝启动），请务必备份 `config.json`/主密钥。

实现位置：

- `internal/datacrypt/`：AES-GCM 加解密、主密钥格式解析与 `GenerateMasterKey`（`crypto/rand` + 标准 base64）、keyId、AAD 绑定、密钥环与 `Reencrypt`。
- `internal/config/`：配置加载、环境变量补充（配置优先并保留环境变量原始值供告警比对）、必填校验、`masterKey`/`masterKeyPrevious`/`schemaVersion` 解析与原子写回（临时文件 + fsync + rename + 0600）。
- `internal/bootstrap/`：配置初始化/补全/重置（保留主密钥与 schemaVersion）、主密钥缺失时自动生成写回、geo 释放。
- `internal/store/store.go`：按 `config.json` 的 `schemaVersion` 与 `schema_migrations` 差异执行 SQL 迁移，每个迁移独立事务并记录版本。
- `internal/store/crypto.go`：加密列清单、字段加解密、启动加密迁移、密钥轮换与 WAL/VACUUM 清理。
- `internal/store/*.go`：各表读写时透明加解密，列表关键字搜索改为应用层解密过滤。
- `internal/auth/seed.go`：初始超级管理员环境变量校验与幂等创建（已有管理员不重置密码）。

## 2. 主密钥与启动必填校验

### 2.1 主密钥来源与优先级

主密钥以 **`config.json` 的持久化值为准**，环境变量仅在配置缺失/为空时作为来源，规则如下：

1. **`config.json` 的 `masterKey` 字段已有非空值**：始终以配置值为准，重启复用同一密钥，已有加密数据可继续读取。无论环境变量 `COB_SHORT_LINK_MASTER_KEY` 如何变化都**不会覆盖或改写** `config.json`；如果环境变量设置了且与配置值不一致，启动控制台会打印明确 warning（说明环境变量与 `config.json` 不一致、已忽略环境变量并使用 `config.json` 的值；不输出密钥明文）。配置文件中的主密钥格式非法时拒绝启动，不会回退到环境变量。
2. **`config.json` 的 `masterKey` 缺失/为空且设置了环境变量 `COB_SHORT_LINK_MASTER_KEY`**：校验环境变量格式（非法则拒绝启动），使用该密钥并**原子写回 `config.json` 持久化**，日志提示已写入并请妥善备份（不打印密钥）；此后同样以 `config.json` 为准。
3. **`config.json` 缺失/为空且环境变量也未设置**：启动阶段（打开/迁移数据库之前）使用 `crypto/rand` 生成 32 字节随机密钥，编码为标准 base64（等价于 `openssl rand -base64 32`，不依赖本机安装 openssl），原子写回实际使用的 `config.json`（同目录临时文件 + fsync + rename，权限尽量收紧为 `0600`，保留原有全部字段），并在日志中提示「已在 config.json 生成主密钥，请妥善备份」（**不打印密钥本身**）。写回失败（目录/文件只读、权限不足等）会明确报错并阻止启动。

`masterKeyPrevious` / `COB_SHORT_LINK_MASTER_KEY_PREVIOUS` 遵循同样优先级：`config.json` 的 **`masterKeyPrevious` 已有值优先**，环境变量与配置不一致时打印 warning（不泄露密钥）并忽略环境变量，不改写配置；仅当 `config.json` 缺失/为空 `masterKeyPrevious` 时，才使用环境变量作为旧主密钥补充（若当前主密钥正是由环境变量提供或自动生成写回，则旧主密钥也会一并写入 `config.json` 的 `masterKeyPrevious`；若 `masterKey` 已存在于配置，则环境变量旧密钥仅在本次启动生效、不改写配置文件）。

| 环境变量 / 配置字段 | 必填 | 说明 |
| --- | --- | --- |
| `config.json` → `masterKey` | 否（缺失自动生成） | 持久化的当前主密钥，**权威来源**；已有非空值时始终以配置为准，缺失/为空时由环境变量提供（写回配置）或自动生成并写回，后期通常不变 |
| `COB_SHORT_LINK_MASTER_KEY` | 否 | 当前主密钥环境变量，仅当 `config.json` 的 `masterKey` 缺失/为空时生效（校验并使用并写回配置）；配置已有值时不同只打印 warning 并忽略、绝不改写配置。接受标准 base64（解码后 32 字节，兼容去填充写法）或 64 位 hex（大小写均可） |
| `config.json` → `masterKeyPrevious` | 否 | 旧主密钥，权威来源；可为字符串（逗号分隔）或字符串数组（推荐数组）；已有值时环境变量不同只打印 warning 并忽略 |
| `COB_SHORT_LINK_MASTER_KEY_PREVIOUS` | 否 | 旧主密钥环境变量，多个以英文逗号分隔；仅当 `config.json` 的 `masterKeyPrevious` 缺失/为空时作为补充，用于解密旧密文并在启动时轮换为当前主密钥 |

手动生成密钥的等价命令（仅用于自行指定密钥时）：

```bash
# base64（推荐，32 字节）
openssl rand -base64 32

# 或 64 位 hex
openssl rand -hex 32
```

主密钥不会进入日志与 `/api/v1/settings` 响应，错误提示不会回显密钥内容。**请妥善备份 `config.json`（含 `masterKey`）与数据卷；丢失主密钥后数据库中的表单/提交/通知/全局配置密文不可恢复。** `COB_SHORT_LINK_RESET_CONFIG=1` 重置配置与自动补全缺失键时都会保留原有 `masterKey`、`masterKeyPrevious` 与 `schemaVersion` 字段，不会把已保存的主密钥弄丢。

### 2.2 启动校验清单

在监听端口前，`config.Load` 会汇总所有必填与格式问题并一次性输出，任一项不满足即退出（退出码 1）：

1. **主密钥**：不再是必填环境变量。`config.json` 已有主密钥时以其为准，环境变量不同仅告警忽略；配置主密钥非法时拒绝启动。配置缺失/为空时使用环境变量（非法则拒绝启动）并写回配置，若也无环境变量则启动阶段自动生成并写回 `config.json`。生效的旧主密钥（配置优先，缺失时取环境变量）中任意一个格式非法即拒绝启动；若生效主密钥本身无效则直接报错，不会静默改用其他来源。
2. `COB_SHORT_LINK_INIT_ADMIN_USERNAME`：**每次启动必填**，规范化小写后需为 3-32 位字母、数字、下划线、点或连字符；不再默认回退 `admin`。
3. `COB_SHORT_LINK_INIT_ADMIN_PASSWORD`：**每次启动必填**，沿用现有密码策略（至少 10 位、不超过 72 字节、不能与用户名相同）。
   - 首次空库启动时用于创建超级管理员；
   - 管理员已存在时仍要求这两个环境变量存在且合法，但**不会重置已有管理员密码**（保持幂等语义）。
4. `COB_SHORT_LINK_ADMIN_PATH`：**必须非空**，必须以 `/` 开头且为单级路径（仅允许字母、数字、`.`, `_`, `~`, `-`），不允许空白、不允许保留路径（`api`、`auth`、`assets`、`_media`、`healthz`、`readyz`、`favicon.ico`、`form`），不允许 `/` 或尾随多余路径。内置默认值与 `defaults/config.json` 默认值为 `/admin`；显式空值（环境变量或配置文件中的 `adminPath: ""`）会报错而不会悄悄回退默认值。
5. `schemaVersion`（若配置）：必须为非负整数；启动时与数据库 `schema_migrations` 及最新内嵌迁移版本比较，详见第 8 节。

错误示例（汇总形式）：

```text
启动前配置校验失败:
- 缺少必填环境变量 COB_SHORT_LINK_INIT_ADMIN_USERNAME（初始超级管理员用户名）
- 缺少必填环境变量 COB_SHORT_LINK_INIT_ADMIN_PASSWORD（初始超级管理员密码）
- COB_SHORT_LINK_ADMIN_PATH 非法: adminPath 不能为空，请设置如 /admin 的管理端一级路径
```

```text
启动前配置校验失败:
- 字段加密主密钥配置非法: COB_SHORT_LINK_MASTER_KEY 或 config.json masterKey 非法: 主密钥解码后长度必须为 32 字节，实际为 16 字节
```

```text
写入主密钥到配置文件 config/config.json 失败: ...（请检查配置文件权限与 config 目录挂载，确保可写）
```

```text
COB_SHORT_LINK_INIT_ADMIN_PASSWORD 不符合密码策略: 密码至少需要 10 位
```

```text
COB_SHORT_LINK_ADMIN_PATH 非法: adminPath 必须以 / 开头，例如 /admin
```

### 2.3 本地开发

- `scripts/dev.ps1`：保留 `-AdminPath` 默认 `/web`；不再强制生成/注入 `dev/.master-key` 环境变量。若 `dev/config.json` 缺失 `masterKey` 且旧 `dev/.master-key` 存在，脚本会将其导入 `dev/config.json` 以兼容旧加密数据；否则交给应用首次启动自动生成并写入 `dev/config.json`（若环境变量 `COB_SHORT_LINK_MASTER_KEY` 已设置且配置仍缺失 `masterKey`，应用会使用环境变量并写回配置；配置已有主密钥时始终以配置为准，不同环境变量只告警忽略）。`dev/` 已被 `.gitignore` 忽略，**不要提交**。脚本仍设置初始超管用户名/密码与 `adminPath`，`pwsh -File scripts/dev.ps1` 可直接启动。
- `make dev`：主密钥同样以 `dev/config.json` 为准、缺失时自动生成或由环境变量提供并写回；若存在旧 `dev/.master-key` 且配置中尚未保存 `masterKey`，兼容将其作为环境变量注入，由应用使用并写回 `dev/config.json`，确认后可删除旧文件。
- 手动 `go run ./cmd/server` 时只需导出初始超管用户名/密码等必填环境变量（见 README「本地运行」），主密钥会自动生成并写入 `config/config.json`。

## 3. 加密列清单与明文边界

所有敏感业务负载列在写入 SQLite 前加密，读取时在 store 层解密。以下为完整清单（`internal/store/crypto.go` 中 `encryptedColumnSpecs`）：

| 表 | 加密列 | 保留明文字段（索引/排序/关联/分页所需） |
| --- | --- | --- |
| `app_settings` | `amap_js_api_key`、`amap_security_js_code`、`s3_endpoint`、`s3_region`、`s3_bucket`、`s3_access_key_id`、`s3_secret_access_key`、`s3_path_prefix`、`s3_public_base_url` | `id`、`updated_by`、`updated_at` |
| `form_templates` | `name`、`description`、`fields_json`（其中包含内嵌 `settings` 包装） | `id`、`status`、`version`、`created_by`、`updated_by`、`created_at`、`updated_at` |
| `form_template_versions` | `name`、`description`、`fields_json`、`settings_json`、`change_note` | `id`、`template_id`、`version`、`status`、`created_by`、`created_at` |
| `forms` | `name`、`description`、`fields_json`、`password_hash`（bcrypt 哈希再加密） | `id`、`template_id`、`public_id`、`version`、`status`、`password_version`、`allow_edit`、`geofence_revision`、`domain_id`、`link_id`、`created_by`、`updated_by`、`created_at`、`updated_at` |
| `form_submissions` | `schema_json`、`data_json`、`ip`、`ua`、`location_verification_json` | `id`、`form_id`、`form_version`、`edit_token_hash`（已是随机凭证的 SHA-256 摘要）、`revision`、`source`、`created_by`、`deleted_at`、`deleted_by`、`created_at`、`updated_at` |
| `form_notifications` | `wecom_webhook_url`、`wecom_secret` | `form_id`、`enabled`、`notify_on_create`、`mask_sensitive`、`hide_location`、`created_at`、`updated_at` |
| `form_notification_deliveries` | `last_error` | `id`、`form_id`、`submission_id`、`status`、`attempts`、`response_code`、`created_at`、`updated_at` |
| `form_submission_logs` | `actor_name`、`summary`、`detail_json` | `id`、`form_id`、`submission_id`、`action`、`actor_type`、`actor_id`、`created_at` |

说明：

- `form_templates` 当前表结构没有独立 `settings_json` 列，设置项保存在 `fields_json` 的 `settings` 字段内，已随 `fields_json` 加密；`form_template_versions` 有独立的 `settings_json` 列并已加密。
- `edit_token_hash` 是编辑凭证的 SHA-256 摘要（不是明文凭证或业务负载），保留明文用于编辑凭证校验。
- `form_submissions` 的 `source`/`created_by`/`deleted_at`/`deleted_by` 与 `form_submission_logs` 的 `id`/`form_id`/`submission_id`/`action`/`actor_type`/`actor_id`/`created_at` 仅用于来源/创建者/软删除状态与日志时间线查询索引，保留明文；日志中的操作人名称、摘要与字段变更明细（`actor_name`/`summary`/`detail_json`）属于业务负载，按记录 ID 绑定 AAD 加密存储。修改日志明细中的手机号/身份证值在写入前已脱敏。
- 其它非表单模块（`users` 密码仍为 bcrypt 哈希、`sessions` 仅存 token 哈希、`domains`、`links`、`visits`、`media`、`link_operations` 等）不在本次加密范围。需要特别说明：创建表单关联短链时，短链服务会以表单名称作为短链标题，因此 `links.title` 与 `link_operations.title` / `items_json` / `before_json` / `after_json` 会保存该表单名称；这些属于短链模块的展示/审计与恢复数据，本期保持明文（短链列表搜索、恢复审计依赖这些字段）。如对表单名称有更高保密要求，请避免为表单自动生成短链或后续单独评估短链表加密。
- 业务外部表现不变：API/JSON 响应、XLSX 导出、企业微信通知 Markdown、模板版本恢复、乐观锁 409 冲突信息中的 `changeNote` 均使用解密后的值。

## 4. 旧数据加密迁移与清理

启动顺序：

1. `config.Load` 解析配置与环境变量，完成初始超管用户名/密码、`adminPath` 等校验；若显式配置了主密钥/旧密钥则校验并构建密钥环，主密钥缺失时允许通过并等待下一步生成。
2. `bootstrap.Ensure` 准备目录、配置模板、合并缺失键（保留已有主密钥与 schemaVersion）；按 2.1 规则准备主密钥：配置已有 `masterKey` 时以其为准（环境变量不同仅打印不含明文的 warning 并忽略，不改写配置）；配置缺失/为空时采用环境变量或自动生成，并在**打开/迁移数据库之前**原子写回配置（日志提示备份，不输出密钥），随后构建密钥环并释放 geo 文件。配置写回失败即报错阻止启动。
3. `store.OpenWithKeyringVersioned(cfg.DBPath(), cfg.Keyring, opts)` 打开 SQLite（开启 `secure_delete=ON`、WAL、外键等 PRAGMA），按 `config.json` 的 `schemaVersion` 与数据库 `schema_migrations` 差异执行内嵌 SQL 迁移（版本号驱动、每个迁移独立事务并写回配置版本，详见第 8 节；历史迁移 001~011 不修改，当前最新迁移为 012_form_submission_lifecycle.sql：新增提交逻辑删除/来源/创建人字段与 `form_submission_logs` 操作日志表，旧提交默认未删除且不补写日志）。
4. **schema 迁移后**执行应用层字段加密迁移 `migrateFieldEncryption`：
   - 在单个事务内扫描上述 8 张表的全部加密列；
   - 空值跳过；
   - 非 `enc:` 前缀的旧明文 → 用当前主密钥加密重写；
   - `enc:v1:` 密文 → 先用当前/旧密钥校验并解密：
     - 使用当前密钥且校验通过：跳过（幂等，避免二次加密）；
     - 使用旧密钥（`masterKeyPrevious` 或 `COB_SHORT_LINK_MASTER_KEY_PREVIOUS`）且解密成功：用当前主密钥重新加密重写（密钥轮换）；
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
2. **轮换时必须直接更新 `config.json`**（因为 `config.json` 已有 `masterKey` 时始终以配置为准，环境变量不会覆盖它）：
   - 先备份旧 `config.json`，把 `masterKey` 改为新密钥、把旧密钥填入 `masterKeyPrevious`（数组或逗号分隔字符串；若配置已有 `masterKeyPrevious` 请以配置为准编辑），重启服务。
   - 若 `config.json` 原本没有 `masterKey`，环境变量可作为过渡来源并会被写回配置；但配置一旦写入 `masterKey`，之后环境变量的不同值只会产生 warning 并被忽略，不能用于覆盖配置中的旧密钥。配置已有 `masterKeyPrevious` 时，`COB_SHORT_LINK_MASTER_KEY_PREVIOUS` 同样只告警忽略。
3. 启动时完成加密迁移：所有旧 keyId 密文以新密钥重新加密，无法解密的记录会使启动失败（此时恢复原配置/环境变量即可，不要删除旧密钥）；写入后自动执行 WAL checkpoint 与 VACUUM。
4. 确认服务启动成功、关键页面/表单/提交/版本/全局配置读取正常后，从 `masterKeyPrevious` / `COB_SHORT_LINK_MASTER_KEY_PREVIOUS` 中移除旧密钥并再次重启；之后仅使用新密钥即可解密。
5. 妥善离线备份新的 `config.json`/主密钥并更新密钥管理系统；确认无回滚需求后再安全处置旧密钥备份。

注意：

- **主密钥丢失或 `config.json` 被换成新密钥不可恢复**：数据库中的表单模板、版本、表单、提交记录、通知配置与全局配置均无法解密。请把包含 `masterKey` 的 `config.json`/主密钥保存在受控的密码管理器/KMS/Secret 中并做离线备份（挂载 `config/` 卷必须可写、可持久化），不要提交真实密钥到 Git 或写入镜像。
- 轮换前先备份数据库文件、`config.json` 与旧主密钥；轮换后旧密文被重写且文件页被清理，旧主密钥不再能解密新密文。
- `config.json` 已有主密钥而环境变量给出不同密钥时，启动会打印 warning 并忽略环境变量，仍使用 `config.json` 的密钥；如果此时 `config.json` 中的密钥与数据库密文不匹配且未配置旧密钥，启动会因无法解密而安全失败并给出明确提示，不会覆盖或把密文当明文处理。
- 更换 `config.json` 中的 `masterKey` 前请先按上文把旧密钥写入 `masterKeyPrevious` 或配置正确的轮换设置，否则密文无法解密。

## 6. 搜索、分页与功能保持

名称/描述/字段 JSON/提交数据/IP/UA 等列加密后无法再对密文做 SQL `LIKE`，因此以下列表关键字搜索改为应用层解密过滤：

- 表单模板列表：状态仍由 SQL 过滤；有关键字时按 `updated_at DESC, id DESC` 取出候选模板，解密后匹配 `name` / `description`（大小写不敏感的子串匹配），再按原 `page/pageSize` 分页并返回准确 `total`。无关键字时仍走 SQL 分页，仅在需要时解密当前页。
- 表单列表：状态、`templateId` 仍由 SQL 过滤；有关键字时解密后匹配 `name` / `description` / `public_id`，应用层分页；无关键字时 SQL 分页。
- 提交记录列表：`formId`、`status`（`active` 默认仅 `deleted_at = 0` / `deleted` 仅已删除 / `all` 全部）、`from`/`to` 时间范围仍由 SQL 过滤；有关键字时解密后匹配提交数据 JSON（重新序列化后的键值内容）、`ip`、`ua`，应用层分页；无关键字时 SQL 分页。导出接口按 `status` 过滤并读取对应记录解密后写 XLSX（默认仅正常记录）。提交操作日志按 `form_id`/`submission_id` 明文条件查询并按 `created_at, id` 排序，返回前解密操作人、摘要与变更明细。
- 版本历史、模板/表单字段变更检测、无变化检测、409 冲突中的最新 `changeNote`、表单密码校验、企业微信通知内容与发送记录均在解密后的值上比较/使用。
- 性能取舍：正确性优先；无关键字列表不会整表解密，仅解密当前页；关键字搜索会读取并解密满足 SQL 明文字段筛选的候选行后再分页。

## 7. 高德 Key 与 S3 密钥静态保护说明

- 高德 JS API Key、安全密钥 `securityJsCode`、S3 Endpoint/Access Key/Secret Key 等全部配置值在 SQLite `app_settings` 中为 `enc:v1` 密文，静态数据库文件或备份拷贝无法直接读出明文。
- 高德 JS API 属于**前端可见凭据**：地图功能要求浏览器加载 Key 与 `securityJsCode`（通过 `GET /api/v1/settings/amap` 仅向拥有 `form:write` / `form:template:write` / `settings:write` 的登录用户返回明文，前端写入 `window._AMapSecurityConfig` 并加载高德 JS SDK）。因此静态加密不等于隐藏 Key；仍需在高德控制台配置域名白名单、最小化权限并限制后台账号权限，通过 HTTPS 提供管理端。
- S3 Access Key/Secret 只在后端保存与校验，接口只返回掩码或是否已配置，明文不写日志、不返回给前端。
- 企业微信 Webhook URL/加签 Secret 同样加密保存，接口仅返回掩码；发送失败记录的 `last_error` 也加密保存，并在写入前统一脱敏。

## 8. config.json schemaVersion 与 SQL 迁移版本驱动

`config.json`（与 `defaults/config.json` 模板、`internal/config.Config`）新增整数字段 `schemaVersion`，含义是**已应用的数据库 SQL 迁移版本号**；`defaults/config.json` 模板值为 `0`（表示尚未应用，首次启动后按实际执行结果写回），最大值为当前程序内嵌迁移的最大编号（由 `migrations/*.sql` 文件名自动解析，当前为 `012`，即 `12`）。数据库内的 `schema_migrations(version INTEGER PRIMARY KEY, name TEXT, applied_at INTEGER)` 表结构与迁移文件命名/顺序保持不变，继续用于迁移审计与旧库兼容。

### 8.1 启动迁移流程

1. 加载内嵌迁移并自动计算 `latest = 最大文件版本号`（不写死）。
2. 打开数据库后检查/创建/升级 `schema_migrations` 表，读取已应用版本集合与最大已应用版本 `applied`（空库为 0）。
3. 读取 `config.json` 的 `schemaVersion`（旧配置缺失视为 0）：
   - `schemaVersion > latest`：配置版本高于当前程序支持的最新迁移，**报错拒绝启动**。
   - 数据库 `applied > latest`：数据库已由更新版本程序迁移，**报错拒绝启动**（请升级程序或恢复备份）。
   - `schemaVersion > applied`：配置版本高于数据库实际（例如手工改高配置或数据库被回退），为避免跳过脚本，**报错拒绝启动**并提示版本不一致。
   - `schemaVersion < applied`（含旧配置缺失字段为 0 而旧库已有 `schema_migrations` 记录）：视为配置落后，**自动对齐为 `applied` 并原子写回 `config.json`**，不重跑旧迁移（尤其避免重复执行含 `ALTER TABLE` 的非幂等 010/011/012）。
   - `schemaVersion == applied`：从版本号大于该值开始执行待应用脚本。
4. 按版本号升序逐个执行版本号大于当前有效版本的迁移：每个迁移在**独立事务**内执行 SQL 并写入 `schema_migrations`，提交成功后通过回调把新版本原子写回 `config.json`（保留 `masterKey` 等其它全部字段）。
5. 全部成功后 `config.json` 的 `schemaVersion` 等于实际应用的最新版本；版本相等且无待执行迁移时不重复执行，也不改写配置文件（幂等）。

典型场景：

- **全新空库 + 缺失 `schemaVersion`（0）**：按序执行 001..latest，每个成功后写回版本，最终 `schemaVersion=latest`。
- **升级场景**：数据库与配置版本均为 `N`（如 9），新程序 `latest=12` → 只按顺序执行版本号大于 N 的 `010`、`011`、`012` 并写回 `12`，不重跑 001..009。
- **旧库兼容**：旧库已有 `schema_migrations`（如 1..12）但旧 `config.json` 没有 `schemaVersion` → 自动对齐为已应用最大版本并写回，不重跑旧迁移。
- **失败处理**：某个迁移失败时该迁移事务整体回滚、不写入 `schema_migrations`，`config.json` 版本只停留在**已成功提交的前序最大版本**（不会前进到失败版本及之后）；修复后重启从该版本继续。若迁移事务已提交但写回 `config.json` 失败，同样中止启动，下次启动会按数据库已应用版本对齐而不是重复执行。
- **多实例并发**：沿用 SQLite 单写者、事务、WAL 与 `busy_timeout`；单副本/Recreate 部署语义不变。

### 8.2 新增 SQL 迁移约定

1. 在 `internal/store/migrations/` 新增文件，命名为 `NNN_说明.sql`（三位及以上递增序号 + 下划线，例如 `013_form_uploads.sql`），版本号必须唯一且递增。
2. 不要修改已经发布/执行过的历史迁移文件；新变更只追加新文件。`latest` 会自动随最大编号变化，无需改代码或配置默认值。
3. 迁移 SQL 在事务中执行；避免包含 SQLite 不支持事务的语句（如 `VACUUM`/`PRAGMA journal_mode` 等），并尽量使用 `IF NOT EXISTS` 等安全写法。需要回填数据时注意旧数据兼容。
4. 升级已有实例时只需替换程序并重启：启动按 `config.schemaVersion` 与 `latest` 差执行新脚本并同步写回版本号。手动改高 `config.json` 的 `schemaVersion` 会导致配置版本高于数据库而拒绝启动，请勿手工跳过迁移。

## 9. 敏感 settings 接口应用层传输加密（事项 40）

> 以下协议实现于 `internal/apicrypt/`，由 `internal/httpapi/router.go` 通过 `a.encrypted(...)` 仅包裹三个敏感 settings 接口；前端实现于 `web/src/utils/apiCrypto.ts` 并接入 `web/src/api/index.ts`。其它接口不启用、行为不变。

### 9.1 加密范围与公开参数接口

仅以下三个接口强制加密：

- `GET /api/v1/settings/runtime`
- `PUT /api/v1/settings/runtime`
- `GET /api/v1/settings/amap`

服务端启动（`API.Handler()` 初始化）时生成一把**进程生命周期临时 P-256 密钥对**；重启即更换密钥，旧 `keyId` 自动失效。公开只读接口：

```http
GET /api/v1/crypto/params
Cache-Control: no-store
→ 200 {"version":1,"keyId":"<16位hex>","algorithm":"P-256","publicKey":"<无填充base64url，65字节未压缩点 0x04||X||Y>"}
```

`keyId = hex(SHA-256(publicKey)[:8])`（16 位小写 hex）。该路由在路由表显式使用 `a.public(...)` 包装（不加载 Session，仍走全局 CSRF/同源校验与 `withAdminPath`），`scripts/check-permissions.sh` 白名单仅放行同时含 `/api/v1/crypto/params` 与 `a.public(` 的路由。

### 9.2 密钥协商与派生

1. 客户端每条加密请求生成临时 P-256 密钥对（WebCrypto `ECDH P-256`），导出 65 字节未压缩公钥 `clientPub`（无填充 base64url）。
2. 双方计算 ECDH 共享密钥 `Z`（32 字节 x 坐标）。
3. HKDF-SHA256（`Extract(salt, Z)` + `Expand(PRK, info, 32)`，与浏览器 WebCrypto HKDF 逐字节一致）：
   - 固定 `salt = "cob-short-link:api:v1:salt"`
   - 请求密钥：`info = "cob-short-link:api:v1:req"`（客户端加密 PUT 请求体，服务端解密）
   - 响应密钥：`info = "cob-short-link:api:v1:resp"`（服务端加密响应，客户端解密）
4. 两把方向密钥均为 32 字节 AES-256-GCM 密钥；每条请求使用新的临时客户端密钥对与新的 12 字节随机 nonce，响应使用新的 12 字节随机 nonce。

### 9.3 GET 请求头与 PUT 信封格式

**GET/HEAD**（无请求体）：

- 请求头 `X-Crypto-Key-Id: <keyId>`
- 请求头 `X-Crypto-Client-Pub: <clientPub，无填充 base64url 65 字节>`
- 响应 AAD 的第 5 行 `requestId` 为空字符串。

**PUT**（`Content-Type: application/json`，请求体必须是加密信封，禁止直接发送业务 JSON）：

```json
{
  "v": 1,
  "keyId": "<当前keyId>",
  "clientPub": "<无填充base64url 65字节>",
  "requestId": "<1-128字符，建议16字节随机base64url>",
  "ts": 1767000000,
  "nonce": "<无填充base64url 12字节>",
  "data": "<无填充base64url(AES-256-GCM ciphertext||tag)>"
}
```

- 请求 AAD（UTF-8，以 `\n` 连接 5 行，`ts` 为十进制 Unix 秒）：`method\npath\nkeyId\nrequestId\nts`。`path` 为去掉 `adminPath` 前缀后的规范 API 路径（如 `/api/v1/settings/runtime`，不含 query）。
- 时间戳窗口：`|now - ts| <= 300s`。
- 防重放：服务端内存短期缓存已成功解密并消费的 `requestId`（按 `max(now, ts) + 300s` 过期，每次消费清理过期项）；同一 `requestId` 再次请求返回 `409 crypto_replay`。
- 解密得到的明文 JSON 替换原 `r.Body` 后交给原 handler；handler 的权限、CSRF、参数校验、审计与落库逻辑完全不变。

**响应信封**（GET/PUT 所有成功与处理内错误响应，含 401/403/404/400 校验错误）：

```json
{"v":1,"nonce":"<无填充base64url 12字节>","data":"<无填充base64url密文+tag>"}
```

- 响应头：`Content-Type: application/json; charset=utf-8`、`Cache-Control: no-store`、`X-Content-Type-Options: nosniff`、`X-Content-Encrypted: v1`、正确的 `Content-Length`；保留原 handler 状态码。
- 响应 AAD（`\n` 连接 5 行）：`method\npath\nkeyId\nstatus\nrequestId`；GET 的 `requestId` 为空字符串（末尾保留换行符）。
- 包装器缓冲 handler 写入的状态码/响应头/响应体，再统一加密输出，wire 上绝不出现明文敏感字段。

**错误码（握手/解密/防重放阶段返回明文小 JSON，不含敏感数据）**：

| HTTP | code | 场景 |
| --- | --- | --- |
| 400 | `crypto_required` | GET 缺少加密请求头，或 PUT 请求体不是加密信封（收到明文请求） |
| 409 | `crypto_key_mismatch` | `keyId` 与服务端当前密钥不匹配；响应体额外携带 `keyId`（当前值），前端清缓存重取参数后自动重试一次 |
| 400 | `crypto_expired` | `ts` 超出 ±300s 时间窗 |
| 409 | `crypto_replay` | `requestId` 已使用（重放） |
| 400 | `crypto_invalid` | 版本不支持、公钥/nonce/base64 非法、AES-GCM 认证失败（密文篡改、AAD 不匹配、错误密钥）等 |
| 500 | `crypto_unavailable` / `crypto_internal` | 服务端密钥初始化/响应加密内部异常 |

### 9.4 前端透明加密层与安全边界

- `web/src/api/index.ts` 仅当 `method + path` 命中 `/api/v1/settings/runtime`（GET/PUT）或 `/api/v1/settings/amap`（GET）时走 `web/src/utils/apiCrypto.ts`；其它接口保持原明文 JSON 调用，不受影响。
- `apiCrypto.ts`：缓存 `GET /api/v1/crypto/params`（内存并发去重）；每次请求生成临时 ECDH P-256 密钥对并 HKDF 派生请求/响应密钥；PUT 加密请求体并附带必要请求头，GET 携带 `X-Crypto-Key-Id`/`X-Crypto-Client-Pub`；响应按 `X-Content-Encrypted: v1` 自动解密（包括加密的 401/403/业务错误）；遇到明文 `409 crypto_key_mismatch` 清空缓存、重新获取参数并自动重试一次，不无限重试；解密失败/网络错误抛出明确中文错误（`ApiError`），权限/强制改密事件与原先一致。
- WebCrypto 要求：浏览器需支持 `crypto.subtle` 的 ECDH P-256、HKDF-SHA256、AES-256-GCM，且处于安全上下文（HTTPS；`localhost`/`127.0.0.1` 开发可用）。不可用时设置页/地图弹窗显示明确提示，不发送明文回退请求。
- 安全边界：应用层加密可防止网络面板/服务端访问日志/抓包中出现 settings 请求与响应明文体（PUT 高德 Key/S3 配置、GET 返回的掩码/高德明文），但**仍必须使用 HTTPS** 防中间人篡改/重放公钥；XSS、恶意浏览器扩展、本机 DevTools 或页面内存仍可获取运行期明文，不能替代 CSP、XSS 防护、最小权限与高德域名白名单。服务端临时密钥仅内存保存、不写日志、不落盘。

## 10. 测试覆盖

- `internal/datacrypt`：密钥格式解析（base64/hex/非法/长度）、`GenerateMasterKey` 32 字节标准 base64 随机性、随机 nonce、密文格式、往返、错误密钥、篡改、AAD 不匹配、旧密钥解密与重加密、环境变量解析。
- `internal/config`：主密钥不再必填环境变量、配置文件 `masterKey`/`masterKeyPrevious`/`schemaVersion` 解析、配置已有主密钥优先于环境变量、配置缺失时环境变量生效、非法值拒绝、`AsMap` 不泄漏密钥、配置文件原子写回保留其它字段/权限 0600/未变更跳过写入、初始超管与环境变量校验、`adminPath` 校验。
- `internal/bootstrap`：主密钥缺失自动生成 32 字节 base64 并写回 `config.json`（保留其它字段/权限/日志不打印密钥/重启复用）、已有主密钥复用、配置已有 key 且环境变量不同时忽略环境变量并打印不含明文的 warning 且不改写配置字节、config 缺失时采用环境变量并写回配置/旧密钥、`COB_SHORT_LINK_RESET_CONFIG` 保留主密钥/旧密钥/schemaVersion、写回失败阻止启动、重启后加密数据仍可解密及替换配置密钥安全失败。
- `internal/auth`：初始超管环境变量必填、首次创建、已有管理员不重置密码但变量仍必填。
- `internal/store`：版本驱动迁移（全新库 0..latest、旧库对齐不重跑、schemaVersion=9 仅执行 010/011/012、版本相等幂等、配置高于数据库/latest 与数据库高于 latest 报错、迁移失败回滚且配置版本不前进、写回配置失败中止）；011→012 升级保留旧提交默认未删除/来源 public/无日志且日志表创建成功；008~012 明文旧库（含提交操作日志明文）启动升级后所有加密列为 `enc:v1` 密文、文件与 WAL 字节不含测试明文标记、搜索/版本恢复/日志读取可用、重复启动幂等不二次加密、旧密钥轮换与清理、损坏密文/错误密钥/AAD 搬移拒绝启动且不覆盖、缺失主密钥拒绝打开、旧明文兼容读取。
- `internal/apicrypt`：Go/WebCrypto 固定 P-256 ECDH 与 HKDF-SHA256 向量逐字节一致、AES-256-GCM 往返/篡改/AAD 错误/错误密钥/nonce 错误失败、GET/PUT 握手、响应加密头与密文、业务错误加密、重放/过期/篡改/keyId 不匹配错误码、requestId 缓存过期清理。
- `internal/httpapi`：加密落库后模板/表单/提交关键字搜索、XLSX 导出、密码校验、通知配置、全局配置与解密读取正常；`GET /api/v1/crypto/params` 匿名只读 `no-store`；三个 settings 接口明文请求返回 `crypto_required`；加密客户端覆盖原权限矩阵（401/403 加密返回）/掩码/校验清除语义且 wire 无明文敏感字段；重放/过期/篡改/旧 keyId 返回明确错误码；原有全部 Go 测试、gofmt、go vet、govulncheck、权限检查与前端构建保持通过。
