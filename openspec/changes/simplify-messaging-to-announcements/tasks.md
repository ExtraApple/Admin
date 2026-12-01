## 1. Domain & Persistence Models

- [x] 1.1 收敛 `internal/messaging/domain`：在 `lifecycle.go`、`message.go`、`user_state.go` 与 `events.go` 中移除 `MessageKindPrivate`、`MessageKindBroadcast`、`PrivateRecipient`、`ValidatePrivateRecipient`、`ErrPrivateRecipientInvalid`、`MarkPrivateRecipientDeleted` 及 `EventNameMessageCreated`，仅保留 `MessageKindAnnouncement` 与公告生命周期状态机和事件。
- [x] 1.2 更新 `internal/messaging/adapters/gorm/models.go`：从 `Models()` 移除 `MessageRecipient` 注册（不自动删除旧表或历史非公告数据），确认 `messages` 索引满足按 `(kind, status, publish_at DESC, id DESC)` 查询 100 条收件箱窗口。

## 2. GORM Repository & 100-Item Inbox Retention Window

- [x] 2.1 重构 `internal/messaging/adapters/gorm/repository.go` 收件箱查询与状态管理：移除 `MessageRecipient` 读写、`DeletePrivateInbox` 与 `ListPrivateNotificationUserIDs`；统一查询限定 `kind = 'announcement'`。
- [x] 2.2 实现单用户 100 条滑动**收件箱保留窗口（Inbox Retention Window）**：先按 `kind = 'announcement'`、`status IN ('published', 'expired', 'revoked')`、`publish_at <= now` 及动态受众规则取 `ORDER BY publish_at DESC, id DESC LIMIT 100` 基础窗口，再将到期但尚未被后台任务转换的 `published` 归一化为有效 `expired`，仅对窗口内记录执行 `message_user_states` 懒初始化（`joined_at > publish_at` 初始化为已读），并在窗口内执行分类、已读状态、关键词筛选与分页。
- [x] 2.3 对齐 `FindInboxMessage`、`MarkInboxRead` 与 `CountUnreadInbox` 的窗口边界：滑出 100 条窗口的公告不可见且不可标记已读；`expired` 与 `revoked` 占位隐藏 `BodyHTML` 且不计入 `CountUnreadInbox`；未读统计仅保留 `Announcement` 与 `Total`（保证 `Total == Announcement <= 100`）。

## 3. Application Services, Revocation, Projection & Consumer

- [x] 3.1 清理 `internal/messaging/application` 中的私信与群发能力：移除 `SendPrivateMessage`、`DeletePrivateInbox`、`RevokeOwnPrivateMessage`、`CreateBroadcast`、`ListBroadcasts`、`EditBroadcast`、`PermissionBroadcastManage`、`ErrRecipientUnavailable` 及相关存储接口方法；将共享动态受众解析提取并重命名为公告语义（`ErrAudienceInvalid` / `resolveAnnouncementAudiences`）。
- [x] 3.2 收敛 `internal/messaging/application/managed_revocation.go`：仅允许撤回 `kind == announcement` 且 `status == published` 的公告；超级管理员（`all` 范围）可跨组织撤销，组织管理员仅可撤销管辖范围内且由本人发布的公告，彻底移除「撤销普通用户消息」分支。
- [x] 3.3 收敛 `internal/messaging/application/notification_projection.go` 与 `event_consumer.go`：通知投影仅允许 `announcement` 的 `MessagePublished` 事件并复用 100 条窗口与有效发布状态过滤；消费端解析动态受众时限定公告类型并对历史遗留非公告事件安全跳过。
- [x] 3.4 更新 `internal/messaging/application/service.go` 中的图片读取可见性检查：要求关联公告位于用户 100 条收件箱保留窗口内且有效状态为 `published`（`expired`、`revoked` 或已滑出窗口一律拒绝）。

## 4. HTTP DTO, Handlers, Error Codes & Route Catalog

- [x] 4.1 更新 `internal/messaging/adapters/http/dto.go` 与 `errors.go`：移除 `SendPrivateMessageRequest`、`CreateBroadcastRequest`、`CodeRecipientUnavailable`（`MSG_RECIPIENT_UNAVAILABLE`）；将 `UnreadCountResponse` 收敛为 `{ announcement, total }`；移除用户收件箱查询中的 `kind` 筛选参数解析。
- [x] 4.2 更新 `internal/messaging/adapters/http/routes.go` 与 `admin_routes.go`：移除 `POST /api/user/messages/private`、`DELETE /api/user/messages/:id/inbox`、`POST /api/user/messages/:id/revoke`、`POST /api/user/messages/images`、`GET /api/admin/messages`、`POST /api/admin/messages/broadcast` 与 `POST /api/admin/messages/:id/revoke` 路由与处理函数，确保 Route Catalog、API Metadata、权限同步与 OpenAPI 快照仅包含公告、分类、管理图片、收件箱、WebSocket 与 Outbox/DLQ 路由。
- [x] 4.3 核对 `internal/app/messaging.go` 与 `internal/app/app.go` 组合根装配，清理不再使用的私信/群发依赖注释或接口方法。

## 5. Tests, Documentation & Verification

- [x] 5.1 清理并重写受影响的单元测试与集成测试：删除 `private_message_test.go`、`broadcast_service_test.go`、`broadcast_management_test.go`，更新 `domain/*_test.go`、`adapters/gorm/*_test.go`、`application/*_test.go`、`adapters/http/*_test.go` 与 `internal/app/messaging*_test.go`。
- [x] 5.2 新增针对 100 条收件箱保留窗口的专项自动化测试：验证第 101 条发布后最旧公告滑出列表/详情/标记已读/图片读取/未读统计、关键词或分类筛选不召回第 101 条、其他组织收件箱不受影响、管理端仍可查询完整历史、有效 `expired` 与 `revoked` 保留空正文占位且不计未读，以及组织管理员不可撤销他人公告与已移除路由返回 404/405。
- [x] 5.3 同步更新 `docs/runbooks/messaging.md` 与 `TODO.md`（记录已移除路由/权限码、旧表非破坏性演进及可选人工清理指引，并标记内部消息领域收敛边界）。
- [x] 5.4 执行全量回归验证：`go test ./...`、`go build ./...`、架构边界测试 `go test ./testsupport/...` 与路由/OpenAPI 契约测试，确认全部通过。
