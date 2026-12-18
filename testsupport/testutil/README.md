# 数据库测试门禁

## SQLite 快速门禁

日常开发和普通 CI 执行：

```powershell
go test ./... -count=1
```

- 默认测试不得依赖外部 MySQL。
- 数据库测试使用 `testutil.OpenIsolatedSQLite(t)`。
- Helper 每次创建独立的临时文件数据库，并在测试清理阶段先关闭底层
  `sql.DB`，以支持 Windows 删除临时目录。
- SQLite 适用于 Model 映射、基础约束、Repository CRUD、普通事务回滚、
  顺序 Service 行为和失败注入。

## MySQL 强制门禁

合并和发布前必须执行：

```powershell
$env:ADMIN_TEST_MYSQL_DSN = "<user>:<password>@tcp(<host>:3306)/<database>?charset=utf8mb4&parseTime=True&loc=Local"
.\testsupport\testutil\run-mysql-gate.ps1
```

MySQL 测试文件使用：

```go
//go:build mysql_integration
```

并非所有 `mysql_integration` 测试都以 `TestMySQL` 开头（例如 `internal/app/seed_public_api_mysql_test.go` 中的 `TestSyncCatalogAPIPersistsPublicNeedAuthZeroOnMySQL`），请直接运行 `.\testsupport\testutil\run-mysql-gate.ps1` 或 `go test -tags=mysql_integration ./... -count=1`，不要仅用 `-run TestMySQL` 过滤以免漏跑。门禁未提供 DSN、数据库不可达或任一测试失败时均失败，不允许设置为可选或允许失败。

以下语义只能由真实 MySQL 验收，SQLite 结果不能替代：

- MySQL upsert 方言；
- `SELECT ... FOR UPDATE`、并发初始化和并发失效；
- 事务隔离、死锁识别和有界重试；
- 授权版本主写与用户生命周期业务更新的原子提交；
- `user_access_versions` 的 AutoMigrate、索引、外键和软删除交互。

## Redis 强制门禁

认证与 SID 会话、Refresh 原子轮换／固定 30 秒幂等结果／异常重用撤销、Logout 与轮换并发的真实 Redis 验收（不再使用 Access 黑名单退出）：

```powershell
$env:ADMIN_TEST_REDIS_ADDR = "127.0.0.1:6379"
.\testsupport\testutil\run-redis-gate.ps1
```

可选设置 `ADMIN_TEST_REDIS_PASSWORD` 和 `ADMIN_TEST_REDIS_DB`；门禁默认使用数据库 15。

必须指向专用隔离 Redis，不连接生产、不清空共享数据库、不输出 Cookie／JWT／Secret。真实 Redis 错误必须保持基础设施失败，不能伪装为缺失会话或 401。门禁不能替代 HTTPS Cookie 属性、Web Locks／存储能力、跨标签、未知响应恢复及 logout-pending 的真实浏览器验收；见[登录安全手册](../../docs/runbooks/login-security.md)。上述命令是执行入口，不表示当前已执行或所有验收已通过。

## MinIO 强制门禁

对象存储 Put/Open/Stat/List/Delete 与消息图片清理真实链路验收：

```powershell
$env:ADMIN_TEST_MINIO_ENDPOINT = "127.0.0.1:9000"
$env:ADMIN_TEST_MINIO_ACCESS_KEY = "minioadmin"
$env:ADMIN_TEST_MINIO_SECRET_KEY = "minioadmin"
$env:ADMIN_TEST_MINIO_SECURE = "false"
.\testsupport\testutil\run-minio-gate.ps1
```

MinIO 门禁创建唯一测试 bucket，并在测试结束时删除对象和 bucket；缺少连接配置或真实服务不可达时失败。

## RabbitMQ 集成门禁

Broker 建连、TLS 配置校验、Quorum 拓扑声明与 Publisher Confirm 真实链路验收使用显式构建标签：

```go
//go:build rabbitmq_integration
```

覆盖测试文件：

- `internal/platform/rabbitmq/rabbitmq_integration_test.go`
- `internal/messaging/adapters/rabbitmq/rabbitmq_integration_test.go`

运行示例：

```powershell
$env:ADMIN_TEST_RABBITMQ_HOST = "127.0.0.1"
$env:ADMIN_TEST_RABBITMQ_PORT = "5672"
$env:ADMIN_TEST_RABBITMQ_USERNAME = "<user>"
$env:ADMIN_TEST_RABBITMQ_PASSWORD = "<password>"
$env:ADMIN_TEST_RABBITMQ_VHOST = "<vhost>"
go test -tags=rabbitmq_integration ./internal/platform/rabbitmq ./internal/messaging/adapters/rabbitmq -count=1
```

可选设置 `ADMIN_TEST_RABBITMQ_TLS`、`ADMIN_TEST_RABBITMQ_CA_FILE` 与 `ADMIN_TEST_RABBITMQ_SERVER_NAME`。测试会自动创建独立名称的临时消费者队列并在结束时清理；缺少必需环境变量或真实 Broker 不可达时失败。
