# 操作日志

> 本文只保留审计日志的分类、脱敏和归档边界。查询接口契约以本地 `http://localhost:8080/docs` 与 `http://localhost:8080/docs/openapi.json` 为准；当前行为以 [`openspec/specs/logging/spec.md`](../../openspec/specs/logging/spec.md) 为准。

## 与运行日志的区别

| 类型 | 用途 | 存储 |
|---|---|---|
| Zap 运行日志 | 启动、请求、后台任务和故障排查 | 标准输出与轮转文件 |
| 审计日志 | 谁在何时调用了什么 API，以及结果和耗时 | `audit_logs` / `audit_log_archives` |

审计日志不能用运行日志替代。

## 记录内容

`/api/*` 请求记录 method、path、query、status、duration、client IP、user agent、创建时间以及可用的用户 ID。其中 Query 不原样落库，而是经 `SanitizeQuery` 按 10 字段白名单（`page`、`size`、`user_id`、`username`、`method`、`path`、`status`、`category`、`start_time`、`end_time`）过滤。

分类（按以下优先级判定）：

| category | 用途 |
|---|---|
| `message` | 优先判定：`/api/user/messages*`、`/api/admin/messages*`、`/api/admin/announcements*`、`/api/admin/message-categories*` 的全部请求（含 GET 查询） |
| `login` | `/api/login` 登录请求 |
| `data_access` | 其余路径的 GET 查询 |
| `permission` | `/api/admin/permissions*`、`/api/admin/permission-groups*`、`/api/admin/menus*`、`/api/admin/apis*`、角色权限／菜单关联（`/api/admin/roles/*/{permissions,menus}`）以及用户角色绑定（`/api/admin/users/*/role-bindings`）的写操作 |
| `operation` | 其他业务写操作 |
| `api` | 其他 API 请求 |

除上述优先归入 `message` 的消息路径外，GET 查询类角色、权限、菜单与 API 管理接口仍属于 `data_access`，不属于权限变更。

## 脱敏与上传／消息审计

- JSON 中的敏感与高隐私字段统一写为 `***`，包括密码类、验证码、Token／JWT／签名材料、`cookie`／`set-cookie`、`email`／`pending_email`、`markdown`／`body`／`body_html`／`html`／`content` 以及 `url`／`external_url`／`image_url`／`redirect_url` 等字段。
- 非 GET/HEAD 的消息路径请求不记录原始请求体，Body 固定记录 `[message omitted]`，并由 `MessageMetadata` 在 metadata 中写入受控的 `action` 与可选 `resource_id`。
- multipart 请求不读取或记录文件内容，Body 使用固定省略标记 `[multipart omitted]`。
- 上传审计只记录用途、清洗后的文件名、大小、声明/检测 MIME、结果、策略版本和稳定原因码。
- 不记录二进制内容、原始客户端路径、object key、签名 URL、存储凭据或底层解析错误。
- 异步审计写入失败不改变业务响应，但必须写入受控运行日志。

## 查询入口

Swagger UI 的 `audit` 标签提供：

- 全部审计日志（`/api/admin/audit-logs`，支持按 `category` 筛选，含 `message`）。
- 登录日志（`/api/admin/login-logs`，`login`）。
- 操作日志（`/api/admin/operation-logs`，合并返回 `operation` 与 `permission` 两类写操作）。
- 权限变更日志（`/api/admin/permission-logs`，`permission`）。
- 数据访问日志（`/api/admin/data-access-logs`，`data_access`）。

查询支持的分页和筛选参数以运行中的 OpenAPI 与处理器实现为准。

## 冷热归档

```yaml
audit_log_archive:
  enabled: true
  retention_days: 90
  batch_size: 1000
```

启用后，后台任务按批次把超过保留天数的日志及 metadata 从热表复制到冷表；只有复制成功后才删除热表记录。关闭时不启动归档任务。
