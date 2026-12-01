## REMOVED Requirements

### Requirement: 私信发送
**Reason**: 按 ADR 0015 与领域重设计，后台管理系统内部消息收敛为管理员单向通知公告，移除用户间一对一私信及普通用户发消息能力。
**Migration**: 移除 `POST /api/user/messages/private`、`DELETE /api/user/messages/:id/inbox`、`POST /api/user/messages/:id/revoke`、`POST /api/user/messages/images` 及 `MessageRecipient` 运行时读写；现有环境不自动删除历史 `message_recipients` 表或历史 `private` 行，运行时查询统一限定 `kind = 'announcement'`。

## RENAMED Requirements

- FROM: `### Requirement: 管理员群发与公告`
- TO: `### Requirement: 通知公告管理`

## MODIFIED Requirements

### Requirement: 通知公告管理

具备 `admin.messages.announcement.manage` 权限和组织数据范围的管理员 SHALL 能以**通知公告（Announcement）**作为唯一内部消息形态，面向组织、角色或全体用户创建并管理 `draft`、`scheduled`、`published`、`expired` 和 `revoked` 生命周期。创建公告 SHALL 始终先进入 `draft`，立即发布与定时发布均通过显式发布动作完成；每个目标组织 SHALL 创建独立公告副本、分类绑定和动态受众规则；跨组织重叠用户的副本、已读状态和 Outbox 事件不得去重。任一目标组织缺少有效分类或副本写入失败 SHALL 回滚整批事务。系统 SHALL NOT 提供独立的管理员群发路由（`GET /api/admin/messages`、`POST /api/admin/messages/broadcast`）或 `admin.messages.broadcast.manage` 权限码。

#### Scenario: 多组织公告副本原子创建
- **WHEN** 具备权限和范围的管理员向多个目标组织创建通知公告
- **THEN** 系统 SHALL 为每个目标组织创建状态为 `draft` 的独立公告副本与动态受众规则
- **AND** 若任一目标组织缺少对应启用分类或写入失败，系统 SHALL 回滚整批事务而不留下部分副本

#### Scenario: 显式立即发布与定时发布
- **WHEN** 管理员对 `draft` 公告调用显式发布接口
- **THEN** 未设置未来 `publish_at` 时系统 SHALL 将其转为 `published` 并同事务写入 `MessagePublished` Outbox 事件
- **AND** 设置未来 `publish_at` 时系统 SHALL 将其转为 `scheduled` 等待到期发布

#### Scenario: 已移除群发入口不再暴露
- **WHEN** 客户端请求原群发路由 `GET /api/admin/messages` 或 `POST /api/admin/messages/broadcast`
- **THEN** 系统 SHALL NOT 注册或开放这些路由，且 Route Catalog 与权限同步 SHALL NOT 声明 `admin.messages.broadcast.manage`

### Requirement: 动态收件箱与已读

已认证用户 SHALL 通过只读**消息收件箱（Message Inbox）**查询其当前可见的通知公告、详情、已读状态与未读数量；用户不可主动删除收件箱消息。收件箱 SHALL 按发布时间倒序（`publish_at DESC, id DESC`）对单个用户施加 **100 条收件箱保留窗口（Inbox Retention Window）**，窗口包含当前符合动态受众且 `publish_at <= now` 的 `published`、有效 `expired`（含尚未被后台任务转换但 `expires_at <= now` 的公告）与 `revoked` 公告。

分类、已读状态、关键词筛选与分页 SHALL 仅在该 100 条基础窗口内执行；当新公告发布使某用户可见总数超过 100 条时，最旧公告 SHALL 自动滑出该用户的收件箱列表、详情访问、标记已读、图片可见性与未读统计，但不物理删除数据库共享公告主体，也不影响其他组织用户或管理端历史查询。窗口内有效状态为 `expired` 或 `revoked` 的公告 SHALL 仅返回空 `body_html` 受控占位且不计入未读总数；`GET /api/user/messages/unread-count` SHALL 仅返回 `{ announcement, total }`（不再返回 `private` 或 `broadcast` 字段），并保证 `total == announcement <= 100`。公告首次进入窗口时的已读状态 SHALL 根据成员 `joined_at` 与公告发布时间初始化：发布时间早于成员 `joined_at` 时初始化为已读，否则初始化为未读。

#### Scenario: 收件箱 100 条滑动保留窗口与自动淘汰
- **WHEN** 某用户所在组织已可见 100 条已发布公告，管理员又发布第 101 条公告
- **THEN** 该用户查询 `GET /api/user/messages` 时 `total` SHALL 为 100，最新公告位于首位，最旧第 1 条公告滑出收件箱
- **AND** 该用户即使通过关键词或分类筛选，也 SHALL NOT 召回已滑出 100 条窗口的第 101 条旧公告
- **AND** 该用户请求已滑出公告的详情（`GET /api/user/messages/:id`）或标记已读（`PUT /api/user/messages/:id/read`）时 SHALL 返回 `404 MSG_NOT_FOUND`
- **AND** 数据库中的共享公告主体及管理端 `GET /api/admin/announcements/:id` SHALL 保持完整，且其他未满 100 条组织的用户收件箱不受影响

#### Scenario: 滑出窗口的未读公告同步退出未读统计
- **WHEN** 一条未读公告因新公告发布而滑出用户的 100 条收件箱保留窗口
- **THEN** `GET /api/user/messages/unread-count` SHALL 不再计入该已滑出公告
- **AND** 响应仅包含 `announcement` 与 `total`，且不大于窗口内当前可见有效已发布公告数

#### Scenario: 窗口内已过期与已撤销公告保留受控占位且不计未读
- **WHEN** 位于用户 100 条保留窗口内的公告已撤销，或已达到/超过 `expires_at`（即使后台过期任务尚未运行）
- **THEN** 收件箱列表与详情 SHALL 展示该条目的受控元数据及 `revoked`/`expired` 状态，且 `body_html` 为空字符串
- **AND** 该条目 SHALL NOT 计入 `GET /api/user/messages/unread-count` 的未读数

#### Scenario: 新入组成员历史公告默认已读
- **WHEN** 用户在公告 `publish_at` 之后加入目标组织并查询收件箱
- **THEN** 该公告在窗口内可见，但其首次初始化状态 SHALL 为已读且不计入未读总数

#### Scenario: 用户侧不可删除收件箱消息
- **WHEN** 客户端请求已移除的 `DELETE /api/user/messages/:id/inbox`
- **THEN** 系统 SHALL NOT 提供用户主动删除收件箱消息的能力

### Requirement: 消息撤销

系统 SHALL 仅通过管理员入口 `POST /api/admin/announcements/:id/revoke`（权限码 `admin.messages.revoke.all`）撤销状态为 `published` 的通知公告：超级管理员（数据范围 `all`）可跨组织撤销任意已发布公告；组织管理员仅可撤销位于其管辖组织及子组织范围内且**由本人发布**的公告，不得撤销其他管理员发布的公告。撤销 SHALL 保留消息主体、操作者、撤销时间和审计事实，隐藏收件人可读正文，并同事务递增聚合版本及产生 `MessageRevoked` Outbox 刷新事件。系统 SHALL NOT 开放普通用户撤销路由 `POST /api/user/messages/:id/revoke` 或原 `POST /api/admin/messages/:id/revoke`。

#### Scenario: 公告发布者与超级管理员撤销公告
- **WHEN** 具备 `admin.messages.revoke.all` 的公告发布者在其管辖范围内撤销本人已发布公告，或超级管理员跨组织撤销任意已发布公告
- **THEN** 系统 SHALL 将公告状态转为 `revoked`、写入 `MessageRevoked` Outbox 事件并记录审计元数据
- **AND** 用户收件箱读取该公告时 SHALL 仅获得空 `body_html` 受控占位

#### Scenario: 组织管理员不可撤销他人发布的公告
- **WHEN** 非全量范围的组织管理员尝试撤销同组织或子组织内由其他管理员发布的公告
- **THEN** 系统 SHALL 拒绝操作并返回 `403 MSG_PERMISSION_DENIED`
- **AND** 公告状态、正文与聚合版本 SHALL 保持不变

### Requirement: 内容、图片和外链安全

系统 SHALL 只持久化通过安全策略的清洗 HTML，不持久化原始 Markdown。消息图片使用专用临时用途、15 分钟绑定期和 JPEG/PNG/WebP 完整校验；图片上传入口 SHALL 仅面向具备 `admin.messages.announcement.manage` 权限的管理员（`POST /api/admin/messages/images`），不再开放普通用户上传入口 `POST /api/user/messages/images`。图片读取（`GET /api/user/messages/:id/images/:image_id`）SHALL 仅在关联公告位于用户 100 条收件箱保留窗口内且有效状态为 `published` 时放行；普通文件入口不得暴露消息图片。外链代理只允许 HTTPS 公网目标，拒绝私网、环回、云元数据、不受控重定向、超时、超大响应和 MIME 不匹配。

#### Scenario: 仅管理员可上传消息图片且读取受窗口与状态约束
- **WHEN** 具备公告管理权限的管理员通过 `POST /api/admin/messages/images` 上传合规图片并绑定至公告，用户读取该公告图片
- **THEN** 仅当公告位于该用户 100 条收件箱保留窗口内且有效状态为 `published` 时系统 SHALL 返回图片
- **AND** 当公告已过期、已撤销、滑出 100 条窗口或用户不再符合动态受众时，系统 SHALL 拒绝返回图片

### Requirement: 通知投影 Contract

未来通知 Consumer SHALL 通过最小 Messaging Projection Contract 查询当前可发送且未读的通知公告投递投影。系统 SHALL 仅允许 `announcement` 的 `published` 事件触发投递投影；查询动态受众时 SHALL 跳过已读用户、停用用户、已过期/已撤销公告以及该公告已滑出其 100 条收件箱保留窗口的用户。RabbitMQ 事件不得携带正文、邮箱、手机号或静态受众快照。

#### Scenario: 仅通知公告发布事件返回未读且在窗口内的投影
- **WHEN** 未来通知 Consumer 携带 `MessagePublished` 事件请求可发送投影
- **THEN** 系统 SHALL 仅返回当前启用、符合动态受众、公告位于其 100 条保留窗口内且尚未阅读的收件人投影
- **AND** 非 `MessagePublished` 事件或非 `published`/已过期公告 SHALL 返回空集合
