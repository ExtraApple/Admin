# docs 使用说明

`docs/` 保存实现导航与编码门禁、业务模块边界摘要、运维手册、架构图与只读历史归档。接口契约不在 Markdown 中重复维护。

## 事实来源

| 内容 | 入口 |
| --- | --- |
| 当前系统行为（What）与变更提案 | [`openspec/specs/`](../openspec/specs/)、[`openspec/config.yaml`](../openspec/config.yaml) |
| 代码导航、架构编码约定与验证门禁（How） | [`module-navigation.md`](module-navigation.md)（Scoped RBAC 锁序见 [`modules/data-scope.md`](modules/data-scope.md)，前端约定见 [`modules/admin-workbench.md`](modules/admin-workbench.md)） |
| API 路径、请求和响应 Schema | 本地 `http://localhost:8080/docs`、`http://localhost:8080/docs/openapi.json` |

发生冲突时，当前系统行为以 [`openspec/specs/`](../openspec/specs/) 为准；运行代码用于核验实现一致性。

## 目录职责

| 目录 | 内容 |
| --- | --- |
| [`modules/`](modules/) | 现行前后端模块边界摘要、Scoped RBAC 锁序契约、前端工作台约定与非 API 规则 |
| [`runbooks/`](runbooks/) | 现行配置、部署、安全、联调、排障和维护手册 |
| [`assets/architecture/`](assets/architecture/) | Mermaid 架构源文件及 SVG、PNG 导出文件 |
| [`archive/`](archive/) | **只读历史归档**：历史架构决策摘要、早期架构演进摘要、已退役迁移记录、历史时点评审与验收证据（**非现行事实来源**） |

## 业务模块摘要

| 文档 | 领域 |
| --- | --- |
| [`user-management.md`](modules/user-management.md) | 用户、会话、头像、邮箱验证、逐人角色绑定入口与用户回收站边界 |
| [`role-management.md`](modules/role-management.md) | 角色模板（`scope_level`）、权限/菜单配置与只读绑定视图 |
| [`permission-management.md`](modules/permission-management.md) | 权限码、权限同步及作用域感知的授权总览／风险读模型入口 |
| [`data-scope.md`](modules/data-scope.md) | Scoped RBAC 作用域角色绑定、委派上限、InnoDB 规范锁序与错误码矩阵 |
| [`menu-management.md`](modules/menu-management.md) | 菜单树和菜单维护 |
| [`menu-api-integration.md`](modules/menu-api-integration.md) | 菜单与 API 权限码联动 |
| [`api-metadata-management.md`](modules/api-metadata-management.md) | API 元数据、漂移治理和运行时策略 |
| [`organization-management.md`](modules/organization-management.md) | 组织单位、人事成员归属、删前绑定引用保护与子树移树失效 |
| [`dictionary-management.md`](modules/dictionary-management.md) | 字典类型、字典条目及默认 Seed 枚举（含 `binding_scope`、`role_scope_level`） |
| [`admin-workbench.md`](modules/admin-workbench.md) | React 工作台 API Client、内存会话安全、Scoped RBAC 前端不变量、Radix Portal 样式陷阱与测试门禁 |

> **模块覆盖说明**：`messaging`、`files`、`audit` 不在 `modules/` 另建重复副本，统一见对应运维手册（[`runbooks/messaging.md`](runbooks/messaging.md)、[`runbooks/file-management.md`](runbooks/file-management.md)、[`runbooks/audit-logging.md`](runbooks/audit-logging.md)）与主规格（[`openspec/specs/internal-messaging/spec.md`](../openspec/specs/internal-messaging/spec.md)、[`openspec/specs/file-management/spec.md`](../openspec/specs/file-management/spec.md)、[`openspec/specs/file-access-contract/spec.md`](../openspec/specs/file-access-contract/spec.md)、[`openspec/specs/logging/spec.md`](../openspec/specs/logging/spec.md)）。授权总览与风险读模型见 [`modules/permission-management.md`](modules/permission-management.md) 与 [`openspec/specs/authorization-overview/spec.md`](../openspec/specs/authorization-overview/spec.md)。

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

工作台 npm 命令、开发代理、同源生产部署、内存 Access／HttpOnly Refresh Cookie 与 API Client 原生入口见 [根 README](../README.md#管理工作台)。可信外部 Origin、回环开发例外及同窗口切换／回滚边界见 [配置手册](runbooks/configuration.md#浏览器会话与反向代理)；Cookie 控制命令、退出待确认及故障恢复见 [登录安全策略](runbooks/login-security.md)。隔离 MySQL／Redis／MinIO 与真实数据准备边界见 [配置手册](runbooks/configuration.md#工作台隔离联调环境)，用户定向角色绑定／组织编辑及 409 处理见 [用户管理](modules/user-management.md)。

历史资料与已退役记录（含历史架构决策摘要 [`archive/architecture-decisions.md`](archive/architecture-decisions.md)、早期架构演进摘要 [`archive/architecture-evolution.md`](archive/architecture-evolution.md)、授权版本停机切换记录 [`archive/access-version-storage-switch.md`](archive/access-version-storage-switch.md) 与时点评审快照 [`archive/reviews/`](archive/reviews/)）统一收口于 [`archive/`](archive/README.md)，均属只读归档，不作为现行运维或行为依据。

## 文档维护约定

```text
/
├── openspec/
│   ├── config.yaml  # 架构上下文、核心概念边界与 OpenSpec 生成规则
│   ├── specs/       # 系统可观察行为事实源（入库）
│   └── changes/     # 本地变更提案与归档工作区（不入库）
└── docs/
    ├── README.md
    ├── module-navigation.md  # 模块导航、架构编码约束与验证门禁
    ├── modules/              # 前后端模块边界、锁序与 UI 检查清单
    ├── runbooks/             # 现行运维与排障手册
    ├── assets/               # 架构图源文件与导出产物
    └── archive/              # 只读历史归档（非事实源）
```

- **行为与规范分工**：`openspec/specs/` 只描述系统当前可观察行为（What），通过 `openspec/changes/` 提案并在验收后合并同步、运行 `openspec validate --specs --no-interactive`；架构边界、编码约定与验证门禁维护在 [`module-navigation.md`](module-navigation.md) 及对应 `modules/` 文档中（How）。
- **非 API 文档与图表维护**：Route Descriptor 与 OpenAPI 维护接口契约，不在 Markdown 中重复抄写全量接口字段表；模块摘要只记录 Swagger 不适合表达的边界与背景；可执行运维步骤进入 `runbooks/`；历史材料归入 `archive/` 并保持只读；图表文件放于 `assets/architecture/` 并使用相对路径。
- 如果实现或新设计与现有 OpenSpec 或架构约定冲突，必须明确指出冲突，不保留过时结构、临时调试日志或未批准方案。
