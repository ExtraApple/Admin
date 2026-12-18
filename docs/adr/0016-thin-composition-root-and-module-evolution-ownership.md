# 收紧组合根边界、确立数据演进所有权与模块分层标尺

## 状态

已接受并已实施（规划的全部三批次——① Messaging 后台运行循环/清理/就绪/日志策略与强类型 Bridge 迁出、② 模块自治 `PreMigrate`/`PostMigrate` 钩子、`SyncCatalogAPIs` 归位与全 `internal/app/**` AST 防直写门禁、③ Authorization 总览读模型收回——均已于提交 `8ebb54c` 完成落地）。

本决策细化并强化 [ADR 0006](0006-modular-layered-monolith-contracts-and-composition-root.md) 的组合根边界与模块分层规则，兑现 [ADR 0013](0013-authorization-overview-as-scope-aware-read-model.md) 的授权总览归属，并在保持外部可观测契约兼容的前提下严格守住 [ADR 0009](0009-message-image-cleanup-ownership-and-rotation.md) 的消息图片清理所有权；不重写既有 ADR 的历史迁移事实。

## 背景

`restructure-layered-monolith` 完成后，`internal/` 已建立固定一级业务模块与调用方 Contract 体系，但演进过程中出现两类结构失衡：

1. **组合根 `internal/app` 曾出现业务逻辑与直写 SQL 堆积**（决策背景，已于提交 `8ebb54c` 治理完毕）：此前因架构边界测试对 `app` 豁免跨模块 Adapter 限制，且原有防直写门禁仅覆盖 `internal/app/seeddata/`，`internal/app` 一度承接了本应属于业务模块的实现——包括 `messaging.go` 中的清理轮次状态机、4 个后台重连循环、28 字段日志脱敏白名单与组织/角色交集计算，`readiness.go` 中的 Broker 状态机与 Outbox 统计，`migrate.go` 中跨 4 张业务表的数据回填及重复硬编码的 V1 MIME 白名单，`seed.go` 中直接写入 `apis` 表的 `syncCatalogAPIs`，以及 `authorization_overview.go` 中 4 模块内存聚合与可见性裁剪。
2. **扁平模块与分层模块的升级标准缺乏显式判据**：`dictionary` 等简单模块按 [ADR 0006](0006-modular-layered-monolith-contracts-and-composition-root.md) 保持单包扁平，容易在后续评审中被误判为“未完成拆层的遗留代码”，进而诱发为追求目录对称而制造浅层透传对象的过度重构。

需要在不破坏既有 HTTP/WebSocket、数据库 Schema、OpenSpec 调度与日志契约的前提下，明确组合根的硬边界、启动期数据演进的所有权归属，以及扁平模块升级分层的客观标尺。

## 决策

### 1. `internal/app` 仅保留薄组合根职责，禁止业务编排与运行时规则

`internal/app` 仅负责配置加载、Platform 基础设施开关、模块构造与依赖装配、纯类型转换桥接（Bridge）、Route Catalog/Gin 注册、后台任务挂载以及启动期迁移/Seed 的阶段顺序编排。以下逻辑不得驻留于 `internal/app`：

- 业务状态机、重试/保留默认策略、固定业务错误码、集合交集或可见性过滤计算；
- 领域日志字段白名单与脱敏策略；
- 面向具体业务表的持久化查询、回填或写入 SQL；
- 通过运行时类型断言探测可选能力并在失配时静默返回空结果的桥接实现（统一改为构造期编译校验的强类型接口依赖）。

拆治 `internal/app` 的方式固定为**纵向把泄漏实现归还给所属业务模块**，而不是将未瘦身的胶水逻辑横向切分为多个互相导出内部装配结构的 `internal/app/*` 子包。

### 2. 启动期数据演进采用模块所有权与全 `internal/app/**` AST 防直写门禁

- **两阶段迁移钩子**：`internal/app/migrate.go` 固定执行显式三步——**`PreMigrate(db)` → `AutoMigrate(models...)` → `PostMigrate(db)`**，自身只负责 MySQL 版本校验、汇总各模块 `Models()`、执行 `AutoMigrate` 与按依赖顺序调度模块钩子。迁移前预规范化（如 `files.purpose` 空值修正）与迁移后历史数据回填/策略降级分别归还 `files`、`identity`、`organization`、`messaging` 持久化适配器；各模块钩子必须幂等且快速失败，继续遵守 [ADR 0009](0009-message-image-cleanup-ownership-and-rotation.md) 关于 MySQL `CHECK` 约束非法历史数据直接失败的语义。
- **单一策略事实源**：V1 托管文件允许 MIME 白名单统一由 `internal/uploadsecurity` 导出，禁止在迁移回填代码中复制硬编码列表。
- **Seed 同步归位**：`syncCatalogAPIs` 从 `internal/app/seed.go` 下沉至 `internal/apimetadata/adapters/gorm`，与 `syncCatalogPermissions` 及 `internal/app/seeddata/` 保持同等的数据所有权模型。
- **全目录 AST 门禁**：将既有防直写测试从仅检查 `internal/app/seeddata/` 扩展为覆盖 **`internal/app/` 下全部生产 Go 文件**，禁止在 `internal/app/**` 中对 `*gorm.DB` 直接调用业务表读写方法（`Model`、`Table`、`Create`、`Save`、`Updates`、`Update`、`UpdateColumn`、`Delete`、`First`、`Find`、`Where`、`Pluck`、`Count`、`Migrator`），仅显式放行 `migrate.go` 的版本查询与 `AutoMigrate`、`seed.go` 的事务边界以及 `build.go` 的连接生命周期操作。

### 3. Messaging 后台编排、就绪状态与日志策略归还 `internal/messaging`

- **清理编排与 ADR 0009 兼容**：保持现有 OpenSpec 约定的唯一 `messaging-cleanup` 后台任务、15 分钟父超时、5 任务串行顺序及 7 个固定日志事件名不变。将清理轮次编排器（超时控制、任务状态聚合、30 天死信保留期与结构化事件输出）迁入 `internal/messaging/application`；`cleanup_message_images` 由 `internal/app` 以中立任务回调接缝（仅返回中立计数与失败项报告，不引入 `files` 领域类型）注入，确保 `messaging` 不导入、不拥有消息图片清理队列或对象生命周期。
- **其余 4 个后台运行循环与默认策略**：驱动 `BrokerState` 状态转换及固定 `failure_code` 告警日志的 4 个后台运行循环（Outbox、Consumer、DLQ Recorder、Refresh Subscriber）连同重试延迟与 DLQ 保留默认策略一并迁入 `internal/messaging`，`internal/app/messaging.go` 只做 `BackgroundJob` 注册与上下文生命周期接线。
- **就绪探针**：`messagingBrokerState` 状态机与 Outbox 待处理统计迁回 `internal/messaging/application`，`internal/app/readiness.go` 收敛为 `/api/ready` Route Descriptor 薄壳。因当前仅探测 RabbitMQ 单一组件，遵循「单适配器不预建假想接缝」原则，不提前抽象通用多组件探针注册框架。
- **日志白名单与受众交集**：28 字段运行时日志脱敏白名单过滤沉淀至 `internal/messaging/application/runtime_logging.go`（作为包装下游 `RuntimeLogger` sink 的纯过滤层），`internal/app` 的 Zap 适配器仅负责字段类型编码；组织成员与角色成员交集计算收回 `internal/messaging/application`。

### 4. Authorization 总览聚合读模型收回 `internal/authorization/application`

- 兑现 [ADR 0013](0013-authorization-overview-as-scope-aware-read-model.md)，将 `internal/app/authorization_overview.go` 中的 4 模块事实聚合与可见性裁剪逻辑收回 `internal/authorization/application`。
- 移除宽泛的单一聚合接口 `AuthorizationOverviewReader`；`authorization/application` 直接复用自身 `Repository`（角色列表、用户角色摘要、角色权限事实）与已注入的 `OverviewUserDirectory`，仅新增 2 个最小跨模块只读 Contract（面向 Navigation 的角色菜单与菜单目录读口、面向 Organization 的用户组织归属与组织目录读口）。
- `internal/app` 仅保留纯类型转换桥接，组织侧经由无持久化模型的读口提供，不再直接消费 `organization.Unit` GORM Model 或向总览重复注入 `*authgorm.Repository`。

### 5. 扁平模块保持扁平与升级三层结构的客观标尺

继续维持 [ADR 0006](0006-modular-layered-monolith-contracts-and-composition-root.md) 的「复杂分层、简单扁平」策略。`dictionary`、`uploadsecurity`、`routecatalog`、`apidoc` 等低复杂度 CRUD 或纯进程内能力模块**保持扁平，不做三层拆分**，避免引入 1:1 透传结构而降低模块深度与维护局部性。

仅当一个扁平模块同时满足以下 **至少 2 条客观信号** 时，才升级为 `domain / application / adapters` 分层结构：

1. **多真实 Adapter**：出现 ≥2 个真实外部适配器（如缓存、MQ、对象存储或外部服务，而非单一 GORM + SQLite 本地替身）。
2. **编译期持久化隔离需求**：对外暴露的接口与内部 GORM Model / `*GORMRepository` 需要包级隔离，以阻止组合根或跨模块绕过模块接口直接依赖持久化实现。
3. **核心编排复杂度与门禁需求**：核心业务体量与 HTTP/ORM 代码混在同一包内已显著抬高认知成本，且需要 `/domain/`、`/application/` 路径接入核心层禁导入架构门禁自动兜底。
4. **独立可复用领域模型**：存在跨模块共享的值类型或需脱离数据库高频单测的纯领域不变量，需要独立 `domain` 包隔离依赖。

## 替代方案

- **将 `dictionary` 等所有扁平模块统一拆为 `domain / application / adapters`**：目录外观一致，但对无跨模块依赖、单数据库适配器的标准 CRUD 会制造三套字段相同的透传类型，降低模块深度与修改局部性；不采用。
- **保留现有代码归属，仅把 `internal/app` 横向拆分为 `app/wiring`、`app/jobs`、`app/bridges` 子包**：无法解决业务策略（如重复 MIME 白名单）与所属模块割裂的问题，还会被迫导出大量原本包私有的装配中间结构；不采用。
- **将 `cleanup_message_images` 从 `messaging-cleanup` 中拆为独立 `files` 后台任务**：可彻底解耦两域调度，但会破坏现行 OpenSpec 中 15 分钟统一父超时、5 任务顺序与 7 个固定日志事件名契约；在无新产品诉求时收益低于契约变更成本，不采用。
- **在 `app/readiness.go` 提前抽象通用 `ComponentProbe` 注册框架**：当前 `/api/ready` 仅上报 RabbitMQ 单一组件，提前引入多探针注册表属于单适配器假想接缝；待实际新增第二个健康探针组件时再演进。
- **AST 防直写门禁仅覆盖 `migrate.go`、`seed.go` 和 `seeddata/`**：留下从 `app/*.go` 其他文件继续直写业务表的旁路；全 `internal/app/**` 覆盖成本接近零且护栏完整，故选择全覆盖。

## 后果

- **行为零变更约束**：落地实施不改变任何 HTTP/WebSocket 路径与响应契约、OpenSpec 调度与日志事件名、数据库表结构、Redis Key 或 RabbitMQ 拓扑；验收覆盖架构边界测试、全量单元测试、路由快照比对及真实 MySQL/Redis/MinIO 集成门禁。
- **实施状态（已完成）**：规划的三批次——「① Messaging 清理/运行循环/就绪/日志策略与强类型 Bridge → ② 模块自治 `PreMigrate`/`PostMigrate` 钩子、`SyncCatalogAPIs` 与全 `internal/app/**` AST 门禁 → ③ Authorization 总览读模型收回」——均已于提交 `8ebb54c` 完成落地。
- **明确非目标**：
  - `navigation` 是否依据第 5 节标尺升级为三层结构，以及 `navigation.WithCacheInvalidation` 未接线接缝的处置（参照 [ADR 0008](0008-authorization-and-audit-ports-on-demand.md) 核查），均作为独立议题单开决策，不与本 ADR 捆绑。
  - `dictionary` 保持扁平，仅可按需做包内微调（如消除 `service.go` 对 `gorm.ErrRecordNotFound` 的直接判断），不列为分层重构对象。
  - 本决策不引入新业务概念，不修改 `CONTEXT.md`。

## 关联记录

- [ADR 0002](0002-development-database-evolution-with-automigrate-and-seed.md)：开发阶段 AutoMigrate 与幂等 Seed 演进方式。
- [ADR 0006](0006-modular-layered-monolith-contracts-and-composition-root.md)：分层单体模块划分、调用方 Contract 与唯一组合根（本记录细化其组合根边界与分层判据）。
- [ADR 0008](0008-authorization-and-audit-ports-on-demand.md)：按需引入端口、不留未接线接缝的原则。
- [ADR 0009](0009-message-image-cleanup-ownership-and-rotation.md)：消息图片清理由 Files 拥有与 MySQL `CHECK` 约束失败语义。
- [ADR 0013](0013-authorization-overview-as-scope-aware-read-model.md)：授权总览聚合读取逻辑归属 Authorization Application。
- [业务模块代码导航](../module-navigation.md)：模块清单与架构验证入口。
