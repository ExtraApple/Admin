# 业务模块代码导航

代码按业务模块组织；入口、基础设施和路由装配集中在 `internal/app`，不要从已退役的技术目录寻找业务实现。

![模块组合关系](assets/architecture/module-composition.svg)

## 启动与装配

1. `main.go` 只调用 `app.BuildFromPath`、`Application.Run` 和 `Application.Close`。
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
| `testsupport/` | 全仓测试基建：架构边界与命名长度 AST 门禁、隔离 SQLite 辅助、前后端共享响应契约夹具与真实中间件门禁 | `architecture_boundary_test.go`、`testutil/README.md`、`testdata/api-response-contract.json` |

## 模块内依赖

复杂模块使用 `adapters -> application -> domain` 方向；简单模块保持扁平。Application 所需的跨模块能力由调用方在 `contracts.go` 声明最小接口，再由 App 注入实现。业务模块不得导入其他模块的 Adapter、`internal/app` 或全局运行时状态。

- Messaging RabbitMQ、Outbox 和 DLQ Recorder 处置见 [`runbooks/messaging.md`](runbooks/messaging.md)。
- 工作台启动、代理、生产 SPA 回退和原生响应入口见 [根 README](../README.md#管理工作台)；隔离运行环境见 [`runbooks/configuration.md`](runbooks/configuration.md#工作台隔离联调环境)。
- 真实用户归属读模型在 `internal/identity/application/admin_users.go`；用户定向作用域角色绑定写入（`PUT /api/admin/users/:id/role-bindings`，含 Scope Ceiling 与 Grant Ceiling）由 Authorization 拥有，人事组织归属写入（`PUT /api/admin/users/:id/organizations`）在 `internal/organization/user_memberships.go`。页面不得跨越这两个所有权或通过整组覆盖模拟逐人修改。
- 工作台现行规格与响应契约分别见 [`admin-workbench`](../openspec/specs/admin-workbench/spec.md) 和 [`api-response-contract`](../openspec/specs/api-response-contract/spec.md)（源自历史变更 `build-admin-workbench` 与 `standardize-api-response-contract`）。

Route Descriptor 是业务 HTTP 入口的唯一声明。新增或修改接口时，同时更新 Handler、访问等级、默认权限码、审计分类和完整 OpenAPI operation；App 从 Route Catalog Snapshot 统一执行 Gin 注册、启动 Seed、API/权限同步和文档生成。

## 后端 Go 命名约定

1. **长度上限与 AST 门禁**：`internal/**` 与 `main.go` 生产代码中的函数、类型方法及接口方法名称不得超过 24 字符，由 `TestArchitectureProductionFunctionNameLength` 强制校验；极少数与领域类型严格配对的导出构造器或错误定义可登记于显式豁免表（附理由、上限 28 字符，陈旧条目自动拦截）。
2. **避免上下文重复与统一短词**：函数/方法复用包名与接收者上下文，不重复拼接模块前缀；高频跨模块概念统一使用 `Org`、`DLQ`、`Perm`、`Auth`、`Msg`、`WS`；同包内 3 个及以上长前缀 Functional Option 优先收敛为 `<Feature>Options` 结构体。
3. **持久化适配器按 Contract 对齐**：若 Application 已拆分独立仓储 Contract 与 `Dependencies` 字段（如 `files/adapters/gorm` 区分 `NewRepository` 与 `NewMessageImageStore`），适配器按 Contract 分离，避免单宽结构体叠加冗长方法前缀。

## 验证入口

```powershell
go test ./testsupport -run TestArchitecture -count=1
go test ./internal/routecatalog ./internal/app -count=1
go test ./... -count=1
```

第一条包含全部 20 个架构边界测试，其中 `TestArchitectureDeclaredDependenciesAreWired`
校验每个 `Dependencies` 结构体的 `required` 字段是否已被组合根显式装配，`TestArchitectureAppDoesNotDirectlyQueryOrWriteBusinessTables` 校验 `internal/app/` 全部生产文件不直接读写业务表，`TestArchitectureProductionFunctionNameLength` 校验生产函数与接口方法命名长度上限及豁免表有效性。

真实 MySQL、Redis 和 MinIO 门禁位于 `testsupport/testutil/run-*-gate.ps1`；这些门禁验证 SQLite 无法覆盖的锁、并发、DDL、缓存和对象存储语义。
