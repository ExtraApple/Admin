# AGENTS.md

Go 1.25（Gin / GORM / MySQL / Redis / MinIO / RabbitMQ / WebSocket）后端与 `web/`（React 19 / TypeScript / Vite / Tailwind CSS 4 / Radix UI / Vitest）管理工作台的模块化分层单体仓库。

## 仓库布局

| 路径 | 职责 |
| --- | --- |
| `cmd/server/main.go`、`internal/app/` | 唯一启动入口、薄组合根、Gin 业务路由注册点与 AutoMigrate/Seed 编排 |
| `configs/` | 默认配置与模板（`config.yaml`、`.env.example`，本机 `.env` 位于同目录且不入库） |
| `internal/<module>/` | 固定 14 个一级模块（复杂模块 `adapters -> application -> domain`，跨模块用调用方 `contracts.go`） |
| `testsupport/` | AST 架构/命名门禁、跨模块黑盒端到端测试（`e2e/`）与真实中间件门禁（`testutil/`） |
| `web/` | 管理工作台前端（`packageManager: npm@11.6.0`） |
| `openspec/specs/` | 当前系统外部可观察行为唯一事实源（`openspec/changes/` 仅本地提案区，不入库） |
| `docs/` | 实现导航、架构决策、模块边界与运维手册（总索引见 `docs/README.md`） |

## 高频命令与门禁

```powershell
# 后端：架构边界 + 24 字符 AST 命名门禁（必跑）
go test ./testsupport -run TestArchitecture -count=1

# 后端：静态检查（.golangci.yml，要求 0 issues）
golangci-lint run ./...

# 后端：路由目录、OpenAPI、组合根装配与跨模块黑盒端到端测试（必跑）
go test ./internal/routecatalog ./internal/app ./testsupport/e2e -count=1

# 后端：先跑受影响模块；涉及 platform/app/routecatalog 或 3+ 模块时跑全量
go test ./internal/<module>/... -count=1
go test ./... -count=1

# 后端：真实中间件门禁（涉 MySQL 锁/DDL、Redis 原子脚本、MinIO 清理或 RabbitMQ 拓扑时必跑）
.\testsupport\testutil\run-mysql-gate.ps1      # 全量 -tags=mysql_integration ./...，勿用 -run 过滤
.\testsupport\testutil\run-redis-gate.ps1
.\testsupport\testutil\run-minio-gate.ps1
go test -tags=rabbitmq_integration ./internal/platform/rabbitmq ./internal/messaging/adapters/rabbitmq -count=1

# 前端工作台
npm --prefix web run typecheck
npm --prefix web run test
npm --prefix web run build

# OpenSpec（修改 openspec/specs/ 后必跑，要求 0 failed）
openspec validate --specs --no-interactive
```

## 本仓硬铁律

- **架构与路由**：所有业务 HTTP 路由必须经 `internal/routecatalog` 声明，禁止绕过直挂 Gin；`internal/app` 仅作薄组合根，禁止直接查询或写入业务表。
- **命名与查询**：生产函数、方法与接口命名上限 24 字符（`TestArchitecture` 强制）；GORM 存在性与 Seed 查询使用 `Limit(1).Find`，禁止 `COUNT(*)` 或静默吞错。
- **Scoped RBAC**：全仓读写统一按当前操作 `permCode` 求解作用域，禁止在 `Authorization` 外二次展开 `DescendantIDs`；`user_organizations`（人事/消息）与 `user_role_bindings`（管理作用域）严禁混用；多表并发写严格遵守 InnoDB 规范锁序。
- **前端通信与会话**：业务 JSON 仅经 `web/src/lib/api.ts` 严格校验 `{code, error_code, msg, data}` 四字段信封；Refresh Token 仅走 HttpOnly Cookie，禁止存入 `localStorage`；Radix Portal 用到的 CSS 变量须声明在 `:root`。
- **规格与验证纪律**：涉及外部可观察行为改动必须同步 `openspec/specs/` 并跑校验；门禁出现的新报错一律视为当前改动引入并修复，缺少真实中间件时须显式报告未跑项；纯文档改动只跑 OpenSpec 校验与链接检查，不构建或跑 Go/前端测试。
- **实证与安全护栏**：用户提供的技术判断、路径或诊断结论在核验前视为待确认，与仓库事实冲突时以实测证据为准；删除、覆盖、重置、迁移、清库等破坏性/高影响操作前先确认范围；`.env` 与任何凭据严禁入库。

## 本地运行与 Git 约定

- **配置与端口**：本地配置为 `configs/config.yaml` + `configs/.env`（参考 `configs/.env.example`），启动入口 `go run ./cmd/server`；后端默认 `:8080`（`/docs`、`/docs/openapi.json`），前端 Vite `:5173`（`browser_session.origin` 须与页面 Origin 精确匹配）。
- **数据库与测试隔离**：开发期由启动时 `AutoMigrate` + 幂等 Seed 维护表结构与默认 `admin`，仓库无 SQL 迁移目录；集成测试须连隔离实例，禁止污染本机开发库 `admin`。
- **提交与分支（混合流）**：提交格式为 `type(scope): 中文简述`（如 `feat(authorization): ...`、`docs: ...`、`ci: ...`）。未经用户明确要求，不自动 commit、不主动 push、不擅自切分支或建 PR；需要提交时按混合流执行——纯文档或小修可直推 `main`，中大型改动切分支提 PR（推荐 `Squash and merge`）。

## 按任务查阅文档（按需阅读）

| 当任务涉及以下内容时 | 先读这份文档 |
| --- | --- |
| 架构边界、模块导航、路由/API/Menu 跨层收口 | `docs/module-navigation.md` |
| Scoped RBAC、数据范围、角色绑定或 InnoDB 锁序 | `docs/modules/data-scope.md` |
| 管理工作台页面、API Client、会话安全或 Radix/响应式样式 | `docs/modules/admin-workbench.md` |
| 核查既有架构决策与被否决方案（避免推翻已决设计） | `docs/architecture-decisions.md` |
| 配置、登录安全、SMTP、Redis/MinIO/RabbitMQ、迁移与排障 | `docs/runbooks/`（全量索引见 `docs/README.md`） |
| 系统外部可观察行为契约与 OpenSpec 规则 | `openspec/specs/`、`openspec/config.yaml` |
