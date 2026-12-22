# 历史架构决策摘要（只读归档）

> **只读历史归档 — 非现行事实来源**
> 本文从已退役的 `docs/adr/`（16 份历史架构决策记录，编号 `0001`–`0017`，完整原文保留在 Git 历史，可通过 `git log -- docs/adr/` 查阅）提炼而来，仅用于保留关键技术选型的背景、取舍与被否决方案。
> **现行行为、编码规范与模块入口请统一查阅**：
> - 系统当前可观察行为：[`openspec/specs/`](../../openspec/specs/)
> - 代码导航、架构编码约定与验证门禁：[`docs/module-navigation.md`](../module-navigation.md)
> - 文档总入口：[`docs/README.md`](../README.md)

---

## 一、架构与工作流基线

### 0001 — OpenSpec 作为系统行为事实来源
- **决策**：将 `openspec/specs/` 作为系统外部可观察行为的唯一事实来源并入库；`openspec/changes/` 仅作本地变更草案与归档工作区（`.gitignore` 不入库），验收后合并回主规格并通过 `openspec validate --specs --no-interactive` 校验。
- **取舍**：避免多套需求文档、聊天记录或 Issue 描述互相漂移；`docs/` 仅补充实现导航、编码规范、运维手册与背景。

### 0002 — 开发阶段使用 AutoMigrate 与幂等 Seed
- **决策**：开发演进期继续使用 GORM `AutoMigrate` 与幂等 Go Seed 初始化基础数据，暂不维护正式 SQL migration 目录。
- **取舍**：显著降低快速演进期的模型调整成本；待核心表结构稳定并进入正式生产演进时，需切换为显式可审查的 SQL migration 工具。

### 0006 — 模块化分层单体、调用方 Contract 与唯一组合根
- **决策**：退役早期按技术横向划分的 `handler/service/model/router/global` 目录，固定 `internal/` 下 14 个一级模块；复杂模块内部按 `adapters -> application -> domain` 单向依赖，简单模块保持扁平；跨模块能力由调用方在 `contracts.go` 声明最小接口，`internal/app` 作为唯一组合根与 Gin 路由注册点，`internal/routecatalog` 作为静态路由与 OpenAPI 唯一事实源。
- **取舍**：在不拆分微服务的前提下消除巨型平铺包与全局服务定位器耦合，让业务边界、事务所有权和路由契约可通过 AST 测试持续验证。

### 0008 — 授权与审计端口按需引入，不留未接线接缝
- **决策**：区分“有书面规格依据的预留扩展点”与“从未注入却形同放行的死接缝”；删除 `files` 中长期为 `nil` 的未接线对象级授权与审计端口，并引入 AST 测试强制校验各模块 `Dependencies` 标注的 `required` 字段均已被组合根装配。
- **被否决方案**：用注释保留未接线代码（实测证明 `authorize()` 存在本身会反复误导审计者以为已实现对象级判权）。

### 0016 — 薄组合根与模块演进所有权
- **决策**：收紧 `internal/app` 边界（AST 禁止直接查询/写入业务表），将跨模块读聚合、后台清理编排与启动期数据演进钩子（`PreMigrate` / `PostMigrate`）归还所属模块；明确扁平模块仅在出现多适配器、跨模块核心不变量或领域复杂度提升时才升级为三层结构。
- **被否决方案**：把 `dictionary` 等简单 CRUD 一刀切拆成三层（制造透传样板、降低模块深度）；把 `internal/app` 拆成 `wiring/jobs/bridges` 而不归还所有权；提前为单个 `/api/ready` 探针抽象通用注册框架。

---

## 二、身份、会话与文件安全

### 0004 — Authorization 拥有独立授权版本存储
- **决策**：将授权版本从 `users.token_version` 迁出至 Authorization 独占的 `user_access_versions` 表，作为全局凭据失效的唯一持久化版本源，通过停机切换退出旧字段与镜像写。
- **取舍**：相比 Redis 存储，MySQL 表提供清晰的持久化与事务一致性（授权变更与版本递增同事务提交），代价是受保护请求需读取授权版本。

### 0010 — 身份邮箱确认与替换按用户行锁线性化
- **决策**：当“验证待确认邮箱”与“发起新的邮箱替换”并发到达时，通过用户行锁按提交顺序线性化，任何事务不得静默覆盖已提交邮箱事实或丢失最新 `pending_email`。

### 0014 — 浏览器会话恢复与独立登录会话撤销
- **决策**：用「内存 Access Token + Host-only/HttpOnly/SameSite=Strict `admin_refresh` Cookie + Redis 独立登录会话（SID）」替代纯内存双 Token 与 Access 黑名单退出。普通退出只撤销当前 SID 不提升授权版本；安全/授权变更仍提升 `user_access_versions` 全局失效。Redis 原子轮换提供固定 30 秒同尝试恢复窗口（防丢响应误判重放），多标签通过原生 Web Locks 与非凭据 `localStorage` 事件键串行化协调。
- **被否决方案**：Refresh 存 `localStorage`（XSS 直接窃取续期凭据）；无状态 Refresh（无法立即撤销单次登录）；普通退出提升授权版本（误杀其他设备登录）；严格一次消费无恢复窗口（网络丢包即误判重用攻击）；MySQL 建会话表（增加跨存储迁移成本，转而接受 Redis 成为认证安全依赖）。

### 0009 — 消息图片清理由 Files 持久化管理并排除未绑定轮转
- **决策**：Files 拥有 `message_image_cleanup_jobs` 持久化清理队列（`retry_count` 由 MySQL `>= 8.0.16` `CHECK (0–24)` 约束），先登记原始存储位置、删对象成功后再同事务删记录；轮转任务排除未绑定消息图片与待清理对象。
- **取舍**：增加队列与人工 dead 处置，但彻底避免“先删记录再删对象失败导致孤立对象永久泄漏”以及清理与热冷轮转竞态。

---

## 三、授权模型与 Scoped RBAC 演进

### 0003 — 权限码统一菜单可见性与 API 授权
- **决策**：角色授权、菜单节点与 API 元数据共享同一套稳定 `permission_code`，菜单控制前端入口可见性，API 中间件控制后端放行。
- **取舍**：消除前后端双套权限错位，代价是权限码变更需联动校验菜单、API、角色与会话失效。

### 0012 — 面向用户的归属关系维护
- **决策**：管理员用户列表与详情读取真实多归属关系并暴露隐藏归属标志；用户角色与组织归属写入均改为用户定向 `PUT`（携带 `expected_access_version` 乐观锁，409 冲突要求重载核对），并保留操作者可管辖范围之外的既有归属。
- **取舍**：取代早期“读取全组再覆盖整组成员”的脆弱模式，清晰拆分 Authorization 与 Organization 各自所有权，不伪造跨模块原子保存。

### 0013 — 授权总览作为作用域感知只读模型
- **决策**：后端在 Authorization Application 提供按操作者数据范围裁剪的聚合只读总览与分页风险清单，聚焦高影响配置风险（已分配停用菜单、缺权限码菜单、已绑定用户的空权限角色、可管辖无角色用户），所有修复跳转回对应领域详情页执行。
- **被否决方案**：前端拼装多接口自行重算授权规则（快照不一致且复制业务规则）；首版做逐用户精确有效权限差分（复杂度过高）。

### 0017 — 迁移至按权限码求解的作用域角色绑定（Scoped RBAC）
- **决策**：执行开发期 Clean Cutover，纯化 `roles` 为能力模板（`scope_level`: `global` / `scoped`），以四元组 `user_role_bindings(user_id, role_id, scope_type, organization_id)` 替代 `user_roles` 与 `role_data_scopes`；全仓读写统一按当前操作 `permCode` 求解作用域（彻底消除跨组织权限串位）；`user_organizations` 回归纯人事归属与消息受众；分级授权强制 Scope Ceiling + Grant Ceiling 与范围外绑定保留；确立全仓 InnoDB 规范锁序（`organizations → user_access_versions → users → roles(ASC) → user_role_bindings`）。
- **被否决方案**：引入外部 ReBAC 服务如 OpenFGA / SpiceDB（引入独立部署与跨存储双写一致性复杂度，而单体核心诉求“组织树 × 角色模板 × 权限码”在单 MySQL 事务内即可强一致闭环）；新旧表双写兼容过渡（长期背负双心智模型）；业务调用方二次展开 `DescendantIDs`（破坏单组织 `org` 与子树 `org_tree` 隔离）。

---

## 四、前端工作台与内部消息

### 0011 — 管理端采用 React 与可定制组件路线
- **决策**：`web/` 采用 React + TypeScript + Vite + Tailwind CSS + 按需 shadcn/ui（基于 Radix UI，不选 Base UI），所有业务 JSON 经单一 `web/src/lib/api.ts` 严格校验 `{code, error_code, msg, data}` 信封；角色权限与菜单维持独立只读详情与独立编辑页，保存前展示影响摘要。
- **被否决方案**：成套后台管理模板或 Element Plus（外观与交互束缚过重，难以承接定制化授权剖面与契约错误映射）；全裸 Radix UI 自建所有基础控件（通用表单维护成本过高）。

### 0007 — 内部消息采用动态受众、跨组织独立副本与异步 Outbox
- **决策**：新增独立 `internal/messaging` 模块；公告受众按当前组织/角色关系动态计算；跨组织发布为每个目标组织生成独立副本并绑定组织分类；WebSocket 仅作为一次性 ticket（60s）鉴权的可恢复刷新通道；RabbitMQ 采用事务 Outbox + Publisher Confirm + 消费者手动 ACK + 5 级重试与 DLQ，Broker 不可用时不回滚消息主事务；邮箱验证作为外部通知资格的最小同步 SMTP 能力（禁 opportunistic TLS 降级）。

### 0015 — 收敛内部消息为单一通知公告与 100 条收件箱窗口
- **决策**：移除私信、管理员群发与收件箱物理删除入口，仅保留通知公告单模与单用户 100 条滑动收件箱保留窗口（超出自动滑出但不删共享公告主体与审计记录）。
- **被否决方案**：超 100 条时物理删除最旧公告主体（误伤其他组织或制度公告、破坏审计引用）；仅在前端隐藏私信与群发（后端长期背负无产品价值的冗余代码与路由）。
