# TODO

前端页面接入单独追踪；其他模块原有勾选不代表相应工作台页面已完成。

## 已完成：WebSocket 验收问题修复

change 名称：`fix-websocket-ticket-auth`。代码、自动化回归、隔离 curl 冒烟与真实 Chromium 复验已完成；详细证据见 [`docs/reviews/evidence/workbench-connectivity-2026-11-17.md`](docs/reviews/evidence/workbench-connectivity-2026-11-17.md) 的「WebSocket ticket 认证修复复验」。

- [x] 浏览器 WebSocket ticket 升级：`GET /api/user/messages/ws` 改为 `Public` + Handler ticket 认证，Chromium 无 `Authorization` 升级返回 `101`；ticket 签发路由仍为 `Authenticated`。W-02、W-05、W-06 已关闭。
- [x] 无效 WebSocket ticket：Redis `redis.Nil` 映射为未找到，无／无效／过期／重复 ticket 均返回 `401 MSG_WS_TICKET_INVALID`，不再返回 500；W-03 已关闭。
- [x] Origin 与用户状态：不可信 Origin 和停用用户拒绝升级，用户状态查询失败返回 `503`；未新增 access level、消息权限码或 RabbitMQ 拓扑。

## 前端后续待办

以下是已讨论的候选事项，按建议优先级排列，尚未立项或实施。实施前先确认范围并创建独立 OpenSpec change；仅在实现并验证后勾选，详细执行步骤以对应 change 的 `tasks.md` 为准。

### 已完成：完善个人资料

change 名称：`complete-profile-self-service`。代码、自动化回归、隔离真实 HTTP／MySQL／Redis／MinIO 与浏览器联合验收已完成；脱敏证据见 [`openspec/changes/complete-profile-self-service/evidence.md`](openspec/changes/complete-profile-self-service/evidence.md)。

- [x] 昵称编辑：接入 `PUT /api/user/info`，支持保存、取消与失败保留输入，成功后同步个人页及顶部账号显示；用户 ID、用户名、角色权限和启用状态保持只读。
- [x] 头像维护：接入 `POST /api/user/avatar` 与 `DELETE /api/user/avatar`，支持上传前预览、上传和恢复默认头像；遵守后端文件校验规则，更新后个人页与顶栏一致，避免缓存继续展示旧图。
- [x] 修改密码：接入 `PUT /api/user/password`，提供旧密码、新密码、确认密码和明确的失败反馈；成功后清除敏感输入并按既有 Cookie Logout／授权版本失效语义引导重新登录，不通过自动续期继续使用旧授权。

### 后续：菜单与接口管理

change 名称：`implement-menu-api-management-ui`。代码与自动化回归已完成；隔离真实 MySQL／Redis／MinIO／RabbitMQ 与真实浏览器联合验收已完成（证据命令与结果见本节末）。

- [x] 菜单管理页面：菜单树维护、类型表单、创建/修改/删除预览与 fingerprint 提交、按钮 API 绑定/清空、前端路由目录同步均接入真实接口；无权限用户看不到配置管理入口，直接访问显示权限提示。
- [x] 接口管理页面：服务端分页与分组/方法/状态/认证/审计/RouteState 筛选、只读路由字段、元数据编辑、删除、路由/权限同步与生成按钮菜单均接入真实接口；沿用 Route Catalog／OpenAPI 事实，未新增后端路由或前端路由定义来源。

验证命令与结果：

- `go test ./...`：全部包通过（含新增 `route_state` 筛选与 API 同步预览/提交一致性测试）。
- `web`：`npm run typecheck` 通过；`npm test -- --run` 11 个文件／161 个用例通过；`npm run build` 成功。
- 隔离运行：MySQL 8（13306）、Redis 7（16379）、MinIO（19000）、RabbitMQ（15672）容器 + 独立配置，浏览器实测 `/menus`、`/apis`：菜单/按钮创建、目录同步全跳过 0 新增、API 绑定与 `clear=true` 清空、接口元数据保存、陈旧 fingerprint 冲突阻止提交并保留草稿、路由同步存在漂移时禁止提交、生成按钮菜单、375／850／1440 宽度、亮色/暗色主题、Esc 关闭对话框并归还焦点。
- 已知平台语义：菜单与 API 元数据写入会提升受影响用户的访问版本，操作员自己的下一次请求会被会话守卫引导重新登录（页面已显示服务器确认结果）。

### 随后：审计日志查询

- [x] 审计日志查询页面：先核对查询接口、允许的筛选项与可见范围，再接入列表、分页、筛选和详情；遵守敏感信息脱敏要求，提供加载、空结果、失败与无权限状态。已完成：后端补充 `username` 包含筛选、`size` 上限 50、本地时区解析和非法时间 422；页面支持五类页签、权限裁剪、URL 恢复、详情 Sheet 与热表边界提示。验证：`go test ./...`、`npm run typecheck`、`npm test -- --run`（13 文件／174 用例）、`npm run build`；隔离 MySQL／Redis／MinIO／RabbitMQ + 浏览器验收（单权限页签、1 小时预设、窄时间范围、850／501 宽度、暗色主题）。

### 单独讨论：邮箱更换与验证

- [x] 明确邮箱更换与验证的前端流程：区分当前邮箱、待验证邮箱与验证状态，确认当前密码校验、邮件发送／重发、验证入口及会话影响后单独立项，不默认并入个人资料首个 change。已完成：邮箱卡片支持换绑、验证当前／待验证邮箱、重发、取消待验证；新增邮件链接自动确认、SMTP 策略端点和稳定 503／409 错误码；未验证邮箱直接替换、待验证邮箱保留、邮箱变化不提升授权版本。验证：`go test ./...`、`npm run typecheck`、`npm test -- --run`（14 文件／184 用例）、`npm run build`；Mailpit + 隔离 MySQL／Redis／MinIO／RabbitMQ 浏览器验收（已验证换绑→待验证→登录链接确认、匿名链接回跳、未验证直接替换、取消待验证、SMTP 关闭策略、429、850／375 宽度、亮暗主题）。

### 实施与验收边界

- 沿用现有登录页、主题、账号菜单和会话机制，不另建认证 Client、不在 Web Storage 保存 Token、不新增退出二次确认。
- 写请求不自动重放；编辑页面沿用未保存修改保护，不因普通业务错误误判退出。
- 验收关注真实保存与刷新后保持、个人页与顶部显示同步、会话失效处理，以及亮暗主题、窄屏和键盘操作。
- 当前工作台行为以[工作台主规格](openspec/specs/admin-workbench/spec.md)为准；若待办与现行契约冲突，先讨论并在对应 change 中明确，不直接改动行为。

## 用户管理

- [x] JWT 验证
- [x] 随机数字登录验证码
- [x] 登录注册用户
- [x] 管理员用户
- [x] 删除用户
- [x] 查询所有用户
- [x] 查询所有用户信息
- [x] 创建用户
- [x] 修改全部用户信息
- [x] Ban 用户
- [x] UnBan 用户
- [x] 强制用户下线
- [x] 普通用户查询自己信息
- [x] 普通用户修改自己信息
- [x] 修改头像
- [x] 登出
- [x] 修改密码
- [ ] 绑定/验证联系方式（手机、邮箱）
- [x] 个人中心-初始上下文（菜单+权限+用户信息聚合）
- [x] sha-256验证头像上传完整度

## 菜单管理

- [x] 获取菜单列表（树形）
- [x] 创建菜单
- [x] 修改菜单
- [x] 删除菜单
- [x] 同步前端路由到菜单表
- [x] 菜单绑定权限码
- [x] 按钮权限控制字段
- [x] 菜单绑定 API
- [x] 查询菜单绑定 API
- [x] 从 API 生成按钮菜单
- [x] 菜单与 API 权限码联动

## 权限管理

- [x] 获取权限列表
- [x] 创建权限
- [x] 修改权限
- [x] 删除权限
- [x] 同步权限
- [x] 权限分组管理
- [x] 获取权限码列表（前端按钮级控制）

## 角色管理

- [x] 获取角色列表
- [x] 创建角色
- [x] 修改角色
- [x] 删除角色
- [x] 角色绑定权限
- [x] 角色绑定菜单
- [x] 角色数据权限范围

## 文件管理

- [x] 上传文件（普通文件仅 PDF/TXT/CSV；图片走头像与消息图片用途）
- [x] 下载文件（应用侧 HMAC 签名链接；无预签名 URL、无断点续传）
- [x] 获取文件列表
- [x] 获取文件详情
- [x] 修改文件信息
- [x] 删除文件
- [x] 按 bucket/目录浏览文件
- [x] 文件轮转（已配置）
- [x] 文件上传安全策略（大小限制、MIME 白名单、危险扩展名拒绝）

## 字典管理

- [x] 字典类型列表/创建/修改/删除
- [x] 字典条目列表/创建/修改/删除
- [x] 按类型编码获取字典条目（前端下拉框）
- [ ] 多语言字典

## 内部消息（仅通知公告 + 100 条收件箱保留窗口，见 ADR 0015）

- [x] 管理员通知公告管理（草稿、定时/立即发布、编辑、撤销，跨组织独立副本）
- [x] 只读用户消息收件箱（单用户 100 条滑动保留窗口、动态受众、有效过期/撤销占位）
- [x] 消息分类管理（组织级）
- [x] 标记已读与未读统计（`{ announcement, total }`，上限 100）
- [x] 仅管理员上传消息图片与窗口内有效发布态图片读取
- [x] 已按 ADR 0015 移除私信与管理员群发路由/权限码（`simplify-messaging-to-announcements`）

## 操作日志

- [x] Zap 运行日志模块
- [x] API 调用日志（api-audit-logs）
- [x] 登录日志（login-audit-logs）
- [x] 操作日志（operation-audit-logs）
- [x] 权限变更日志（permission-audit-logs）
- [x] 数据访问日志（data-access-audit-logs）
- [x] 日志冷热归档策略
- [ ] 日志按月分表策略

## 登录安全策略

- [x] 登录策略配置（密码重试次数限制、锁定时间）
- [x] 验证码策略

## 组织管理

- [x] 组织单位列表/创建/修改/删除
- [x] 组织树
- [x] 成员绑定组织
- [x] 组织数据范围过滤

## API 管理

- [x] 自动扫描注册所有 API 路由
- [x] 手动创建 API
- [x] 修改 API
- [x] 删除 API
- [x] 同步 API 权限
- [x] API 动态权限中间件
- [x] 从 API 生成按钮菜单
- [x] API 权限码同步关联菜单
- [x] 删除 API 时清理菜单关联
