## Why

后端内部消息模块已按 [ADR 0015](../../../docs/adr/0015-announcement-only-messaging-and-inbox-retention-window.md) 收敛为单向通知公告与 100 条收件箱滑动保留窗口，并完成 WebSocket 一次性 ticket 认证修复，但管理工作台（`web/`）尚未提供面向已登录用户的通知公告阅读、顶栏未读提醒与实时刷新界面。同时，现有用户收件箱接口缺少分类名称、组织名称和已绑定图片 ID 等只读展示元数据，也缺少不依赖管理权限的用户侧分类筛选列表接口，需要以最小后端补齐配合正式前端接入。

## What Changes

- **最小后端只读补齐（无破坏性变更）**：
  - 扩展 `GET /api/user/messages` 与 `GET /api/user/messages/:id` 返回的 `MessageDTO`，向后兼容新增 `category_name`、`organization_name` 与 `image_ids` 只读字段；其中 `image_ids` 仅在公告有效状态为 `published` 时返回有序的已验证绑定图片 ID，有效 `expired` 与 `revoked` 公告继续返回空正文且不返回 `image_ids`。
  - 新增已认证只读路由 `GET /api/user/messages/categories`（`routecatalog.Authenticated`），按当前用户所属组织返回可用于收件箱筛选的分类列表（包含所属组织下已启用分类以及当前 100 条保留窗口内引用的分类，附带 `organization_name`），普通登录用户无需具备 `admin.messages.category.manage` 即可筛选分类。
  - 在 `internal/files` 与 `internal/messaging` 的既有端口契约上增加最小只读查询能力（按 `logical_message_id` 批量查询有效绑定图片 ID，按组织 ID 批量查询组织名称），并在 `internal/app/messaging.go` 组合根完成装配；同步更新 Route Catalog、API Metadata 与 OpenAPI 快照断言。
- **工作台壳层消息入口、顶栏提醒与常驻实时同步**：
  - 左侧导航新增顶级展示分组「消息中心 → 我的通知」（`/messages`），对所有已登录用户可见且不依赖管理菜单或管理权限；侧边栏菜单项不显示未读提醒角标。
  - 桌面端已打开页面栏将 `/messages` 与 `/messages/:id` 收纳为单一「我的通知」一级模块页签；顶栏面包屑按静态规则生成 `工作台 / 消息中心 / 我的通知` 与 `工作台 / 消息中心 / 我的通知 / #<id>`。
  - 顶栏右侧新增纯铃铛图标通知触发按钮（桌面 `34×34px`、窄屏 `44×44px`）：存在未读时于图标右上角叠加 `7×7px` 暖陶红（`--warning`）`2px` 镂空圆点，零未读时完全静默；悬停／聚焦提示未读数量，点击展开通知预览浮层（支持「全部／未读」切换、手动刷新、直达单条公告与「查看全部通知」入口）。
  - 在工作台壳层维护单连接消息同步上下文：通过 `POST /api/user/messages/ws-ticket` 签发一次性 ticket 并升级 `GET /api/user/messages/ws`（携带最新游标 `cursor`），收到 `inbox.refresh` 或 `inbox.full_refresh_required` 时联动刷新未读计数、浮层与列表；WS 不可用或断线时执行指数退避重连，并以非阻断状态胶囊 + 手动刷新降级；在 `web/vite.config.ts` 为 `/api/` 代理启用 `ws: true`。
- **用户端「我的通知」主页面（`/messages` 与 `/messages/:id`）**：
  - 桌面端（`> 850px`）采用双栏 Master-Detail 布局：顶部整合筛选栏（`全部 / 未读` 分段计数、分类下拉、公告标题关键词搜索、WS 同步状态胶囊、手动刷新）、左侧 `360px` 列表栏（未读 `3px` 深海青竖条与加粗标题、`已撤销`/`已过期` 状态徽标与弱化样式、底栏「保留最近 100 条窗口」边界说明与服务端分页）以及右侧专注阅读区（`--display` 衬线标题、`≤68ch` 安全清洗 HTML 正文排版、外链标识与安全打开属性、底部受控附件图片画廊与键盘可操作大图灯箱）。
  - 移动端（`≤ 850px`）切换为单栏列表／详情视图，提供顶部返回列表栏与 `44px` 触控高度，避免页面级横向滚动。
  - 打开未读的 `published` 公告时自动调用 `PUT /api/user/messages/:id/read`（失败保留未读态并提供「重试标为已读」）；正在阅读的公告在实时修订时展示非侵入更新提示条，在实时撤销时立即切换为空正文受控占位并隐藏附件；深链访问已滑出 100 条窗口或不可见的 `/messages/:id`（`404`）时展示清晰边界提示与返回列表入口。
  - 站内附件图片经 Bearer 鉴权以 Blob ObjectURL 加载并在切换／卸载时回收，不把 Token 写入图片 URL；补齐 `web/src/lib/errors.ts` 中 `MSG_*` 错误码本地化翻译；正式实现完成后移除临时静态预览文件 `web/messages-preview.html`。

### Non-Goals

- 不实现管理员侧通知公告管理页面（创建、编辑、发布、撤销、图片上传）与消息分类管理页面，也不实现 Outbox／Consumer DLQ 运维排障界面（后续按需独立立项）。
- 不调整后端公告 Markdown 解析与 `bluemonday` HTML 清洗白名单策略（不新增 GFM 表格放行或站内相对路径内联图片）。
- 不新增「全部标为已读」、用户删除／归档／隐藏收件箱消息、个人消息偏好设置或批量操作。
- 不改变单用户 100 条收件箱滑动保留窗口、动态受众懒计算、WebSocket 一次性 ticket 与 Origin 校验或 RabbitMQ Outbox／Consumer 拓扑。
- 不在 `localStorage`、`sessionStorage` 或 Cookie 中持久化公告正文、未读数、分类列表或 WebSocket 游标。

## Capabilities

### New Capabilities

（无新增能力目录；全部行为变更归属既有能力规格。）

### Modified Capabilities

- `internal-messaging`: 新增面向已认证用户的收件箱展示元数据（`category_name`、`organization_name` 与仅有效发布态可见的 `image_ids`）以及只读用户分类列表接口 `GET /api/user/messages/categories`。
- `admin-workbench`: 在工作台壳层、导航分组与桌面端已打开页面栏中接入「消息中心 → 我的通知」入口、顶栏暖陶红镂空圆点通知触发器与预览浮层、壳层单连接 WebSocket 实时同步及 `/messages`（含 `/messages/:id`）双栏／单栏通知阅读器。

## Impact

- **受影响路由**：
  - 新增：`GET /api/user/messages/categories`（`routecatalog.Authenticated`）。
  - 扩展（向后兼容）：`GET /api/user/messages`、`GET /api/user/messages/:id` 的 `MessageDTO` 响应字段。
- **受影响权限码**：无新增、修改或移除；用户侧通知接口与前端入口均仅要求已认证登录态。
- **受影响模型与存储**：不新增或修改 MySQL 表结构、GORM 迁移模型、Redis key 或 MinIO bucket。
- **受影响代码模块**：
  - 后端：`internal/files/application/`、`internal/files/adapters/gorm/`、`internal/messaging/application/`、`internal/messaging/adapters/gorm/`、`internal/messaging/adapters/http/`、`internal/app/messaging.go` 及对应测试。
  - 前端：`web/vite.config.ts`、`web/src/App.tsx`、`web/src/components/WorkbenchShell.tsx`、`web/src/lib/workbench-navigation.ts`、`web/src/lib/workbench-tabs.ts`、`web/src/lib/api.ts`、`web/src/lib/models.ts`、`web/src/lib/errors.ts`、新增消息中心上下文／组件／页面／样式与单元测试，以及清理临时文件 `web/messages-preview.html`。
