# user-management Specification

## Purpose

用户管理覆盖账号注册、登录返回的用户信息、个人资料维护、头像上传、修改密码、前端初始化上下文，以及管理员对用户的管理操作。

## Requirements

### Requirement: 用户注册
系统 SHALL 允许用户在通过验证码和共享新设密码策略校验后公开注册账号。所有新设密码入口 SHALL 复用共享密码策略，在执行 bcrypt Hash 前要求有效 UTF-8、至少 8 个 Unicode 字符（按码点计数）、最多 72 个 UTF-8 字节、包含大写/小写/数字/标点或符号四类 Unicode 字符中的至少 3 类、不含任何 Unicode 控制字符或空白字符（不自动 trim、不做 NFKC 归一化），且在目标用户名去首尾空白非空时不得忽略大小写包含该用户名；系统 SHALL NOT 截断密码或更换密码算法，新密码哈希默认使用 bcrypt `cost = 12`。注册 DTO（`binding:"required,min=8"`，不设 `max`）、接口说明和客户端提示 SHALL 与该边界一致，SHALL NOT 将 255 个字符描述为均可接受的新密码。

#### Scenario: 注册成功
- **WHEN** 请求向 `POST /api/register` 提交唯一用户名、唯一邮箱、符合共享新设密码策略的密码和有效验证码
- **THEN** 系统 SHALL 创建一个角色为 `user`、状态为 `1` 的用户
- **AND** 系统 SHALL 使用默认 `cost = 12` 的 bcrypt 存储密码
- **AND** 响应 SHALL 返回不包含密码的脱敏用户信息

#### Scenario: 用户名或邮箱已存在
- **WHEN** 请求提交的用户名或邮箱已被其他用户使用（含软删除用户的唯一索引占用）或被其他活跃用户的 `pending_email` 占用，或并发写入命中唯一索引冲突
- **THEN** 系统 SHALL 拒绝注册并返回 HTTP 409 和 `IDENTITY_CONFLICT`
- **AND** 系统 SHALL NOT 在已可判定的冲突场景执行 bcrypt Hash，或将唯一约束冲突返回为 HTTP 500

#### Scenario: 注册密码违反共享业务策略
- **WHEN** 注册请求通过结构校验（或经应用层直接调用），而新密码不足 8 个 Unicode 字符、超过 72 个 UTF-8 字节（包括字符数较少的多字节密码）、包含 Unicode 空白或控制字符、字符类别少于 3 类，或忽略大小写包含目标用户名
- **THEN** 共享密码策略 SHALL 在 bcrypt Hash 前返回 HTTP 422 和 `IDENTITY_VALIDATION_INVALID`
- **AND** 响应 SHALL 保留既有 `password / IDENTITY_PASSWORD_INVALID` 字段错误结构（`message: "password does not meet the security requirements"`）
- **AND** 系统 SHALL NOT 截断、自动 trim 或 NFKC 归一化密码，SHALL NOT 调用 bcrypt Hash、创建用户或将该输入错误返回为 HTTP 500
- **AND** DTO SHALL NOT 设置 `max` 校验提前将超 72 字节的业务错误改为 HTTP 400

#### Scenario: 保留注册校验分层
- **WHEN** 注册请求缺少必填字段或密码少于 8 个 Unicode 字符
- **THEN** 系统 SHALL 保留结构性缺字段及最小字符长度校验的 HTTP 400 和 `HTTP_REQUEST_INVALID` 分层
- **AND** 共享业务密码策略失败 SHALL 保留 HTTP 422 字段错误分层，既有验证码和用户名/邮箱唯一性要求保持不变

### Requirement: 当前用户资料
系统 SHALL 允许已认证用户读取和修改自己的非敏感资料字段，但头像 SHALL 只能通过专用头像接口修改。本人邮箱换绑 SHALL 复用既有 `PUT /api/user/info` 请求字段、当前密码校验和邮箱验证协议，并由个人资料邮箱编辑器接入；已验证邮箱的候选 SHALL 保留待验证语义，未验证邮箱 SHALL 保留直接替换并发送验证的语义。

#### Scenario: 查询当前用户资料
- **WHEN** 已认证用户调用 `GET /api/user/info`
- **THEN** 系统 SHALL 返回脱敏后的用户信息
- **AND** 响应 SHALL 永远不包含密码哈希
- **AND** 只有头像对象标识、归属、规范 UUID 扩展名、MIME 和验证状态均可信时，响应头像 SHALL 为 `/api/avatars/<user-id>`
- **AND** 其他情况响应头像 SHALL 为 `/api/avatars/default`

#### Scenario: 修改当前用户资料
- **WHEN** 已认证用户调用 `PUT /api/user/info` 并提交昵称或邮箱
- **THEN** 系统 SHALL 只更新允许修改的字段
- **AND** 如果邮箱已被其他用户使用，系统 SHALL 拒绝请求
- **AND** 如果没有任何可更新字段，系统 SHALL 拒绝请求
- **AND** 提交非空邮箱时，系统 SHALL 校验当前密码

#### Scenario: 资料接口提交头像字段
- **WHEN** `PUT /api/user/info` 请求包含 `avatar` 字段
- **THEN** 系统 SHALL 拒绝请求
- **AND** 系统 SHALL NOT 把外部 URL、MinIO 路径或其他客户端值写入头像字段

#### Scenario: 个人资料界面提交昵称
- **WHEN** 用户在个人资料界面保存昵称
- **THEN** 客户端 SHALL 只发送昵称字段，并要求其非空、非全空白且最多 100 个 Unicode 字符
- **AND** 客户端 SHALL NOT 自动 Trim、改变大小写或提供清空昵称操作
- **AND** 用户 ID、用户名、角色和启用状态 SHALL 保持只读；邮箱 SHALL 由独立邮箱编辑器按换绑协议提交
- **AND** 成功响应 SHALL 沿用既有脱敏用户信息结构，SHALL NOT 添加资料版本或暴露头像摘要及存储标识

#### Scenario: 保留本人邮箱修改协议
- **WHEN** 客户端通过本人资料接口提交非空 `email`
- **THEN** 系统 SHALL 保留 `current_password` 校验、邮箱唯一性检查及邮箱验证流程
- **AND** 已验证邮箱的变更 SHALL 保留待验证邮箱语义，未验证邮箱 SHALL 保留既有直接更新及验证语义
- **AND** 个人资料邮箱编辑器 SHALL 复用该协议，不得绕过密码校验或改变邮箱验证响应语义

#### Scenario: 纯资料修改不提升授权版本
- **WHEN** 用户仅修改自己的昵称、上传头像或恢复默认头像，且未发生其他身份或授权状态变化
- **THEN** 系统 SHALL NOT 创建或提升该用户的授权版本
- **AND** 仍有效的 Access Token 和 Refresh Token SHALL 按既有会话规则继续有效

#### Scenario: 并发资料写入
- **WHEN** 多个合法昵称或头像写请求先后实际提交到数据库
- **THEN** 系统 SHALL 以最后实际数据库写入的值为准
- **AND** 系统 SHALL NOT 为本轮自助维护引入 CAS、编辑锁或资料版本字段

### Requirement: 邮箱换绑与验证
系统 SHALL 允许已认证用户通过本人资料接口换绑自己的邮箱，并通过一次性邮箱验证凭据确认邮箱所有权。换绑 SHALL 要求当前密码；已验证当前邮箱的候选 SHALL 进入 `pending_email`，未验证当前邮箱的候选 SHALL 直接替换当前邮箱并签发验证凭据。系统 SHALL 同时拒绝与其他用户当前邮箱（含软删除用户的唯一索引占用）或活跃用户待验证邮箱重复的地址，管理员 SHALL NOT 代用户换绑邮箱。

系统 SHALL 提供 `GET /api/user/email-verification-policy` 返回当前部署是否可发送验证邮件。发送器未启用时，换绑与重发 SHALL 返回 503 `IDENTITY_EMAIL_VERIFICATION_DISABLED`；确认与取消 SHALL 保持可用。验证邮件 SHALL 使用受信任前端源生成链接并包含手动 token；token SHALL 在 15 分钟内有效且只能使用一次，每用户每小时最多签发 3 次。系统 SHALL 提供 `POST /api/user/email-verifications/cancel`，按客户端提交的当前 `pending_email` 匹配取消；不匹配时返回 409 `IDENTITY_EMAIL_PENDING_STALE`。待验证邮箱 SHALL 在验证成功、显式取消或再次换绑前保留，系统 SHALL NOT 自动过期清理。

#### Scenario: 已验证邮箱换绑进入待验证
- **WHEN** 当前邮箱已验证的用户提交不同的新邮箱和正确当前密码
- **THEN** 系统 SHALL 写入 `pending_email`，保留当前已验证邮箱和通知资格
- **AND** 系统 SHALL 签发一次性验证凭据并发送验证邮件
- **AND** 响应 SHALL 返回新的待验证邮箱与当前验证状态

#### Scenario: 未验证邮箱换绑直接替换
- **WHEN** 当前邮箱未验证的用户提交不同的新邮箱和正确当前密码
- **THEN** 系统 SHALL 直接替换当前邮箱并清空待验证邮箱与验证时间
- **AND** 系统 SHALL 签发验证凭据并发送验证邮件
- **AND** 响应 SHALL 反映新的未验证当前邮箱

#### Scenario: 当前密码与唯一性
- **WHEN** 用户提交非空邮箱但当前密码错误
- **THEN** 系统 SHALL 返回 422 和 `current_password` 字段错误，不改变邮箱或待验证邮箱
- **WHEN** 用户提交的邮箱已被其他用户的当前邮箱（含软删除用户的唯一索引占用）或其他活跃用户的待验证邮箱占用
- **THEN** 系统 SHALL 返回 HTTP 409 和 `IDENTITY_CONFLICT`，不改变邮箱或待验证邮箱，且 SHALL NOT 将唯一约束冲突返回为 HTTP 500

#### Scenario: 验证邮件链接与 token
- **WHEN** 系统签发邮箱验证凭据
- **THEN** 邮件 SHALL 使用受信任前端源生成 `/profile#email_token=...` 链接，并同时包含可手动输入的 token
- **AND** token SHALL 在 15 分钟内有效、只能使用一次，且每用户每小时最多签发 3 次
- **AND** 邮件 SHALL 说明链接和 token 的用途及有效期

#### Scenario: 确认待验证邮箱
- **WHEN** 用户提交与其用户和待验证邮箱匹配的有效 token
- **THEN** 系统 SHALL 原子地把待验证邮箱提升为当前邮箱、清空待验证邮箱并记录验证时间
- **AND** 该 token SHALL 被标记为已使用
- **AND** 响应 SHALL 返回更新后的用户资料

#### Scenario: 确认当前未验证邮箱
- **WHEN** 当前邮箱未验证且用户提交与该当前邮箱匹配的有效 token
- **THEN** 系统 SHALL 记录验证时间并保留当前邮箱
- **AND** token SHALL 被标记为已使用

#### Scenario: 确认时地址已被占用
- **WHEN** 用户提交有效 token，但目标邮箱在确认前已被其他用户的当前邮箱（含软删除用户的唯一索引占用）或其他活跃用户的待验证邮箱占用
- **THEN** 系统 SHALL 返回 HTTP 409 和 `IDENTITY_CONFLICT`，不提升目标邮箱
- **AND** token SHALL 被标记为已使用，待验证邮箱保持待用户取消或再次换绑

#### Scenario: 无效、过期或已使用 token
- **WHEN** 用户提交格式错误、已过期或已使用的 token
- **THEN** 系统 SHALL 返回 422 `IDENTITY_EMAIL_VERIFICATION_INVALID`
- **AND** 系统 SHALL NOT 改变当前邮箱、待验证邮箱或验证时间

#### Scenario: 重发验证邮件
- **WHEN** 用户请求重发且存在待验证邮箱
- **THEN** 系统 SHALL 向待验证邮箱签发新的验证凭据并发送邮件
- **WHEN** 当前邮箱未验证且没有待验证邮箱
- **THEN** 系统 SHALL 向当前邮箱签发新的验证凭据并发送邮件
- **AND** 当前邮箱已验证且没有待验证邮箱时 SHALL 返回冲突
- **AND** 超过每小时配额时 SHALL 返回 429 `IDENTITY_EMAIL_VERIFICATION_RATE_LIMITED`

#### Scenario: 取消待验证邮箱
- **WHEN** 用户提交与当前展示一致的 `pending_email`
- **THEN** 系统 SHALL 清空待验证邮箱并失效该候选的未使用凭据
- **AND** 当前已验证邮箱、验证状态和通知资格 SHALL 保持不变
- **AND** 取消 SHALL NOT 要求再次输入当前密码
- **WHEN** 提交的 `pending_email` 与当前值不一致或已无待验证邮箱
- **THEN** 系统 SHALL 返回 409 `IDENTITY_EMAIL_PENDING_STALE`
- **AND** 系统 SHALL NOT 清空或覆盖任何邮箱状态

#### Scenario: 待验证邮箱保留与地址占用
- **WHEN** 验证凭据过期而用户尚未确认或取消
- **THEN** `pending_email` SHALL 继续保留并继续占用该地址的唯一性
- **AND** 用户 SHALL 可以重发、验证、取消或再次换绑
- **AND** 系统 SHALL NOT 自动清空待验证邮箱

#### Scenario: SMTP 未启用
- **WHEN** 当前部署未启用验证邮件发送
- **THEN** 策略端点 SHALL 返回不可用
- **AND** 换绑与重发 SHALL 返回 503 `IDENTITY_EMAIL_VERIFICATION_DISABLED`
- **AND** 确认与取消 SHALL 保持可用，不依赖 SMTP

#### Scenario: 邮箱状态变化不提升授权版本
- **WHEN** 用户换绑、确认或取消邮箱
- **THEN** 系统 SHALL NOT 提升该用户的授权版本
- **AND** 仍有效的 Access Token 和 Refresh Token SHALL 按既有会话规则继续有效

#### Scenario: 并发换绑、确认与取消
- **WHEN** 换绑、确认或取消并发到达同一用户
- **THEN** 系统 SHALL 按用户行锁取得的先后线性化
- **AND** 任一事务 SHALL NOT 覆盖已提交的当前邮箱、丢失最新待验证邮箱或产生部分提交

### Requirement: 头像上传
系统 SHALL 允许已认证用户通过 `POST /api/user/avatar` 上传一个受支持的静态图片，并只保存完整解码和标准化后的头像对象。原文件和标准化输出的独立字节上限 SHALL 均为当前 `file_upload.avatar_max_size_mb × 1024 × 1024`；multipart 总请求体上限 SHALL 为该字节上限额外加 256 KiB，额外开销 SHALL NOT 扩大原文件或输出上限。接口说明 SHALL 完整列出静态 JPEG、PNG 和 WebP，SHALL NOT 因本次规则读取而改变既有后端图片处理行为。

#### Scenario: 无透明头像上传成功
- **WHEN** 用户上传未超过头像配置上限、尺寸不超过 8,192×8,192、总像素不超过 40,000,000 且可完整解码的静态 JPEG、PNG 或 WebP
- **AND** 解码后像素不包含透明通道
- **THEN** 系统 SHALL 按比例缩放到最大 1,024×1,024
- **AND** 系统 SHALL 移除非像素元数据并编码为质量 85 的 JPEG
- **AND** 系统 SHALL 使用服务端生成的 `.jpg` object key 写入私有 `image` bucket
- **AND** 系统 SHALL 保存对象标识和 `image/jpeg`，而不是客户端 URL

#### Scenario: 透明头像上传成功
- **WHEN** 用户上传通过验证且解码后包含透明通道的静态 PNG 或 WebP
- **THEN** 系统 SHALL 按比例缩放到最大 1,024×1,024
- **AND** 系统 SHALL 移除非像素元数据并重新编码为 PNG
- **AND** 系统 SHALL 使用服务端生成的 `.png` object key 和 `image/png`

#### Scenario: 头像请求体或输出过大
- **WHEN** 头像 multipart 总请求体超过配置字节上限加 256 KiB，或原文件、重新编码后的输出任一超过配置字节上限
- **THEN** 系统 SHALL 返回 HTTP 413
- **AND** 系统 SHALL NOT 更新用户头像记录

#### Scenario: 头像尺寸或像素超限
- **WHEN** 图片任一边超过 8,192 像素或总像素超过 40,000,000
- **THEN** 系统 SHALL 在完整像素解码前拒绝图片
- **AND** 系统 SHALL 返回 `IMAGE_DIMENSION_LIMIT`

#### Scenario: 头像格式不受支持或损坏
- **WHEN** 头像不是 JPEG、PNG、WebP，声明类型与真实类型不一致，图片不能完整解码，或图片为动画 WebP/APNG
- **THEN** 系统 SHALL 在写入 MinIO 前拒绝上传
- **AND** 系统 SHALL 返回稳定类型或解码错误

#### Scenario: 新头像对象写入失败
- **WHEN** 标准化成功但新头像无法写入 MinIO
- **THEN** 系统 SHALL 保留当前头像记录
- **AND** 系统 SHALL 返回不包含底层存储信息的服务错误

#### Scenario: 新头像写入后数据库确认未提交
- **WHEN** 新头像对象写入成功且用户记录更新明确确认未提交
- **THEN** 系统 SHALL 删除刚写入的新对象
- **AND** 系统 SHALL 保留原头像记录

#### Scenario: 新头像数据库提交结果不确定
- **WHEN** 新头像对象写入成功但用户记录更新返回错误且无法确认是否已经提交
- **THEN** 系统 SHALL 返回不包含底层数据库信息的持久化错误
- **AND** 系统 SHALL NOT 删除可能已经被用户记录引用的新对象
- **AND** 系统 SHALL NOT 尝试删除旧头像对象

#### Scenario: 新头像替换成功
- **WHEN** 新头像对象和数据库记录均更新成功
- **THEN** 系统 SHALL 返回更新后的脱敏用户信息
- **AND** 系统 SHALL 在数据库成功后尝试删除旧的系统生成头像对象
- **AND** 旧对象删除失败 SHALL NOT 回滚已经成功的新头像

### Requirement: 头像内容摘要
系统 SHALL 对用户头像标准化后实际写入 MinIO 的内容计算服务端 SHA-256，并与可信头像元数据一起持久化。

#### Scenario: 上传头像建立摘要
- **WHEN** JPEG、PNG 或 WebP 头像通过验证并完成标准化重新编码
- **THEN** 系统 SHALL 对重新编码后的完整 JPEG 或 PNG 字节计算 SHA-256
- **AND** 系统 SHALL 将 64 个小写十六进制字符的 `avatar_content_sha256` 与头像 object name、规范 MIME、验证状态和验证时间在同一次数据库更新中持久化
- **AND** 系统 SHALL NOT 保存原始上传图片的摘要作为可信头像摘要

#### Scenario: 恢复默认头像清除摘要
- **WHEN** 用户成功通过 `DELETE /api/user/avatar` 恢复系统默认头像
- **THEN** 系统 SHALL 清空 `avatar_content_sha256` 及其他可信自定义头像元数据

#### Scenario: 既有可信头像没有摘要
- **WHEN** 用户具有本策略上线前创建的可信头像且 `avatar_content_sha256` 为空
- **THEN** 系统 SHALL 保留现有可信头像行为
- **AND** 系统 SHALL NOT 在服务启动或头像读取时自动读取 MinIO 补算摘要
- **AND** 用户下次成功上传头像时 SHALL 建立新的摘要基线

#### Scenario: 头像摘要不对外暴露
- **WHEN** 系统返回用户资料、登录信息、初始化上下文或头像内容
- **THEN** 响应 SHALL NOT 包含 `avatar_content_sha256`
- **AND** 系统 SHALL NOT 将头像摘要写入 object key、头像 URL、普通运行日志或审计元数据

#### Scenario: 头像摘要用途受限
- **WHEN** 系统生成或保存头像摘要
- **THEN** 系统 SHALL NOT 信任客户端提供的摘要
- **AND** 系统 SHALL NOT 将摘要用于自动去重、唯一约束或恶意图片判定

### Requirement: 恢复默认头像
系统 SHALL 允许已认证用户通过 `DELETE /api/user/avatar` 恢复系统默认头像。

#### Scenario: 恢复默认头像成功
- **WHEN** 用户调用恢复默认头像接口
- **THEN** 系统 SHALL 清除当前可信头像对象标识并返回默认头像地址
- **AND** 系统 SHALL 在数据库更新成功后尝试删除旧的系统生成头像对象

#### Scenario: 重复恢复默认头像
- **WHEN** 用户已经没有可信头像对象并再次调用恢复默认头像接口
- **THEN** 系统 SHALL 成功返回默认头像结果
- **AND** 系统 SHALL NOT 因数据库字段没有发生变化而返回持久化失败
- **AND** 系统 SHALL NOT 尝试删除不存在或不可信的头像对象

#### Scenario: 删除旧头像对象失败
- **WHEN** 数据库已经恢复默认头像但旧对象删除失败
- **THEN** 系统 SHALL 保持默认头像结果
- **AND** 系统 SHALL 记录受控清理错误但不得向客户端暴露 object key 或 MinIO 原始错误

### Requirement: 历史头像来源过渡
系统 SHALL 把策略上线前的自定义头像视为未验证来源，并 SHALL NOT 自动信任或删除。

#### Scenario: 用户存在历史自定义头像
- **WHEN** 用户头像只存在于旧 `avatar` URL 字段且没有 V1 验证通过的头像对象标识
- **THEN** 用户信息、登录响应和初始化上下文 SHALL 返回系统默认头像
- **AND** 系统 SHALL NOT 请求、代理或内联显示该历史外部 URL

#### Scenario: 历史头像迁移
- **WHEN** 新头像字段首次上线
- **THEN** 数据迁移 SHALL 只写入历史状态
- **AND** 数据迁移 SHALL NOT 读取、解码、重新编码或删除历史头像对象

#### Scenario: 用户重新上传头像
- **WHEN** 具有历史未验证头像的用户成功上传 V1 标准化头像
- **THEN** 系统 SHALL 使用新的系统对象标识
- **AND** 系统 SHALL NOT 自动删除无法确认归属的历史对象

### Requirement: 受控头像读取
系统 SHALL 通过公开只读的应用接口提供可信头像和系统默认头像，同时保持私有 `image` bucket、object key 和历史头像来源不可见。

#### Scenario: 读取可信用户头像
- **WHEN** 客户端调用 `GET /api/avatars/:user_id` 且对应用户具有归属、规范 UUID 扩展名、MIME 和验证状态均可信的头像对象
- **THEN** 系统 SHALL 从私有 `image` bucket 流式返回该标准化 JPEG 或 PNG
- **AND** 响应 SHALL 设置规范 `Content-Type`、`X-Content-Type-Options: nosniff` 和受控公开缓存头
- **AND** 响应 SHALL NOT 暴露 object key、MinIO URL 或存储凭据

#### Scenario: 读取不可信或不可用的用户头像
- **WHEN** 用户不存在、没有可信头像、只有历史头像 URL、可信对象缺失或对象暂时无法读取
- **THEN** `GET /api/avatars/:user_id` SHALL 返回应用内置的系统默认 PNG
- **AND** 系统 SHALL NOT 请求、代理、重定向或内联历史头像 URL
- **AND** 响应差异 SHALL NOT 暴露用户是否存在或对象存储状态

#### Scenario: 读取默认头像
- **WHEN** 客户端调用 `GET /api/avatars/default`
- **THEN** 系统 SHALL 返回应用内置的系统默认 PNG
- **AND** 响应 SHALL 设置 `image/png`、`X-Content-Type-Options: nosniff` 和受控公开缓存头

#### Scenario: 未携带 JWT 读取头像
- **WHEN** 浏览器通过普通 `<img src>` 请求受控头像地址
- **THEN** 系统 SHALL 允许匿名只读访问
- **AND** 接口 SHALL NOT 返回用户资料、验证元数据或任何非图片内容

### Requirement: 修改密码
系统 SHALL 允许已认证用户在验证旧密码后通过 `PUT /api/user/password` 修改密码。新密码 SHALL 通过与注册、管理员创建用户共用的密码策略：有效 UTF-8、至少 8 个 Unicode 字符（按码点计数）、最多 72 个 UTF-8 字节、包含大写/小写/数字/标点或符号四类 Unicode 字符中的至少 3 类、不含任何 Unicode 控制字符或空白字符（不自动 trim、不做 NFKC 归一化），且在当前用户名去首尾空白非空时不得忽略大小写包含该用户名；新密码与确认密码 DTO（`binding:"required,min=8"`，不设 `max`）、接口说明和客户端提示 SHALL 与该边界一致，SHALL NOT 继续宣称 255 个字符均可新设。

改密应用层校验 SHALL 严格保持既有顺序与故障分层：先校验新密码与确认密码一致（`confirm_password / IDENTITY_PASSWORD_CONFIRMATION_INVALID`）→ 无状态新密码格式策略（`password / IDENTITY_PASSWORD_INVALID`）→ 新旧密码复用检查（`new_password / IDENTITY_PASSWORD_REUSE`，在读取用户数据库记录之前返回 422）→ 查询当前用户 → 校验旧密码（`old_password / IDENTITY_OLD_PASSWORD_INVALID`）→ 校验新密码不包含当前用户名（`password / IDENTITY_PASSWORD_INVALID`）→ 使用默认 `cost = 12` 的 bcrypt 计算新密码哈希 → 在同一事务内原子更新密码并提升授权版本。该限制 SHALL NOT 收紧登录密码、旧密码（`old_password`）或换绑邮箱 `current_password` 的验证范围，存量 `cost = 10` 哈希与历史旧密码 SHALL 继续兼容。

#### Scenario: 修改密码成功
- **WHEN** 旧密码正确
- **AND** 新密码和确认密码一致
- **AND** 新密码与旧密码不同
- **AND** 新密码满足共享密码策略（至少 8 个 Unicode 字符、最多 72 个 UTF-8 字节、至少 3 类字符、不含空白或控制字符且忽略大小写不包含当前用户名）
- **THEN** 系统 SHALL 使用默认 `cost = 12` 的 bcrypt 存储新的密码哈希
- **AND** 系统 SHALL 在同一事务中使该用户旧 token 失效
- **AND** 系统 SHALL 沿用既有成功信封返回 HTTP 200

#### Scenario: 读库前按顺序拦截确认、格式与复用错误
- **WHEN** 改密请求在应用层触发确认密码不一致、无状态新密码格式策略失败或新旧密码相同
- **THEN** 系统 SHALL 在读取用户数据库记录之前按“确认一致 → 无状态格式策略 → 复用检查”顺序返回对应 HTTP 422 字段错误
- **AND** 系统 SHALL NOT 因提前查询数据库而将上述业务校验错误误报为内部读取失败

#### Scenario: 新密码违反共享业务策略或包含当前用户名
- **WHEN** 请求满足结构性校验（或经应用层直接调用），且新密码与确认密码一致，但新密码不足 8 个 Unicode 字符、超过 72 个 UTF-8 字节、包含空白或控制字符、字符类别少于 3 类，或在旧密码校验通过后命中忽略大小写包含当前用户名
- **THEN** 共享密码策略 SHALL 在 bcrypt Hash 前返回 HTTP 422 和 `IDENTITY_VALIDATION_INVALID`
- **AND** 响应 SHALL 包含既有 `password / IDENTITY_PASSWORD_INVALID` 字段错误（`message: "password does not meet the security requirements"`），供客户端定位密码输入
- **AND** 系统 SHALL NOT 截断、自动 trim 或 NFKC 归一化密码，SHALL NOT 执行密码写入或授权版本提升，也 SHALL NOT 返回 Hash 导致的 HTTP 500
- **AND** 新密码及确认密码 DTO SHALL NOT 设置 `max` 规则将超 72 字节业务错误提前转为 HTTP 400

#### Scenario: 改密结构性校验与旧密码兼容
- **WHEN** 请求缺少必填密码字段或新密码、确认密码少于 8 个 Unicode 字符
- **THEN** 系统 SHALL 保留结构校验的 HTTP 400 和 `HTTP_REQUEST_INVALID` 分层
- **AND** 登录、改密 `old_password` 与邮箱换绑 `current_password` 校验 SHALL 保持只读 `Compare` 向后兼容，SHALL NOT 对存量 `cost = 10` 哈希或不足 8 字符、含空白、含用户名、超过 72 字节的历史密码施加新设密码限制

### Requirement: 头像上传规则读取
系统 SHALL 提供 `GET /api/user/avatar-upload-policy`，静态访问等级为 Authenticated，允许已认证用户只读获取实际上传大小规则；系统 SHALL NOT 为该端点增加 Permission Code、配置项、Redis key、数据库或存储模型。

#### Scenario: 读取当前头像文件上限
- **WHEN** 已认证用户请求头像上传规则且当前实际配置有效
- **THEN** 系统 SHALL 以 HTTP 200 返回既有 `code`、`error_code`、`msg`、`data` 四字段信封
- **AND** `data` SHALL 仅为 `{max_bytes: 正整数}`，其值来自上传处理实际使用的 `file_upload.avatar_max_size_mb × 1024 × 1024`
- **AND** 响应 SHALL 设置 `Cache-Control: no-store`
- **AND** 响应 SHALL NOT 包含 multipart 额外开销、对象键、摘要、bucket 或存储配置

#### Scenario: 未认证读取规则
- **WHEN** 未认证客户端请求头像上传规则
- **THEN** 系统 SHALL 按既有认证协议拒绝请求
- **AND** 系统 SHALL NOT 将该路由变为公开端点或要求新增业务权限码

#### Scenario: 规则配置无效或读取失败
- **WHEN** 当前实际规则无法得到正整数上限或规则读取发生服务故障
- **THEN** 系统 SHALL 返回安全的失败响应，SHALL NOT 返回伪造默认值或成功的无效规则
- **AND** 客户端 SHALL 仅禁用选图和上传并允许重试，SHALL NOT 因该局部失败阻止头像展示、恢复默认或其他编辑区
- **AND** 真实认证终态 SHALL 继续触发现有全局会话处理，不得被当作局部规则错误吞掉

### Requirement: 共享用户读取错误与提交结果分类
系统 SHALL 在共享用户读取及写后回读中仅将 `errors.Is(err, ErrUserNotFound)` 为真的既有错误判定为身份不存在；其他读取故障 SHALL 保留为内部服务故障。分类 SHALL 覆盖 UserService.Get、本人资料更新、改密及其共享 Get 的受保护 JSON 消费者，包括管理端更新后回读；Application SHALL 复用现有错误体系，SHALL NOT 引入 ORM 错误依赖。其他已有上下文／头像用例 SHALL 保留其接口语义，公开头像读取的默认图片回退 SHALL NOT 被此 JSON 错误分类替换。

#### Scenario: 已确认当前身份不存在
- **WHEN** 当前身份的用户读取返回与既有 `ErrUserNotFound` 匹配的错误，包括被包装的错误
- **THEN** 系统 SHALL 沿用该调用既有身份不存在及认证失效映射
- **AND** 管理端目标不存在等非本人身份语义 SHALL 保留既有未找到映射，SHALL NOT 被改为操作者认证失效

#### Scenario: 真实用户读取故障
- **WHEN** 用户读取或共享回读发生非 `ErrUserNotFound` 的数据库或 Repository 故障
- **THEN** HTTP 边界 SHALL 返回 HTTP 500、`IDENTITY_INTERNAL_ERROR` 和 `data: null` 的既有四字段信封
- **AND** 响应 SHALL NOT 暴露数据库、ORM、连接、查询或底层错误原因
- **AND** 系统 SHALL NOT 将该错误伪装成用户不存在或触发身份不存在所对应的登出

#### Scenario: 写入前用户读取失败
- **WHEN** 本人资料、密码或其他受影响写用例在提交前读取用户发生真实故障
- **THEN** 系统 SHALL 按内部故障拒绝本次操作，SHALL NOT 宣称目标身份不存在
- **AND** 系统 SHALL NOT 继续基于空用户执行写入

#### Scenario: 写入已提交但回读失败
- **WHEN** 资料或管理端更新已确认提交，而为了生成响应进行的用户回读发生真实故障
- **THEN** 系统 SHALL 返回安全的 HTTP 500 和 `IDENTITY_INTERNAL_ERROR`，`data` 为 null
- **AND** 系统 SHALL NOT 声称写入已经回滚、伪造成功用户信息或把回读失败当作写入未提交
- **AND** 客户端 SHALL 说明未取得最终资料并允许显式重新读取，SHALL NOT 自动重发写请求
- **AND** 管理保护、邮箱禁写及既有授权版本更新事实 SHALL 保持，不得因响应回读失败绕过保护或重复失效

#### Scenario: 写入结果未知或响应丢失
- **WHEN** 写入无法确认是否提交，或客户端未收到可确认结果的响应
- **THEN** 系统和客户端 SHALL 将结果视为未知，SHALL NOT 假报成功或回滚
- **AND** 客户端 SHALL NOT 自动重发写请求或通过试登录推断改密结果
- **AND** 已有头像补偿 SHALL 继续仅按明确提交分类执行，SHALL NOT 删除可能已被提交记录引用的新对象
### Requirement: 前端初始化上下文
系统 SHALL 提供一个已认证接口，一次性返回前端初始化所需数据。

#### Scenario: 客户端请求初始化上下文
- **WHEN** 已认证用户调用 `GET /api/user/context`
- **THEN** 系统返回脱敏用户信息
- **AND** 系统通过实时授权快照（`authorization.Snapshot`）返回该用户当前有效的角色码和权限码
- **AND** 系统返回该用户可访问的启用菜单树

### Requirement: 管理员用户列表
系统 SHALL 允许管理员通过 `GET /api/admin/users?page=&size=&keyword=&status=` 在其对 `admin.users.get` 权限码求得的用户数据范围内分页查询脱敏用户；每项 SHALL 返回按操作者只读范围裁剪的真实 `role_bindings[]`（每项包含 `role_id`、`role_code`、`role_name`、`role_status`、`role_scope_level`、`scope_type`、`organization_id`、`organization_name` 与 `manageable`）、`has_unmanaged_role_bindings`、当前操作者可管理的 `organizations[]`（组织 ID、名称）、`has_unmanaged_organizations` 及 `protected`（受保护身份标志，不受绑定可见性过滤影响），不得以旧 `users.role` 字段推断用户的角色绑定。`role_bindings[]` 或 `organizations[]` 为空而对应 `has_unmanaged_*` 为 `true` 时，不得将其解释为用户无绑定或无归属。

#### Scenario: 管理员查询用户列表
- **WHEN** 管理员调用 `GET /api/admin/users`
- **THEN** 系统按 `admin.users.get` 权限码求解用户数据范围并返回分页后的脱敏用户列表，每项附有可见 `role_bindings[]`、`has_unmanaged_role_bindings`、可管理 `organizations[]`、`has_unmanaged_organizations` 与 `protected`
- **AND** 响应包含与筛选结果一致的总数、页码和每页数量

#### Scenario: 按用户名昵称和状态筛选
- **WHEN** 管理员提交 `keyword` 和 `status` 并指定页码及每页数量
- **THEN** 系统在操作者对 `admin.users.get` 的用户数据范围内按用户名或昵称及状态筛选后分页，`total` 表示筛选后符合条件的用户数
- **AND** 系统 SHALL NOT 返回范围外用户

#### Scenario: 返回可见角色绑定、范围外标志与组织归属
- **WHEN** 用户持有多个作用域角色绑定（含操作者范围外或超出操作者委派上限的绑定），且同时属于可管理组织和范围外组织
- **THEN** 对该用户的列表项，系统仅在 `role_bindings[]` 中返回当前操作者只读范围内可见的绑定及逐项 `manageable` 标志、设置 `has_unmanaged_role_bindings = true`，并在 `organizations[]` 中只列出可管理组织且设置 `has_unmanaged_organizations = true`
- **AND** 系统 SHALL NOT 将范围外绑定或范围外组织的标识与名称泄露到响应中

#### Scenario: 无匹配用户
- **WHEN** 指定筛选条件在操作者的数据范围内没有匹配的用户
- **THEN** 系统返回空用户列表和 `total = 0`

### Requirement: 管理员按 ID 查询用户详情
系统 SHALL 提供受 `admin.users.id.get` 权限码保护的 `GET /api/admin/users/:id`；对操作者在 `admin.users.id.get` 权限码下可见的用户返回脱敏资料、按只读范围裁剪的 `role_bindings[]`（含每项 `manageable`）、`has_unmanaged_role_bindings`、当前操作者可管理的 `organizations[]`、`has_unmanaged_organizations`、`protected` 和该用户当前的 `access_version`，以支持安全的逐人编辑。

#### Scenario: 读取可见用户详情
- **WHEN** 有 `admin.users.id.get` 权限的管理员查询数据范围内的用户，包括本人或持有现存 `admin` 绑定的受保护用户
- **THEN** 系统返回该用户的可见 `role_bindings[]`、`has_unmanaged_role_bindings`、范围内组织、隐藏组织标志、`protected` 及当前授权版本，且不返回密码哈希或范围外组织身份
- **AND** 当目标用户持有现存 `admin` 绑定时，即使该绑定因作用域裁剪对区域管理员不可见，`protected` 仍 SHALL 返回 `true`

#### Scenario: 用户有不可见或不可管辖的角色绑定与组织归属
- **WHEN** 目标用户的某个角色绑定或组织归属在操作者可见或可管辖范围之外
- **THEN** 系统将对应 `has_unmanaged_role_bindings` 或 `has_unmanaged_organizations` 设为 `true`，且不向响应泄露范围外组织 ID 或名称

#### Scenario: 详情不可见或缺少权限
- **WHEN** 目标用户不在操作者对 `admin.users.id.get` 的用户数据范围内，或操作者缺少 `admin.users.id.get` 权限
- **THEN** 系统拒绝详情读取，不暴露目标用户的角色绑定、组织归属或授权版本

#### Scenario: 用户不存在
- **WHEN** 管理员按 ID 请求不存在的用户
- **THEN** 系统返回未找到错误，不返回其他用户的归属或授权版本

### Requirement: 管理员创建用户
系统 SHALL 提供受 `admin.users.post` 权限码保护的 `POST /api/admin/users` 接口，允许在 `admin.users.post` 权限码下具有全量作用域（`scope.All`，即持有启用 `admin(global, 0)` 绑定或具备该权限码的 `global` 绑定）的管理员直接创建用户身份，不依赖公开注册验证码，也不触发验证邮件发送。该接口 SHALL 只创建用户身份本身，SHALL NOT 写入角色绑定或组织归属，旧兼容列 `users.role` SHALL 固定写入 `"user"` 且不可由请求指定。新设密码 SHALL 复用与公开注册、修改密码一致的共享密码策略（有效 UTF-8、至少 8 个 Unicode 字符、最多 72 个 UTF-8 字节、包含大写/小写/数字/标点或符号四类 Unicode 字符中的至少 3 类、不含任何 Unicode 控制字符或空白字符、不自动 trim 或 NFKC 归一化，且忽略大小写不得包含目标用户名；DTO 不设 `max`），并使用默认 `cost = 12` 的 bcrypt 存储密码哈希。

#### Scenario: 全量作用域管理员创建用户成功
- **WHEN** 具有 `admin.users.post` 权限且当前对该权限码具备全量作用域（`scope.All`）的管理员向 `POST /api/admin/users` 提交唯一用户名（3–100 字符）、唯一合法邮箱（最多 100 字符）、符合共享密码策略的密码，以及可选昵称（最多 100 字符）和状态（`0` 或 `1`，省略时默认 `1`）
- **THEN** 系统 SHALL 使用默认 `cost = 12` 的 bcrypt 存储密码哈希，创建固定 `role = "user"` 且 `email_verified_at = NULL`（未验证）的用户记录，并在同一事务中确保该用户具有有效初始授权版本
- **AND** 系统 SHALL NOT 触发 SMTP 验证邮件发送
- **AND** 系统 SHALL 返回 HTTP 200 及与 `GET /api/admin/users/:id` 一致的脱敏 `AdminUser` 结构（包含 `id`、默认头像 `/api/avatars/default`、空 `role_bindings[]`、`has_unmanaged_role_bindings: false`、`protected: false`、空 `organizations[]`、`has_unmanaged_organizations: false` 和 `access_version`），且永远不包含密码哈希

#### Scenario: 非全量作用域管理员被拒绝创建用户
- **WHEN** 操作者持有 `admin.users.post` 权限，但其当前对该权限码的数据范围不是全量作用域（包括在并发降权后不再具备 `scope.All`）
- **THEN** 系统 SHALL 返回 HTTP 403 和 `IDENTITY_PERMISSION_DENIED`
- **AND** 系统 SHALL NOT 创建用户记录，且 SHALL NOT 通过冲突错误暴露用户名或邮箱是否已被占用

#### Scenario: 用户名或邮箱与现存记录、待验证邮箱或软删记录冲突
- **WHEN** 全量数据范围管理员提交的用户名或邮箱已被现有用户（含软删除用户的唯一索引占用）或其他用户的 `pending_email` 占用
- **THEN** 系统 SHALL 返回 HTTP 409 和 `IDENTITY_CONFLICT`
- **AND** 系统 SHALL NOT 创建重复用户或把唯一约束冲突返回为 HTTP 500

#### Scenario: 请求结构或密码策略不合法
- **WHEN** 请求缺少必填字段、用户名长度不在 3–100、密码不足 8 个 Unicode 字符、邮箱格式或长度不合法、昵称超长或状态不是 `0`/`1`
- **THEN** 系统 SHALL 按既有结构校验分层返回 HTTP 400 和 `HTTP_REQUEST_INVALID`
- **WHEN** 请求通过结构校验（或经应用层直接调用），但密码不足 8 个 Unicode 字符、超过 72 个 UTF-8 字节、包含 Unicode 控制字符或空白字符、字符类别少于 3 类或忽略大小写包含目标用户名，或用户名/非空昵称为全空白
- **THEN** 系统 SHALL 返回 HTTP 422 和 `IDENTITY_VALIDATION_INVALID`（密码错误携带 `password / IDENTITY_PASSWORD_INVALID` 字段错误，`message: "password does not meet the security requirements"`）
- **AND** 系统 SHALL NOT 调用 bcrypt Hash 或创建用户

### Requirement: 逐人修改角色绑定
系统 SHALL 提供受 `admin.users.id.role-bindings.put` 权限码保护的 `PUT /api/admin/users/:id/role-bindings`，请求为 `{ bindings: [{ role_id, scope_type, organization_id }], expected_access_version }`，成功返回 `{ access_version }`。该请求 SHALL 仅对操作者可管辖（`canManageBinding` 为 `true`）范围内的目标用户 `user_role_bindings` 做差量增删，原样保留操作者不可管辖的既有绑定，且不改变其他用户绑定或用户的组织成员归属；空 `bindings: []` SHALL 仅清空操作者可管辖的绑定。

事务写入 SHALL 遵守全局无死锁加锁顺序（`organizations` → `user_access_versions` → `users` → 升序 `roles` → `user_role_bindings FOR UPDATE`），在锁内先校验 `expected_access_version` 及身份、范围、Scope Ceiling、Grant Ceiling 与引用前提，再比较可管辖绑定集合是否等价：
- **输入与存在性校验**：HTTP DTO 结构校验失败（`bindings` 缺失、项内 `role_id <= 0` 或 `scope_type` 非法，`expected_access_version` 缺失或 `<= 0`）返回 `422 AUTHZ_VALIDATION_INVALID` 并携带对应字段错误（`bindings / AUTHZ_BINDINGS_INVALID`、`expected_access_version / AUTHZ_ACCESS_VERSION_INVALID`）；应用层校验失败（角色不存在、`scope_level × scope_type` 不匹配、`global`/`self` 传入非零 `organization_id` 或 `org`/`org_tree` 传入 `0`/不存在组织）返回 `422 AUTHZ_VALIDATION_INVALID`；目标用户为操作者本人、不存在或已软删除返回 `422 AUTHZ_INVALID_USER`。
- **保护与并发冲突**：目标用户持有受保护身份、请求触及 `admin` 角色、`expected_access_version` 过期或锁复核发现并发漂移，返回 `409 AUTHZ_CONFLICT`。
- **Scope Ceiling 与 Grant Ceiling**：目标用户超出操作者对 `admin.users.id.role-bindings.put` 的用户作用域，或任一提交绑定超出 Scope Ceiling（非全局操作者仅可授予 `scoped` 角色模板；`org` 须位于 `orgSet`；`org_tree` 须位于 `treeOrgSet`，纯 `org` 绑定即便针对叶子组织也不得授予 `org_tree`；禁止授予 `global`/`self`）或 Grant Ceiling（目标角色持有的每项权限码，操作者在该目标作用域下必须具备不弱于目标的覆盖能力），返回 `403 AUTHZ_PERMISSION_DENIED`。
- **幂等与版本**：可管辖目标集合规范化去重后与当前可管辖集合等价时，返回当前 `access_version` 且不调用 `EnsureAndIncrement`；真实差量变化仅提升目标用户一次并使旧 Access/Refresh Token 失效。

#### Scenario: 修改单个普通用户的多条作用域角色绑定
- **WHEN** 有权限的管理员为范围内非本人、非受保护的活跃用户提交合法 `bindings` 集合与当前 `expected_access_version`
- **THEN** 系统仅对操作者可管辖范围内的绑定做差量增删，保留操作者不可管辖的既有绑定且不影响其他用户或组织归属
- **AND** 仅当可管辖绑定真实变化时，系统提升目标用户版本并返回新的 `access_version`，使旧 Access/Refresh Token 失效

#### Scenario: 空集合仅清空可管辖绑定并保留范围外绑定
- **WHEN** 受限管理员对持有范围外绑定的可管理用户提交 `bindings: []` 和当前 `expected_access_version`
- **THEN** 系统 SHALL 仅删除操作者可管辖范围内的既有绑定，范围外或超出委派上限的既有绑定保持原样不被删除

#### Scenario: 过期版本或受保护目标返回冲突
- **WHEN** 请求的 `expected_access_version` 已过期，或目标用户持有现存 `admin` 绑定，或请求包含 `admin` 角色
- **THEN** 系统 SHALL 返回 HTTP 409 和 `AUTHZ_CONFLICT`，不修改任何绑定或授权版本

#### Scenario: 超出 Scope Ceiling 或 Grant Ceiling 被拒绝
- **WHEN** 非全局管理员尝试授予 `global`/`self` 绑定、`global` 模板角色、范围外组织绑定，或仅持单组织 `org` 绑定却尝试授予叶子组织的 `org_tree` 绑定，或目标角色包含操作者在目标作用域下不具备的权限码
- **THEN** 系统 SHALL 返回 HTTP 403 和 `AUTHZ_PERMISSION_DENIED`，不修改任何绑定或授权版本

#### Scenario: 绑定参数、目标用户非法或缺少写入权限
- **WHEN** 请求缺少 `bindings`、包含不存在角色或非法作用域/组织组合、目标用户为本人/不存在/已软删除，或操作者缺少 `admin.users.id.role-bindings.put` 权限
- **THEN** 系统 SHALL 拒绝整次请求（按各自错误码返回 422/403），不部分更新绑定或提升版本

#### Scenario: 逐人角色绑定等价集合与过期等价请求
- **WHEN** 目标用户当前版本匹配，且规范化去重后的可管辖目标集合与当前可管辖集合完全一致
- **THEN** 系统 SHALL 返回当前 `access_version` 且不提升版本，也不重建保留行
- **WHEN** 目标集合与当前等价但 `expected_access_version` 已过期
- **THEN** 系统 SHALL 返回 HTTP 409 和 `AUTHZ_CONFLICT`，不以 no-op 绕过 CAS

#### Scenario: 无变化与真实修改合法先后
- **WHEN** 合法无变化先完成，随后基于同一仍当前版本的真实绑定修改提交
- **THEN** 系统 SHALL 允许两次成功，只有真实修改提升版本并使旧 Token 失效

### Requirement: 管理员修改用户
系统 SHALL 允许管理员修改非保护用户，同时保护自己和管理员用户不被管理端修改。管理员用户更新 SHALL NOT 代改邮箱；邮箱所有权变更由用户本人经密码校验与邮箱验证流程完成。

管理端更新 SHALL 接受省略或空字符串email的合法请求；此时不提出邮箱变更。对任何非空字符串email，系统 SHALL 在业务禁写边界拒绝整次更新，不以可选邮箱格式校验阻断其他合法字段入口。

纯昵称变更与合法全同值更新 SHALL NOT 创建或提升授权版本，也不得使旧有效会话失效；只有本次真实身份/授权状态变化触发对应失效。没有任何合法可更新字段的请求仍拒绝，管理保护和邮箱禁止优先执行。

#### Scenario: 管理员修改普通用户
- **WHEN** 管理员修改另一个非管理员用户的昵称、角色或状态
- **THEN** 系统应用提交的字段
- **AND** 响应返回更新后的脱敏用户信息
- **AND** 仅当本次真实角色或状态变化影响登录态时，系统 SHALL 创建或提升目标用户授权版本
- **AND** 仅发生上述登录态变化时，系统使目标用户旧 Access Token 和 Refresh Token 失效

#### Scenario: 管理员尝试修改自己或其他管理员
- **WHEN** 目标用户是操作者本人，或目标用户持有现存 `admin` 角色绑定（受保护身份）
- **THEN** 系统拒绝修改

#### Scenario: 管理员提交邮箱更新
- **WHEN** 管理员更新另一个可管理且非保护的用户，并提交非空 `email`
- **THEN** 系统 SHALL 拒绝整次更新，并返回既有邮箱字段错误 `IDENTITY_ADMIN_EMAIL_NOT_WRITABLE`
- **AND** 系统 SHALL NOT 改变目标用户的邮箱、待验证邮箱或邮箱验证状态
- **AND** 其他同时提交的资料字段 SHALL NOT 部分生效，目标用户授权版本 SHALL NOT 因该被拒绝请求而改变

#### Scenario: 无邮箱字段的合法资料更新
- **WHEN** 有权限管理员对范围内非本人且非保护用户提交合法昵称、角色或状态字段，不提交email
- **THEN** 系统 SHALL 进入并完成既有用户修改用例，返回更新后的脱敏信息
- **AND** 邮箱、待验证邮箱与验证状态保持不变；版本触发仍按该请求适用的既有规则执行

#### Scenario: 空邮箱不表示清空邮箱
- **WHEN** 合法管理更新包含email空字符串和其他合法字段
- **THEN** 系统 SHALL 将email视为未提出变更并处理其他合法字段
- **AND** 不得清空现有邮箱或绕过本人/受保护用户限制

#### Scenario: 非空邮箱与其他字段混合
- **WHEN** 同一可管理目标请求包含非空email字符串，无论是否满足邮箱地址格式
- **THEN** 系统 SHALL 拒绝整次更新并返回IDENTITY_ADMIN_EMAIL_NOT_WRITABLE字段错误
- **AND** 其他字段、邮箱状态和授权版本均不因该失败请求改变

#### Scenario: 纯昵称变更保留会话
- **WHEN** 有权限管理员只修改可管理非保护用户昵称，身份/授权状态不变
- **THEN** 系统 SHALL 保存昵称并返回脱敏结果，不创建或提升授权版本
- **AND** 此前仍有效的Access/Refresh继续按原版本正常使用；无版本记录的用户不因资料写入创建版本

#### Scenario: 合法全同值更新
- **WHEN** 请求提交了合法可更新字段，但在事务中规范化后全部与当前事实相同
- **THEN** 系统 SHALL 成功返回当前脱敏资料，不提升版本

#### Scenario: 昵称与真实身份状态变化混合
- **WHEN** 请求同时修改昵称及真正影响登录态的已接受角色或状态字段
- **THEN** 系统 SHALL 在同一事务保存并按现行规则处理一次版本失效，旧Access/Refresh拒绝

#### Scenario: 主动Kick不适用资料豁免
- **WHEN** 管理员调用既有强制下线命令或实际状态切换接口
- **THEN** 系统 SHALL 保留其主动失效/状态翻转与版本语义，不因无昵称变化当成no-op

### Requirement: 管理员删除用户
系统 SHALL 允许管理员软删除非保护用户，并在同一数据库事务中清理待验证邮箱与未使用邮箱验证凭据，防止删除前会话 Token 和邮箱验证凭据在用户恢复后重新生效。软删除将用户移入可恢复软删除状态（`deleted_at IS NOT NULL, anonymized_at IS NULL`）；在经受控匿名化释放前，软删除用户的 `username` 与 `email` 仍保留唯一索引占用；用户一旦进入匿名化墓碑终态（`anonymized_at IS NOT NULL`），SHALL 不可恢复。

#### Scenario: 管理员删除普通用户
- **WHEN** 管理员删除另一个非管理员用户
- **THEN** 系统 SHALL 在同一数据库事务中清空该用户的 `pending_email`、将该用户全部 `used_at IS NULL` 的邮箱验证凭据标记为已失效、软删除用户并执行 `EnsureAndIncrement`
- **AND** 系统 SHALL 保留该用户的授权版本记录以及主邮箱与用户名的软删占位，并使其进入可恢复软删除状态
- **AND** 该清理 SHALL NOT 依赖 SMTP 是否启用，且 SHALL NOT 影响其他用户的凭据或已消费凭据的历史时间
- **AND** 任一步失败时系统 SHALL 回滚待验证邮箱清理、凭据失效、用户删除和授权版本变化

#### Scenario: 软删除用户被恢复
- **WHEN** 系统恢复处于可恢复软删除状态（`deleted_at IS NOT NULL, anonymized_at IS NULL`）的用户
- **THEN** 系统 SHALL 沿用删除时已经提升的授权版本
- **AND** 删除前签发的 Access Token、Refresh Token 与未消费邮箱验证凭据 SHALL NOT 重新生效

#### Scenario: 管理员尝试删除自己或其他管理员
- **WHEN** 目标用户是操作者本人，或目标用户持有现存 `admin` 角色绑定（受保护身份）
- **THEN** 系统拒绝删除

### Requirement: 管理员切换用户状态
系统 SHALL 允许管理员切换非保护用户的启用状态。

#### Scenario: 管理员切换普通用户状态
- **WHEN** 管理员对非管理员用户调用 `PUT /api/admin/users/:id/status`
- **THEN** 系统将状态从 `1` 改为 `0`，或从 `0` 改为 `1`
- **AND** 系统 SHALL 通过 `EnsureAndIncrement` 创建或提升目标用户授权版本
- **AND** 系统使目标用户旧 Access Token 和 Refresh Token 失效

#### Scenario: 管理员尝试切换自己或其他管理员状态
- **WHEN** 目标用户是操作者本人，或目标用户持有现存 `admin` 角色绑定（受保护身份）
- **THEN** 系统拒绝操作

### Requirement: 管理员强制用户下线
系统 SHALL 允许管理员主动使非保护用户的旧 token 失效。

#### Scenario: 管理员强制普通用户下线
- **WHEN** 管理员对非管理员用户调用 `PUT /api/admin/users/:id/kick`
- **THEN** 系统 SHALL 通过 `EnsureAndIncrement` 创建或提升目标用户授权版本
- **AND** 系统不修改目标用户资料和用户状态
- **AND** 目标用户旧 Access Token 和 Refresh Token 在后续请求中失效

#### Scenario: 管理员尝试强制下线自己或其他管理员
- **WHEN** 目标用户是操作者本人，或目标用户持有现存 `admin` 角色绑定（受保护身份）
- **THEN** 系统拒绝操作


### Requirement: 软删用户角色绑定生命周期与受控清理
软删除用户 SHALL NOT 通过 `PUT /api/admin/users/:id/role-bindings` 新增或编辑角色绑定（返回 `422 AUTHZ_INVALID_USER`）；其既有 `user_role_bindings` 在角色删除（`DELETE /api/admin/roles/:id`）或用户受控匿名化（`POST /api/admin/users/:id/anonymize`）时 SHALL 随事务原子清理，且独立授权版本记录 SHALL 保留。

#### Scenario: 拒绝为软删除用户写入角色绑定
- **WHEN** 管理员对已软删除用户调用 `PUT /api/admin/users/:id/role-bindings`
- **THEN** 系统 SHALL 返回 HTTP 422 和 `AUTHZ_INVALID_USER`，不修改绑定或版本记录

#### Scenario: 恢复不还原已被清理的绑定或归属
- **WHEN** 软删期间角色被删除或组织归属被受控清理后用户恢复身份
- **THEN** 系统 SHALL 保留清理后的关系事实，不自动恢复角色绑定或组织归属

### Requirement: 管理员查询已软删除用户列表
系统 SHALL 提供受 `admin.deleted-users.get` 权限码保护的 `GET /api/admin/deleted-users?page=&size=&keyword=` 接口，允许在 `admin.deleted-users.get` 权限码下具有全量作用域（`scope.All`）的管理员分页查询处于可恢复软删除状态的用户（`deleted_at IS NOT NULL AND anonymized_at IS NULL`），按 `deleted_at desc, id desc` 排序。列表 SHALL 返回脱敏用户资料、删除时间 `deleted_at`、当前保留的真实 `role_bindings[]` 与 `organizations[]`、受保护标志 `protected` 与 `access_version`，SHALL NOT 返回密码哈希、可信头像对象键或摘要，也 SHALL NOT 包含活跃用户或已匿名化墓碑。

#### Scenario: 全量作用域管理员查询可恢复软删除用户
- **WHEN** 具有 `admin.deleted-users.get` 权限且当前对该权限码具备全量作用域（`scope.All`）的管理员调用 `GET /api/admin/deleted-users` 并可选提供 `keyword`、`page`、`size`
- **THEN** 系统 SHALL 仅返回 `deleted_at IS NOT NULL AND anonymized_at IS NULL` 且匹配用户名、昵称或邮箱关键词的分页记录及对应 `total`
- **AND** 每项返回 `role_bindings[]`、`organizations[]`、`protected` 与 `access_version`，头像 SHALL 返回 `/api/avatars/default`，且响应永远不包含密码哈希或头像存储元数据
- **AND** 持有现存 `admin` 角色绑定的记录 SHALL 标记 `protected = true`

#### Scenario: 已匿名化墓碑不出现在回收站列表
- **WHEN** 某用户已完成受控匿名化（`anonymized_at IS NOT NULL`）
- **THEN** `GET /api/admin/deleted-users` SHALL NOT 返回该墓碑记录，且 `total` SHALL NOT 计入该记录

#### Scenario: 非全量作用域管理员被拒绝查询已软删除用户
- **WHEN** 操作者持有 `admin.deleted-users.get` 权限，但其当前对该权限码的数据范围不是全量作用域
- **THEN** 系统 SHALL 返回 HTTP 403 和 `IDENTITY_PERMISSION_DENIED`
- **AND** 系统 SHALL NOT 泄露任何已软删除用户的身份或归属信息

### Requirement: 管理员恢复软删除用户
系统 SHALL 提供受 `admin.users.id.restore.post` 权限码保护的 `POST /api/admin/users/:id/restore` 接口，允许在 `admin.users.id.restore.post` 权限码下具有全量作用域（`scope.All`）的管理员将非本人、非受保护且处于可恢复软删除状态的用户恢复为活跃状态（`deleted_at = NULL`）。恢复操作 SHALL 沿用软删除时已经提升的 `access_version`，保持 `pending_email` 为空与既有已清理的关系事实，返回与 `GET /api/admin/users/:id` 一致的脱敏 `AdminUser`。

#### Scenario: 全量作用域管理员恢复软删除普通用户
- **WHEN** 具有 `admin.users.id.restore.post` 权限且在事务锁内确认当前对该权限码具备全量作用域（`scope.All`）的管理员对一个非本人、未持有 `admin` 绑定的可恢复软删除用户调用 `POST /api/admin/users/:id/restore`
- **THEN** 系统 SHALL 在单一数据库事务中清除目标用户的 `deleted_at`，保留其既有 `status`、`email`、`email_verified_at` 与当前仍保留的角色绑定/组织关系
- **AND** 系统 SHALL 沿用删除时已提升的 `access_version`，删除前签发的 Access Token、Refresh Token 与未消费邮箱验证凭据 SHALL NOT 重新生效
- **AND** 软删期间已被受控清理的角色绑定或组织归属 SHALL NOT 被自动恢复
- **AND** 响应 SHALL 返回 HTTP 200 及脱敏 `AdminUser`

#### Scenario: 恢复活跃用户或已匿名化墓碑被拒绝
- **WHEN** 目标用户当前处于活跃状态（`deleted_at IS NULL`）或已完成受控匿名化（`anonymized_at IS NOT NULL`）
- **THEN** 系统 SHALL 返回 HTTP 409 和 `IDENTITY_CONFLICT`
- **AND** 系统 SHALL NOT 修改目标用户状态、归属或授权版本

#### Scenario: 恢复不存在用户、本人、受保护身份或非全量范围被拒绝
- **WHEN** 目标用户 ID 不存在
- **THEN** 系统 SHALL 返回 HTTP 404 和 `IDENTITY_USER_NOT_FOUND`
- **WHEN** 目标用户为操作者本人
- **THEN** 系统 SHALL 返回 HTTP 422 和 `IDENTITY_VALIDATION_INVALID`
- **WHEN** 操作者当前对 `admin.users.id.restore.post` 的数据范围不是全量作用域（含并发降权）或目标用户持有 `admin` 角色绑定（受保护身份）
- **THEN** 系统 SHALL 返回 HTTP 403 和 `IDENTITY_PERMISSION_DENIED`
- **AND** 系统 SHALL NOT 改变任何用户记录或授权版本

### Requirement: 管理员受控匿名化已软删除用户
系统 SHALL 提供受 `admin.users.id.anonymize.post` 权限码保护的 `POST /api/admin/users/:id/anonymize` 接口，允许在 `admin.users.id.anonymize.post` 权限码下具有全量作用域（`scope.All`）的管理员对非本人、非受保护且已软删除但尚未匿名化的用户执行不可逆受控匿名化。请求体 SHALL 必填 `confirm_username` 并与事务锁内目标当前 `username` 精确一致。匿名化 SHALL 保留 `users.id` 墓碑行（维持 `audit_logs`、`audit_log_archives`、`files`、`messages` 系列表引用完整）与 `user_access_versions` 行，并在同一数据库事务中释放原 `username` 与 `email` 唯一键、清理 PII 与关联归属；事务提交后再对原可信自定义头像执行受控存储清理。

#### Scenario: 全量作用域管理员受控匿名化软删除普通用户
- **WHEN** 具有 `admin.users.id.anonymize.post` 权限且在事务锁内确认当前对该权限码具备全量作用域（`scope.All`）的管理员对非本人、非受保护且处于可恢复软删除状态的用户提交匹配的 `confirm_username`
- **THEN** 系统 SHALL 在同一数据库事务中：
  - 移除该用户的全部 `user_role_bindings` 与 `user_organizations` 归属关系
  - 将该用户全部剩余 `used_at IS NULL` 的 `email_verification_credentials` 标记为已失效
  - 将 `username` 改写为唯一不可逆占位值 `deleted_<id>_<unix_nano>`、将 `email` 改写为唯一不可逆占位值 `deleted_<id>_<unix_nano>@deleted.invalid`，从而立即释放原用户名与原邮箱的唯一索引占用
  - 将 `password` 置为不可匹配哨兵值 `"!"`，清空 `nickname`、`pending_email`、`email_verified_at` 及全部头像字段（含 `avatar`、`avatar_object_name`、`avatar_content_type`、`avatar_content_sha256`、`avatar_validation_status`、`avatar_validated_at`），将 `status` 置为 `0`，写入 `anonymized_at` 并保持 `deleted_at` 非空
  - 对 `user_access_versions` 执行 `EnsureAndIncrement` 并永久保留该版本记录
- **AND** 事务任一步失败时，系统 SHALL 完整回滚上述全部数据库变更，且 SHALL NOT 提前删除对象存储中的头像对象
- **AND** 匿名化提交后，新用户注册、管理员创建用户与邮箱换绑 SHALL 可以重新使用原用户名与原邮箱，且历史 `audit_logs`、`files`、`messages` 对该 `user_id` 的引用保持完整

#### Scenario: 匿名化提交后受控清理可信头像与忽略历史未验证头像
- **WHEN** 受控匿名化数据库事务成功提交，且目标用户匿名化前具有经系统验证的可信自定义头像对象（`TrustedAvatarObjectName`）
- **THEN** 系统 SHALL 在事务提交后尝试删除私有 `image` bucket 中对应的可信头像对象
- **AND** 若对象删除失败，系统 SHALL 保持匿名化成功响应并记录不含 object key 或底层存储原始错误的受控运行日志
- **WHEN** 目标用户匿名化前仅有历史未验证 `avatar` URL 或默认头像
- **THEN** 系统 SHALL NOT 尝试从对象存储或外部地址删除该历史来源

#### Scenario: 确认用户名不匹配或请求结构无效
- **WHEN** 请求体缺少必填 `confirm_username` 或为空字符串
- **THEN** 系统 SHALL 返回 HTTP 400 和 `HTTP_REQUEST_INVALID`
- **WHEN** `confirm_username` 与事务锁内目标用户当前 `username` 不一致
- **THEN** 系统 SHALL 返回 HTTP 422、`IDENTITY_VALIDATION_INVALID` 及 `confirm_username / IDENTITY_CONFIRM_USERNAME_MISMATCH` 字段错误
- **AND** 系统 SHALL NOT 执行任何清理、改写或版本变更

#### Scenario: 禁止直接匿名化活跃用户或重复匿名化墓碑
- **WHEN** 目标用户仍处于活跃状态（`deleted_at IS NULL`）或已经完成匿名化（`anonymized_at IS NOT NULL`）
- **THEN** 系统 SHALL 返回 HTTP 409 和 `IDENTITY_CONFLICT`
- **AND** 系统 SHALL NOT 改写目标用户、清理归属或删除头像对象

#### Scenario: 匿名化不存在用户、本人、受保护身份或非全量范围被拒绝
- **WHEN** 目标用户 ID 不存在
- **THEN** 系统 SHALL 返回 HTTP 404 和 `IDENTITY_USER_NOT_FOUND`
- **WHEN** 目标用户为操作者本人
- **THEN** 系统 SHALL 返回 HTTP 422 和 `IDENTITY_VALIDATION_INVALID`
- **WHEN** 操作者当前对 `admin.users.id.anonymize.post` 的数据范围不是全量作用域（含并发降权）或目标用户持有 `admin` 角色绑定（受保护身份）
- **THEN** 系统 SHALL 返回 HTTP 403 和 `IDENTITY_PERMISSION_DENIED`
- **AND** 系统 SHALL NOT 修改目标用户、角色绑定/组织归属、授权版本或头像对象

#### Scenario: 启动 Seed 不恢复已匿名化墓碑
- **WHEN** 系统启动执行 `SeedAdminUser` 检查配置管理员用户
- **THEN** Seed 查询 SHALL 仅匹配 `anonymized_at IS NULL` 的记录，绝不恢复任何已匿名化墓碑

