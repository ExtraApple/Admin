## Context

当前 `internal/messaging` 按 [ADR 0007](../../../docs/adr/0007-internal-messaging-domain-decisions.md) 实现了三种消息形态：`private`（同组织一对一私信）、`broadcast`（管理员群发）和 `announcement`（通知公告）。随着 [ADR 0015](../../../docs/adr/0015-announcement-only-messaging-and-inbox-retention-window.md) 和 [CONTEXT.md](../../../CONTEXT.md) 确立新的后台管理领域边界，内部消息收敛为单一的管理员单向**通知公告（Announcement）**，用户收件箱变为只读入口并引入 100 条**收件箱保留窗口（Inbox Retention Window）**。

既有基础设施——模块化分层单体（`domain` / `application` / `adapters/{gorm,http,redis,rabbitmq}`）、跨组织独立副本、组织级消息分类、WebSocket 一次性 ticket 与 Redis Stream 24h 游标刷新、Transactional Outbox、RabbitMQ 竞争消费者与 Consumer DLQ、C5 定时发布/过期维护循环——全部保留并继续运行，仅移除私信与群发分支并调整收件箱读模型。

## Goals / Non-Goals

**Goals:**
- 将 `internal/messaging` 领域、应用、仓储、HTTP 路由、权限码与测试全面收敛为单一 `announcement` 形态，彻底删除私信与管理员群发分支（无兼容 shim）。
- 实现单用户 100 条滑动**收件箱保留窗口**（`publish_at DESC, id DESC LIMIT 100`），覆盖列表、筛选、分页、详情、标记已读、未读统计与图片读取一致性。
- 在不破坏已有数据库数据与审计引用的前提下完成平滑演进（不自动 `DROP TABLE` 或物理删除历史行）。
- 同步更新 `internal-messaging` 与 `file-management` 规格契约及相关运维文档。

**Non-Goals:**
- 不改动 RabbitMQ Exchange/Queue/Routing Key 拓扑（仍绑定 `messaging.message.*.v1`）、Redis key 格式、MinIO bucket 命名及 WebSocket ticket/Origin 鉴权协议。
- 不实现前端工作台消息页面（留待后续前端独立 change 接入）。
- 不引入点对点指定个人受众、用户主动隐藏/归档或物理删除超过 100 条的共享公告主体。
- 不在 `app.Migrate` 中自动删除旧 `message_recipients` 表或清理历史 `private`/`broadcast` 数据库记录。

## Decisions

### 1. 领域与事件模型收敛（Announcement-Only）
- **决策**：
  - `domain.MessageKind` 仅保留 `MessageKindAnnouncement`（`"announcement"`），移除 `MessageKindPrivate`、`MessageKindBroadcast`、`PrivateRecipient`、`ValidatePrivateRecipient`、`ErrPrivateRecipientInvalid` 及 `MarkPrivateRecipientDeleted`。
  - `domain.EventName` 移除仅由私信产生的 `EventNameMessageCreated`；保留 `EventNameMessagePublished`、`EventNameMessageEdited`、`EventNameMessageRevoked`、`EventNameMessageExpired`（及既有测试用 `EventNameInvalid`）。
  - `domain.InitialMessageStatus` 与 `domain.CanTransitionMessage` 仅维护公告状态机 `draft → scheduled / published → expired / revoked`。
  - `domain.ShouldInitializeMessageUnread` 统一按 `!publishedAt.Before(audienceEnteredAt)` 判定（即发布时间早于成员 `joined_at` 默认已读，否则未读）。
- **替代方案**：保留 `MessageKindPrivate`/`MessageKindBroadcast` 枚举常量但返回错误。放弃该方案以避免死代码与双轨分支残留。

### 2. HTTP 路由、DTO 与权限码收敛
- **决策**：
  - **移除用户侧路由**：`POST /api/user/messages/private`、`DELETE /api/user/messages/:id/inbox`、`POST /api/user/messages/:id/revoke`、`POST /api/user/messages/images`。
  - **移除管理侧路由**：`GET /api/admin/messages`、`POST /api/admin/messages/broadcast`、`POST /api/admin/messages/:id/revoke`。
  - **移除权限码**：`admin.messages.broadcast.manage`（同步从 Route Catalog 消失；新环境 Seed 不再生成该 API 与权限码）。
  - **移除私有错误与请求结构**：`SendPrivateMessageRequest`、`CreateBroadcastRequest`、`CodeRecipientUnavailable`（`MSG_RECIPIENT_UNAVAILABLE`）、`ErrRecipientUnavailable`；将 `ErrBroadcastAudienceInvalid` / `resolveBroadcastAudiences` 重命名为 `ErrAudienceInvalid` / `resolveAnnouncementAudiences`（保持 HTTP 错误码 `MSG_AUDIENCE_INVALID` 稳定）。
  - **收敛未读统计响应**：`UnreadCountResponse` 从 `{ private, broadcast, announcement, total }` 收敛为 `{ announcement, total }`（两者数值相等，保留 `total` 便于前端徽标统一读取）。
  - **收敛收件箱查询参数**：`GET /api/user/messages` 不再接收 `kind` 过滤参数（或不再暴露多形态筛选），仅支持 `category_id`、`read`、`keyword`、`offset`、`limit`。
  - **公告创建与发布保持显式两步安全状态机**：`POST /api/admin/announcements` 始终创建 `draft`；`POST /api/admin/announcements/:id/publish` 负责立即发布或进入定时发布（未来前端的「立即发布」按钮可依次调用创建与发布，避免单次创建意外广播）。
- **替代方案**：在 `POST /api/admin/announcements` 上新增 `publish_now` 布尔字段。放弃该方案以维持 [ADR 0007](../../../docs/adr/0007-internal-messaging-domain-decisions.md) 与现有规格中「创建只产生 draft、发布必为显式动作」的防误发边界。

### 3. 100 条收件箱保留窗口（Inbox Retention Window）查询与一致性设计
- **决策**：定义常量 `DefaultInboxRetentionLimit = 100`（单用户收件箱上限），所有用户收件箱相关读/写路径共享同一窗口计算语义：
  1. **窗口构建（先截断、后筛选）**：
     - 资格条件：`kind = 'announcement'`、`status IN ('published', 'expired', 'revoked')`、`(publish_at IS NULL OR publish_at <= now)`，且存在匹配当前用户 `memberships`（及 `roleIDs`）的 `message_audiences` 行。
     - 排序与上限：`ORDER BY publish_at DESC, id DESC LIMIT 100`。
     - **关键不变量**：`category_id`、`read`、`keyword` 筛选与 `offset`/`limit` 分页**必须**在取得这 ≤100 条基础窗口之后执行，防止用户通过搜索关键词召回已经滑出 100 条窗口的旧公告（第 101 条及更早）。
  2. **有效过期态归一化**：
     - 即使 C5 小时级维护任务尚未将到期公告的数据库行从 `published` 转为 `expired`，只要 `status == 'published' && expires_at != nil && !expires_at.After(now)`，读模型立即将其有效状态归一化为 `expired`。
     - 窗口内所有有效状态为 `expired` 或 `revoked` 的公告均返回空 `body_html`（`""`）受控占位，不返回正文；用户图片读取入口（`GET /api/user/messages/:id/images/:image_id`）仅对「位于窗口内且有效状态为 `published`」的公告放行，否则返回 `404 MSG_NOT_FOUND`。
  3. **懒初始化与未读统计边界**：
     - 仅对窗口内 ≤100 条记录执行 `message_user_states` 懒初始化（`joined_at > publish_at` 置 `read_at = now`），避免全历史无界写入。
     - `CountUnreadInbox` 仅统计窗口内**有效状态为 `published` 且 `read_at == nil`** 的公告数量，保证 `unread <= visible_published <= visible_total <= 100`：滑出第 100 条的未读公告、`expired` 占位和 `revoked` 占位均不产生幽灵未读红点。
     - `FindInboxMessage`（服务于 `GET /api/user/messages/:id`、`PUT /api/user/messages/:id/read` 与图片可见性校验）严格在 100 条窗口内检索目标 `message_id`；滑出窗口的公告对用户返回 `404 MSG_NOT_FOUND`，但管理端 `GET /api/admin/announcements/:id` 仍可按管理范围完整查看。
- **替代方案**：
  - *按数据库物理删除最旧公告*：与动态受众、跨组织独立副本和审计引用冲突，已在 [ADR 0015](../../../docs/adr/0015-announcement-only-messaging-and-inbox-retention-window.md) 否决。
  - *对已过期/已撤销占位继续计入未读*：用户需点击无正文占位才能清掉红点，体验差且与通知投影跳过非 `published` 的语义不一致；因此统一由有效 `published` 且未读条目决定未读数。

### 4. 撤销权限、通知投影与消费刷新收敛
- **决策**：
  - `RevokeManagedMessage`（路由 `POST /api/admin/announcements/:id/revoke`，权限 `admin.messages.revoke.all`）：仅接受 `kind == MessageKindAnnouncement` 且 `status == MessageStatusPublished` 的公告。若操作者数据范围为 `all`（超级管理员），可跨组织撤销；若非 `all`（组织管理员），必须同时满足目标组织在其管辖组织及子组织范围内 **且** `message.SenderID == request.ActorID`（仅撤销本人发布的公告），彻底移除原「撤销普通用户消息」分支。
  - `ProjectNotificationRecipients`：仅接受 `kind == MessageKindAnnouncement` 且 `event == EventNameMessagePublished`，并复用 `FindInboxMessage`（受 100 条窗口与有效发布状态约束），移除 `ListPrivateNotificationUserIDs` 与 `NotificationStore` 私有方法。
  - `EventConsumer`：处理公告生命周期事件（`published`/`edited`/`revoked`/`expired`），解析动态受众时强制要求 `kind == MessageKindAnnouncement`；若历史遗留队列中偶发旧 `private`/`broadcast` 事件，跳过并记录受控诊断后完成，不崩溃或死循环重试。

### 5. 数据库演进与非破坏性升级策略
- **决策**：
  - 从 `messaginggorm.Models()` 移除 `MessageRecipient{}`，全新数据库不再创建 `message_recipients` 表。
  - **不在 `app.Migrate` 中执行 `DROP TABLE message_recipients` 或 `DELETE FROM messages WHERE kind <> 'announcement'`**。
  - 所有运行时查询（收件箱、未读数、管理列表、公告维护任务、撤销、投影）均显式附加 `kind = 'announcement'` 条件，天然隔离旧环境中可能存在的历史 `private`/`broadcast` 数据与旧 `message_recipients` 表。
  - 旧环境中既有 `apis` / `permissions` 表里残留的已移除路由元数据（如 `admin.messages.broadcast.manage` 或 `/api/user/messages/private`）由管理员按既有 API/权限治理流程或运维手册说明清理，不破坏启动 Seed 幂等性。

## Risks / Trade-offs

- **[Risk] 已存在旧数据与旧 API 元数据残留** → 通过运行时强制 `kind = 'announcement'` 隔离旧消息行，避免破坏性自动删表；在 `docs/runbooks/messaging.md` 记录可选的人工归档/清理旧 `message_recipients` 表及退役 API 元数据步骤。
- **[Risk] 收件箱筛选在应用层对 ≤100 条记录过滤的性能与索引** → 窗口查询固定 `LIMIT 100` 且按 `(publish_at DESC, id DESC)` 排序，应用层内存过滤最多 100 条（微秒级）；同时核验 `messages` 表的 `(kind, status, publish_at)` 复合或现有索引足以覆盖高频收件箱查询。
- **[Risk] 大量既有测试强依赖 `private` 与 `broadcast` 夹具** → 必须同步清理 `private_message_test.go`、`broadcast_service_test.go`、`broadcast_management_test.go` 并重写 `inbox_visibility_test.go`、`managed_revocation_test.go`、`notification_projection_test.go`、`user_routes_test.go`、`admin_routes_test.go`、`route_descriptors_test.go` 及 `internal/app/messaging*_test.go`，确保测试直接锁死新契约（而非保留已移除行为的假测试）。
- **[Trade-off] 滑出 100 条窗口的未读公告不再触发红点且用户端返回 404** → 这是 100 条滑动窗口的预期行为；若用户需要查阅超过 100 条之前的历史公告，仅由具备管理权限的人员在管理端公告列表查看，避免用户收件箱与未读数语义割裂。
