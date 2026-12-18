# Zap 运行日志

> 本文只保留当前运行日志架构和运维约束。已确认行为以 [`openspec/specs/logging/spec.md`](../../openspec/specs/logging/spec.md) 为准。

## 当前架构

运行日志由 `internal/platform/logging` 创建，App 将 Zap Logger 显式注入模块、数据库适配器（`internal/platform/database` 的 `NewGORMConfig`／`NewGORMLogger`）和后台任务。业务代码不依赖 `global.Logger`，也不从旧的 `initialize` 或 `middleware` 目录获取日志能力。

```text
internal/platform/logging
→ 创建 Zap Logger 和 lumberjack 输出
→ internal/app 统一装配
→ 模块与后台任务通过显式依赖记录日志
```

## 配置

```yaml
logger:
  level: "debug"
  format: "console"
  output: "logs/app.log"
  max_size: 100
  max_backups: 7
  max_age: 30
  compress: true
```

日志同时写入标准输出和轮转文件。配置决定级别、编码格式、输出路径、文件大小、保留数量、保留天数和压缩策略。

## 使用边界

- 运行日志用于启动、基础设施、HTTP 请求、后台任务和故障排查。
- HTTP 请求日志记录 method、path、status、latency、client IP 和 user agent。
- 不记录请求体、Authorization header、密码、验证码或 Token。
- 日志中不得暴露 MinIO 凭据、对象 key、数据库密码或 JWT Secret。
- 审计日志用于安全业务追踪，写入数据库；不能用运行日志替代审计日志。
- 模块需要日志能力时通过构造参数或最小 Contract 注入，不新增全局状态。

### 数据库查询日志（GORM Zap 脱敏适配）

- `internal/platform/database` 通过 `NewGORMConfig` / `NewGORMLogger` 将 GORM 全部查询日志统一路由到 Zap，不再使用 GORM 默认控制台输出。
- 默认级别为 `Warn`，慢查询阈值为 `200ms`（超过阈值记录 `database slow query`）。
- 适配器实现 `gorm.ParamsFilter` 剥离全部 SQL 绑定参数，确保邮箱、密码、Token 摘要与消息正文不进入日志。
- 抑制预期内非故障结果：`gorm.ErrRecordNotFound`、`context.Canceled` 与 MySQL `1062`（唯一键冲突）。
- 查询失败仅输出受控字段 `error_class`（及可用时的 `mysql_error_number`）、参数化 SQL、调用方与耗时，不打印底层驱动原始错误文本。

## Messaging 运行日志

Messaging 的 Application 层使用供应商无关的 `RuntimeLogger` Contract，由 `internal/messaging/application/runtime_logging.go`（`NewAllowlistLogger`／`RuntimeLogKeyAllowed`）统一执行受控字段白名单过滤；`internal/app/messaging.go` 仅作为无白名单逻辑的纯 Zap sink 转发层。Outbox、事件 Consumer、RabbitMQ Consumer、DLQ Recorder 和 Consumer DLQ Replay 记录稳定事件名、阶段、事件或投影引用、失败分类和受控重试次数。

既有 Messaging 消费与投递日志的字段包括 `consumer`、`event_id`、`failure_code`、`stage`、`retry_attempt`、`worker_id`、`outbox_id`、`dead_lettered`、`state`、`audience_observed_count`、`projection_id`、`replay_cycle`、`result`、`pending_count` 和 `oldest_pending_age`；周期维护另使用下文列出的受控字段。原始 Broker、数据库、Redis、MinIO、解析器和 SMTP 错误不得作为日志字段或消息写入。

Consumer DLQ 投影提交后，只有同一 `(consumer, failure_code)` 从零变为非零的 `pending` 才调用无返回值 `MessagingMetrics.RecordConsumerDLQPending`（默认 `NewLoggingMetrics` 发出 `messaging_consumer_dlq_pending` 事件并携带 `consumer`、`failure_code`、`pending_count`、`oldest_pending_age`）。该 Adapter 是 best-effort；异常只记录 `messaging_consumer_dlq_metrics_failed`，不阻塞投影提交、RabbitMQ ACK 或触发 AMQP 重试。

RabbitMQ 不可用时 `/api/ready` 只报告受控组件状态和 `last_error_code`；Consumer DLQ 数量、最旧年龄和处置动作不写入就绪响应。Outbox 死信和 Consumer DLQ 只能通过受保护的管理员入口或受限运维队列处置。

## 消息周期维护日志

`messaging-cleanup` 每轮复用 Messaging `worker_id` 并生成独立 `run_id`；`messaging_cleanup_started`、`messaging_cleanup_finished`、`messaging_cleanup_task_started`、`messaging_cleanup_task_finished`、`messaging_cleanup_item_failed`、`messaging_cleanup_task_skipped`、`messaging_cleanup_dead_lettered` 为固定事件名。通过二者关联子任务及逐项失败，不为成功对象逐条输出。失败及 dead 转移记录 Warn，但未接通外部告警投递。原有两项清理与图片清理、公告发布／过期在同一轮中报告；Broker 启动未配置时发布项记录 `rabbitmq_not_configured`，计数全为零。

Messaging 白名单（`RuntimeLogKeyAllowed`）只编码受控字段：`run_id`、`worker_id`、`task`、`stage`、`status`、`failure_code`、`processed`、`succeeded`、`skipped`、`failed`、`duration_ms`、`timed_out`、`file_id`、`cleanup_job_id`、`message_copy_id`、`retry_attempt`、`batch_size` 和 `run_at`，以及前述已有 Messaging 字段（含 `oldest_pending_age`）。`run_at` 为 UTC RFC3339Nano 字符串，`duration_ms` 为整数毫秒；处理过的项满足 `processed=succeeded+skipped+failed`。任务可能因查询错误在零处理量时失败，因父取消／配置而跳过，或在超时后保留已完成计数。NoSuchKey 且数据库终结成功计 succeeded，CAS 冲突计 skipped。运行码区分登记、持久化、存储权限、超时、取消和 `message_image_cleanup_scope_untrusted` 等受控失败；不记录 bucket、object_name、主机/IP、消息正文、原始 SDK／数据库／Broker 错误或凭据，完整对象定位只在受控数据库记录中。

## 排查入口

1. 检查标准输出和 `logger.output` 指定文件。
2. 检查目录写权限和轮转参数。
3. 区分运行故障与审计事件；审计查询见 [`audit-logging.md`](audit-logging.md)。
