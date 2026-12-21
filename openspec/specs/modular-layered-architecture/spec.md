# modular-layered-architecture Specification

## Purpose

定义业务模块边界、模块内分层、跨模块 Contract、组合根、资源 Scope 和已退役目录禁回流约束。
## Requirements
### Requirement: 固定业务模块边界
系统 SHALL 将业务代码组织在固定的 `internal` 一级模块中，并为每项业务数据和用例指定唯一所有者。

#### Scenario: 检查一级模块
- **WHEN** 架构边界测试扫描 `internal` 下的系统模块
- **THEN** 系统只使用 `app`、`platform`、`identity`、`authorization`、`navigation`、`apimetadata`、`organization`、`dictionary`、`files`、`audit`、`messaging`、`routecatalog`、`apidoc` 和 `uploadsecurity`
- **AND** 系统不为角色、权限、菜单或按钮继续增加独立一级业务模块

#### Scenario: 消息模块所有权
- **WHEN** 代码访问消息主体、分类、受众、收件箱状态、Outbox 或消息事件幂等数据
- **THEN** 该数据的写入用例 SHALL 由 `messaging` 唯一拥有
- **AND** Identity、Organization、Authorization、Files、Audit 和 Platform SHALL 通过显式 Contract 提供能力

#### Scenario: 一级模块禁止独立通知模块
- **WHEN** 架构边界测试扫描 `internal` 下的系统模块
- **THEN** 系统 SHALL NOT 为邮件或短信增加独立一级业务模块

#### Scenario: 检查业务所有权
- **WHEN** 代码访问角色、权限、菜单、API 元数据、用户身份或组织数据
- **THEN** 该数据的写入用例 SHALL 由其唯一所有模块提供
- **AND** 其他模块 SHALL 通过显式 Contract 使用该能力

### Requirement: 模块内部按复杂度分层
复杂模块 SHALL 在模块内部按 Domain、Application 和 Adapter 分离职责，简单模块 SHALL 能够保持扁平而不创建空层；复杂 HTTP Adapter SHALL 进一步按现有业务能力保持局部内聚，而不是把路由聚合、全部 DTO、全部 Handler 和共享传输辅助长期集中在一个混合职责文件中。

#### Scenario: 复杂模块依赖方向
- **WHEN** 架构测试检查复杂模块的包依赖
- **THEN** HTTP 和基础设施 Adapter 可以依赖 Application
- **AND** Application 可以依赖 Domain
- **AND** Domain SHALL NOT 依赖 Application 或 Adapter

#### Scenario: 简单模块保持局部性
- **WHEN** 模块属于低复杂度 CRUD 或纯进程内能力（如 `dictionary`、`uploadsecurity`、`routecatalog`、`apidoc`），不具备多真实 Adapter、复杂跨模块编排或独立可复用领域模型
- **THEN** 模块 SHALL 能够在自身目录内保持扁平
- **AND** 模块 SHALL NOT 为目录形式统一创建 1:1 透传的 Domain、Application 或 Adapter 子包

#### Scenario: 扁平模块升级为分层结构的触发条件
- **WHEN** 团队评估是否将一个既有扁平模块拆分为 `domain / application / adapters` 分层结构
- **THEN** 仅当该模块同时满足以下至少 2 条客观信号时才执行分层升级：
  1. 存在至少 2 个真实外部 Adapter（而非单一 GORM 与本地 SQLite 测试替身）；
  2. 对外暴露的接口与内部 GORM Model 或持久化 Adapter 需要编译期包级隔离；
  3. 核心编排体量与 HTTP/ORM 共包已显著削弱局部定位，且需要接入 `/domain/` 与 `/application/` 核心层禁导入门禁；
  4. 存在独立可复用的纯领域不变量或跨模块共享值类型需要独立 `domain` 包
- **AND** 未达到上述条件时 SHALL 保持扁平

#### Scenario: Authorization HTTP Adapter 按能力内聚
- **WHEN** 架构测试检查 `internal/authorization/adapters/http`
- **THEN** `routes.go` SHALL 只负责聚合 Authorization 的 Route Descriptor
- **AND** 角色、权限和权限分组的 Handler、请求 DTO、响应 DTO 及映射逻辑 SHALL 分别保留在对应能力文件
- **AND** 角色绑定只读查询与用户定向角色绑定写入 SHALL 与角色能力放置，角色权限 SHALL 与权限能力放置
- **AND** 只有 Handler 状态、Descriptor 构造和已被多个能力实际消费的传输辅助 SHALL 放入本包共享文件

#### Scenario: 拆分不创建虚假边界
- **WHEN** Authorization HTTP Adapter 按能力拆分文件
- **THEN** 系统 SHALL 保持单一 `internal/authorization/adapters/http` 包
- **AND** 系统 SHALL NOT 为角色、权限、权限分组或关联操作创建新的一级业务模块或无独立不变量的子包

#### Scenario: 拆分保持路由契约
- **WHEN** Authorization HTTP Adapter 完成文件拆分
- **THEN** Route Descriptor SHALL 保持原有 Method、Path、Access Level、名称、分组、Permission Code、审计分类、Handler 对应关系和 OpenAPI Schema
- **AND** Descriptor 的相对顺序 SHALL 保持不变
- **AND** HTTP 请求/响应 JSON、状态码和消息文本 SHALL 保持不变

### Requirement: 核心层隔离框架和全局状态
Domain 和 Application SHALL 与 HTTP 框架、ORM Model、基础设施 SDK 及全局运行时状态隔离。

#### Scenario: Domain 依赖检查
- **WHEN** 架构测试扫描 Domain 包
- **THEN** Domain SHALL NOT 导入 Gin、GORM、Redis、MinIO、`global` 或 `initialize`

#### Scenario: Application 依赖检查
- **WHEN** 架构测试扫描 Application 包
- **THEN** Application SHALL NOT 导入 Gin、GORM Model、`global`、`initialize` 或其他业务模块的 Adapter

### Requirement: App 统一装配系统
`internal/app` SHALL 是唯一系统组合根，并由 `internal/platform` 提供配置、数据库、缓存、对象存储、RabbitMQ 和日志等基础设施实例。`internal/app` SHALL 保持薄组合根职责，只负责配置加载、基础设施装配、模块构造、纯类型转换桥接、Route Catalog/Gin 注册、后台任务挂载以及启动期迁移与 Seed 的阶段顺序编排，SHALL NOT 承载业务编排状态机、领域默认策略、脱敏白名单、集合交集、可见性裁剪或业务表直写 SQL。

#### Scenario: 启动系统
- **WHEN** 服务启动
- **THEN** App SHALL 创建基础设施、Repository 和 Application Service
- **AND** App SHALL 注入跨模块 Capability、收集路由并启动后台任务
- **AND** 业务模块 SHALL NOT 自行创建数据库、Redis 或 MinIO 客户端
#### Scenario: Messaging 启动装配
- **WHEN** 服务启动
- **THEN** App SHALL 创建 RabbitMQ Publisher、Messaging Repository、Application Service、HTTP Adapter、Outbox Worker、WebSocket Consumer 和 `MessagingMetrics` Adapter
- **AND** App SHALL 注入 Identity、Organization、Authorization、Files、Audit 和 MessagingMetrics Contract
- **AND** 业务模块 SHALL NOT 自行创建数据库、Redis、MinIO 或 RabbitMQ 客户端

#### Scenario: RabbitMQ 暂时不可用
- **WHEN** RabbitMQ 连接或拓扑声明暂时失败
- **THEN** App SHALL 保持 MySQL 消息事实写入能力并将 Outbox Worker 标记为延迟
- **AND** Messaging SHALL NOT 创建替代 Broker 或全局客户端

#### Scenario: RabbitMQ 降级就绪
- **WHEN** RabbitMQ 不可用但 MySQL 消息事务仍可接受写入
- **THEN** `GET /ping` SHALL 继续只报告进程存活，`GET /api/ready` SHALL 返回 HTTP 200 及受控 RabbitMQ 状态字段
- **AND** 总体和 RabbitMQ 组件状态 SHALL 为 `degraded`
- **AND** 响应 SHALL NOT 泄露 Broker 地址、凭据、时间戳、Worker 身份或原始错误

#### Scenario: Consumer DLQ 不改变就绪
- **WHEN** Messaging 存在待处置 Consumer DLQ 投影
- **THEN** `GET /api/ready` SHALL 保持 HTTP 200 和原 status
- **AND** 待处置统计 SHALL 通过受保护查询和监控指标提供，而非公开就绪响应

#### Scenario: 执行迁移和 Seed
- **WHEN** 服务执行数据库迁移或 Seed
- **THEN** `internal/app/migrate.go` SHALL 按显式三步编排执行：`PreMigrate(db)` → `AutoMigrate(models...)` → `PostMigrate(db)`，并汇总各模块导出的 `Models()` 而不直接列举业务表结构体或执行业务表回填 SQL
- **AND** 各业务模块 SHALL 拥有并实现自身的迁移前/后幂等且快速失败的数据演进能力，以及自身基础数据与目录同步写入能力（含 `apimetadata` 拥有的 `SyncCatalogAPIs`）
- **AND** `internal/app/seed.go` 与 `internal/app/seeddata/` SHALL 仅负责事务边界与阶段顺序编排，SHALL NOT 直接读写任何业务模块拥有的表

#### Scenario: 组合根桥接器使用编译期强类型接口
- **WHEN** `internal/app` 构造跨模块桥接适配器（Bridge）以满足调用方 Contract
- **THEN** 桥接适配器 SHALL 仅做纯类型映射与方法委托，并在字段类型中显式声明全部所需提供方接口
- **AND** 桥接适配器 SHALL NOT 使用运行时类型断言探测可选方法并在失配时静默返回空切片或空映射

### Requirement: 调用方拥有最小跨模块 Contract
跨模块同步调用 SHALL 使用调用方定义的最小接口，并由 App 显式注入提供方实现。

#### Scenario: Application 调用其他模块能力
- **WHEN** 一个 Application 用例需要组织层级、授权快照、菜单树或 API 元数据能力
- **THEN** 调用方 SHALL 在单一 `contracts.go` 中声明所需最小接口
- **AND** Contract SHALL NOT 暴露 GORM Model、Gin Context 或基础设施客户端

#### Scenario: 提供方实现 Contract
- **WHEN** App 组装调用方和提供方
- **THEN** 提供方 SHALL 通过 Go 隐式接口满足调用方 Contract
- **AND** 提供方 SHALL NOT 为实现该 Contract 导入调用方包

### Requirement: 跨模块值类型保持稳定和最小
跨模块 Contract SHALL 使用业务值类型传递身份、授权快照和数据范围，不得泄漏持久化或 HTTP 实现。

#### Scenario: 创建请求 Principal
- **WHEN** Identity 完成 Token、活动登录会话、用户存在性和启用状态校验
- **THEN** 系统 SHALL 创建只携带用户 ID 的 Principal
- **AND** JWT 中的旧角色或权限快照 SHALL NOT 绕过运行时授权校验

#### Scenario: 返回 Access Snapshot
- **WHEN** Identity 请求用户初始化上下文或其他模块请求授权快照
- **THEN** Authorization SHALL 返回最小的角色、权限和授权版本值
- **AND** 返回值 SHALL NOT 包含 GORM Model、SQL 或基础设施客户端

### Requirement: 模块所有权保持分离
Authorization、Navigation、API Metadata、Identity 和 Organization SHALL 按各自变化原因维护业务能力。

#### Scenario: 授权和导航数据归属
- **WHEN** 系统维护角色模板（含 `scope_level`）、权限、作用域角色绑定（`user_role_bindings`）、角色权限、按权限码求解的数据范围、菜单、角色菜单或菜单 API 关联
- **THEN** 角色模板、权限、`user_role_bindings`、角色权限和按权限码求解的数据范围 SHALL 由 Authorization 拥有
- **AND** 菜单、`role_menus`、`menu_apis` 和可见菜单树 SHALL 由 Navigation 拥有

#### Scenario: 角色菜单路由归属
- **WHEN** 系统处理 `POST /api/admin/roles/:id/menus` 或 `GET /api/admin/roles/:id/menus`
- **THEN** 路由和用例 SHALL 由 Navigation 拥有
- **AND** URL 中出现角色资源 SHALL NOT 改变 `role_menus` 的数据所有权

#### Scenario: 身份和 API 元数据归属
- **WHEN** 系统处理 JWT、Refresh Token、用户状态、用户上下文或 API 运行时策略
- **THEN** JWT、Refresh Token、登录会话及其撤销、用户状态和用户上下文编排 SHALL 由 Identity 拥有
- **AND** `apis`、状态、认证标记、审计标记和 Permission Code 策略 SHALL 由 API Metadata 拥有

#### Scenario: 组织、文件和系统能力归属
- **WHEN** 系统维护组织树、组织成员、字典、管理员文件、用户头像、审计、OpenAPI 或上传验证
- **THEN** 组织树和成员关系 SHALL 由 Organization 拥有
- **AND** 字典类型和条目 SHALL 由 Dictionary 拥有
- **AND** 管理员文件 SHALL 由 Files 拥有，用户头像 SHALL 由 Identity 拥有
- **AND** 审计采集和记录 SHALL 由 Audit 拥有
- **AND** OpenAPI 生成 SHALL 由 API Doc 拥有，文件内容验证 SHALL 由 Upload Security 提供

### Requirement: 数据范围使用资源明确的 Scope
Authorization SHALL 依据调用方显式传入的操作权限码（`permCode`）从 `user_role_bindings` 求解数据范围，拥有数据的业务模块 SHALL 将资源类型明确的 Scope 应用到自身查询，且不得对已求解的 `OrganizationScope` 做重复子树展开。

#### Scenario: 应用用户数据范围
- **WHEN** 用户管理查询或写入需要数据范围过滤
- **THEN** 调用方 SHALL 显式传入当前操作权限码 `permCode`（空值 fail-closed 报错），Authorization SHALL 返回对应 `UserScope`
- **AND** 用户 Repository SHALL 使用 `All` 或 `UserIDs` 应用过滤

#### Scenario: 应用组织数据范围
- **WHEN** 组织管理、消息或总览查询需要数据范围过滤
- **THEN** 调用方 SHALL 显式传入当前操作权限码 `permCode`（空值 fail-closed 报错），Authorization SHALL 返回对应 `OrganizationScope`
- **AND** 资源 Repository SHALL 使用 `All` 或 `OrganizationIDs` 应用过滤

#### Scenario: Scope 表示全部数据
- **WHEN** Scope 的 `All = true`
- **THEN** 对应 ID 集合 SHALL 为空
- **AND** 资源 Repository SHALL 不增加 ID 限制

#### Scenario: Scope 表示无可见数据
- **WHEN** 操作者没有任何持有该 `permCode` 的启用角色绑定导致 Scope 的 `All = false` 且对应 ID 集合为空
- **THEN** 资源 Repository SHALL 返回空结果
- **AND** 空集合 SHALL NOT 被解释为全部数据或隐式回退为操作者本人

#### Scenario: self 绑定作用域
- **WHEN** 操作者在某 `permCode` 下仅匹配 `self` 角色绑定
- **THEN** `UserScope` SHALL 只包含当前用户 ID
- **AND** `OrganizationScope` SHALL 返回无可见组织的空集合

#### Scenario: Scope 保持存储无关
- **WHEN** Authorization 返回任意资源 Scope
- **THEN** Scope SHALL NOT 包含 SQL、GORM Scope 或数据库字段名

### Requirement: 单一正式模块路径与已退役技术目录禁回流
系统 SHALL 仅通过 `internal/` 下的正式业务模块及 `internal/app` 组合根承载运行路径，不得恢复已退役的顶层按技术分层目录或引入旁路兼容入口。

#### Scenario: 禁止恢复已退役顶层技术目录
- **WHEN** 架构边界测试检查仓库顶层目录与生产代码导入路径
- **THEN** 系统 SHALL NOT 保留或重新引入顶层 `handler`、`service`、`dto`、`model`、`router`、`middleware`、`global` 或 `utils` 业务目录
- **AND** 系统 SHALL NOT 引入绕过正式业务模块与组合根的遗留兼容 Adapter 或旁路入口

### Requirement: Messaging 核心层隔离异步基础设施
系统 SHALL 将 RabbitMQ、Redis、GORM 和 WebSocket 细节限制在 Messaging Adapter、Platform Adapter 或 App 组合根。

#### Scenario: Messaging 分层依赖
- **WHEN** 架构测试检查 `internal/messaging`
- **THEN** `domain` 不得依赖 Application 或 Adapter，`application` 不得依赖 Gin、GORM Model、Redis、MinIO、RabbitMQ SDK 或其他 Adapter
- **AND** RabbitMQ、Redis、GORM 和 WebSocket 连接只能由 Adapter 或 App 装配

#### Scenario: Messaging 运行 Contract
- **WHEN** Messaging 需要跨模块通知、身份、组织、文件或运行观测能力
- **THEN** Application SHALL 声明最小供应商无关 Contract
- **AND** App SHALL 显式注入实现，Contract SHALL NOT 暴露持久化模型、基础设施客户端、正文或凭据

### Requirement: 调用方拥有消息跨模块 Contract
跨模块同步调用 SHALL 使用 Messaging 或调用方定义的最小 Contract，不得共享持久化模型。

#### Scenario: 消息查询组织与授权
- **WHEN** Messaging 需要判断动态受众或管理员组织范围
- **THEN** Messaging SHALL 通过显式 Contract 获取组织成员、角色关系和数据范围
- **AND** Contract SHALL 只返回业务值类型和资源 Scope

#### Scenario: 消息图片读写
- **WHEN** Messaging 创建或读取消息图片
- **THEN** Messaging SHALL 调用 Files 的消息图片 Contract
- **AND** Contract SHALL 不暴露 MinIO URL、object key、GORM Model 或存储客户端

#### Scenario: Application 使用消息事件能力
- **WHEN** Messaging Application 写入消息状态并请求发布事件
- **THEN** Application SHALL 依赖抽象的 Outbox/Publisher Contract
- **AND** Domain/Application SHALL NOT 导入 RabbitMQ Client、Gin、GORM Model、Redis Client 或 MinIO Client

#### Scenario: 未来邮件短信接入
- **WHEN** 后续能力消费内部消息事件
- **THEN** 邮件和短信 SHALL 作为 App 注入的进程内 Consumer Adapter，通过 Messaging Projection Contract 查询内容和用户标识，再通过 Identity Contract 解析渠道地址
- **AND** 邮件、短信 SHALL NOT 直接写入 Messaging Model、调用网络 Projection API 或修改 Messaging 核心事务

### Requirement: 声明依赖必须由组合根显式装配

`internal/app` SHALL 显式装配每个依赖结构体的 `required` 字段；
依赖结构体 SHALL 为每个字段标注 `required` 或 `optional`，
SHALL NOT 存在未标注的字段。

具体地：

- 依赖结构体 SHALL 与 `Dependencies` 同构，且每个字段 SHALL 带有
  `// wiring: required` 或 `// wiring: optional` 注解。
- 注解 SHALL 说明该字段缺失时的后果与兜底来源。
- `required` 字段 SHALL 在 `internal/app` 的对应字段字面量中显式赋值。
- `optional` 字段仅当构造器存在显式兜底分支且兜底值为安全默认时方可标注。
- 系统 SHALL 在自动化架构测试中校验上述约束，
  SHALL NOT 依赖人工检查或代码评审发现遗漏。

#### Scenario: required 字段已在组合根装配

- **WHEN** 依赖结构体的某字段标注为 `required`
- **AND** 该字段在 `internal/app` 的字段字面量中被显式赋值
- **THEN** 架构测试 SHALL 通过

#### Scenario: required 字段漏装配

- **WHEN** 依赖结构体的某字段标注为 `required`
- **AND** 该字段未出现在 `internal/app` 的任何字段字面量中
- **THEN** 架构测试 SHALL 失败
- **AND** 失败信息 SHALL 指明模块与字段名

#### Scenario: 字段缺少接线注解

- **WHEN** 依赖结构体存在未标注 `required` 或 `optional` 的字段
- **THEN** 架构测试 SHALL 失败
- **AND** 系统 SHALL NOT 为该字段假定默认语义

#### Scenario: 注解书写不符合约定

- **WHEN** 字段注解不是精确的 `// wiring: required` 或 `// wiring: optional`
- **THEN** 架构测试 SHALL 失败
- **AND** 系统 SHALL NOT 把拼写偏差解释为其他语义

#### Scenario: optional 字段省略装配

- **WHEN** 依赖结构体的某字段标注为 `optional`
- **AND** 构造器对该字段存在显式兜底分支
- **AND** 组合根未显式赋值该字段
- **THEN** 架构测试 SHALL 通过
- **AND** 构造器 SHALL 使用兜底值继续工作

#### Scenario: 别名或位置参数形式绕过校验

- **WHEN** 存在依赖结构体的类型别名声明
- **OR** 组合根使用位置参数形式的依赖字面量
- **THEN** 架构测试 SHALL 失败
- **AND** 系统 SHALL NOT 静默跳过该结构体的校验

### Requirement: 组合根全目录防直写业务表 AST 门禁
系统 SHALL 通过覆盖 `internal/app/` 全部生产 Go 文件的自动化 AST 架构测试禁止组合根直接读写业务表，并确保迁移回填复用业务策略的单一事实源。

#### Scenario: 禁止 internal/app 全部生产文件直接调用业务表读写
- **WHEN** 架构边界测试扫描 `internal/app/` 下全部生产 Go 文件（含 `migrate.go`、`seed.go`、`seeddata/` 及其他装配文件）
- **THEN** 除显式放行的 `build.go` 连接生命周期、`migrate.go` 的 MySQL 版本查询与 `AutoMigrate` 以及 `seed.go` 的 `Transaction` 边界外，任何文件 SHALL NOT 对数据库句柄直接调用 `Model`、`Table`、`Create`、`Save`、`Updates`、`Update`、`UpdateColumn`、`UpdateColumns`、`Delete`、`First`、`Find`、`Take`、`Last`、`Where`、`Pluck`、`Count`、`Exec` 或 `Migrator`
- **AND** 发现违规调用时架构测试 SHALL 失败并指明具体文件与方法名

#### Scenario: 托管文件迁移降级复用 Upload Security 单一 MIME 事实源
- **WHEN** `files` 模块的 `PostMigrate` 对超出 V1 托管文件策略的历史已验证记录执行降级
- **THEN** 允许的规范 MIME 白名单 SHALL 从 `internal/uploadsecurity` 导出的单一函数读取
- **AND** `internal/app` 与 `internal/files` SHALL NOT 另行硬编码重复的 V1 MIME 白名单常量

### Requirement: Messaging 运行时编排与观测策略归属 Messaging 模块
Messaging 的周期维护轮次编排、后台重试循环、就绪状态机、运行时日志脱敏白名单与组织/角色受众交集计算 SHALL 归属 `internal/messaging`，而 `internal/app` 只负责装配、薄传输适配与任务挂载。

#### Scenario: 清理轮次编排归位且遵守 Files 图片清理所有权
- **WHEN** 服务运行唯一 `messaging-cleanup` 后台任务
- **THEN** 轮次超时预算（15 分钟父超时与各子任务超时）、5 任务串行顺序、30 天死信保留期、状态聚合与 7 个固定日志事件输出 SHALL 由 `internal/messaging/application` 拥有
- **AND** `cleanup_message_images` SHALL 由 `internal/app` 通过中立任务回调接缝注入，回调结果仅包含中立计数与失败项值类型
- **AND** `internal/messaging` SHALL NOT 导入 `internal/files` 或拥有消息图片清理队列与对象生命周期

#### Scenario: Messaging 后台运行循环与就绪状态机归位
- **WHEN** 服务运行 Outbox、Consumer、DLQ Recorder 与 Refresh Subscriber 后台任务或响应 `GET /api/ready`
- **THEN** 4 个后台运行循环的重试退避、固定 `failure_code` 告警日志、默认重试延迟与 DLQ 保留期、`BrokerState` 状态机及 Outbox 待处理统计 SHALL 由 `internal/messaging` 拥有
- **AND** `internal/app/readiness.go` SHALL 只保留 `/api/ready` Route Descriptor 与响应映射薄壳，且 SHALL NOT 为单一 RabbitMQ 探针预建通用多组件探针注册框架
- **AND** `internal/messaging/application` SHALL 继续保持零 RabbitMQ/Redis/Gin/GORM 导入

#### Scenario: 运行时日志脱敏白名单与受众交集归位
- **WHEN** Messaging 输出受控运行时日志或计算组织内指定角色的受众成员集合
- **THEN** 允许输出的 28 个运行时日志字段白名单过滤 SHALL 由 `internal/messaging/application` 拥有，`internal/app` 的日志适配器仅做下游字段编码
- **AND** 组织成员与角色成员的交集计算 SHALL 由 `internal/messaging/application` 执行，而不是放在 `internal/app` 的跨模块桥接器内

### Requirement: Authorization 总览聚合读模型由 Authorization Application 拥有
授权总览与风险清单的跨模块事实聚合与操作者数据范围裁剪 SHALL 由 `internal/authorization/application` 完整拥有，`internal/app` 仅提供最小跨模块只读适配。

#### Scenario: 使用自身仓储与两个最小跨模块只读 Contract 聚合总览事实
- **WHEN** `authorization/application` 执行授权总览或分页风险清单查询
- **THEN** `authorization/application` SHALL 直接通过自身 `Repository` 读取角色列表、用户角色绑定摘要与角色权限事实，通过已注入的 `OverviewUserDirectory` 读取用户目录，并仅通过 2 个最小跨模块只读 Contract（分别面向 Navigation 与 Organization）读取角色菜单与组织成员/目录事实
- **AND** 系统 SHALL 移除原宽接口 `AuthorizationOverviewReader` 及 `internal/app` 中的跨模块内存 Join 与可见性过滤逻辑

#### Scenario: 组织总览读取不暴露 GORM Model
- **WHEN** `internal/app` 为 `authorization/application` 适配 Organization 只读 Contract
- **THEN** 适配 SHALL 通过 `organization.ScopeReader` 的无持久化模型值类型方法完成
- **AND** 适配层 SHALL NOT 引用 `organization.Unit` GORM Model 或直接注入 `organization.Repository`

### Requirement: 后端生产函数与接口命名简洁性及 AST 防回流门禁
后端生产 Go 代码（`internal/**` 与 `main.go`，排除 `*_test.go`）中的函数、方法及接口方法名称 SHALL 保持简洁、可读并避免包内上下文重复；仓库 SHALL 通过 AST 架构测试对生产函数与接口方法命名长度设置上限，并对极少数确需豁免的合理导出构造器或标准定义采用显式登记制。

#### Scenario: 生产函数与接口方法命名长度上限门禁
- **WHEN** 架构测试扫描 `internal/**` 与 `main.go` 中的全部生产 Go 文件（排除 `*_test.go`）
- **THEN** 所有顶层函数声明、类型方法声明及接口方法声明的名称长度 SHALL 不超过 24 个 ASCII 字符
- **AND** 未在显式豁免表登记的 ≥ 25 字符符号 SHALL 导致架构测试失败，并报告相对文件路径、行号、符号名与实际长度

#### Scenario: 显式豁免表受控且防陈旧与防路由词冲突
- **WHEN** 某个与领域类型严格配对的导出构造器或标准定义确需超过 24 字符（初始仅限 `NewRefreshStreamPublisher`、`NewWebSocketTicketService`、`NewRecordingFailureRouter`、`MethodNotAllowedDefinition`）
- **THEN** 该符号 SHALL 显式登记在架构测试豁免表中并附带书面理由，且长度上限 SHALL NOT 超过 28 个字符
- **AND** 豁免表中若存在已从生产代码删除或改名的陈旧条目，架构测试 SHALL 失败以防止豁免表腐化
- **AND** 任何新增或重命名后的生产函数与方法 SHALL NOT 触发既有 Gin 路由注册方法名禁令（`GET`/`POST`/`PUT`/`PATCH`/`DELETE`/`HEAD`/`OPTIONS`/`Any`/`Match`/`Handle`/`Static`/`StaticFile`/`StaticFS`）

#### Scenario: 消除包内上下文重复与统一项目短词约定
- **WHEN** 开发者在业务模块内定义生产函数、方法或跨模块 Contract
- **THEN** 函数或方法名 SHALL 复用包名或接收者提供的上下文，SHALL NOT 重复拼接所属模块或子主题前缀（如 `identity/adapters/http` 错误工厂统一使用 `err*` 而非 `identity*`，`organization` 内不重复 `Organization`，`authorization/application` 总览辅助不重复 `Authorization`）
- **AND** 跨模块高频概念 SHALL 遵循统一短词约定：`Org`（Organization）、`DLQ`（ConsumerDeadLetter）、`Perm`（Permission）、`Auth`（Authentication）、`Msg`（Message）、`WS`（WebSocket）
- **AND** 同一包内出现 3 个及以上带长功能前缀的 Functional Option（`With<Feature>*`）时，SHALL 优先合并为单一 `<Feature>Options` 配置结构体（如 `identity/application` 的 `EmailVerifyOptions`）

#### Scenario: 持久化适配器按 Application Contract 对齐以消除方法前缀叠加
- **WHEN** 模块已在 Application 层分离独立仓储 Contract 且由独立 `Dependencies` 字段注入（如 `files/application` 的 `Repository` 与 `MessageImageRepository`）
- **THEN** 持久化适配器 SHALL 按 Contract 拆分独立适配器结构体（如 `files/adapters/gorm` 的 `NewRepository` 与 `NewMessageImageStore`），避免单一宽结构体兼任多套仓储职责而为方法叠加冗长前缀
- **AND** 若多个小接口本就由复合 `application.Repository` 嵌入并供维护任务共用（如 `messaging/application.Repository` 与 `CleanupMaintenanceStore`），适配器 SHALL 保持单一组合结构并通过统一短词收敛方法名，SHALL NOT 仅为缩短命名引入额外桥接包装层

#### Scenario: 内部命名瘦身与适配器重构保持零外部契约漂移
- **WHEN** 完成后端生产函数重命名、选项结构体化与适配器拆分
- **THEN** 所有 HTTP/WebSocket 路由（Method、Path、Access Level、Permission Code、审计分类、相对顺序）、HTTP DTO 结构体名称及 OpenAPI Schema 名称 SHALL 保持完全不变
- **AND** JSON 请求/响应载荷、业务错误码、结构化日志事件名与字段白名单、数据库表与列结构、Redis Key、MinIO Bucket 与 RabbitMQ 队列/路由键名称 SHALL 保持完全不变
