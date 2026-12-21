# docs 使用说明

`docs/` 保存实现导航、业务边界摘要、运维手册、架构决策、架构图与只读历史归档。接口契约不在 Markdown 中重复维护。

## 事实来源

| 内容 | 入口 |
| --- | --- |
| 领域术语 | [`CONTEXT.md`](../CONTEXT.md) |
| 当前系统行为（What） | [`openspec/specs/`](../openspec/specs/) |
| 编码规范、架构门禁与工作流（How，Trellis Mode A） | [`.trellis/spec/`](../.trellis/spec/)、[`.trellis/workflow.md`](../.trellis/workflow.md) |
| API 路径、请求和响应 Schema | 本地 `http://localhost:8080/docs`、`http://localhost:8080/docs/openapi.json` |
| 长期架构决策 | [`adr/`](adr/) |
| 代码导航 | [`module-navigation.md`](module-navigation.md) |

发生冲突时，当前系统行为以 [`openspec/specs/`](../openspec/specs/) 为准；运行代码用于核验实现一致性。

## 目录职责

| 目录 | 内容 |
| --- | --- |
| [`adr/`](adr/) | 已接受的长期架构决策 |
| [`modules/`](modules/) | 现行业务模块边界摘要和非 API 规则 |
| [`runbooks/`](runbooks/) | 现行配置、部署、安全、联调、排障和维护手册 |
| [`assets/architecture/`](assets/architecture/) | Mermaid 架构源文件及 SVG、PNG 导出文件 |
| [`archive/`](archive/) | **只读历史归档**：早期架构演进摘要、已退役迁移记录、历史时点评审与验收证据（**非现行事实来源**） |

## 业务模块摘要

| 文档 | 领域 |
| --- | --- |
| [`user-management.md`](modules/user-management.md) | 用户、会话、头像、邮箱验证、逐人角色绑定入口与用户回收站边界 |
| [`role-management.md`](modules/role-management.md) | 角色模板（`scope_level`）、权限/菜单配置与只读绑定视图 |
| [`permission-management.md`](modules/permission-management.md) | 权限码、权限同步及作用域感知的授权总览／风险读模型入口 |
| [`data-scope.md`](modules/data-scope.md) | Scoped RBAC 作用域角色绑定、按权限码求解与委派上限 |
| [`menu-management.md`](modules/menu-management.md) | 菜单树和菜单维护 |
| [`menu-api-integration.md`](modules/menu-api-integration.md) | 菜单与 API 权限码联动 |
| [`api-metadata-management.md`](modules/api-metadata-management.md) | API 元数据、漂移治理和运行时策略 |
| [`organization-management.md`](modules/organization-management.md) | 组织单位、人事成员归属、删前绑定引用保护与子树移树失效 |
| [`dictionary-management.md`](modules/dictionary-management.md) | 字典类型、字典条目及默认 Seed 枚举（含 `binding_scope`、`role_scope_level`） |

> **模块覆盖说明**：`messaging`、`files`、`audit` 不在 `modules/` 另建重复副本，统一见对应运维手册（[`runbooks/messaging.md`](runbooks/messaging.md)、[`runbooks/file-management.md`](runbooks/file-management.md)、[`runbooks/audit-logging.md`](runbooks/audit-logging.md)）与主规格（[`openspec/specs/internal-messaging/spec.md`](../openspec/specs/internal-messaging/spec.md)、[`openspec/specs/file-management/spec.md`](../openspec/specs/file-management/spec.md)、[`openspec/specs/file-access-contract/spec.md`](../openspec/specs/file-access-contract/spec.md)、[`openspec/specs/logging/spec.md`](../openspec/specs/logging/spec.md)）。授权总览与风险读模型见 [`modules/permission-management.md`](modules/permission-management.md)、[`openspec/specs/authorization-overview/spec.md`](../openspec/specs/authorization-overview/spec.md)、[ADR 0013](adr/0013-authorization-overview-as-scope-aware-read-model.md) 与 [ADR 0017](adr/0017-scoped-rbac-role-bindings.md)。

## 架构决策（ADR）索引

完整长期架构决策位于 [`adr/`](adr/)，关键演进记录包括：

- [ADR 0001 — OpenSpec 作为行为事实来源](adr/0001-openspec-as-behavior-source-of-truth.md)
- [ADR 0002 — 开发期 AutoMigrate 与幂等 Seed](adr/0002-development-database-evolution-with-automigrate-and-seed.md)
- [ADR 0003 — 权限码统一菜单与 API 授权](adr/0003-permission-code-unifies-menu-and-api-authorization.md)
- [ADR 0004 — Authorization 拥有授权版本存储](adr/0004-authorization-owns-access-version-storage.md)
- [ADR 0006 — 模块化分层单体契约与组合根](adr/0006-modular-layered-monolith-contracts-and-composition-root.md)
- [ADR 0011 — React 工作台与可定制 UI 技术栈](adr/0011-react-frontend-and-customizable-ui-stack.md)
- [ADR 0012 — 面向用户的归属关系维护](adr/0012-user-oriented-membership-management.md)
- [ADR 0013 — 授权总览作为作用域感知只读模型](adr/0013-authorization-overview-as-scope-aware-read-model.md)
- [ADR 0014 — 浏览器会话恢复协议](adr/0014-browser-session-recovery.md)
- [ADR 0016 — 薄组合根与模块演进所有权](adr/0016-thin-composition-root-and-module-evolution-ownership.md)
- [ADR 0017 — 迁移至按权限码求解的作用域角色绑定（Scoped RBAC）](adr/0017-scoped-rbac-role-bindings.md)

## 运维手册

| 文档 | 主题 |
| --- | --- |
| [`configuration.md`](runbooks/configuration.md) | 配置来源、Secret、浏览器会话反代与隔离联调环境 |
| [`login-security.md`](runbooks/login-security.md) | 验证码、登录锁定、Cookie 会话协议、退出恢复与安全命令 |
| [`email-delivery.md`](runbooks/email-delivery.md) | 邮件发送：Mailpit 本地验收、QQ／生产 SMTP 切换 |
| [`database-migration-and-seeding.md`](runbooks/database-migration-and-seeding.md) | AutoMigrate、Seed 和启动初始化 |
| [`file-management.md`](runbooks/file-management.md) | 文件安全、状态和存储 |
| [`runtime-logging.md`](runbooks/runtime-logging.md) | Zap 运行日志 |
| [`messaging.md`](runbooks/messaging.md) | RabbitMQ、Outbox 和 DLQ Recorder 处置 |
| [`audit-logging.md`](runbooks/audit-logging.md) | 审计日志和冷热归档 |
| [`api-documentation.md`](runbooks/api-documentation.md) | Swagger UI 和 OpenAPI 维护 |
| [`ui-acceptance-test-accounts.md`](runbooks/ui-acceptance-test-accounts.md) | UI 验收测试账号用途、数据边界与使用规则 |

工作台 npm 命令、开发代理、同源生产部署、内存 Access／HttpOnly Refresh Cookie 与 API Client 原生入口见 [根 README](../README.md#管理工作台)。可信外部 Origin、回环开发例外及同窗口切换／回滚边界见 [配置手册](runbooks/configuration.md#浏览器会话与反向代理)；Cookie 控制命令、退出待确认及故障恢复见 [登录安全策略](runbooks/login-security.md)。隔离 MySQL／Redis／MinIO 与真实数据准备边界见 [配置手册](runbooks/configuration.md#工作台隔离联调环境)，用户定向角色绑定／组织编辑及 409 处理见 [用户管理](modules/user-management.md)；架构取舍见 [ADR 0011](adr/0011-react-frontend-and-customizable-ui-stack.md)、[ADR 0012](adr/0012-user-oriented-membership-management.md) 与 [ADR 0017](adr/0017-scoped-rbac-role-bindings.md)。

历史资料与已退役迁移记录（如授权版本停机切换记录 [`archive/access-version-storage-switch.md`](archive/access-version-storage-switch.md)、早期架构演进摘要 [`archive/architecture-evolution.md`](archive/architecture-evolution.md) 与时点评审快照 [`archive/reviews/`](archive/reviews/)）统一收口于 [`archive/`](archive/README.md)，均属只读归档，不作为现行运维或行为依据。

## 领域文档与治理规则

本项目采用 single-context 领域文档布局。

### 开始工作前

根据任务范围阅读：

- [`CONTEXT.md`](../CONTEXT.md)：统一领域术语，只记录业务概念，不记录实现细节。
- [`docs/adr/`](adr/)：难以撤销且存在明确取舍的架构决策。
- [`.trellis/spec/`](../.trellis/spec/) 与 [`.trellis/workflow.md`](../.trellis/workflow.md)：项目编码规范、验证门禁与统一开发工作流（本地任务 `.trellis/tasks/` 与工作日志 `.trellis/workspace/` 已加入 `.gitignore`，不纳入公开仓库）。
- [`openspec/specs/`](../openspec/specs/)：系统当前可观察行为的事实来源（Trellis Mode A：行为变化时直接更新对应 `spec.md` 并运行 `openspec validate --specs --no-interactive`）。
- `docs/`：实现导航、业务模块边界摘要、运维手册、架构图和只读历史归档。

不存在相关文件时可以继续工作，不需要为了形式创建空文档。

### 仓库文档结构

```text
/
├── CONTEXT.md
├── .trellis/
│   ├── spec/       # 编码规范与验证门禁（入库）
│   ├── tasks/      # 本地任务工作区（不入库）
│   └── workspace/  # 本地会话日志（不入库）
├── openspec/
│   └── specs/      # 系统可观察行为事实源（入库）
└── docs/
    ├── README.md
    ├── module-navigation.md
    ├── adr/
    ├── assets/
    ├── modules/
    ├── runbooks/
    └── archive/    # 只读历史归档（非事实源）
```

### CONTEXT.md

只维护领域术语、定义、边界和应避免使用的同义词。

不得把以下内容写入 `CONTEXT.md`：

- API 详细行为
- 数据库结构
- 实现任务
- 临时设计草稿
- 架构决策过程

### OpenSpec 与 Trellis Mode A 分工

- `openspec/specs/` 只描述系统当前可观察行为（What）；任务规划、实现与验证工作流统一交由 Trellis（`.trellis/tasks/`），不再使用已退役的 OpenSpec 本地变更目录与 `openspec-propose` 等旧变更命令。
- `.trellis/spec/` 只描述编码规范、架构边界与验证门禁（How），不重复抄写业务行为契约。
- 涉及外部可观察行为变化时，直接同步更新对应 `openspec/specs/<cap>/spec.md` 并运行 `openspec validate --specs --no-interactive`。
- 不在 `CONTEXT.md` 中复制 Requirement 和 Scenario。

### ADR

仅当决策同时满足以下条件时创建 ADR：

1. 后续改变成本较高。
2. 缺少背景时会令人困惑。
3. 存在真实的方案取舍。

### 使用统一术语

代码、测试、需求记录、OpenSpec 和审查意见应优先使用 `CONTEXT.md` 中定义的术语。

如果实现或新设计与现有 ADR、OpenSpec 或术语定义冲突，必须明确指出冲突。

### 非 API 文档与图表维护

- Route Descriptor 和 OpenAPI 生成链路维护接口契约，不在 Markdown 中重复抄写全量接口字段表。
- 模块摘要只记录 Swagger 不适合表达的边界、背景和验证重点。
- 可执行部署、切换和排障步骤进入 `runbooks/`；长期架构取舍进入 `adr/`；历史演进摘要、已退役迁移记录与时点评审进入 `archive/` 并保持只读。
- 图表源文件与导出文件放在 `assets/architecture/`，引用文档使用相对路径。
- 不保留临时调试日志、过期目录结构、伪代码实现步骤或未批准的未来方案。
