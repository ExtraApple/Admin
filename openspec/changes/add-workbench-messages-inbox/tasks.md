## 1. 后端跨模块只读端口与持久化查询

- [x] 1.1 在 `internal/files/application/contracts.go`、`internal/files/adapters/gorm/repository.go` 与 `internal/files/application/service.go` 中新增按 `logical_message_id` 批量查询有效绑定消息图片 ID 的只读方法 `ListBoundMessageImageIDs(ctx, logicalMessageIDs)`，仅返回 `purpose = 'message_image'`、`validation_status = 'validated'`、允许的图片 MIME 且未进入 `message_image_cleanup_jobs` 队列的有序图片 ID 映射。
- [x] 1.2 在 `internal/organization/scope.go`（复用于 `repository.ListUnitsByIDs`）新增组织名称批量查询能力，并在 `internal/messaging/application/contracts.go` 定义窄只读 Facet `OrganizationNamesReader` 与 `MessageImageIDsReader`。
- [x] 1.3 在 `internal/messaging/application/repository.go` 与 `internal/messaging/adapters/gorm/repository.go` 新增 `ListCategoriesByIDs` 与复用 100 条保留窗口逻辑的 `ListInboxCategoryIDs` 批量只读查询方法。
- [x] 1.4 在 `internal/app/messaging.go` 组合根中为 `messagingOrganizationReader` 与 `messagingFilesReader` 装配组织名称批量查询与绑定图片 ID 批量查询适配器。

## 2. 后端消息服务装配与 HTTP / Route Catalog 契约

- [x] 2.1 扩展 `internal/messaging/application/repository.go` 中的 `InboxMessage` 与 `internal/messaging/application/service.go` 中的 `ListInbox`、`GetInboxMessage`，通过批量 `enrichInboxMessages` 回填 `CategoryName`、`OrganizationName` 与 `ImageIDs`（仅有效 `published` 公告回填 `ImageIDs`，有效 `expired`/`revoked` 公告恒为空，缺失名称优雅降级为空字符串）。
- [x] 2.2 在 `internal/messaging/application/service.go`（或独立用户分类查询方法）实现 `ListUserCategories`，合并当前用户所属组织已启用分类与当前 100 条收件箱保留窗口内公告引用的分类，按 `(organization_id ASC, sort ASC, id ASC)` 排序并附带 `OrganizationName`。
- [x] 2.3 更新 `internal/messaging/adapters/http/dto.go` 与 `internal/messaging/adapters/http/routes.go`：`MessageDTO` 新增 `category_name`、`organization_name` 与 `image_ids`（`toMessageDTO` 对 `expired`/`revoked` 再次强制置空 `body_html` 与 `image_ids`）；`MessageCategoryDTO` 新增 `organization_name`；在 `/api/user/messages/:id` 之前注册 `GET /api/user/messages/categories`（`routecatalog.Authenticated`）。

## 3. 后端自动化测试与契约验证

- [x] 3.1 为 `internal/files` 补充 `ListBoundMessageImageIDs` 单元测试与 GORM 集成测试，覆盖多 `logical_message_id` 批量返回、按 ID 升序、排除未校验/非图片/已进入清理队列文件与空输入边界。
- [x] 3.2 为 `internal/messaging`（application、gorm 与 http adapter）及 `internal/app` 补充测试，验证 `GET /api/user/messages` 与 `GET /api/user/messages/:id` 的 `category_name`、`organization_name`、`image_ids`（已发布有图、无图、已过期、已撤销隐藏 `image_ids` 与元数据缺失降级），以及 `GET /api/user/messages/categories`（普通用户无管理权限可访问、已停用但窗口内引用分类保留、跨组织附带 `organization_name`、无组织返回空列表）。
- [x] 3.3 更新 `internal/messaging/adapters/http/route_descriptors_test.go` 等 Route Catalog / OpenAPI 契约测试并执行 `go test ./...`、`go build ./...` 与 `go test ./testsupport/...` 确认全绿。

## 4. 前端基础层：代理、错误翻译、模型与查询工具

- [x] 4.1 更新 `web/vite.config.ts` 为 `/api/` 代理启用 `ws: true`，确保本地开发环境同源升级 `GET /api/user/messages/ws`。
- [x] 4.2 在 `web/src/lib/errors.ts` 补齐全部 20 个 `MSG_*` 公开错误码的中文用户提示翻译。
- [x] 4.3 在 `web/src/lib/models.ts` 与 `web/src/lib/api.ts` 新增通知公告相关 TypeScript 模型与 `api.messages` 客户端方法（`list`、`get`、`markRead`、`unreadCount`、`categories`、`issueWebSocketTicket`）。
- [x] 4.4 新增 `web/src/lib/message-query.ts`（`read`、`category_id`、`keyword`、`page` 的 URL 查询参数解析与序列化）及 `web/src/lib/message-html.ts`（为清洗后 `body_html` 外链加固 `target="_blank" rel="noopener noreferrer"` 与外链标识并过滤非预期危险标签）。

## 5. 前端壳层集成：实时同步、导航分组、页签栏与顶栏浮层

- [x] 5.1 新增 `web/src/lib/message-sync.tsx` 壳层单连接 `MessageSyncProvider`：在 `phase === 'authenticated'` 时初始化未读计数、申请一次性 `ws-ticket` 建立同源 WebSocket、实现 `event_id` 幂等去重与 `cursor` 游标恢复、处理 `inbox.refresh` 与 `inbox.full_refresh_required`、实现指数退避重连与手动刷新降级，并在退出/切换账号/会话挂起时彻底清理连接与内存状态（不写入 Web Storage）。
- [x] 5.2 更新 `web/src/lib/workbench-navigation.ts` 与 `web/src/lib/workbench-tabs.ts`：新增顶级展示分组「消息中心 → 我的通知」（`/messages`，对所有已登录用户可见，无未读角标）、新增 `messages` 一级模块页签归属（覆盖 `/messages` 与 `/messages/:id`）及静态层级面包屑（`工作台 / 消息中心 / 我的通知` 与 `工作台 / 消息中心 / 我的通知 / #<id>`）。
- [x] 5.3 新增 `web/src/components/MessageBellPopover.tsx` 顶栏通知组件：纯铃铛触发器（桌面 `34×34px`、窄屏 `44×44px`）、未读时右上角 `7×7px` `--warning` `2px` 镂空圆点与零未读静默态、悬停／聚焦提示未读数、预览浮层（全部／未读切换、手动刷新、近期最多 8 条通知直达与「查看全部通知」）、Escape／点击外部关闭与焦点恢复，并遵循 `UnsavedGuard`。
- [x] 5.4 更新 `web/src/components/WorkbenchShell.tsx` 与 `web/src/App.tsx`：挂载 `MessageSyncProvider`，在顶栏 `.top-actions` 接入 `MessageBellPopover`，注册 `/messages` 与 `/messages/:id` 路由。

## 6. 前端「我的通知」主页面、附件画廊与样式

- [x] 6.1 新增 `web/src/components/MessageAttachments.tsx`：使用 `api.image('/api/user/messages/:id/images/:image_id')` 以 Bearer 鉴权加载 Blob ObjectURL（不将 Token 写入 URL），切换公告或卸载时回收 ObjectURL，支持单张失败重试与无障碍键盘可操作大图灯箱（方向键切换、`Escape` 关闭并恢复焦点）。
- [x] 6.2 新增 `web/src/pages/MessagesPage.tsx` 与 `web/src/messages.css`：实现桌面双栏 Master-Detail 布局（顶部整合筛选栏、左侧 `360px` 列表栏配未读深海青竖条与「保留最近 100 条窗口」底栏分页、右侧 `--display` 衬线标题与 `≤68ch` 正文阅读区）与 `≤ 850px` 移动端单栏列表／详情切换及顶部返回栏；实现打开未读 `published` 公告自动标记已读与失败重试、已撤销／已过期受控占位、实时修订非侵入更新条与实时撤销即时切换、深链 `404` 窗口淘汰说明与返回入口，并完整适配瓷白浅色与深海青暗色主题。

## 7. 前端测试、清理与端到端核验

- [x] 7.1 补充并更新前端 Vitest 测试：覆盖 `workbench-navigation.test.tsx`、`workbench-tabs.test.ts`、`WorkbenchShell.test.tsx` 以及新增的 `message-query.test.ts`、`message-sync.test.tsx`、`MessageBellPopover.test.tsx`、`MessagesPage.test.tsx`（含自动标为已读及重试、实时修订/撤销、WS 断线降级、附件 ObjectURL 回收与灯箱、404 深链边界与移动端单栏行为）。
- [x] 7.2 删除临时静态设计预览文件 `web/messages-preview.html`，确认仓库中无残留引用。
- [x] 7.3 执行完整验证：`cd web && npm run typecheck && npm test -- --run && npm run build` 与后端 `go test ./...`，并在真实浏览器中验证浅色／暗色主题与 `1440px`、`850px`、`375px` 视口下的壳层、顶栏通知浮层、双栏／单栏阅读与实时刷新流程。
