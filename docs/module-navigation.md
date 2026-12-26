# 业务模块代码导航

代码按业务模块组织；入口、基础设施和路由装配集中在 `internal/app`，不要从已退役的技术目录寻找业务实现。

![模块组合关系](assets/architecture/module-composition.svg)

## 启动与装配

1. `cmd/server/main.go` 只调用 `app.BuildFromPath`、`Application.Run` 和 `Application.Close`（默认加载 `configs/config.yaml` 及同目录 `configs/.env`）。
2. `internal/app/build.go` 读取配置并通过 `internal/platform` 创建 MySQL、Redis、MinIO、RabbitMQ 和 Zap。
3. `internal/app/app.go` 构造各模块、收集 Route Descriptor、建立 Route Catalog，并启动迁移、Seed、HTTP 与后台任务。
4. `internal/app/http.go` 是唯一业务 Gin 路由注册点；`internal/app/migrate.go` 和 `internal/app/seed.go` 分别是唯一迁移与 Seed 编排入口。

## 模块索引

| 模块 | 所有权 | 建议起点 |
| --- | --- | --- |
| `internal/identity` | 用户、验证码、登录、JWT、Refresh Token、独立登录会话（Cookie/SID）、用户资料与头像 | `application/service.go`、`adapters/http/routes.go` |
| `internal/authorization` | 角色模板（`scope_level`）、权限、作用域角色绑定（`user_role_bindings`）、按权限码求解的数据范围、访问快照、授权版本与授权总览/风险读模型 | `application/service.go`、`application/overview_service.go`、`domain/policy.go` |
| `internal/navigation` | 菜单、角色菜单、菜单 API 绑定和可见菜单树 | `service.go`、`routes.go` |
| `internal/apimetadata` | API 元数据、运行时访问策略和 API 同步 | `application/core.go`、`adapters/http/routes.go` |
| `internal/organization` | 组织单位、人事成员关系（`user_organizations`）、组织树和资源 Scope 辅助 | `service.go`、`hierarchy.go` |
| `internal/dictionary` | 字典类型、字典条目及公开读取 | `service.go`、`http.go` |
| `internal/files` | 管理员文件记录、存取、轮转和重新验证 | `application/service.go`、`adapters/http/routes.go` |
| `internal/audit` | 请求审计、脱敏、异步记录和冷热归档 | `service.go`、`adapters/http/routes.go` |
| `internal/messaging` | 公告、动态受众、收件箱、WebSocket 刷新、Outbox、RabbitMQ Consumer、Consumer DLQ、周期清理编排与就绪状态 | `application/service.go`、`application/cleanup_runner.go`、`application/event_consumer.go`、`adapters/http/routes.go`、`adapters/rabbitmq/topology.go` |
| `internal/uploadsecurity` | 文件内容检测、重编码、摘要和安全策略 | `stage.go`、`content.go` |
| `internal/routecatalog` | 静态路由事实、Descriptor 校验和只读快照 | `catalog.go` |
| `internal/apidoc` | 基于 Route Catalog 与 API Metadata 的 OpenAPI 文档 | `service.go` |
| `internal/platform` | 配置、日志、数据库与事务运行器、缓存、对象存储、RabbitMQ（`rabbitmq`）、统一 HTTP 响应（`httpresponse`）与配置影响辅助（`configimpact`） | 对应基础设施子目录 |
| `internal/app` | 唯一薄组合根、Gin 注册、迁移/Seed 阶段顺序编排与后台任务挂载（不直写业务表） | `build.go`、`app.go`、`migrate.go`、`seed.go` |
| `web/` | React 工作台、内存会话、集中响应 Client 与权限导航 | `src/App.tsx`、`src/lib/api.ts`、`src/lib/session.tsx`、`src/pages/ManagementPages.tsx` |
| `testsupport/` | 全仓测试基建：架构边界与命名长度 AST 门禁、跨模块黑盒端到端测试（`e2e/`）、隔离 SQLite 辅助、前后端共享响应契约夹具与真实中间件门禁 | `architecture_boundary_test.go`、`e2e/`、`testutil/README.md`、`testdata/api-response-contract.json` |

## 架构边界与编码约定

### 模块内依赖与薄组合根

- **固定单向依赖**：复杂模块遵循 `adapters -> application -> domain` 单向依赖；简单模块保持扁平（`navigation`、`organization`、`dictionary`、`audit`、`uploadsecurity`、`routecatalog`、`apidoc`）。`domain` 与 `application` 层严禁导入 `gin`、`gorm`、`go-redis`、`minio-go`、`/adapter(s)` 或 `/global`。
- **跨模块调用**：由调用方在自身 `contracts.go` 声明最小接口并由 `internal/app` 装配；业务模块禁止导入其他模块的 `adapters/`、`internal/app` 或全局运行时状态。
- **薄组合根边界（`internal/app`）**：`internal/app` 仅允许构造基础设施、实例化模块、装配 `Dependencies`、做轻量类型桥接、收集 Route Descriptor、编排迁移/Seed 阶段顺序及挂载后台任务。**严禁**在 `internal/app/` 下直接读写业务表（AST 门禁强制拦截），严禁把业务编排、跨模块读聚合、清理调度或数据迁移钩子塞进 `internal/app`，亦不得用运行时类型断言绕过缺失的 Contract 方法。

### HTTP 路由、访问等级与统一响应

- **唯一路由声明与注册点**：`internal/app/http.go` 仅通过 `routecatalog.Catalog` 注册业务路由，禁止在别处直接调用 Gin `.GET/.POST/...` 注册业务入口。新增或修改接口时，必须在 Route Descriptor 中同步补全 Method、Path、Handler、静态 `AccessLevel`（`Public` / `Authenticated` / `PermissionControlled`）、默认权限码、审计分类与完整 OpenAPI operation/schema。
- **静态最低认证门槛**：Route Catalog 的 `AccessLevel` 是最低认证下限，运行时 API Metadata 不得将 `Authenticated` 或 `PermissionControlled` 路由降级为匿名可访问。
- **统一 JSON 响应信封**：所有业务 JSON 响应必须通过 `internal/platform/httpresponse` 输出 `{code, error_code, msg, data}`（成功时 `msg="success"`、`error_code=""`，无值用 `null`，空列表用 `[]`）。二进制下载、头像、HTML 与原始 OpenAPI 为显式原生响应例外，流提交后不得追加 JSON。

### 后端 Go 命名与 GORM 约定

1. **长度上限与 AST 门禁**：`internal/**` 与 `cmd/**` 生产代码中的函数、类型方法及接口方法名称不得超过 24 字符，由 `TestArchitectureProductionFunctionNameLength` 强制校验；极少数与领域类型严格配对的导出构造器或错误定义可登记于显式豁免表（附理由、上限 28 字符，陈旧条目自动拦截）。
2. **避免上下文重复与统一短词**：函数/方法复用包名与接收者上下文，不重复拼接模块前缀；高频跨模块概念统一使用 `Org`、`DLQ`、`Perm`、`Auth`、`Msg`、`WS`；同包内 3 个及以上长前缀 Functional Option 优先收敛为 `<Feature>Options` 结构体。
3. **持久化适配器按 Contract 对齐**：若 Application 已拆分独立仓储 Contract 与 `Dependencies` 字段（如 `files/adapters/gorm` 区分 `NewRepository` 与 `NewMessageImageStore`），适配器按 Contract 分离，避免单宽结构体叠加冗长方法前缀。
4. **GORM 查询与脱敏日志**：存在性校验与 Seed 查询优先使用 `db.Limit(1).Find(&dest)` 并检查 `tx.RowsAffected == 0`，避免 `First` 产生无关 `record not found` 日志；GORM 日志统一经 `internal/platform/database` Zap 脱敏输出，严禁打印密码、Token、密钥或原始敏感请求体；关联状态变更与授权版本递增须按契约置于同一事务内。

### 相关模块入口

- Scoped RBAC 锁序、委派上限与错误码矩阵见 [`modules/data-scope.md`](modules/data-scope.md)。
- 前端工作台 API Client、会话安全与 Radix Portal 检查清单见 [`modules/admin-workbench.md`](modules/admin-workbench.md)；启动代理与部署边界见 [根 README](../README.md#管理工作台)、[`runbooks/configuration.md`](runbooks/configuration.md#工作台隔离联调环境)。
- Messaging RabbitMQ、Outbox 和 DLQ Recorder 处置见 [`runbooks/messaging.md`](runbooks/messaging.md)。
- 真实用户归属读模型在 `internal/identity/application/admin_users.go`；用户定向作用域角色绑定写入（`PUT /api/admin/users/:id/role-bindings`）归属 Authorization，人事组织归属写入（`PUT /api/admin/users/:id/organizations`）归属 Organization。
- 工作台现行规格与响应契约见 [`admin-workbench`](../openspec/specs/admin-workbench/spec.md) 和 [`api-response-contract`](../openspec/specs/api-response-contract/spec.md)。

## 验证门禁与跨层收口清单

### 后端快速门禁与全量回归

```powershell
# 20 项架构边界与 24 字符 AST 命名门禁（模块根目录、薄组合根、必填依赖装配）
go test ./testsupport -run TestArchitecture -count=1

# Go 静态检查（.golangci.yml，含四类集成测试 build tags，要求 0 issues）
golangci-lint run ./...

# Route Catalog、OpenAPI 生成、组合根白盒装配与跨模块黑盒端到端测试
go test ./internal/routecatalog ./internal/app ./testsupport/e2e -count=1

# 受影响模块及调用方单测（改动涉及 platform/app/routecatalog 或 3+ 模块时跑全量）
go test ./internal/<changed-module>/... -count=1
go test ./... -count=1
```

### 真实中间件门禁（SQLite 不可替代）

涉及 MySQL 锁/DDL/并发、Redis 流/TTL/原子脚本、MinIO 对象清理或 RabbitMQ 拓扑/DLQ 语义时，必须在隔离本地环境运行对应门禁（见 [`testsupport/testutil/README.md`](../testsupport/testutil/README.md) 与 [`runbooks/configuration.md`](runbooks/configuration.md)）：

- MySQL / Redis / MinIO：`testsupport/testutil/run-{mysql,redis,minio}-gate.ps1`（MySQL 门禁必须跑完整 `-tags=mysql_integration ./...`，不得仅用 `-run TestMySQL` 过滤以免漏跑）。
- RabbitMQ：`go test -tags=rabbitmq_integration ./... -count=1`。
- 本地缺少中间件时须显式报告未跑项，不得声称全量通过。

### 前端与 OpenSpec 格式门禁

```powershell
npm --prefix web run typecheck
npm --prefix web run test
npm --prefix web run build
openspec validate --specs --no-interactive   # 更新 openspec/specs/ 后必跑，要求 0 failed
```

### 跨层收口检查清单（Auth / Route / API / Menu / UI）

凡涉及接口、RBAC、菜单或工作台的改动，收口前须逐项核对：

1. **Route Catalog 与 OpenAPI**：新增/修改接口均已通过 Route Descriptor 声明静态 `AccessLevel`、默认权限码、审计分类与完整 OpenAPI Schema。
2. **API Metadata 与漂移态**：核对四类 `route_state`（`matched`、`metadata_only`、`catalog_only`、`access_mismatch`）及只读 `expected_need_auth` / `expected_permission_code`，确保运行时元数据不降低静态认证门槛。
3. **权限码与菜单绑定**：核对清空 `permission_code`（`""`）时的 `menu_apis` 冲突拦截、Navigation 原子同步与授权版本失效。
4. **高影响影响预览门禁**：核对高影响写操作（改权限/状态、删除、同步、漂移对齐、废弃清理、生成按钮）上的 `menu-api-impact-preview` fingerprint 校验。
5. **前后端契约一致**：同步 `web/src/lib/{models,api,errors}.ts`、`testsupport/testdata/api-response-contract.json`（共享错误文案变化时）及 `*.test.tsx`；字符数与 UTF-8 字节数统计保持 Go（`utf8.RuneCountInString` / `len`）与 JS（`[...v].length` / `TextEncoder`）口径一致。
6. **Scoped RBAC 与审计分类闭环**：核对所有作用域写入口均传入精确 `permCode`、遵守 InnoDB 规范锁序、不在 `Authorization` 之外二次展开 `DescendantIDs`，并在增删权限写路由时同步对齐 `internal/audit/service.go` `Classify`（详见 [`modules/data-scope.md`](modules/data-scope.md#并发加锁顺序与工程不变量)）。
7. **规格与现行文档同步**：涉及外部可观察行为变化时同步更新 `openspec/specs/<cap>/spec.md` 并跑 `openspec validate --specs --no-interactive`；涉及环境变量、中间件拓扑或模块入口变化时同步对应 `docs/runbooks/`、`docs/modules/` 或本文；涉及重大架构取舍时同步更新 [`docs/architecture-decisions.md`](architecture-decisions.md)。
