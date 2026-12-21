# internal-messaging Specification

## Purpose

内部消息模块负责管理员通知公告、组织级消息分类、动态受众、100 条收件箱保留窗口、已读状态、撤销边界和 RabbitMQ 异步刷新事件。MySQL 是事实来源；RabbitMQ 只传递最小领域事件；WebSocket 只向已认证客户端提供刷新提示。
## Requirements
### Requirement: 通知公告管理

具备 `admin.messages.announcement.manage` 权限和按该权限码由角色绑定求得组织数据范围的管理员 SHALL 能以**通知公告（Announcement）**作为唯一内部消息形态，面向组织、角色或全体用户创建并管理 `draft`、`scheduled`、`published`、`expired` 和 `revoked` 生命周期。仅持有单组织 `org` 绑定时作用域严格限于绑定组织本身，不得二次展开其下级子组织；仅持有 `org_tree` 或 `global` 绑定时才覆盖对应子树或全量组织。创建公告默认进入 `draft`，亦可通过可选 `publish_mode`（`draft`、`immediate`、`scheduled`）原子创建目标状态，或对草稿通过显式发布动作完成立即发布与定时发布；每个目标组织 SHALL 创建独立公告副本、分类绑定和动态受众规则；跨组织重叠用户的副本、已读状态和 Outbox 事件不得去重。任一目标组织缺少有效分类或副本写入失败 SHALL 回滚整批事务。系统 SHALL NOT 提供独立的管理员群发路由（`GET /api/admin/messages`、`POST /api/admin/messages/broadcast`）或 `admin.messages.broadcast.manage` 权限码，且 SHALL NOT 提供用户间一对一私信或普通用户发消息能力（移除 `POST /api/user/messages/private`、`DELETE /api/user/messages/:id/inbox`、`POST /api/user/messages/:id/revoke`、`POST /api/user/messages/images`）。

#### Scenario: 多组织公告副本原子创建
- **WHEN** 具备权限和范围的管理员向多个目标组织创建通知公告
- **THEN** 系统 SHALL 为每个目标组织创建独立公告副本（省略 `publish_mode` 时默认状态为 `draft`）与动态受众规则
- **AND** 若任一目标组织缺少对应启用分类或写入失败，系统 SHALL 回滚整批事务而不留下部分副本

#### Scenario: 显式立即发布与定时发布
- **WHEN** 管理员对 `draft` 公告调用显式发布接口
- **THEN** 未设置未来 `publish_at` 时系统 SHALL 将其转为 `published` 并同事务写入 `MessagePublished` Outbox 事件
- **AND** 设置未来 `publish_at` 时系统 SHALL 将其转为 `scheduled` 等待到期发布

#### Scenario: 已移除群发入口不再暴露
- **WHEN** 客户端请求原群发路由 `GET /api/admin/messages` 或 `POST /api/admin/messages/broadcast`
- **THEN** 系统 SHALL NOT 注册或开放这些路由，且 Route Catalog 与权限同步 SHALL NOT 声明 `admin.messages.broadcast.manage`

### Requirement: 组织分类

系统 SHALL 提供组织级消息分类的创建、修改、停用和删除。编码只在同一组织内唯一；已引用分类可停用但不可删除；管理员的管辖组织按 `admin.messages.category.manage` 权限码由角色绑定精确求解（`org` 仅限本组织，`org_tree` 覆盖子树，`global` / 活跃 `admin(global, 0)` 可跨组织管理），消息模块不得对已求解的组织范围再做重复后代展开；系统不得预置默认分类。

#### Scenario: 消息分类约束
- **WHEN** 管理员创建、修改或删除消息分类
- **THEN** 系统 SHALL 执行按 `admin.messages.category.manage` 求解的精确组织范围、编码唯一和已引用分类保护规则
- **AND** 仅对父组织持有单组织 `org` 绑定时，系统 SHALL 拒绝管理其下级子组织的分类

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

系统 SHALL 仅通过管理员入口 `POST /api/admin/announcements/:id/revoke`（权限码 `admin.messages.revoke.all`）撤销状态为 `published` 的通知公告：在 `admin.messages.revoke.all` 权限码下具备全量作用域（`scope.All`，即活跃 `admin(global, 0)` 或对应 `global` 绑定）的管理员可跨组织撤销任意已发布公告；受限组织管理员仅可撤销位于其在 `admin.messages.revoke.all` 权限码下精确求得组织范围（单组织 `org` 不得二次展开子组织）内且**由本人发布**的公告，不得撤销其他管理员发布的公告。撤销 SHALL 保留消息主体、操作者、撤销时间和审计事实，隐藏收件人可读正文，并同事务递增聚合版本及产生 `MessageRevoked` Outbox 刷新事件。系统 SHALL NOT 开放普通用户撤销路由 `POST /api/user/messages/:id/revoke` 或原 `POST /api/admin/messages/:id/revoke`。

#### Scenario: 公告发布者与全量作用域管理员撤销公告
- **WHEN** 具备 `admin.messages.revoke.all` 的公告发布者在其精确管辖组织范围内撤销本人已发布公告，或对该权限码具备全量作用域的管理员跨组织撤销任意已发布公告
- **THEN** 系统 SHALL 将公告状态转为 `revoked`、写入 `MessageRevoked` Outbox 事件并记录审计元数据
- **AND** 用户收件箱读取该公告时 SHALL 仅获得空 `body_html` 受控占位

#### Scenario: 受限组织管理员不可撤销他人发布或非管辖子组织的公告
- **WHEN** 非全量范围的组织管理员尝试撤销他人发布的公告，或仅持单组织 `org` 绑定却尝试撤销下级子组织的公告
- **THEN** 系统 SHALL 拒绝操作（他人公告返回 `403 MSG_PERMISSION_DENIED`，超出组织作用域返回 `403 MSG_SCOPE_DENIED`）
- **AND** 公告状态、正文与聚合版本 SHALL 保持不变

### Requirement: 内容、图片和外链安全

系统 SHALL 只持久化通过安全策略的清洗 HTML，不持久化原始 Markdown。消息图片使用专用临时用途、15 分钟绑定期和 JPEG/PNG/WebP 完整校验；图片上传入口 SHALL 仅面向具备 `admin.messages.announcement.manage` 权限的管理员（`POST /api/admin/messages/images`），不再开放普通用户上传入口 `POST /api/user/messages/images`。图片读取（`GET /api/user/messages/:id/images/:image_id`）SHALL 仅在关联公告位于用户 100 条收件箱保留窗口内且有效状态为 `published` 时放行；普通文件入口不得暴露消息图片。外链代理只允许 HTTPS 公网目标，拒绝私网、环回、云元数据、不受控重定向、超时、超大响应和 MIME 不匹配。

#### Scenario: 仅管理员可上传消息图片且读取受窗口与状态约束
- **WHEN** 具备公告管理权限的管理员通过 `POST /api/admin/messages/images` 上传合规图片并绑定至公告，用户读取该公告图片
- **THEN** 仅当公告位于该用户 100 条收件箱保留窗口内且有效状态为 `published` 时系统 SHALL 返回图片
- **AND** 当公告已过期、已撤销、滑出 100 条窗口或用户不再符合动态受众时，系统 SHALL 拒绝返回图片

### Requirement: WebSocket 刷新提示

系统 SHALL 通过一次性、60 秒有效且只存储摘要的 WebSocket ticket 建立已认证 Gateway。ticket SHALL 是 `GET /api/user/messages/ws` 握手升级的唯一身份凭据：该路由 SHALL 使用现有 `Public` 访问等级，不经过统一 Bearer 中间件，但 Handler SHALL 原子消费 ticket 并取得绑定用户；`Public` 不代表匿名。签发 ticket 的 `POST /api/user/messages/ws-ticket` 仍 SHALL 要求已认证 Bearer。升级 SHALL 校验精确的可信 Origin，并重新检查 ticket 绑定用户仍处于启用状态。刷新 payload 只包含事件 ID、游标、消息副本引用和用户引用，不得包含正文、HTML、图片、URL 或 Token。Gateway SHALL 支持 24 小时 Redis Stream 游标恢复、事件 ID 幂等和超窗全量刷新控制事件；慢连接关闭不得删除 MySQL 事实或恢复事件。

#### Scenario: 有效 ticket 升级
- **WHEN** 已认证用户申请一次性 ticket，并使用该 ticket 从可信 Origin 发起 WebSocket 升级
- **THEN** 系统 SHALL 原子消费 ticket、绑定 ticket 所属用户并返回 `101 Switching Protocols`
- **AND** 连接 SHALL NOT 要求浏览器提供 `Authorization` header

#### Scenario: 无效、过期或已消费 ticket
- **WHEN** 客户端使用不存在、已过期、已消费或属于其他用户的 ticket 发起升级
- **THEN** 系统 SHALL 在协议升级前返回 `401 MSG_WS_TICKET_INVALID`
- **AND** Redis ticket 不存在 SHALL NOT 被归类为内部错误或返回 500

#### Scenario: 不可信 Origin 或停用用户
- **WHEN** 升级请求来自非 `browser_session.origin` 的 Origin，或 ticket 所属用户已被停用
- **THEN** 系统 SHALL 拒绝升级且不建立 WebSocket 连接
- **AND** 不得以匿名方式继续连接

#### Scenario: 收件箱刷新提示
- **WHEN** 消息状态变化导致收件箱可能变化
- **THEN** 系统 SHALL 向已认证客户端提供不含正文的可恢复刷新提示

#### Scenario: 断线恢复
- **WHEN** 客户端携带最后游标重新申请 ticket 并升级
- **THEN** 系统 SHALL 按当前用户可见范围补发 24 小时内的事件
- **AND** 重复事件 SHALL 保持幂等

### Requirement: RabbitMQ Outbox 事件

消息事实 SHALL 与最小领域事件在同一事务写入 MySQL Outbox。Outbox Worker SHALL 使用 Publisher Confirm、30 秒租约和 `FOR UPDATE SKIP LOCKED` 的短事务；确认超时、连接失败或 Broker 拒绝按五级 `1/2/4/8/16` 秒重试，第五次失败进入死信。事件按消息副本的 `aggregate_version` 严格发布，死信 Outbox 只能由在 `admin.messages.outbox.replay` 权限码下具备全量作用域（`scope.All`）的管理员入口按原事件身份重放。

#### Scenario: Outbox 事件可靠发布
- **WHEN** 消息事实提交后投递系统暂时不可用
- **THEN** 系统 SHALL 保留 Outbox 事实并按受控次数重试，最终失败进入死信

### Requirement: 消费快照、幂等和 Consumer DLQ

竞争 Consumer SHALL 使用 `prefetch=1`、事件消费幂等记录、30 秒可续租租约和单调 `snapshot_fence`；首次处理动态受众时以不超过 500 用户的批次固化不超过 100,000 用户完整快照。快照未完成或围栏丢失时不得写 Redis Stream 或 ACK；容量超限不得写部分快照并须重新计算。Redis Stream 写入使用原子事件去重；迟到旧聚合版本 SHALL 标记 `superseded`，不得倒置刷新。

终态失败 SHALL 进入 Consumer DLQ Recorder；Recorder 先持久化唯一 `(consumer_name,event_id)` 投影再 ACK。投影重放持有 30 秒租约，Confirm 成功为 `replayed`，失败恢复 `pending`；同一事件再次第五次失败 SHALL 复用投影并递增 `replay_cycle`。在 `admin.messages.dead-letter.manage` 权限码下具备全量作用域（`scope.All`）的管理员通过受保护入口查询、重放或丢弃投影；Recorder 告警队列只能由受限运维工具或 RabbitMQ Management 处置。

#### Scenario: Consumer 死信处置
- **WHEN** 事件处理超过受控重试上限
- **THEN** 系统 SHALL 先持久化唯一死信投影再确认原消息，并支持受保护重放

### Requirement: 通知投影 Contract

未来通知 Consumer SHALL 通过最小 Messaging Projection Contract 查询当前可发送且未读的通知公告投递投影。系统 SHALL 仅允许 `announcement` 的 `published` 事件触发投递投影；查询动态受众时 SHALL 跳过已读用户、停用用户、已过期/已撤销公告以及该公告已滑出其 100 条收件箱保留窗口的用户。RabbitMQ 事件不得携带正文、邮箱、手机号或静态受众快照。

#### Scenario: 仅通知公告发布事件返回未读且在窗口内的投影
- **WHEN** 未来通知 Consumer 携带 `MessagePublished` 事件请求可发送投影
- **THEN** 系统 SHALL 仅返回当前启用、符合动态受众、公告位于其 100 条保留窗口内且尚未阅读的收件人投影
- **AND** 非 `MessagePublished` 事件或非 `published`/已过期公告 SHALL 返回空集合

### Requirement: 错误、审计和就绪边界

消息 HTTP 入口 SHALL 使用四字段 JSON envelope 和稳定 `MSG_*` 错误码；Route Catalog、API Metadata、权限同步和 OpenAPI SHALL 使用同一份已校验快照。关键消息操作、权限拒绝、Outbox/Consumer/DLQ 处置 SHALL 写入受控审计或运行日志；日志不得写入正文、HTML、图片、外链 URL、Token、凭据或基础设施原始错误。`/api/ready` 只表达进程和 RabbitMQ/Outbox 就绪状态，不承担 Consumer DLQ 告警。

#### Scenario: 消息错误与审计
- **WHEN** 消息 HTTP 操作成功或被拒绝
- **THEN** 系统 SHALL 返回稳定错误契约并记录受控审计或运行元数据

### Requirement: 已验证邮箱通知渠道

Identity SHALL expose a minimal verified-email notification projection to Messaging. It SHALL return only the current `email` when `email_verified_at` is set; an unverified current address or `pending_email` SHALL never be returned as a deliverable destination. A verified user changing address SHALL continue using the old verified address while `pending_email` is present, and confirmation SHALL atomically promote the pending address before the projection switches. An unverified user's direct replacement SHALL not create a deliverable old-address destination. Existing email normalization and uniqueness rules remain authoritative; phone, SMS and notification preferences are outside this Contract.

#### Scenario: 已验证邮箱通知渠道
- **WHEN** Messaging 查询用户外部通知渠道
- **THEN** Identity SHALL 仅提供当前已验证邮箱，不提供未验证或待验证地址

### Requirement: 消息长度上限来自配置

系统 SHALL 从 `messaging.max_title_runes` 与 `messaging.max_body_runes`
读取消息标题与正文的长度上限，SHALL NOT 使用与配置无关的硬编码值。

具体地：

- 标题 SHALL 按 Unicode 字符数计数，上限取自 `max_title_runes`。
- Markdown 正文 SHALL 按 Unicode 字符数计数，上限取自 `max_body_runes`。
- 默认值 SHALL 为标题 100、正文 20,000，与既往行为一致。
- 配置值为 `0` SHALL 视为"未配置"，取上述默认值；
  配置值为负数或高于上限 SHALL 在配置加载阶段失败。
- 校验 SHALL 在领域层执行，且领域层 SHALL NOT 依赖配置模块；
  上限 SHALL 以值的形式由应用层传入。
- 超出上限时系统 SHALL 返回稳定错误码 `MSG_TITLE_TOO_LONG`
  或 `MSG_BODY_TOO_LONG`。
- 清洗后 HTML 的 128 KiB 上限 SHALL 保持独立且不可通过配置调整。

#### Scenario: 默认配置下的长度边界

- **WHEN** 应用以默认配置启动（`max_title_runes = 100`、`max_body_runes = 20000`）
- **AND** 提交恰好 100 个 Unicode 字符的标题与恰好 20,000 个 Unicode 字符的正文
- **THEN** 系统 SHALL 接受并完成编译

#### Scenario: 默认配置下超出标题上限

- **WHEN** 应用以默认配置启动
- **AND** 提交 101 个 Unicode 字符的标题
- **THEN** 系统 SHALL 拒绝并返回 `MSG_TITLE_TOO_LONG`

#### Scenario: 默认配置下超出正文上限

- **WHEN** 应用以默认配置启动
- **AND** 提交 20,001 个 Unicode 字符的 Markdown 正文
- **THEN** 系统 SHALL 拒绝并返回 `MSG_BODY_TOO_LONG`

#### Scenario: 自定义上限生效

- **WHEN** 配置 `max_title_runes` 为 120 且 `max_body_runes` 为 25000
- **AND** 提交 120 个 Unicode 字符的标题与 25,000 个 Unicode 字符的正文
- **THEN** 系统 SHALL 接受并完成编译

#### Scenario: 长度按 Unicode 字符而非字节计数

- **WHEN** 提交由多字节字符组成的标题或正文
- **THEN** 系统 SHALL 按 Unicode 字符数判定是否超限
- **AND** 系统 SHALL NOT 按字节长度判定

#### Scenario: 清洗后 HTML 上限不可配置

- **WHEN** 消息正文通过长度校验但清洗后 HTML 超过 128 KiB
- **THEN** 系统 SHALL 拒绝并返回 `MSG_HTML_TOO_LARGE`
- **AND** 该上限 SHALL NOT 受 `max_body_runes` 配置影响

#### Scenario: 非法上限配置被拒绝

- **WHEN** 配置的 `max_title_runes` 或 `max_body_runes` 为负数或高于允许上限
- **THEN** 系统 SHALL 在配置加载阶段失败
- **AND** 系统 SHALL NOT 以静默默认值继续启动

#### Scenario: 未配置的上限取默认值

- **WHEN** 配置的 `max_title_runes` 或 `max_body_runes` 为 `0` 或该键缺失
- **THEN** 系统 SHALL 使用默认值（标题 100、正文 20,000）
- **AND** 系统 SHALL NOT 在配置加载阶段失败


### Requirement: 消息周期维护调度

App SHALL 在迁移成功后注册唯一 `messaging-cleanup` 后台任务，启动立即执行一轮，整轮完成后等待一小时再运行下一轮；同一进程 SHALL NOT 重叠执行。每轮 SHALL 使用统一 UTC 资格判断时间，在15分钟父超时内先运行既有受众快照清理和终态 Consumer 死信清理，再顺序运行图片清理、公告发布、公告过期。既有两项各最多30秒，C5三项各最多5分钟，均受父取消约束，不保证后项获得完整时间预算。

系统 SHALL 保留既有快照到期及终态死信30天清理规则和各500条上限；子项失败不阻止后项，父取消后 SHALL 停止启动新子项。迁移本身 SHALL NOT 执行存储清理。

#### Scenario: 启动处理到期存量
- **WHEN** 迁移成功且应用后台任务开始运行
- **THEN** 系统 SHALL 立即执行一轮维护并允许处理历史到期数据
- **AND** 系统 SHALL NOT 以启动时间水位排除历史数据
- **AND** 一轮结束后 SHALL 等待一小时，不承诺整点执行

#### Scenario: 子任务失败隔离
- **WHEN** 图片清理失败或其子 context 超时但父 context 仍有效
- **THEN** 系统 SHALL 记录图片任务结果并继续公告任务
- **AND** 已提交的数据库变更 SHALL 保留

#### Scenario: 整轮取消
- **WHEN** 父 context 到期或应用关闭
- **THEN** 系统 SHALL 取消当前工作并将尚未启动的任务记录为 skipped
- **AND** 系统 SHALL NOT 启动重叠轮次或无取消的后台补偿

#### Scenario: 原有清理继续执行
- **WHEN** C5 接入维护任务，包括启动时未配置 RabbitMQ 的部署
- **THEN** 系统 SHALL 保留并执行既有两项数据库保留期清理
- **AND** 系统 SHALL NOT 将 pending Outbox 或 pending Consumer 死信当作终态历史数据删除

### Requirement: 消息维护批量配置与推进

系统 SHALL 在配置加载阶段读取 `messaging.cleanup_batch_size`，缺省或0取100，1–1000有效，负数或超界启动失败。每次查询及每类C5任务单轮尝试数量 SHALL 不超过该值；图片新登记与到期重试 SHALL 共享图片额度，发布与过期额度相互独立。冲突和失败同样消耗额度，不以成功数量决定是否继续扫描。

候选 SHALL 在数据库内过滤资格、按ID升序有界查询，不改变管理列表排序、分页或total。系统 SHALL 为各候选类别跨轮保存进程内游标与固定扫描上界，已尝试的成功/失败/冲突均推进游标，到扫描尾部再回绕。重启 SHALL 允许重置游标，不承诺跨任意重启的持久公平性。

#### Scenario: 批量默认与非法配置
- **WHEN** 配置缺失或为0
- **THEN** 每类C5任务 SHALL 使用100条额度
- **AND** 负数或大于1000 SHALL 在Load时失败，不以默认值掩盖非法输入

#### Scenario: 有界且独立的任务额度
- **WHEN** 三类任务均有超过N条到期记录且cleanup_batch_size为N
- **THEN** 每类任务 SHALL 最多尝试N个对象或组织副本
- **AND** 图片失败 SHALL NOT 挤占公告发布或公告过期额度
- **AND** 图片首次登记与重试总尝试 SHALL 不超过N

#### Scenario: 坏记录不持续占满前页
- **WHEN** 低ID候选持续失败且进程持续运行
- **THEN** 系统 SHALL 在后续轮次从已尝试ID之后继续至固定扫描上界，再回绕
- **AND** 后续合格记录 SHALL 获得尝试机会，不因每轮从头只取失败前页而永久饥饿

#### Scenario: 新登记与重试均获机会
- **WHEN** 图片新候选与到期重试同时积压
- **THEN** 系统 SHALL 在同一N额度内给两者处理机会；N为1时跨轮交替优先
- **AND** 一侧为空时另一侧 SHALL 能使用剩余额度
- **AND** 同一图片首次尝试后 SHALL NOT 当轮再次作为重试处理

### Requirement: 到期公告副本原子转换

系统 SHALL 按组织副本独立事务推进公告，保持状态、aggregate_version和既有Outbox事件的原子性。发布只选择scheduled且publish_at<=now、expires_at为空或>now的公告；过期选择expires_at<=now的published公告，以及publish_at<=now且已到期的scheduled公告。已错过有效期的scheduled SHALL 直接变为expired，仅产生MessageExpired，不补MessagePublished。

每个成功副本 SHALL 递增一次聚合版本并生成对应最小事件；系统 SHALL NOT 聚合多个组织副本回滚、合并跨组织事件或只写状态不写事件。CAS冲突 SHALL 作为本次未提交跳过，其他单条错误记录并继续，不建立公告失败表。

#### Scenario: 到期公告正常发布
- **WHEN** scheduled公告到达publish_at且尚未达到expires_at
- **THEN** 系统 SHALL 在单副本事务中写入published、新聚合版本和MessagePublished Outbox
- **AND** 系统 SHALL 沿用既有投递链路，不等待Broker确认

#### Scenario: 停机后已错过有效期
- **WHEN** scheduled公告的publish_at和expires_at均不晚于本轮now
- **THEN** 过期任务 SHALL 将该副本直接转为expired并写MessageExpired
- **AND** 发布任务 SHALL NOT 为其产生MessagePublished

#### Scenario: 已发布公告到期
- **WHEN** published公告的expires_at<=now
- **THEN** 过期任务 SHALL 在同一副本事务中写expired状态、版本及MessageExpired

#### Scenario: 并发修改或事件插入失败
- **WHEN** 当前副本CAS冲突或Outbox插入失败
- **THEN** 本次尝试 SHALL NOT 留下无对应事件的新状态
- **AND** CAS冲突 SHALL NOT 被统计为成功发布
- **AND** 其他组织副本 SHALL 继续处理，已成功副本不回滚

### Requirement: 自动公告发布的 Broker 配置边界

自动发布 SHALL 仅受启动时RabbitMQ是否配置的门控，不受瞬时连接健康门控。未配置时 SHALL 跳过自动发布并记录rabbitmq_not_configured，不额外查询待发布数量；图片和公告过期 SHALL 仍运行。配置变更 SHALL 经重启生效，不热创建publisher。

已配置但连接失败时，C5 SHALL 继续提交公告与Outbox，沿用既有有限重试和dead规则；Outbox dead SHALL NOT 回滚公告或自动重新发布。系统 SHALL 复用现有受保护Outbox重放入口和原事件身份，不新增恢复控制面。

#### Scenario: 启动未配置 RabbitMQ
- **WHEN** 应用启动未配置RabbitMQ
- **THEN** 自动发布 SHALL 每轮跳过并记录一次配置原因，计数为0
- **AND** 图片清理与公告过期 SHALL 继续运行，过期事件允许保留在pending Outbox

#### Scenario: 已配置但临时断连
- **WHEN** RabbitMQ已配置但连接不可用
- **THEN** 公告状态转换 SHALL 不等待连接恢复
- **AND** 事件 SHALL 交给既有Outbox有限重试，dead不会因网络恢复自动重放

#### Scenario: 人工重放原 Outbox
- **WHEN** 事件已dead且具备既有超级管理员范围和重放权限的操作者请求恢复
- **THEN** 系统 SHALL 通过既有 `/api/admin/message-outboxes/:id/replay` 重置原Outbox
- **AND** C5 SHALL NOT 回滚公告、创建第二个发布事件或新增API

### Requirement: 收件箱展示元数据
用户侧收件箱列表接口（`GET /api/user/messages`）与单条公告详情接口（`GET /api/user/messages/:id`）返回的 `MessageDTO` SHALL 向后兼容新增只读展示字段：`category_name`、`organization_name` 与 `image_ids`。`category_name` 与 `organization_name` SHALL 反映对应分类与组织的当前名称；`image_ids` SHALL 仅在公告有效状态为 `published`（含尚未过期）时返回已绑定至该公告 `logical_id`、通过校验且未进入删除清理队列的有效图片 ID 升序列表，不得暴露对象存储 bucket、object 路径、预签名 URL 或凭证。

#### Scenario: 已发布公告附带展示元数据与有序附件图片 ID
- **WHEN** 已认证用户通过 `GET /api/user/messages` 或 `GET /api/user/messages/:id` 查询位于其 100 条收件箱保留窗口内且有效状态为 `published` 的公告
- **THEN** 响应中的 `MessageDTO` SHALL 包含该公告对应的 `category_name` 与 `organization_name`
- **AND** 若该公告绑定了已验证的有效消息图片，`image_ids` SHALL 按图片 ID 升序返回全部有效图片 ID；无绑定图片时 `image_ids` 为空或省略
- **AND** 响应 SHALL NOT 包含对象存储路径、bucket 名称、预签名地址或任何访问凭据

#### Scenario: 已过期与已撤销公告隐藏附件图片 ID
- **WHEN** 已认证用户查询位于 100 条保留窗口内、有效状态为 `expired`（含 `expires_at <= now` 的公告）或 `revoked` 的公告列表或详情
- **THEN** 响应 SHALL 保留 `category_name`、`organization_name` 与受控状态元数据，并将 `body_html` 返回为空字符串
- **AND** 响应 SHALL NOT 返回 `image_ids`（`image_ids` 必须为空或省略），与 `GET /api/user/messages/:id/images/:image_id` 的拒绝读取策略保持一致

#### Scenario: 展示元数据缺失时优雅降级
- **WHEN** 某条可见公告关联的分类或组织名称记录缺失，或批量查询未返回对应名称
- **THEN** 系统 SHALL 仍正常返回公告基础字段、`category_id` 与 `organization_id`
- **AND** 缺失的名称字段置为空字符串，不因展示元数据缺失阻断收件箱列表或详情查询

### Requirement: 用户侧消息分类只读查询
系统 SHALL 提供已认证只读路由 `GET /api/user/messages/categories`（访问等级为 `routecatalog.Authenticated`），用于返回当前登录用户在收件箱中可筛选的消息分类列表，不要求管理员权限码（如 `admin.messages.category.manage`）。返回集合 SHALL 包含当前用户所属组织的全部已启用分类，以及虽已停用但仍被用户当前 100 条收件箱保留窗口内公告引用的分类；每条分类项 SHALL 附带 `organization_name` 并按 `(organization_id ASC, sort ASC, id ASC)` 稳定排序。

#### Scenario: 普通登录用户无需管理权限查询所属组织分类
- **WHEN** 仅持有普通登录态、未具备 `admin.messages.category.manage` 权限的已认证用户请求 `GET /api/user/messages/categories`
- **THEN** 系统 SHALL 返回 HTTP `200` 及当前用户所属组织下已启用的消息分类列表与 `total`
- **AND** 系统 SHALL NOT 暴露用户未加入组织的消息分类

#### Scenario: 已停用但仍在 100 条保留窗口内被引用的分类保持可筛选
- **WHEN** 管理员停用某组织下已有公告引用的分类，且该公告仍位于用户 100 条收件箱保留窗口内
- **THEN** `GET /api/user/messages/categories` SHALL 仍包含该分类（其 `enabled` 字段反映真实状态 `false`），确保用户可按该分类筛选历史可见公告
- **AND** 若某已停用分类未被用户当前 100 条窗口内任何公告引用，系统 SHALL NOT 在结果中返回该分类

#### Scenario: 跨组织重名分类附带组织名称
- **WHEN** 用户同时加入多个组织，且不同组织存在同名消息分类
- **THEN** `GET /api/user/messages/categories` 返回的每条分类项 SHALL 包含 `organization_id` 与 `organization_name`，使前端下拉筛选能够清晰区分来源组织

#### Scenario: 无所属组织用户返回空分类列表
- **WHEN** 已认证用户当前未加入任何组织并请求 `GET /api/user/messages/categories`
- **THEN** 系统 SHALL 返回 HTTP `200` 及 `items: []`、`total: 0`

### Requirement: 管理端公告展示元数据、批次筛查与全状态附件读取
管理端公告列表接口（`GET /api/admin/announcements`）与详情接口（`GET /api/admin/announcements/:id`）SHALL 向后兼容补齐只读展示元数据：`organization_name`、`category_name`、`category_code`、`sender_name`、`image_ids` 与 `audiences`（每条受众包含 `organization_id`、`type`，角色受众附带 `role_id` 与 `role_name`）。管理端列表与详情 SHALL 对全部生命周期状态（`draft`、`scheduled`、`published`、`expired`、`revoked`）完整返回清洗后的 `body_html` 及该公告 `logical_id` 关联的有效已绑图片 ID 升序列表，不得影响用户侧收件箱对 `expired`/`revoked` 公告隐藏正文与图片的约束。`GET /api/admin/announcements` SHALL 支持按 `logical_id` 精确筛选同批次兄弟副本，并支持受管理员组织数据范围约束的 `organization_id` 筛选。系统 SHALL 新增管理端图片读取接口 `GET /api/admin/announcements/:id/images/:image_id`（权限码 `admin.messages.announcement.manage`），按组织管辖范围鉴权并对全状态公告返回已绑定的合规图片二进制流，响应头包含 `X-Content-Type-Options: nosniff` 与 `Cache-Control: private, no-store`，不得暴露对象存储路径或凭据。

#### Scenario: 管理端列表与详情返回完整展示元数据与受众清单
- **WHEN** 具备 `admin.messages.announcement.manage` 权限的管理员请求 `GET /api/admin/announcements` 或 `GET /api/admin/announcements/:id`
- **THEN** 响应中的每条公告副本 SHALL 包含对应的 `organization_name`、`category_name`、`category_code`、`sender_name`、`audiences` 与有序 `image_ids`
- **AND** 若某条关联组织、分类、角色或发布者显示名记录缺失，系统 SHALL 优雅降级为空字符串而不阻断查询

#### Scenario: 管理端按同批次 logical_id 与组织范围筛选副本
- **WHEN** 管理员在 `GET /api/admin/announcements` 传入 `logical_id` 或位于其管辖范围内的 `organization_id`
- **THEN** 系统 SHALL 仅返回管理员管辖范围内匹配该 `logical_id` 或 `organization_id` 的公告副本及准确分页总数
- **AND** 当传入的 `organization_id` 超出当前管理员管辖范围时，系统 SHALL 拒绝请求并返回 `403 MSG_SCOPE_DENIED`

#### Scenario: 管理端全状态可读正文与已绑附件图片且不放宽用户端限制
- **WHEN** 具备 `admin.messages.announcement.manage` 且在管辖范围内的管理员请求 `draft`、`scheduled`、`expired` 或 `revoked` 公告的 `GET /api/admin/announcements/:id` 及 `GET /api/admin/announcements/:id/images/:image_id`
- **THEN** 管理端详情 SHALL 返回完整的 `body_html` 与 `image_ids`
- **AND** 管理端读图接口 SHALL 返回 `200` 图片二进制流并附带 `X-Content-Type-Options: nosniff` 与 `Cache-Control: private, no-store`
- **AND** 用户侧 `GET /api/user/messages/:id` 与 `GET /api/user/messages/:id/images/:image_id` 对 `expired`/`revoked` 公告 SHALL 继续隐藏正文并拒绝读取图片

#### Scenario: 越权读取非管辖组织公告图片被拒绝
- **WHEN** 管理员请求不属于其管辖组织的公告图片 `GET /api/admin/announcements/:id/images/:image_id`，或请求未绑定到该公告 `logical_id` 的图片 ID
- **THEN** 超出组织范围时系统 SHALL 返回 `403 MSG_SCOPE_DENIED`
- **AND** 图片未绑定该公告或不存在时系统 SHALL 返回 `404 MSG_NOT_FOUND`

### Requirement: 管理端公告与分类表单选项只读查询
系统 SHALL 提供只读选项路由 `GET /api/admin/announcements/options`（权限码 `admin.messages.announcement.manage`），按 `admin.messages.announcement.manage` 权限码求得的作用域返回当前管理员是否具备全量组织范围（`all_organizations`，对应 `scope.All`）、其精确可管辖组织清单、可用于受众配置的可选启用角色清单以及管辖组织下的已启用消息分类清单（附带 `organization_name`），不要求调用方额外具备组织管理、角色管理或消息分类管理权限。系统 SHALL 另提供只读选项路由 `GET /api/admin/message-categories/options`（权限码 `admin.messages.category.manage`），按 `admin.messages.category.manage` 权限码求得的作用域返回 `all_organizations` 与当前管理员精确可管辖组织清单，不要求调用方具备组织管理或公告管理权限。`GET /api/admin/message-categories` SHALL 在每条分类中返回 `organization_name`，并支持受管辖范围约束的 `organization_id` 筛选；`POST /api/admin/message-categories` 遇到同组织重复编码时 SHALL 返回 `409 MSG_STATE_CONFLICT`。

#### Scenario: 仅持公告管理权限的管理员获取表单受控选项
- **WHEN** 仅具备 `admin.messages.announcement.manage`（不具备组织、角色或分类管理权限）的管理员请求 `GET /api/admin/announcements/options`
- **THEN** 系统 SHALL 返回 HTTP `200`，包含准确的 `all_organizations` 布尔标记、仅限该管理员管辖范围的组织列表、启用态角色列表与管辖组织下的已启用分类列表
- **AND** 返回数据 SHALL NOT 泄露管辖范围外的组织或分类

#### Scenario: 仅持消息分类权限的管理员获取管辖组织选项并按组织筛选分类
- **WHEN** 仅具备 `admin.messages.category.manage` 的管理员请求 `GET /api/admin/message-categories/options` 与 `GET /api/admin/message-categories?organization_id=<id>`
- **THEN** 选项接口 SHALL 返回该管理员可管辖的组织列表
- **AND** 分类列表 SHALL 仅返回该管辖组织下的分类并附带 `organization_name`；若 `organization_id` 超出管辖范围则返回 `403 MSG_SCOPE_DENIED`

#### Scenario: 同组织重复创建同编码消息分类返回状态冲突
- **WHEN** 管理员通过 `POST /api/admin/message-categories` 在同一组织下提交已存在的 `code`
- **THEN** 系统 SHALL 拒绝写入并返回 `409 MSG_STATE_CONFLICT`，不得返回未分类 `500` 内部错误

### Requirement: 公告原子创建发布模式与未发布副本生命周期
`POST /api/admin/announcements` SHALL 向后兼容支持可选字段 `publish_mode`（`draft`、`immediate` 或 `scheduled`，省略时默认为 `draft`）：`draft` 保持创建草稿副本且不写 Outbox；`immediate` 在单事务内为全部目标组织创建状态为 `published`（`publish_at = now`）的副本并写入 `MessagePublished` Outbox 事件；`scheduled` 要求 `publish_at > now` 并在单事务内创建状态为 `scheduled` 的副本且不写 Outbox；任意目标组织缺少对应启用分类、时间非法或写入失败 SHALL 回滚整批事务。系统 SHALL 新增 `DELETE /api/admin/announcements/:id` 与 `POST /api/admin/announcements/:id/unschedule`（权限码 `admin.messages.announcement.manage` + 组织管辖校验），分别用于删除 `draft` 单副本及将 `scheduled` 单副本退回 `draft`。`POST /api/admin/announcements/:id/publish` SHALL 向后兼容支持可选布尔字段 `immediate`（默认 `false`），允许显式提前立即发布 `draft` 或 `scheduled` 副本，同时阻止未显式确认时把 `scheduled` 误提前外发。

#### Scenario: 多组织原子立即发布与缺分类整批回滚
- **WHEN** 管理员调用 `POST /api/admin/announcements` 并传入 `publish_mode: "immediate"` 及多个目标组织
- **THEN** 若全部目标组织均具备对应启用分类且 `expires_at`（如有）严格晚于当前时间，系统 SHALL 在同一事务中创建全部 `published` 副本及对应 `MessagePublished` Outbox 事件
- **AND** 若任一目标组织缺少该启用分类，系统 SHALL 整批回滚并返回 `422 MSG_CATEGORY_UNAVAILABLE`，不留下任何部分副本或 Outbox 事件

#### Scenario: 原子创建定时发布与非法发布模式或时间校验
- **WHEN** 管理员调用 `POST /api/admin/announcements` 传入 `publish_mode: "scheduled"`
- **THEN** 当 `publish_at` 晚于当前时间且 `expires_at`（如有）严格晚于 `publish_at` 时，系统 SHALL 原子创建 `scheduled` 副本且不写入 Outbox
- **AND** 当 `publish_at` 缺失、不晚于当前时间或 `expires_at` 不晚于 `publish_at` 时，系统 SHALL 返回 `422 MSG_MESSAGE_INVALID`；当 `publish_mode` 不在允许枚举内时返回 `400 MSG_REQUEST_INVALID`

#### Scenario: 显式立即发布与定时副本防误触保护
- **WHEN** 管理员调用 `POST /api/admin/announcements/:id/publish`
- **THEN** 对 `draft` 副本未传 `immediate`（或 `false`）时 SHALL 保持既有行为（未来 `publish_at` 转 `scheduled`，否则立即 `published`）；传入 `immediate: true` 时 SHALL 忽略未来 `publish_at`、以当前时间立即转为 `published` 并写 `MessagePublished` Outbox
- **AND** 对 `scheduled` 副本仅在显式传入 `immediate: true` 且未过期时 SHALL 覆盖 `publish_at = now` 提前转为 `published` 并写 Outbox；未传 `immediate: true` 时 SHALL 返回 `409 MSG_STATE_CONFLICT`

#### Scenario: 定时公告退回草稿与仅草稿可删除且隔离兄弟副本和共享图片
- **WHEN** 管辖范围内的管理员对 `scheduled` 副本调用 `POST /api/admin/announcements/:id/unschedule` 或对 `draft` 副本调用 `DELETE /api/admin/announcements/:id`
- **THEN** `unschedule` SHALL 将该 `scheduled` 副本转为 `draft`、保留原 `publish_at`、递增 `aggregate_version` 且不写 Outbox；对非 `scheduled` 副本调用返回 `409 MSG_STATE_CONFLICT`
- **AND** `DELETE` SHALL 仅删除当前 `draft` 副本及其受众规则，不删除同 `logical_id` 兄弟副本与已绑定的 `files` 图片记录；对非 `draft` 副本调用返回 `409 MSG_STATE_CONFLICT`

### Requirement: 管理端单副本编辑生命周期与全员受众边界
`PUT /api/admin/announcements/:id` SHALL 允许具备 `admin.messages.announcement.manage` 权限且覆盖目标组织管辖范围的管理员编辑 `draft`、`scheduled` 与尚未过期的 `published` 单副本，拒绝编辑 `expired`、`revoked` 或已到达 `expires_at` 的 `published` 副本并返回 `409 MSG_STATE_CONFLICT`。单副本编辑 SHALL 始终限定在当前副本所属组织 `message.OrganizationID` 内，不得跨组织迁移或裂变新副本；当对 `admin.messages.announcement.manage` 具备全量作用域（`scope.All`）的管理员传入 `all_users: true` 且 `targets` 为空时，系统 SHALL 为当前副本写入仅作用于 `message.OrganizationID` 的 `type = "all"` 受众规则，不再因展开全量组织而失败。`draft` 与 `scheduled` 编辑 SHALL 递增 `aggregate_version` 且不写 Outbox，其中 `scheduled` 必须保持 `publish_at > now`；`published` 编辑 SHALL 保持 `publish_at` 不可变、递增 `aggregate_version` 并写 `MessageEdited` Outbox；任意状态设置 `expires_at` 必须严格晚于当前时间与生效 `publish_at`。请求中携带 `image_ids` 时仅追加绑定当前操作者上传的未过期临时图片到该副本 `logical_id`，不得解绑历史已绑图片。

#### Scenario: 编辑草稿与定时副本不产生刷新事件并校验时间边界
- **WHEN** 管辖范围内的管理员通过 `PUT /api/admin/announcements/:id` 修改 `draft` 或 `scheduled` 副本的标题、正文、分类、受众、定时时间或有效期
- **THEN** 系统 SHALL 在乐观版本校验通过后更新副本并递增 `aggregate_version`，且不写入 Outbox 事件
- **AND** 若编辑 `scheduled` 副本时 `publish_at` 缺失或不晚于当前时间，或任意可编辑状态提交的 `expires_at` 不晚于当前时间或生效 `publish_at`，系统 SHALL 拒绝并返回 `422 MSG_MESSAGE_INVALID`

#### Scenario: 全量作用域管理员编辑全员公告单副本保留本组织全员受众或切换角色受众
- **WHEN** 对 `admin.messages.announcement.manage` 具备全量作用域（`scope.All`）的管理员通过 `PUT /api/admin/announcements/:id` 编辑一条原为全员受众的公告单副本并传入 `all_users: true`（`targets` 为空）
- **THEN** 系统 SHALL 仅更新当前副本所属组织的受众规则为 `type = "all"`，不修改同批次其他组织兄弟副本
- **AND** 若不具备 `scope.All` 的组织管理员提交 `all_users: true`，系统 SHALL 返回 `403 MSG_SCOPE_DENIED`；管理员亦可将当前副本受众切换为当前组织全员或当前组织下指定角色

#### Scenario: 尝试跨组织迁移受众或编辑终态公告被拒绝
- **WHEN** 管理员编辑单副本时在 `targets` 中指定其他组织 ID，或尝试编辑 `revoked`、`expired` 或已过期 `published` 副本
- **THEN** 跨组织受众 SHALL 返回 `403 MSG_SCOPE_DENIED`，终态或已过期副本 SHALL 返回 `409 MSG_STATE_CONFLICT`

#### Scenario: 编辑公告时追加新上传图片且保留既有绑定图片
- **WHEN** 管理员编辑可编辑态公告并提交新上传的临时 `image_ids`
- **THEN** 系统 SHALL 在同一事务内校验并绑定新图片至该公告的 `logical_id`，同时保留此前已绑定的全部历史图片记录
