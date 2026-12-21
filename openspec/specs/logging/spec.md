# logging Specification

## Purpose

日志模块定义应用运行日志、API 与业务操作审计日志（含 5 类审计查询接口与冷热归档）以及敏感数据脱敏边界。运行日志用于帮助定位服务与后台任务行为，审计日志用于记录安全相关的业务操作。

## Requirements

### Requirement: Zap 运行日志
系统 SHALL 使用 Zap 作为运行日志核心，为服务启动、定时任务、HTTP 请求、分类错误和恢复失败提供运行日志；App/Platform SHALL 负责创建和装配 Logger，Domain 和 Application SHALL 通过显式依赖使用日志能力，不依赖全局运行时状态。

#### Scenario: 服务启动时初始化日志
- **WHEN** App 启动并读取配置成功
- **THEN** `internal/platform/logging` SHALL 创建 Zap Logger
- **AND** App SHALL 将 Logger 注入需要日志能力的模块和后台任务
- **AND** 日志级别、输出配置和现有启动日志行为 SHALL 保持兼容

#### Scenario: 初始化失败
- **WHEN** MySQL、Redis 或 MinIO 初始化失败
- **THEN** 系统写入 error 或 fatal 级别运行日志
- **AND** 失败日志 SHALL 包含错误对象

#### Scenario: Gin 请求日志
- **WHEN** HTTP 请求经过 Gin Engine
- **THEN** 系统写入请求运行日志
- **AND** 日志 SHALL 包含 method、匹配后的 path、status、latency、client_ip、user_agent
- **AND** 日志 SHALL NOT 记录请求体、Authorization header、密码、验证码或 token

#### Scenario: 记录分类服务端错误
- **WHEN** HTTP 请求返回 5xx 且 Gin Context 中存在分类错误的内部 cause
- **THEN** App HTTP 错误日志中间件 SHALL 以 error 级别记录公开 `error_code`、method、path 和 status
- **AND** 运行日志 SHALL NOT 写入 cause 原文或其敏感上下文

#### Scenario: 记录未分类服务端错误
- **WHEN** HTTP 请求返回 5xx 但没有可用内部 cause
- **THEN** App SHALL 记录公开错误码、method、path 和 status
- **AND** App SHALL NOT 伪造数据库、Redis、MinIO 或其他内部原因

#### Scenario: 处理预期客户端失败
- **WHEN** HTTP 请求返回预期 4xx
- **THEN** 系统 SHALL 保留普通请求运行日志
- **AND** 系统 SHALL 默认不再写一条重复 error 级别日志
- **AND** 401/403 请求 SHALL 继续由现有 API 审计链路记录，不得把内部 cause 写入审计数据

#### Scenario: 恢复未提交响应的 panic
- **WHEN** Handler 或中间件 panic 且响应尚未提交
- **THEN** App 恢复中间件 SHALL 记录稳定 `HTTP_INTERNAL_ERROR` 和请求上下文
- **AND** 系统 SHALL NOT 记录 panic 值
- **AND** 系统 SHALL 返回 HTTP 500、`HTTP_INTERNAL_ERROR` 和安全四字段错误信封

#### Scenario: 原生响应提交后失败
- **WHEN** 二进制或其他原生响应已经提交后发生 panic 或流错误
- **THEN** 系统 SHALL 记录服务端错误并终止响应
- **AND** 系统 SHALL NOT 向已提交内容追加 JSON 错误信封

#### Scenario: 文件轮转任务运行
- **WHEN** 文件轮转任务启动、跳过、移动文件或遇到错误
- **THEN** 系统通过注入的 Zap Logger 写入描述执行结果的运行日志

### Requirement: API 审计日志
系统 SHALL 自动记录 `/api/*` 请求到 `audit_logs` 表，并为文件和头像上传记录不包含文件内容的结构化安全元数据。

#### Scenario: 普通 API 请求被记录
- **WHEN** 用户调用 `/api/*` 接口
- **THEN** 系统 SHALL 记录 method、path、query、status、duration、client_ip、user_agent、created_at
- **AND** 如果请求上下文中存在 userID，系统 SHALL 记录 user_id

#### Scenario: 请求体脱敏
- **WHEN** 请求体为 JSON 且包含密码、token 或验证码字段
- **THEN** 系统 SHALL 将敏感字段值记录为 `***`

#### Scenario: multipart 请求
- **WHEN** 请求 Content-Type 为 `multipart/form-data`
- **THEN** 系统 SHALL NOT 读取或记录文件内容
- **AND** 请求 Body SHALL 使用固定省略标记

#### Scenario: 上传验证成功被记录
- **WHEN** 普通文件或头像上传通过验证
- **THEN** 系统 SHALL 在审计 metadata 中记录上传用途、清洗后的文件名、文件大小、声明 MIME、检测 MIME、`accepted` 结果和策略版本
- **AND** 系统 SHALL NOT 记录二进制内容、预签名或签名 URL、MinIO 凭据、object key 或原始客户端路径

#### Scenario: 上传被安全策略拒绝
- **WHEN** 普通文件或头像上传因大小、类型、编码、图片或 Office 安全策略被拒绝
- **THEN** 系统 SHALL 在审计 metadata 中记录 `rejected` 结果和稳定原因码
- **AND** 系统 SHALL NOT 记录图片解析器、ZIP/XML 解析器、数据库或 MinIO 的原始内部错误

#### Scenario: 在文件名不可用前拒绝
- **WHEN** 请求在取得并清洗有效文件名之前因 multipart 或请求体错误被拒绝
- **THEN** 系统 SHALL 记录上传用途和稳定原因码
- **AND** 文件名 metadata SHALL 为空或使用安全占位值，不得记录未清洗路径

### Requirement: 审计日志查询
系统 SHALL 为管理员提供审计日志查询接口，支持分页与筛选，并返回已持久化的上传安全 metadata。五个查询接口 SHALL 接受 `page`、`size`、`user_id`、`username`、`method`、`path`、`status`、`category`、`start_time`、`end_time` 查询参数；`username` 与 `path` SHALL 使用包含匹配，`user_id`、`method`、`status`、`category` SHALL 使用精确匹配。`size` 超过 50 时 SHALL 按 50 处理。`start_time` 与 `end_time` SHALL 使用 `YYYY-MM-DD HH:mm:ss` 格式并按服务器本地时区解析；任一参数非空但无法解析，或开始时间晚于结束时间时，接口 SHALL 返回 422 `AUDIT_VALIDATION_INVALID`，不得忽略筛选条件。

#### Scenario: 查询全部 API 日志
- **WHEN** 管理员请求 `GET /api/admin/audit-logs`
- **THEN** 系统 SHALL 分页返回审计日志
- **AND** 存在结构化 metadata 的日志 SHALL 返回该字段

#### Scenario: 查询登录日志
- **WHEN** 管理员请求 `GET /api/admin/login-logs`
- **THEN** 系统 SHALL 返回 category 为 `login` 的审计日志

#### Scenario: 查询操作日志
- **WHEN** 管理员请求 `GET /api/admin/operation-logs`
- **THEN** 系统 SHALL 返回 category 为 `operation` 或 `permission` 的审计日志

#### Scenario: 查询权限变更日志
- **WHEN** 管理员请求 `GET /api/admin/permission-logs`
- **THEN** 系统 SHALL 返回 category 为 `permission` 的审计日志
- **AND** GET 查询类角色、权限、菜单接口 SHALL NOT 归类为 `permission`
- **AND** 只有权限、权限分组、菜单、API、角色权限／菜单关联以及用户角色绑定（`PUT /api/admin/users/:id/role-bindings`）相关写操作 SHALL 归类为 `permission`

#### Scenario: 查询数据访问日志
- **WHEN** 管理员请求 `GET /api/admin/data-access-logs`
- **THEN** 系统 SHALL 返回 category 为 `data_access` 的审计日志

#### Scenario: 按用户名筛选
- **WHEN** 管理员在任一查询接口提供非空 `username`
- **THEN** 系统 SHALL 只返回 username 包含该值的审计日志
- **AND** 结果 SHALL 继续遵守分页与其余筛选条件

#### Scenario: 分页大小上限
- **WHEN** 管理员请求的 `size` 大于 50
- **THEN** 系统 SHALL 最多返回 50 条记录
- **AND** 响应中的 `size` SHALL 为 50

#### Scenario: 非法时间范围
- **WHEN** `start_time` 或 `end_time` 非空但格式不是 `YYYY-MM-DD HH:mm:ss`，或 `start_time` 晚于 `end_time`
- **THEN** 系统 SHALL 返回 422 `AUDIT_VALIDATION_INVALID`
- **AND** 系统 SHALL NOT 执行该次查询

#### Scenario: 本地时间筛选
- **WHEN** 管理员使用服务器本地时区的 `start_time` 与 `end_time` 发起查询
- **THEN** 系统 SHALL 按同一本地时区比较 `created_at`
- **AND** 筛选结果 SHALL NOT 因 UTC 与本地时区转换产生时间偏移

### Requirement: 审计日志冷热归档
系统 SHALL 支持将超过保留天数的审计日志及其上传安全 metadata 从热表归档到冷表。

#### Scenario: 归档任务未启用
- **WHEN** `audit_log_archive.enabled` 为 false
- **THEN** 系统 SHALL NOT 启动审计日志归档任务

#### Scenario: 归档过期日志
- **WHEN** `audit_log_archive.enabled` 为 true
- **AND** `audit_logs` 中存在早于 `retention_days` 的记录
- **THEN** 系统 SHALL 按 `batch_size` 批量复制记录及 metadata 到 `audit_log_archives`
- **AND** 只有复制成功后才删除 `audit_logs` 中对应记录

### Requirement: Messaging 运行日志与受控观测
系统 SHALL 为 Outbox、RabbitMQ 发布/消费、受控重试、死信和 Consumer DLQ 处置记录不含敏感载荷的稳定运行日志，并通过 App 注入的无返回值 `MessagingMetrics.RecordConsumerDLQPending` 暴露受控 pending 观测。

#### Scenario: Messaging 运行失败
- **WHEN** Outbox 发布、RabbitMQ 消费、重试、死信记录或 Consumer DLQ 重放失败
- **THEN** 运行日志 SHALL 包含事件或投影引用、消费者或发布阶段、稳定失败分类和受控重试信息
- **AND** 运行日志 SHALL NOT 包含 Markdown、HTML、图片、外链 URL、Token、凭据或 Broker/数据库原始错误

#### Scenario: Consumer DLQ 首条 pending 观测
- **WHEN** 同一 Consumer 和稳定失败码的 pending 投影从零变为非零且 MySQL 提交成功
- **THEN** Messaging SHALL best-effort 调用无返回值 `RecordConsumerDLQPending`
- **AND** Observation SHALL 只包含 Consumer、失败码、pending 计数和最旧年龄
- **AND** Adapter 异常 SHALL 只记录受控日志，不阻塞 DLQ Recorder ACK 或触发 AMQP 重试

### Requirement: 敏感请求和审计数据脱敏
系统 SHALL 不在普通请求日志、审计日志、错误响应或交付证据中保存 Authorization、Cookie、Set-Cookie、原始 Access／Refresh Token、可重建凭据的签发材料、WebSocket ticket、消息正文、图片内容、外链 URL、对象存储路径或基础设施原始错误。会话控制协议 SHALL 复用统一受控记录与脱敏边界，不扩大运行日志白名单，不重写历史审计记录。

#### Scenario: 敏感 HTTP 请求
- **WHEN** 请求包含 Authorization、Cookie、ticket、消息正文、图片或外链参数
- **THEN** 请求日志和审计记录 SHALL 省略或替换敏感值
- **AND** HTTP 错误响应 SHALL 只返回稳定错误码和安全提示

#### Scenario: Cookie 签发和续期恢复
- **WHEN** 登录、续期或退出产生 Set-Cookie，或系统处理短期幂等签发材料
- **THEN** 日志、审计、失败响应和持久化验收证据 SHALL NOT 包含这些凭据或可重建内容
- **AND** 错误 SHALL NOT 回显原始 Cookie、Header、Redis／数据库错误或连接信息

#### Scenario: 既有审计语义不扩大
- **WHEN** 会话控制成功、被拒绝或发生真实基础设施故障
- **THEN** 系统 SHALL 继续复用统一异步 Audit 链路与受控安全信息，不单独引入独立观测系统
- **AND** 会话 key SHALL NOT 使用原始 JWT，脱敏规则演进 SHALL NOT 触发历史审计数据迁移

### Requirement: 内部消息操作审计
系统 SHALL 将内部消息关键业务操作、权限拒绝及 RabbitMQ/Outbox/DLQ 处置写入现有 Audit Log 或受控运行日志，并仅保存稳定安全元数据。

#### Scenario: 消息操作和拒绝审计
- **WHEN** 用户或管理员发送、编辑、发布、撤销消息、修改分类，或因权限、组织范围、受众、分类或状态规则被拒绝
- **THEN** Audit SHALL 记录操作者、目标消息副本、组织、动作、结果、稳定原因码和时间
- **AND** Audit SHALL NOT 记录 Markdown、HTML、图片内容或完整外链 URL

#### Scenario: RabbitMQ、Outbox 和 DLQ 失败日志
- **WHEN** Outbox 发布、RabbitMQ 消费、重试、死信处理、DLQ Recorder 持久化或 Consumer DLQ 重放失败
- **THEN** 运行日志 SHALL 包含事件或投影引用、消费者或发布阶段、稳定失败分类和受控重试信息
- **AND** 日志 SHALL NOT 包含正文、HTML、图片、Token、凭据、外链 URL 或 Broker/数据库原始错误

#### Scenario: Consumer DLQ pending 观测
- **WHEN** 同一 Consumer 和稳定失败码的 pending 投影从零变为非零且 MySQL 提交成功
- **THEN** Messaging SHALL best-effort 调用无返回值 `RecordConsumerDLQPending`
- **AND** Observation 只包含 Consumer、失败码、pending 计数和最旧年龄
- **AND** Adapter 异常 SHALL 只记受控日志，不阻塞 ACK 或触发 AMQP 重试

#### Scenario: 邮箱验证审计
- **WHEN** 用户请求、重发或确认邮箱验证，或 SMTP 投递成功、失败、节流拒绝
- **THEN** Audit SHALL 记录用户 ID、操作、结果、稳定原因码和时间
- **AND** Audit 与运行日志 SHALL NOT 记录邮箱地址、token、token 摘要、SMTP 用户名、密码、服务器地址或原始 SMTP 错误

### Requirement: WebSocket ticket 脱敏
系统 SHALL 防止 WebSocket ticket 进入普通请求日志、审计日志和错误响应。

#### Scenario: 请求携带 WebSocket ticket
- **WHEN** 客户端调用 WebSocket ticket 签发或升级接口
- **THEN** 请求日志 SHALL 对 ticket 查询参数和协议字段脱敏
- **AND** 审计和错误响应 SHALL NOT 回显 ticket

### Requirement: C5 维护运行日志

系统 SHALL 沿用App适配的RuntimeLogger为维护轮次、子任务和单条失败输出受控结构化日志。每轮 SHALL 生成run_id并复用现有messaging worker_id，所有该轮日志可据此关联；系统 SHALL NOT 新增任务历史表或为成功对象逐条刷日志。

固定事件名 SHALL 为 messaging_cleanup_started、messaging_cleanup_finished、messaging_cleanup_task_started、messaging_cleanup_task_finished、messaging_cleanup_item_failed、messaging_cleanup_task_skipped、messaging_cleanup_dead_lettered。失败和dead转移 SHALL 输出Warn重点日志；该日志 SHALL NOT 被描述为已经完成外部告警投递。

#### Scenario: 轮次与子任务汇总
- **WHEN** 一轮维护或其中一个子任务开始和结束
- **THEN** 系统 SHALL 输出关联run_id、worker_id及任务名的开始/结果日志
- **AND** 汇总 SHALL 包含status、processed、succeeded、skipped、failed、duration_ms和timed_out
- **AND** 新字段 SHALL 通过实际App白名单编码输出，而不是仅在调用方构造后被过滤

#### Scenario: 区分任务结果与单条结果
- **WHEN** 子任务处理完成、发生错误、超时或执行前被跳过
- **THEN** status SHALL 分别表达succeeded、failed、timed_out或skipped
- **AND** 已尝试项 SHALL 满足processed=succeeded+skipped+failed，不重复计数
- **AND** 对象不存在且数据库成功终结 SHALL 计succeeded；CAS冲突计skipped
- **AND** 执行前配置跳过 SHALL 计数全0；查询失败允许status=failed且processed=0

#### Scenario: 单条失败和人工处理信号
- **WHEN** 对象/副本处理失败、登记失败、hash冲突或队列转dead
- **THEN** 系统 SHALL 记录任务阶段、可用的File Record/队列/消息副本ID、稳定failure_code和受控重试次数
- **AND** 未创建队列时 SHALL 使用File Record ID而不伪造队列ID
- **AND** 后台运行码 SHALL NOT 加入对外HTTP错误码目录

#### Scenario: 日志脱敏与安全编码
- **WHEN** C5记录正常、失败或取消日志
- **THEN** 日志 SHALL NOT 包含bucket、object_name、主机名、IP、正文、凭据或数据库/Broker/SDK原始错误
- **AND** 完整对象定位 SHALL 仅保存在受控数据库记录中
- **AND** run_at SHALL 编码为UTC时间字符串，duration_ms SHALL 为毫秒整数

#### Scenario: 未配置 Broker 的发布跳过
- **WHEN** 自动发布因RabbitMQ启动时未配置而跳过
- **THEN** 系统 SHALL 记录单条任务级跳过日志和rabbitmq_not_configured原因
- **AND** 系统 SHALL NOT 为日志查询积压数量或逐条记录scheduled公告
