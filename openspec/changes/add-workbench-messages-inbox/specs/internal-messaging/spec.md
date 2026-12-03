## ADDED Requirements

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
