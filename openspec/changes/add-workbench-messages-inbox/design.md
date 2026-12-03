## Context

1. **后端现状**：内部消息模块已按照 [ADR 0015](../../../docs/adr/0015-announcement-only-messaging-and-inbox-retention-window.md) 收敛为单向通知公告与单用户 100 条滑动保留窗口，并提供以下已认证用户侧接口：
   - `GET /api/user/messages`（支持 `page`、`size`、`read`、`category_id`、`keyword`）
   - `GET /api/user/messages/unread-count`（返回 `{ announcement, total }`）
   - `GET /api/user/messages/:id`
   - `PUT /api/user/messages/:id/read`
   - `GET /api/user/messages/:id/images/:image_id`（二进制流，`Cache-Control: private, no-store`）
   - `POST /api/user/messages/ws-ticket` 与 `GET /api/user/messages/ws`（`Public` + 一次性 ticket 原子消费 + Origin 与用户启用状态检查，下发 `inbox.refresh` 与 `inbox.full_refresh_required` 帧）
2. **后端展示元数据缺口**：
   - `MessageDTO` 当前仅包含 `category_id`、`organization_id` 与 `logical_id`，未携带 `category_name`、`organization_name` 与 `image_ids`；前端无法直接呈现可读的分类/组织名，也无从得知某条已发布公告绑定了哪些有效图片 ID 以发起 `GET /api/user/messages/:id/images/:image_id`。
   - 当前仅有管理员分类列表接口 `GET /api/admin/message-categories`（需 `admin.messages.category.manage`），普通已认证用户无法拉取用于收件箱筛选的分类下拉项。
3. **前端工作台现状**：
   - 工作台壳层（`web/src/components/WorkbenchShell.tsx`）采用双层吸顶顶栏（上层约 `52px`，下层约 `38px–40px` 桌面端已打开页面栏）、228px 侧边栏（4 个按权限裁剪的展示分组）与 850px 移动端 Sheet 断点。
   - 视觉基线与交互方案已通过静态预览（`web/messages-preview.html`）核定：瓷白浅色／深海青暗色主题、顶栏纯铃铛配暖陶红（`--warning`）`7×7px` 镂空未读圆点、预览浮层、桌面双栏 Master-Detail 与窄屏单栏切换。
   - `web/vite.config.ts` 的 `/api/` 代理尚未启用 `ws: true`；`web/src/lib/errors.ts` 尚未收录 `MSG_*` 错误码翻译。

## Goals / Non-Goals

**Goals:**
- 以最小增量、严格遵守模块分层与接口隔离边界的方式补齐后端只读展示元数据（`category_name`、`organization_name`、`image_ids`）和用户侧分类查询接口（`GET /api/user/messages/categories`）。
- 避免 N+1 查询：收件箱列表与详情的分类名、组织名、绑定图片 ID 均通过批量查询装配；不修改数据库表结构、不新增迁移或索引以外的破坏性变更。
- 在 `WorkbenchShell` 中建立会话内单连接 WebSocket 消息同步上下文，统一驱动顶栏未读提醒圆点、预览浮层与 `/messages` 阅读页面，支持幂等去重、游标恢复、指数退避重连与手动刷新降级。
- 交付完整的桌面双栏与移动端单栏「我的通知」阅读体验（含自动标为已读、失败重试、撤销/过期受控占位、实时修订提醒、鉴权附件画廊与键盘可操作灯箱、100 条窗口边界说明与深链 404 处理）。
- 遵循 OpenSpec / Route Catalog / OpenAPI 契约与现有架构测试边界，实现完成后清理临时文件 `web/messages-preview.html`。

**Non-Goals:**
- 不实现管理员侧通知公告 CRUD、分类管理、图片上传或 Outbox / Consumer DLQ 运维排障界面。
- 不修改公告 Markdown 清洗白名单（`bluemonday` 策略保持不变）。
- 不新增「全部标为已读」、收件箱删除或个人通知偏好开关。
- 不在 `localStorage`、`sessionStorage` 或 Cookie 中持久化任何通知正文、未读数、分类或 WS 游标。
- 不调整 100 条保留窗口上限、动态受众算法或 RabbitMQ 拓扑。

## Decisions

### 1. 跨模块只读端口采用可选 Facet 扩展，遵循现有 `UserRoleIDsReader` 惯例
- **决策**：
  - 在 `internal/messaging/application/contracts.go` 中新增两个窄只读 Facet 接口（与既有 `UserRoleIDsReader` 保持同一风格）：
    - `OrganizationNamesReader`: `OrganizationNames(context.Context, []uint) (map[uint]string, error)`
    - `MessageImageIDsReader`: `ListBoundMessageImageIDs(context.Context, []string) (map[string][]uint, error)`
  - 在 `internal/organization/scope.go` 中扩展 `ScopeReader`（或导出独立 `NameReader` 接口，由现有 `scopeReader` 复用 `repository.ListUnitsByIDs` 实现）提供 `OrganizationNames(context.Context, []uint) (map[uint]string, error)`，由 `internal/app/messaging.go` 中的 `messagingOrganizationReader` 桥接。
  - 在 `internal/files/application/contracts.go` 与 `internal/files/adapters/gorm/repository.go` 中新增 `ListBoundMessageImageIDs(context.Context, []string) (map[string][]uint, error)`：仅查询 `purpose = 'message_image'`、`logical_message_id IN ?`、`validation_status = 'validated'`、`content_type IN ('image/jpeg', 'image/png', 'image/webp')` 且不存在对应 `message_image_cleanup_jobs` 记录的文件 ID，按 `id ASC` 排序并按 `logical_message_id` 分组；在 `internal/files/application/service.go` 暴露同名只读方法，由 `internal/app/messaging.go` 中的 `messagingFilesReader` 桥接。
  - 在 `internal/messaging/application/repository.go` 与 `internal/messaging/adapters/gorm/repository.go` 中补充两个最小批量只读方法：
    - `ListCategoriesByIDs(context.Context, []uint) ([]domain.MessageCategory, error)`（供收件箱展示名称和补充窗口内已停用分类使用）
    - `ListInboxCategoryIDs(context.Context, InboxQuery) ([]uint, error)`（复用 `visibleInboxMessages` 的 100 条保留窗口与动态受众查询，提取窗口内去重 `category_id`）
- **原因**：`internal/messaging` 不直接依赖 `internal/organization` 或 `internal/files` 的持久化模型；使用窄 Facet 既保持组合根显式装配，又避免迫使大量既有单元测试桩实现无关方法。
- **替代方案及弃用理由**：
  - 方案 B：在前端逐条请求管理端分类/组织接口。因普通用户无管理权限且会产生 N+1 请求而否决。
  - 方案 C：在 `internal/messaging` GORM Adapter 中跨表 JOIN `organizations` 与 `files`。破坏模块持久化边界（会被 `testsupport` 架构边界测试和领域隔离原则拒绝），否决。

### 2. 收件箱元组装配与安全隐藏不变量
- **决策**：
  - 扩展 `application.InboxMessage` 增加 `CategoryName string`、`OrganizationName string`、`ImageIDs []uint`；`Service.ListInbox` 与 `Service.GetInboxMessage` 共用 `enrichInboxMessages(ctx, items, now)`，单次请求至多发起 3 次批量读（分类、组织名、绑定图片 ID）。
  - **有效状态与图片可见性不变量**：仅对 `item.Message.Status == domain.MessageStatusPublished && (item.Message.ExpiresAt == nil || item.Message.ExpiresAt.After(now))` 的公告查询并填充 `ImageIDs`；有效 `expired` 与 `revoked` 公告跳过图片查询，且 HTTP 映射函数 `toMessageDTO` 再次强制在 `expired`/`revoked` 状态下清空 `BodyHTML` 与 `ImageIDs`（纵深防御）。
  - `MessageDTO` 序列化约定：`category_name`、`organization_name` 始终为字符串（缺失记录时优雅降级为空字符串）；`image_ids` 使用 `json:"image_ids,omitempty"`（仅已发布且存在有效绑定图片时非空）。
- **原因**：保证客户端永远无法通过列表/详情元数据获知已撤销或已过期公告的图片 ID，与 `OpenVisibleMessageImage` 的访问控制完全一致。

### 3. 用户侧分类筛选接口范围（`GET /api/user/messages/categories`）
- **决策**：
  - 在 `internal/messaging/adapters/http/routes.go` 的 `Routes(service)` 中（且注册在 `/api/user/messages/:id` 之前）新增 `GET /api/user/messages/categories`，访问等级为 `routecatalog.Authenticated`，响应复用 `CategoryListResponse`（`MessageCategoryDTO` 新增可选字段 `organization_name` `json:"organization_name,omitempty"`）。
  - 返回集合 = 「用户当前所属组织下全部 `enabled = true` 分类」 ∪ 「当前 100 条收件箱保留窗口内公告实际引用的分类（即使已停用）」，按 `(organization_id ASC, sort ASC, id ASC)` 稳定排序，并回填 `organization_name`。
  - 前端分类下拉展示规则：当返回的分类跨越多个组织（或存在重名分类）时，选项展示「`分类名 · 组织名`」以消除歧义；单一组织时直接展示分类名。
- **原因**：兼顾“新启用的空分类可提前可见”与“历史已停用但窗口内仍有公告的分类不会在筛选中消失或显示裸 ID”两个边界场景。

### 4. 工作台壳层单连接 `MessageSyncProvider` 与 WebSocket 降级策略
- **决策**：
  - 新增 `web/src/lib/message-sync.tsx`，挂载于 `WorkbenchLayout` 内部（位于 `SidebarProvider key={sessionId}` 之下，因此账号切换或重新登录自然重置状态），接收 `active={phase === 'authenticated'}`。
  - 状态全部驻留 React 状态与 ref 内存：
    - `unreadCount`、`connectionState`（`'connecting' | 'live' | 'reconnecting' | 'offline'`）、`syncVersion`、`lastRefreshEvent`。
    - `cursorRef`（记录最新已处理帧的 `cursor`）、`seenEventIdsRef`（容量 500 的有序去重队列，防止长会话内存泄漏）。
  - 建连流程：先并发拉取 `api.messages.unreadCount()`；随后通过 `api.messages.issueWebSocketTicket()` 取得一次性 ticket，构造同源 `ws://` 或 `wss://` 地址（根据 `window.location.protocol`）并附带 `ticket` 与内存中的 `cursor`（如有）建立原生 `WebSocket`。
  - 帧处理：
    - `inbox.refresh`：若 `event_id` 已在去重集内则忽略；否则记录 `event_id`、更新 `cursorRef`、静默刷新 `unreadCount`、广播 `lastRefreshEvent` 并递增 `syncVersion`。
    - `inbox.full_refresh_required`：清空 `cursorRef`、刷新 `unreadCount`、广播 `fullRefresh: true` 并递增 `syncVersion`。
  - 降级与重连：
    - 当 `phase !== 'authenticated'` 或组件卸载时，立即 `ws.close()`、清理定时器与内存状态。
    - 建连失败（含 `503 MSG_WEBSOCKET_UNAVAILABLE`、网络错误、握手关闭）时不抛出未捕获异常、不触发登出；按指数退避（`1s → 2s → 4s → 8s → 16s → 30s` 上限）重试，前两次标记 `'reconnecting'`，连续失败后转 `'offline'`（同时保留后台低频重连与用户点击「手动刷新」立即触发重连的能力）。
  - 开发环境代理：在 `web/vite.config.ts` 的 `server.proxy['/api/']` 增加 `ws: true`，使浏览器在 Vite dev server 下仍以同源方式升级 WebSocket。

### 5. 前端信息架构、安全正文渲染与附件图片内存管理
- **决策**：
  - **导航与壳层**：
    - `web/src/lib/workbench-navigation.ts` 新增展示分组 `message-center`（标题「消息中心」，置于侧边栏首位，入口为「我的通知」`/messages`，权限判定 `context => !!context`）；`WorkbenchModuleKey` 新增 `'messages'`；面包屑静态生成 `工作台 / 消息中心 / 我的通知` 与 `工作台 / 消息中心 / 我的通知 / #<id>`。
    - `web/src/lib/workbench-tabs.ts` 与 `WorkbenchShell` 复用现有模块去重机制，`/messages` 与 `/messages/:id` 归属单一「我的通知」页签并记录最新完整 URL（含查询参数）。
    - `web/src/components/MessageBellPopover.tsx` 置于顶栏 `.top-actions` 最左侧（ThemeSelector 与账号菜单之前），使用受控 Popover/Dialog 语义（或复用既有 Radix 弹出原语/聚焦管理），渲染 `34×34px`（窄屏 `44×44px`）纯铃铛按钮 + `7×7px` `--warning` `2px` 镂空未读圆点（无数字角标）。
  - **主页面拆分**：
    - `web/src/lib/message-query.ts`：URL 查询参数（`read`、`category_id`、`keyword`、`page`）纯函数解析与序列化（参考 `audit-query.ts`）。
    - `web/src/pages/MessagesPage.tsx`：承载 `/messages` 与 `/messages/:id`（通过 React Router 路由参数 `id` 驱动选中项），包含顶部整合筛选栏、桌面左侧 `360px` 列表栏（底栏标注「保留最近 100 条窗口」+ 分页）、右侧阅读区与移动端单栏返回栏。
    - `web/src/components/MessageAttachments.tsx`：基于 `api.image('/api/user/messages/:id/images/:image_id', { signal })` 异步拉取受控附件图片、管理 Blob ObjectURL 创建与严格回收（切换消息或卸载即 `URL.revokeObjectURL`）、单张失败重试与无障碍键盘灯箱（左右切换、Escape 关闭并恢复原缩略图焦点）。
    - `web/src/messages.css`：沿用 `styles.css` 与 `management.css` 语义 CSS 变量（`--canvas`、`--surface`、`--accent`、`--warning`、`--ink`、`--display` 等），同时完美适配浅色与暗色主题。
  - **正文安全呈现与外链加固**：
    - 后端已使用 `bluemonday` 清洗并持久化 `body_html`；前端在渲染前通过轻量 DOM 解析工具（`DOMParser` 对 `text/html` 仅做只读属性增强，不引入富文本编辑器）统一为外部 `<a>` 链接补齐 `target="_blank"`、`rel="noopener noreferrer"` 与外链标识属性，防止历史清洗片段缺少安全属性，并剥离任何非预期 `<script>`/`<iframe>` 节点作为客户端纵深防御。
  - **自动标为已读与实时冲突处理**：
    - 打开未读 `published` 公告后，按当前 `message.id` 去重发起一次 `PUT /api/user/messages/:id/read`；请求返回后核对当前仍处于同一会话与公告 ID，成功则原地更新列表/详情已读态并同步扣减或刷新未读数；失败保留未读态并在阅读区顶部展示非阻断提示 + 「重试标为已读」按钮。
    - 当 `MessageSyncProvider` 推送当前阅读中 `message_copy_id` 的更新事件（或 `fullRefresh`）时，后台静默请求最新 `GET /api/user/messages/:id`：
      - 若返回 `revoked`/`expired` 或 `404`：立即切换当前视图为对应受控占位／窗口淘汰说明并释放原附件 ObjectURL；
      - 若仍为 `published` 但 `aggregate_version` 递增：不强制覆盖用户当前滚动阅读位置，在阅读区顶部展示非侵入提示条「公告内容已更新」，点击「加载最新内容」后刷新正文与附件。

## Risks / Trade-offs

- **并发 OpenSpec 变更关系**：当前仓库存在已完成但尚未归档的 `simplify-messaging-to-announcements` 变更。→ **缓解**：本变更的 `specs/internal-messaging/spec.md` 全部使用 `## ADDED Requirements`，不与前者 `MODIFIED Requirements` 产生覆盖冲突；二者按任意顺序归档均可干净合并。
- **跨组织重名分类与大量分类**：若超级管理员或跨组织成员加入多个组织，未加分页上限的分类查询可能返回较多记录。→ **缓解**：用户所属组织数量通常有限，且在 GORM 查询中限定 `organization_id IN memberships` 并稳定排序；前端下拉支持原生滚动与「分类名 · 组织名」区分。
- **单用户 100 条保留窗口导致翻页或深链淘汰**：用户浏览第 5 页或停留于某旧公告时，若同时有新公告发布，旧条目可能刚好滑出窗口。→ **缓解**：列表底部明确标注「收件箱保留最近 100 条通知」，深链 `404 MSG_NOT_FOUND` 与实时刷新后的 `404` 均呈现清晰的窗口淘汰说明与返回列表入口，避免困惑。
- **附件图片并发加载与内存占用**：单条公告含多张大图时若未正确释放 ObjectURL 或在快速切换公告时未取消请求，可能造成内存泄漏或陈旧图片闪烁。→ **缓解**：每条公告独立 `AbortController`，卸载/切换立即 abort 并在清理函数中回收所有已分配的 `URL.createObjectURL`。
- **开发环境与生产环境 WebSocket 协议/Origin 差异**：生产环境通过 HTTPS (`wss:`)、开发环境通过 Vite HTTP (`ws:`) 且服务端校验精确 Origin。→ **缓解**：前端根据 `window.location.protocol` 自动选择 `ws:`/`wss:` 并发起同源连接，`web/vite.config.ts` 开启 `ws: true` 保持同源转发，不硬编码后端主机端口。

## Migration Plan

- **数据库与缓存**：无任何表结构变更、无数据回填、无新增 Redis key 或 MinIO bucket。
- **API 兼容性**：`MessageDTO` 与 `MessageCategoryDTO` 仅追加只读字段，完全向后兼容既有调用方；新增 `GET /api/user/messages/categories` 自动纳入 Route Catalog、OpenAPI 文档与 API 元数据同步，不新增权限码。
- **清理**：前端正式组件与页面验收通过后删除临时设计稿文件 `web/messages-preview.html`。
