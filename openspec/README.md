# OpenSpec 使用说明

这个目录维护系统当前外部可观察行为的事实来源（`specs/`）、变更工作区（`changes/`，本地 `.gitignore` 不入库）与 OpenSpec 配置（`config.yaml`）。

## 目录职责

- `specs/`：当前系统已经具备的真实行为规格（共 21 份主规格）。内容聚焦外部可观察行为、契约与边界约束。
- `changes/`：本地开发阶段的变更提案、delta specs、设计与任务清单工作区；验收后同步回 `specs/` 并归档至 `changes/archive/`。
- `config.yaml`：项目架构上下文、核心概念边界与 OpenSpec 各产物生成规则。
- `../docs/`：模块代码导航与编码门禁（`module-navigation.md`）、核心架构决策摘要（`architecture-decisions.md`）、业务模块边界（`modules/`）与运维手册（`runbooks/`）。

## 当前全部主规格（21 份）

- [`access-version-storage`](specs/access-version-storage/spec.md)：独立授权版本持久化存储，为 Access/Refresh 凭据提供统一实时失效版本。
- [`admin-workbench`](specs/admin-workbench/spec.md)：React/Vite 管理工作台页面、会话、数据范围、交互与可访问性契约。
- [`api-management`](specs/api-management/spec.md)：API 元数据、路由同步、授权漂移对齐、废弃清理、权限同步与菜单按钮联动。
- [`api-response-contract`](specs/api-response-contract/spec.md)：统一四字段 JSON 响应信封、HTTP 失败分类、安全错误详情与原生成功响应例外。
- [`auth`](specs/auth/spec.md)：验证码、密码策略、登录锁定、JWT、Redis 独立登录会话与 HttpOnly Refresh Cookie 续期/撤销。
- [`authorization-overview`](specs/authorization-overview/spec.md)：按操作者数据范围裁剪的只读授权总览摘要与分页配置风险核对。
- [`dict-management`](specs/dict-management/spec.md)：字典类型与条目 CRUD、启用筛选、稳定排序与公开读取。
- [`email-delivery-acceptance`](specs/email-delivery-acceptance/spec.md)：邮箱验证在隔离本地环境与可选真实 SMTP 下的验收边界与脱敏要求。
- [`file-access-contract`](specs/file-access-contract/spec.md)：普通托管文件的路由级访问授权边界与消息图片临时记录可见性边界。
- [`file-management`](specs/file-management/spec.md)：文件上传安全验证、元数据 CRUD、浏览、下载与冷热桶轮转。
- [`identity`](specs/identity/spec.md)：已验证邮箱通知渠道资格、待验证邮箱换绑、一次性验证凭据、节流与最小同步 SMTP 投递。
- [`internal-messaging`](specs/internal-messaging/spec.md)：通知公告管理、组织级分类、动态受众、100 条收件箱保留窗口、WebSocket 刷新提示与 RabbitMQ Outbox/DLQ。
- [`logging`](specs/logging/spec.md)：Zap 运行日志、5 类 API/业务审计日志查询、敏感数据脱敏、审计冷热归档与消息维护运行日志。
- [`menu-api-impact-preview`](specs/menu-api-impact-preview/spec.md)：菜单与 API 高影响变更的无副作用服务端影响预览与并发指纹保护。
- [`menu-management`](specs/menu-management/spec.md)：菜单树、菜单 CRUD、角色/用户菜单可见性、路由同步与菜单 API 绑定。
- [`modular-layered-architecture`](specs/modular-layered-architecture/spec.md)：业务模块边界、模块内分层、跨模块 Contract、薄组合根、资源 Scope 与命名长度门禁。
- [`organization-management`](specs/organization-management/spec.md)：组织单位层级 CRUD、组织树、成员关系、循环防护与数据范围过滤。
- [`rbac`](specs/rbac/spec.md)：角色、权限、权限分组、用户角色与角色权限关联、受保护角色与权限同步。
- [`route-catalog`](specs/route-catalog/spec.md)：Route Descriptor 静态路由声明、启动前校验、最低访问等级、唯一 Gin 注册与 OpenAPI/同步快照。
- [`user-management`](specs/user-management/spec.md)：用户注册、资料、密码、头像、实时授权快照上下文、软删除/恢复/匿名化与管理员用户操作。
- [`workbench-integration-acceptance`](specs/workbench-integration-acceptance/spec.md)：前后端隔离集成验收环境、页面与 API 矩阵、权限/数据范围、WebSocket 与资源验收要求。

操作入口见 [根 README](../README.md#管理工作台)、[配置手册](../docs/runbooks/configuration.md#工作台隔离联调环境)、[文档总入口](../docs/README.md) 与 [模块导航](../docs/module-navigation.md)。

## 工作流

本仓库使用 OpenSpec 管理涉及外部可观察行为的变更：

1. 使用 `openspec-propose`（或 `openspec-new-change` → `openspec-continue-change` / `openspec-ff-change`）在 `openspec/changes/<change>/` 下产出提案、delta specs、设计与任务清单。
2. 使用 `openspec-apply-change` 按 `tasks.md` 实施并遵守 `../docs/module-navigation.md` 与对应模块文档中的编码及门禁约束。
3. 使用 `openspec-verify-change` 核验实现与规格一致性，再经 `openspec-archive-change`（或 `openspec-sync-specs`）将 delta specs 合并回 `openspec/specs/` 并归档。
4. 每次更新 `openspec/specs/` 后必须执行校验命令确认零报错：

```powershell
openspec validate --specs --no-interactive
```

## 写作规则

- 规格只写当前系统“外部可观察行为”，不写成长篇实现教程或一次性历史迁移叙事。
- 保留 `Requirement` 和 `Scenario`（`WHEN`/`THEN`/`AND`）结构，确保 `openspec validate --specs --no-interactive` 通过。
- 代码导航、架构编码约束与验证门禁放在 `../docs/module-navigation.md`；核心架构决策摘要放在 `../docs/architecture-decisions.md`；模块边界与运维手册放在 `../docs/` 对应子目录。
- 如果路由、模型、Redis key、MinIO bucket、RabbitMQ 拓扑或权限码会影响外部行为，要在规格里明确写出来。
