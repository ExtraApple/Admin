# 架构演进与早期设计背景（只读历史归档）

> **只读历史归档 — 非现行事实来源**
> 本文从已删除的 `docs/modify/`（7 篇早期重构、路线图与安全讨论草稿；完整原文保留在 Git 历史，可通过 `git log -- docs/modify/` 查阅）提炼而来，仅用于交代关键架构决策的形成脉络。
> **现行系统行为、架构约束与代码入口请统一查阅**：
> - 行为事实来源：[`openspec/specs/`](../../openspec/specs/)
> - 长期架构决策：[`docs/adr/`](../adr/)
> - 代码与模块导航：[`docs/module-navigation.md`](../module-navigation.md)
> - 文档总入口与治理规则：[`docs/README.md`](../README.md)

## 阶段 1：权限链路演进

项目早期仅通过单字段 `users.role = "admin"` 区分管理员与普通用户。为支持精细化授权与实时失效，权限体系逐步演进为以下核心结构：

- **RBAC 与动态接口授权**：以 `roles / permissions / apis / menus` 为权限核心，路由挂载统一动态权限中间件，取代接口级硬编码角色判断。
- **菜单与 API 权限码联动**：菜单目录、页面与按钮统一绑定权限码，支持菜单与 API 绑定、权限码联动更新、从 API 生成按钮菜单以及影响预览门禁（见 [ADR 0003](../adr/0003-permission-code-unifies-menu-and-api-authorization.md)）。
- **组织数据范围与只读核对视图**：建立按本人、本组织、本组织及子组织、全部数据过滤的数据范围体系，并收敛为用户视角归属管理与范围感知授权总览／风险读模型（见 [ADR 0012](../adr/0012-user-oriented-membership-management.md)、[ADR 0013](../adr/0013-authorization-overview-as-scope-aware-read-model.md)）。
- **独立授权版本存储**：将授权版本从 `users.token_version` 迁出至 Authorization 独占的 `user_access_versions` 表，通过 `EnsureVersion` / `EnsureAndIncrement` 支撑权限变更、密码修改与强制下线的即时生效（见 [ADR 0004](../adr/0004-authorization-owns-access-version-storage.md) 与历史停机切换记录 [`access-version-storage-switch.md`](access-version-storage-switch.md)）。

## 阶段 2：从传统技术分层到模块化分层单体

早期代码按技术职责横向分散在顶层 `handler/`、`service/`、`model/`、`dto/`、`router/`、`middleware/`、`initialize/`、`global/` 与 `utils/` 目录中。随着业务增长，`service` 膨胀为巨型平铺包，单业务变更需跨多目录往返，直接依赖 `global.*` 服务定位器导致测试隔离困难，路由、API 同步、OpenAPI 与跨模块事务缺少清晰所有者。

为此项目退役全部传统横向目录，确立「**业务模块优先、复杂模块内部再分层**」的模块化分层单体（不拆分微服务）：

- **固定业务边界**：业务归属统一落入 `internal/<module>`（连同 `internal/app` 与 `internal/platform` 共 14 个一级目录）；复杂模块按 `adapters -> application -> domain` 单向依赖，简单模块保持扁平以避免形式化分层。
- **最小 Contract 与唯一 Route Catalog**：跨模块调用统一通过调用方声明的最小 `contracts.go` 接口解耦；静态路由、访问等级、默认权限码与审计分类收敛至 `internal/routecatalog` 唯一声明，由 `internal/apidoc` 自动生成 OpenAPI 文档。
- **薄组合根与自动门禁**：`internal/app` 作为唯一薄组合根负责依赖注入、Gin 注册与迁移／Seed 编排，不再直写业务表；基础设施构造收口至 `internal/platform`，并由 `testsupport/` 中的 20 项 `TestArchitecture*` 架构边界与命名长度 AST 测试持续守卫（见 [ADR 0006](../adr/0006-modular-layered-monolith-contracts-and-composition-root.md)、[ADR 0008](../adr/0008-authorization-and-audit-ports-on-demand.md)、[ADR 0016](../adr/0016-thin-composition-root-and-module-evolution-ownership.md) 与 [模块导航](../module-navigation.md)）。

## 阶段 3：文件上传安全 V1 → V2 演进背景

改造前，普通文件与头像上传主要依赖客户端文件名、扩展名和声明 MIME，无法可靠阻止伪装文件、损坏内容、超大 multipart 请求及不可信外部头像 URL。

- **V1 已落地基线**：在 multipart 解析前限制请求体并强制单 `file` part；服务端生成 object key 并清洗文件名；管理员普通文件严格限定为 PDF、UTF-8 TXT、UTF-8 CSV 且强制应用侧受控附件下载；用户头像限定 JPEG、PNG、WebP，完整解码剥离元数据、限制尺寸后重编码为标准 JPEG / PNG；对实际存储字节计算服务端 SHA-256 完整性基线（不用于去重或替代恶意文件扫描），同步输出结构化安全审计，并确立消息图片的绑定、清理归属与轮转策略（见 [文件管理运维手册](../runbooks/file-management.md) 与 [ADR 0009](../adr/0009-message-image-cleanup-ownership-and-rotation.md)）。
- **V2 保留候选方向（未承诺排期、不隐式开启）**：外部恶意文件扫描（ClamAV / ICAP / 云扫描）、隔离区、历史对象异步限速重验、上传限流、存储配额、批量上传，以及新增文件类型（如 Office / 压缩包）的独立风险评估。

## 阶段 4：前端工作台与消息领域收敛

- **React 19 管理工作台与会话演进**：项目从纯后端接口扩展为 `web/` 下的 React 19 + TypeScript 管理工作台，统一 `{code, error_code, msg, data}` 响应信封与集中 API Client；认证会话由早期 Access Token 黑名单切换为「内存 Access Token + Host-only / HttpOnly / SameSite=Strict `admin_refresh` 会话 Cookie + Redis 独立登录会话（SID）」，覆盖登录、续期、多标签协调与退出未确认恢复（见 [ADR 0011](../adr/0011-react-frontend-and-customizable-ui-stack.md)、[ADR 0014](../adr/0014-browser-session-recovery.md)）。
- **内部消息领域收敛**：内部消息从早期设想的多模式站内信收敛为「仅通知公告」单模（移除私信与管理员群发，生命周期限定 `published` / `edited` / `revoked` / `expired`），确立单用户 100 条滑动收件箱保留窗口、RabbitMQ Outbox / Consumer / DLQ 投递，以及基于 `Public` 路由 + 一次性 ticket 的 WebSocket 实时刷新链路（见 [ADR 0015](../adr/0015-announcement-only-messaging-and-inbox-retention-window.md)）。

---

> **已退役 `TODO.md` 远期设想附注**：原根目录 `TODO.md` 已退役，其中仅余 2 条未立项远期设想留存备查——**多语言字典**、**日志按月分表策略**（后续如需实施，统一经 `.trellis/tasks/` 与 `openspec/specs/` 评审立项）。
