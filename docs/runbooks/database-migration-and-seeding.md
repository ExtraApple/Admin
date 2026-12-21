# 数据库迁移和 Seed 初始化

> 本文只记录当前启动行为和运维边界。开发阶段继续使用 AutoMigrate 与幂等 Seed 的决策见 [`0002-development-database-evolution-with-automigrate-and-seed.md`](../adr/0002-development-database-evolution-with-automigrate-and-seed.md)。架构事实以 [`openspec/specs/modular-layered-architecture/spec.md`](../../openspec/specs/modular-layered-architecture/spec.md) 为准。

## 当前启动顺序

```text
读取并校验配置
→ 创建 MySQL、Redis、MinIO、RabbitMQ（如配置）和 Zap
→ 构造业务模块与 Route Catalog
→ app.Migrate(db)（由 app.New 编排调用）
→ app.SeedCatalog(...) / seedDescriptors（由 app.New 编排调用，经 internal/app/seeddata 执行阶段事务）
→ 注册并启动 HTTP 与后台任务
```

包级入口 `internal/app/migrate.go`（`app.Migrate`）和 `internal/app/seed.go`（`app.SeedCatalog`，与 `internal/app/seeddata` 协作）是唯一迁移与 Seed 编排入口，由 `app.New` 按序调用。

## AutoMigrate 职责

当前 `app.Migrate(db)`：

- 执行 `validateMySQLServer` 检查，强制要求 MySQL 服务端版本 `>= 8.0.16` 且明确拒绝 MariaDB。
- 先调用 `filesgorm.PreMigrate` 回填历史 `files.purpose` 为 `NULL` 的记录，确保 `AutoMigrate` 安全收敛非空约束。
- 汇总各模块拥有的 GORM Model 并执行 `AutoMigrate`。
- 按序调用各模块自持的迁移后演化钩子：
  - `filesgorm.PostMigrate`：回填历史文件验证状态，并将不符合当前普通文件 V1 白名单的旧 `validated` 文件降级为 `legacy_unverified`。
  - `identitygorm.PostMigrate`：回填历史非默认用户头像的验证状态为 `legacy_unverified`。
  - `organization.PostMigrate`：回填历史组织成员关系缺失的 `created_at`。
  - `messaginggorm.PostMigrate`：以 `created_at` 回填历史 Consumer 死信记录缺失的 `occurred_at`。
- 不读取、删除或重写历史 MinIO 对象。

当前开发阶段没有正式 SQL migration 版本目录。生产环境切换到显式 migration 工具必须作为独立架构与部署变更处理。

## Seed 职责

`app.SeedCatalog`（启动路径由 `app.New` 调用 `seedDescriptors`）通过 `internal/app/seeddata` 阶段事务与 Route Catalog Snapshot 幂等补齐：

- 默认角色模板（`admin` / `user` 及 `scope_level`）、权限分组和字典（含 `binding_scope`、`role_scope_level`）。
- API 元数据与权限码。
- 默认菜单和菜单/API 关联。
- 超级管理员角色权限、菜单与全局角色绑定（`user_role_bindings`）。

Seed 重复执行不得插入重复记录，也不得无条件覆盖管理员维护的展示字段或删除业务数据。

### 阶段提交与身份读取失败

- Seed 按阶段提交，不是一次覆盖所有阶段的全局事务；失败阶段回滚，此前成功阶段保留，排除故障后可用相同配置重跑。
- Identity 判断启用管理员或配置用户名的角色绑定时，查询错误必须向上返回，不能当成“没有管理员”或“没有绑定”。错误经 Finalize、App Build 返回，原 `main.go` 失败退出，不启动 HTTP。
- 已有启用管理员时，修改初始化配置密码不会重置其密码；不要用启动 Seed 代替管理员密码重置流程。读取失败同样不得触发密码恢复、创建用户或提升身份。
- Seed 不创建或修复授权版本，不能用它强制旧会话失效。

实现回归与真实 MySQL 单条查询中断、阶段回滚和恢复启动证据见 [ID-SEED-COUNT 定向报告](../archive/reviews/contract-readiness-id-seed-count.md)及[修复验收记录](../archive/reviews/evidence/id-seed-count-fix-2026-10-16.json)。

## 授权版本边界

- `user_access_versions` 是唯一授权版本存储。
- 新用户首次登录通过 `EnsureVersion` 懒初始化。
- 密码、状态、Kick 和授权关系变化通过 `EnsureAndIncrement` 创建或提升版本。
- Seed 不创建、扫描或修复授权版本。
- `users.token_version`、旧迁移状态、镜像写和旧字段回滚能力已退役，不得恢复。

历史切换和退出证据见 [`access-version-storage-switch.md`](../archive/access-version-storage-switch.md)。

## 运维检查

1. 配置与必需环境变量完整。
2. MySQL、Redis、MinIO 可连接。
3. 启动日志包含迁移和 Seed 结果，且没有部分初始化错误。
4. 超级管理员可登录，API、权限和菜单元数据已补齐。
5. 重复启动不会产生重复基础数据或恢复已退役结构。
