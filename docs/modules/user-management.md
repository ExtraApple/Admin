# 用户管理

> 本文只保留用户、会话和头像的集成边界。接口契约以本地 `http://localhost:8080/docs` 与 `http://localhost:8080/docs/openapi.json` 为准；当前行为以 [`openspec/specs/user-management/spec.md`](../../openspec/specs/user-management/spec.md) 和 [`openspec/specs/auth/spec.md`](../../openspec/specs/auth/spec.md) 为准。

## 模块边界

`internal/identity` 负责用户身份资料、验证码、登录、JWT、Redis 登录会话、Cookie 单次续期、当前会话退出、密码和头像。角色、权限、数据范围与授权版本由 `internal/authorization` 拥有；普通退出不提升用户授权版本，也不再依赖 Access 黑名单。

## 功能入口

Swagger UI 的 `identity` 标签包含：

- 验证码、注册、登录和 Refresh Token。
- 当前用户资料、密码、头像及头像上传策略（`GET /api/user/avatar-upload-policy`）、邮箱换绑与验证策略/操作（`GET /api/user/email-verification-policy`、`POST /api/user/email-verifications` 及 `/confirm`、`/cancel`）、登出和初始化上下文。
- 管理员用户列表、创建（`POST /api/admin/users`）、修改、删除、状态切换、强制下线，以及软删回收站（`GET /api/admin/deleted-users`）、恢复（`POST /api/admin/users/:id/restore`）和受控匿名化（`POST /api/admin/users/:id/anonymize`）。
- 匿名只读的用户头像和默认头像。

## 用户与会话规则

- 注册需要唯一用户名、唯一邮箱、有效验证码和符合复杂度要求的密码。
- 个人资料页提供昵称、头像、邮箱和密码四个独立编辑区。邮箱换绑使用 `PUT /api/user/info` 的 `{email, current_password}`：已验证当前邮箱进入待验证，未验证当前邮箱直接替换；管理员仍不得代改邮箱。头像只能通过专用上传和恢复默认接口修改。
- 修改密码、真实用户身份／角色状态变化、删除用户、强制下线以及适用授权关系变化会提升授权版本；管理端纯昵称和合法全同值资料更新不创建或提升版本。
- 授权版本唯一存储在`user_access_versions`；非登录认证缺行时不补行、不回退旧字段：Access返回401 `AUTHN_TOKEN_INVALID`，Refresh保持401 `AUTHN_REFRESH_TOKEN_INVALID`且不签发Token。Access版本查询的真实数据库故障仍返回安全5xx，不伪装成认证无效，也不公开SQL或凭据；真实缺行、单表查询故障及既有错误边界见[C6验收记录](../archive/reviews/evidence/c6-access-version-auth-fix-2026-10-17.json)。
- 管理员创建用户（`POST /api/admin/users`，权限码 `admin.users.post`）仅允许在 `admin.users.post` 权限码下具备全局作用域（`scope.All`）的管理员创建纯用户身份，固定写入旧列 `role="user"`、不写入角色绑定或组织归属、不触发验证邮件，密码复用共享复杂度策略。
- 用户软删除、授权版本提升、清空 `pending_email` 及作废未消费邮箱验证凭据在同一事务中完成；恢复用户不会让删除前 Token 重新生效，也不会复活已作废的邮箱验证凭据或软删期间已清理的角色绑定/组织归属。
- 软删回收站、恢复与受控匿名化墓碑（`users.anonymized_at` / `AnonymizedAt`）均仅限在对应操作权限码下具备全局作用域（`scope.All`）的管理员，并排除本人及受保护用户：`GET /api/admin/deleted-users`（`admin.deleted-users.get`）查询已软删用户；`POST /api/admin/users/:id/restore`（`admin.users.id.restore.post`）恢复可恢复软删用户；`POST /api/admin/users/:id/anonymize`（`admin.users.id.anonymize.post`）要求提交精确匹配的 `confirm_username`，在事务内清除 `user_role_bindings` 与 `user_organizations`、作废未消费邮箱验证凭据、改写唯一键占位释放原用户名与邮箱、清空 PII 与头像元数据、写入 `anonymized_at` 并提升且保留授权版本（提交后受控清理私有 `image` bucket 中的自定义头像），同时保留 `users.id` 墓碑以维持审计/文件/消息引用完整。
- 管理端不能直接修改本人或受保护用户。保护依据 `user_role_bindings` 中指向现存 `roles.code = admin` 的实际绑定（对外通过 `protected` 布尔字段体现，不受作用域可见性裁剪影响），不依据 `users.role` 或仅返回启用角色的运行时列表；`admin` 角色停用后仍拒绝修改、删除、禁用、强制下线及归属变更，但不因此获得有效权限。常规用户目录不扩大到软删用户（软删回收站由全局作用域专用的 `GET /api/admin/deleted-users` 独立提供），跨模块软删管理事实通过只含 ID／删除标志的独立读取获取。
- 管理员资料更新不代改邮箱：省略或空字符串不提出邮箱变更；任何非空邮箱字符串（包括错误格式）均在业务层整次拒绝，其他字段及授权版本不部分生效。C5打通的入口与实际DTO Schema不变，历史修复验收见[去敏记录](../archive/reviews/evidence/c5-admin-user-update-fix-2026-10-16.json)。
- 管理端PUT在锁定当前目标并通过保护／范围／邮箱检查后比较实际提交字段；纯昵称保存、合法全同值成功均不写授权版本，从未登录且无版本行的用户也不初始化。昵称／旧role字符串沿原值比较保存，不新增Trim或空值政策。真实已接受旧role字段／状态变化与资料同事务失效一次；旧`users.role`不成为RBAC身份来源，Kick、状态翻转及专用归属入口不套用资料豁免。[S2/N4/N6验收](../archive/reviews/evidence/nickname-sessions-2026-10-18.json)已完成并已同步至主规格。
- 资料／版本写入失败的回滚，与已提交后回读失败分开判断；原程序受控回读故障中昵称已提交、版本未变，而现有映射返回401，恢复夹具后同一操作者Token仍有效。该边界单独取证，不把响应失败一律当作已回滚，也不在本目标重写既有错误类。
- 管理端资料修改、软删、状态切换和强制下线在同一事务中复核当前身份、实际保护关联与范围，再提交身份／版本写入；操作者和目标的实际角色依赖先统一升序锁定，不在JOIN中顺带锁一个不匹配的admin角色。普通只读Scope与管理current-read能力分开。
- 软删普通旧成员在组织整组替换中只有在实际移除、范围及保护前提满足时可受控清理；正常新增、保留或逐人修改软删目标（`PUT /api/admin/users/:id/role-bindings` 返回 `422 AUTHZ_INVALID_USER`，逐人组织写入同样拒绝）均拒绝，版本记录不删除。身份恢复不会重建已清关系，旧 Access／Refresh 仍拒绝。
- Seed现存身份和角色引用使用传入事务的当前目标锁；关联锁定记录查询失败继续传播，不视为“无关联”，有效管理员不重写密码。历史ID-SEED-COUNT证据保留原样，不把其旧COUNT路径改称本轮锁定查询覆盖。

## 头像安全边界

- 只接受静态 JPEG、PNG、WebP；完整解码后缩放并重新编码为 JPEG 或 PNG。
- 任一边不超过 8,192 像素，总像素不超过 40,000,000，输出最大 1,024×1,024。
- 自定义头像保存于私有 `image` bucket，外部只返回 `/api/avatars/:user_id` 或默认头像地址。
- 历史外部头像 URL 不被信任、代理或自动删除。
- 头像摘要针对标准化后的存储字节计算，不对外暴露，也不用于自动去重或恶意图片判定。
- 对象写入、数据库更新和旧对象清理遵循补偿边界；底层对象路径和存储错误不得返回客户端。

## 个人资料自助接口

- `GET /api/user/info` 和 `GET /api/user/context` 提供当前用户资料与授权上下文；`PUT /api/user/info` 的昵称写入只提交 `nickname`，邮箱换绑只提交 `{email, current_password}`。昵称要求非空、非全空白、最多 100 个 Unicode 字符，保留原始首尾空白和大小写；用户 ID、用户名、角色和启用状态只读，邮箱由独立邮箱编辑器按换绑协议提交。
- `GET /api/user/avatar-upload-policy` 需要有效 Access，返回 `data.max_bytes` 正整数和 `Cache-Control: no-store`。该值来自当前实际生效的 `file_upload.avatar_max_size_mb`，不返回配置细节；规则读取失败时客户端不能猜测默认上限。头像仍通过 `POST /api/user/avatar` 显式上传，`DELETE /api/user/avatar` 恢复默认。
- `PUT /api/user/password` 的新密码在 bcrypt（默认 `cost = 12`）前执行共享新设密码策略：至少 8 个 Unicode 字符（按码点计数）、UTF-8 不超过 72 字节、四类 Unicode 字符至少 3 类、不含任何空白或控制字符（不自动 trim、不做 NFKC 归一化）且忽略大小写不得包含目标用户名；公开注册（`POST /api/register`）、管理员创建用户（`POST /api/admin/users`）与无启用超管时的 `SeedAdminUser` 均复用同一规则（登录、改密旧密码与换绑邮箱 `current_password` 保持只读兼容且兼容存量 `cost = 10` 哈希）。改密写入与授权版本提升在同一事务完成，成功不签发新 Token，前端随后复用现有 Cookie Logout。
- 前端密码输入只在页面内存中存在；取消、确认切换、真正离开、会话挂起／失效和身份变化都会清除敏感草稿。邮箱当前密码和验证 token 同样在会话挂起或失效时清空；Access 仍有效的临时续期失败保留草稿，同 SID 手动恢复不回填密码或 token；昵称、邮箱候选与待保存头像预览按未保存修改规则保留。

## 邮箱换绑与验证

- 换绑使用 `PUT /api/user/info` 的 `{email, current_password}`。已验证当前邮箱的候选写入 `pending_email`，当前已验证邮箱继续有效；未验证当前邮箱的候选直接替换当前邮箱并发送验证邮件。管理员不得代用户换绑。
- `GET /api/user/email-verification-policy` 返回当前部署是否可发送验证邮件。SMTP 关闭时换绑和重发返回 503 `IDENTITY_EMAIL_VERIFICATION_DISABLED`；确认和取消不依赖 SMTP，仍可使用。
- `POST /api/user/email-verifications` 重发；`/confirm` 提交 `{token}` 确认所有权；`/cancel` 提交当前展示的 `{pending_email}`，匹配时清空候选并失效该候选的未使用凭据，不匹配返回 409 `IDENTITY_EMAIL_PENDING_STALE`。
- 验证邮件为中文，同时包含 `/profile#email_token=...` 链接和手动 token；token 15 分钟有效、一次性、每用户每小时最多签发 3 次。前端自动提交链接 token 后立即清除 fragment，不把 token 写入 Web Storage。
- 待验证邮箱在验证成功、显式取消或再次换绑前保留，并继续占用该地址的唯一性；不会自动过期。邮箱换绑、确认和取消不提升授权版本，也不使现有会话失效。
- 本地 Mailpit 与真实 SMTP 的配置切换、持久化、安全边界和排障见 [邮件发送与本地 SMTP 验收](../runbooks/email-delivery.md)。

## 前端注意事项

- 使用 `/api/user/context` 获取用户、角色、权限和菜单初始化数据。
- Access Token 只用于受保护接口，Refresh Token 只用于刷新。
- 头像可直接使用公开只读地址；管理文件下载仍需携带认证信息。
- 接口字段和状态码不要从本文复制，始终以运行中的 OpenAPI 文档为准。

## 工作台集成（已完成的个人资料自助）

历史变更 `complete-profile-self-service` 已完成代码、自动化回归和隔离真实 HTTP／浏览器联合验收，长期行为以 [`user-management`](../../openspec/specs/user-management/spec.md) 主规格为准。

- 前端公开/会话路由为 `/login`、`/register`、`/logout`；登录后通用路由包括 `/profile`、`/no-management`、`/messages`、`/messages/:id`。用户管理支持 `/users`、`/users/new`、`/users/deleted`、`/users/:id`、`/users/:id/role-bindings`、`/users/:id/organizations`，入口同时受上下文可见菜单及权限码约束。
- `GET /api/admin/users?page=&size=&keyword=&status=` 对应 `admin.users.get`，关键词按用户名／昵称筛选，状态为 0／1，响应 `data={list,total,page,size}`，总数为操作者在 `admin.users.get` 权限码下求得用户数据范围内筛选后的结果。
- 列表项与 `GET /api/admin/users/:id`（`admin.users.id.get`）使用脱敏读模型：`id,username,nickname,avatar,email,status,role_bindings,has_unmanaged_role_bindings,organizations,has_unmanaged_organizations,protected,access_version`。`role_bindings[]` 每项含 `role_id,role_code,role_name,role_status,role_scope_level,scope_type,organization_id,organization_name,manageable`，按操作者只读范围裁剪；`organizations[]` 含 `id,name`，只含操作者可管理归属；`protected` 反映目标是否持有现存 `admin` 绑定（不受可见性过滤影响）。隐藏标志为 `true` 时，即使对应数组为空也不能称用户“未分配角色绑定”或“未加入任何组织”，且不得泄露范围外绑定或组织 ID／名称。
- 新建用户（`/users/new`）受 `admin.users.post` 保护；软删用户回收站（`/users/deleted`）受 `admin.deleted-users.get` 保护，恢复与受控匿名化分别受 `admin.users.id.restore.post`、`admin.users.id.anonymize.post` 保护（均需对应权限码的全局作用域）。角色绑定编辑（`/users/:id/role-bindings`）需 `admin.users.id.get`、`admin.users.id.role-bindings.put` 与 `admin.roles.get`（有 `admin.organizations.tree.get` 时加载组织树用于 `org`/`org_tree` 选择，无权限时仍可维护 `global`/`self`）；组织编辑需 `admin.organizations.tree.get`。状态、强制下线、删除分别受 `admin.users.id.status.put`、`admin.users.id.kick.put`、`admin.users.id.delete` 保护。本人及 `protected = true` 用户可按授权查看，但不可执行这些管理修改、归属修改或生命周期处置。

### 用户定向写入

| 请求 | 权限码 | 必需请求数据 |
|---|---|---|
| `PUT /api/admin/users/:id/role-bindings` | `admin.users.id.role-bindings.put` | `{bindings: [{role_id, scope_type, organization_id}], expected_access_version: number}` |
| `PUT /api/admin/users/:id/organizations` | `admin.users.id.organizations.put` | `{organization_ids: number[], expected_access_version: number}` |

数组必须显式提交，空数组表示清空操作者可管辖范围内的对应集合，不等于缺省或不修改。角色绑定 PUT 遵守全局锁序（`organizations -> user_access_versions -> users -> roles(ASC) -> user_role_bindings`）与 Scope Ceiling + Grant Ceiling，仅增删操作者可管辖绑定并原样保留范围外/不可管辖绑定；组织 PUT 提交该用户完整可管理组织集合并保留范围外关系与未移除关系的 `joined_at`。两者不影响其他用户，不互相覆盖，也不是跨维度原子保存。不能增删 `admin` 角色，违反委派上限返回 `403 AUTHZ_PERMISSION_DENIED`，DTO 结构/字段非法返回 `422 AUTHZ_VALIDATION_INVALID`（携带 `bindings / AUTHZ_BINDINGS_INVALID`、`expected_access_version / AUTHZ_ACCESS_VERSION_INVALID`），角色不存在或作用域/组织组合非法返回 `422 AUTHZ_VALIDATION_INVALID`，本人/缺失/软删目标返回 `422 AUTHZ_INVALID_USER`。

成功返回 `data={access_version}`，下一维度使用返回的当前版本或重新读取详情。目标版本记录仍在同一事务按既有 Ensure 规则初始化／锁定并先比较；身份、保护、范围与全部引用前提满足后，合法等价关系返回当前版本且不提升，真实关系变化才提升目标一次并使旧会话失效。过期返回 HTTP 409 `AUTHZ_CONFLICT`／`ORG_CONFLICT`，即使目标与当前相同也不能绕过 CAS；页面保留未提交草稿，提供重载最新绑定并人工核对后重提交，不静默覆盖。

纯绑定／成员写入与组织层级移动是不同失效来源：前者仅处理实际变化目标，后者仅依据 `user_role_bindings` 中指向变化祖先根的 `org_tree` 绑定识别依赖用户（与 `user_organizations` 解耦），另一 `global` 绑定不豁免已有层级依赖，详见 [ADR 0017](../adr/0017-scoped-rbac-role-bindings.md)。

工作台只在页面内存保留 Access 与用户上下文；Refresh 仅通过 HttpOnly 会话 Cookie 传输。完整刷新先续期并读取真实上下文，确认前不展示受保护内容；退出失败保留跨刷新／标签的待确认标记。Client、浏览器能力与部署规则见 [README](../../README.md#管理工作台)，控制协议和故障处置见[登录安全策略](../runbooks/login-security.md)，架构取舍见 [ADR 0014](../adr/0014-browser-session-recovery.md)。
