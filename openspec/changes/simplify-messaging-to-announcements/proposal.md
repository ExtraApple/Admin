## Why

按照 [ADR 0015](../../../docs/adr/0015-announcement-only-messaging-and-inbox-retention-window.md) 与 [CONTEXT.md](../../../CONTEXT.md) 确立的新领域边界，后台管理系统以管理员向组织、角色或全员发布的单向通知公告为核心，用户间一对一私信并非刚需，而现有「管理员群发」与「通知公告」在受众模型、跨组织独立副本、分类、撤销和只读收件箱语义上高度重叠。为避免前后端长期背负三套消息形态与多余接口，同时为只读收件箱建立可控的历史展示上限，需要通过独立 OpenSpec change 同步收敛行为规范与后端实现。

## What Changes

- **BREAKING** 移除私信（`private`）能力及相关接口与权限语义：
  - 移除路由 `POST /api/user/messages/private`、`DELETE /api/user/messages/:id/inbox`、`POST /api/user/messages/:id/revoke`、`POST /api/user/messages/images`。
  - 移除普通用户发消息、发图、撤销与收件箱删除流程，移除 `MessageKindPrivate`、`PrivateRecipient`、`EventNameMessageCreated` 及相关私有错误映射（`MSG_RECIPIENT_UNAVAILABLE`、`ErrRecipientUnavailable`、`ErrPrivateRecipientInvalid`）。
  - 从 `messaginggorm.Models()` 移除 `MessageRecipient` 自动迁移（不执行破坏性 `DROP TABLE` 或物理删除历史行，运行时查询严格限定 `kind = 'announcement'`）。
- **BREAKING** 移除管理员群发（`broadcast`）形态，收敛为单一**通知公告（`announcement`）**：
  - 移除路由 `GET /api/admin/messages`、`POST /api/admin/messages/broadcast`、`POST /api/admin/messages/:id/revoke` 与权限码 `admin.messages.broadcast.manage`。
  - 保留 `admin.messages.announcement.manage`、`admin.messages.category.manage`、`admin.messages.revoke.all`、`admin.messages.outbox.replay`、`admin.messages.dead-letter.manage` 与既有 `/api/admin/announcements*`、`/api/admin/message-categories*`、`POST /api/admin/messages/images`、Outbox/DLQ 管理路由。
  - 公告撤销权限收敛为仅允许公告发布者本人（在其可管理组织范围内）或超级管理员（`all` 范围）执行，移除原「组织管理员撤销普通用户消息」分支。
- **BREAKING** 重构用户收件箱与未读统计，引入 100 条**收件箱保留窗口（Inbox Retention Window）**：
  - `GET /api/user/messages`、`GET /api/user/messages/:id`、`PUT /api/user/messages/:id/read`、`GET /api/user/messages/:id/images/:image_id` 与 `GET /api/user/messages/unread-count` 统一按发布时间倒序（`publish_at DESC, id DESC`）截取单用户当前可见的最新 **100 条**公告（含 `published` 及保留无正文受控占位的 `expired` / `revoked`）。
  - 筛选（分类、已读状态、关键词）与分页均在 100 条窗口内执行；滑出 100 条窗口的旧公告不再出现在用户收件箱与未读统计中，用户详情/标记已读/图片读取均按不可见拒绝，但数据库共享公告主体、管理端列表与审计日志保持完整。
  - `GET /api/user/messages/unread-count` 响应收敛为仅统计公告窗口内未读数（移除 `private`、`broadcast` 字段），且仅统计窗口内有效 `published` 状态的未读公告（`expired` / `revoked` 占位不计入未读红点）。
- 同步更新通知投影（`ProjectNotificationRecipients`）、RabbitMQ 消费刷新与消息图片可见性规范：移除私信与群发分支，图片上传入口收敛为管理员消息图片入口，图片读取增加 100 条收件箱窗口与有效发布状态约束。

### Non-Goals

- 不实现前端工作台内部消息 UI 页面（前端页面在后端契约收敛完成后另行立项接入）。
- 不引入点对点指定个人受众、普通用户发件箱或用户主动隐藏/归档消息功能。
- 不物理删除超过 100 条的共享公告主体，也不在 `app.Migrate` 中自动 `DROP TABLE message_recipients` 或批量删除历史非公告行。
- 不修改 WebSocket ticket 鉴权、Origin 校验、Redis Stream 24h 游标恢复、RabbitMQ Outbox/Consumer DLQ 拓扑、C5 定时发布/过期维护循环与邮箱验证契约。

## Capabilities

### New Capabilities

（无新增能力目录；全部行为变更归属既有能力规格。）

### Modified Capabilities

- `internal-messaging`: 移除私信与管理员群发需求及路由/权限码，将内部消息收敛为单向通知公告；将用户收件箱重构为只读 + 100 条滑动保留窗口（含有效已发布、已过期与已撤销受控占位，滑出窗口同步退出未读统计），并收敛撤销与通知投影规则。
- `file-management`: 更新「消息图片专用用途与可见性」场景，将消息图片上传收敛至具备消息管理权限的管理员专用入口，并将图片读取拒绝条件从「私信关系被删除」更新为「公告已撤销、已过期、滑出用户 100 条收件箱保留窗口或用户不再符合动态受众」。

## Impact

- **受影响路由**：
  - 移除：`POST /api/user/messages/private`、`DELETE /api/user/messages/:id/inbox`、`POST /api/user/messages/:id/revoke`、`POST /api/user/messages/images`、`GET /api/admin/messages`、`POST /api/admin/messages/broadcast`、`POST /api/admin/messages/:id/revoke`。
  - 变更语义：`GET /api/user/messages`、`GET /api/user/messages/unread-count`、`GET /api/user/messages/:id`、`PUT /api/user/messages/:id/read`、`GET /api/user/messages/:id/images/:image_id`、`POST /api/admin/announcements/:id/revoke`。
- **受影响权限码**：移除 `admin.messages.broadcast.manage`；保留 `admin.messages.announcement.manage`、`admin.messages.category.manage`、`admin.messages.revoke.all`、`admin.messages.outbox.replay`、`admin.messages.dead-letter.manage`。
- **受影响模型与存储**：移除 `MessageRecipient` 注册与读写路径；沿用 `messages`、`message_audiences`、`message_user_states`、`message_categories`、`message_outboxes`、`message_event_consumptions`、`message_event_consumer_cursors`、`message_event_deliveries`、`message_consumer_dead_letters`；不新增或修改 Redis key / MinIO bucket 命名规则。
- **受影响代码模块**：`internal/messaging/domain/`、`internal/messaging/application/`、`internal/messaging/adapters/gorm/`、`internal/messaging/adapters/http/`、`internal/app/` 中关联测试与文档（`TODO.md`、`docs/runbooks/messaging.md`）。
