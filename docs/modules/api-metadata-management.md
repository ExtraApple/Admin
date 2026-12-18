# API 管理

> 本文只保留 API 元数据和运行时策略边界。接口契约以本地 `http://localhost:8080/docs` 与 `http://localhost:8080/docs/openapi.json` 为准；当前行为以 [`openspec/specs/api-management/spec.md`](../../openspec/specs/api-management/spec.md) 为准。

## 模块边界

`internal/apimetadata` 维护 API 元数据、运行时访问策略、权限同步和菜单按钮生成。

API 元数据不会创建或替换 Gin 路由。真实路由由业务模块声明 Route Descriptor，App 通过 Route Catalog 统一注册。

## 关键规则

- `method + path` 唯一，创建和修改时规范化方法与路径；API Metadata 不创建或替换 Gin 路由。
- 列表和详情只读投影当前 Route Catalog 状态：`matched`、`metadata_only`、`access_mismatch`；同步影响预览还会标注 `catalog_only`。命中 Route Catalog 的列表与详情同时返回只读字段 `expected_need_auth` 与 `expected_permission_code`（`metadata_only` 省略），且列表接口支持按 `route_state` 查询筛选。状态不持久化，Route Catalog 是运行时路由唯一事实来源。
- `need_auth=0` 只表示请求不经过统一 Bearer 中间件，不表示匿名可访问。`GET /api/user/messages/ws` 属于此类：升级仍必须提供一次性 ticket，并经 Origin 和用户启用状态校验；`POST /api/user/messages/ws-ticket` 仍为 `Authenticated`。
- API 权限同步按 Route Catalog 的 `fact.PermissionControlled` 分流：仅 `PermissionControlled && NeedAuth=1` 候选补齐空权限码（优先采用 Route Catalog 的 `DefaultPermissionCode`，为空时才按 Method + Path 派生），已有权限不重复创建；非 `PermissionControlled`（`Public` 与 `Authenticated`）路由若残留非空 `permission_code`，无菜单绑定时会被显式清空并回收孤立权限，存在菜单绑定时记入 `blocked` 阻塞列表（全部阻塞且无可执行项时返回冲突 `API_META_CONFLICT`）。一次同步的 API、菜单码、权限、角色授权及适用用户版本共同提交或回滚。
- 路由同步只消费当前 Route Catalog Snapshot，不扫描 Gin Engine；已有管理员名称、分组、权限码、备注、排序和策略字段不被同步覆盖，返回实际创建统计。
- 权限同步响应包含 `created`、`created_count`、`updated_api`、`cleared_api`、`reclaimed_permissions` 与 `blocked`：`created`/`created_count` 只包含最终提交且实际新增的权限（恢复既有权限不算新建），`updated_api` 统计补齐空码项，`cleared_api`、`reclaimed_permissions` 与 `blocked` 分别统计清空残留权限码、回收孤立权限及因菜单绑定而阻塞的条目。失败不返回部分成功统计。
- 修改已绑定菜单的权限码、API 状态或删除 API 时，菜单、关联 API、权限、角色授权和用户 access version 保持事务原子性；失败完整回滚。对已绑定菜单的 API 通过 `PUT /api/admin/apis/:id` 显式提交空 `permission_code` 时拒绝并返回冲突（`API_META_CONFLICT`）。
- 公开、停用或不需要认证的 API 不得生成按钮菜单；按钮父级只能是目录或页面。生成按钮会确保权限记录并建立 `menu_apis` 关联。
- 漂移治理写入接口：`POST /api/admin/apis/align`（权限码 `admin.apis.align.post`，预览 `operation="align"`）按当前 Route Catalog 期望值单条或批量原子对齐 `access_mismatch`；`POST /api/admin/apis/prune-metadata-only`（权限码 `admin.apis.prune-metadata-only.post`，预览 `operation="prune-metadata-only"`）在单事务内批量硬删除全部无菜单绑定的 `metadata_only` 记录并回收孤立权限（存在菜单绑定时阻断）。两者均受 `impact-preview` 与 `expected_fingerprint` 保护。
- 高影响 API 写入先调用 `POST /api/admin/apis/impact-preview`，再提交 64 位小写 SHA-256 `expected_fingerprint`；删除使用 `X-Expected-Fingerprint`。陈旧指纹返回 `API_META_CONFLICT`，不自动重放或覆盖并发修改。
- `POST /api/admin/apis/impact-preview` 复用 `admin.apis.get`，覆盖更新、删除、路由同步、权限同步、按钮生成、授权漂移对齐（`align`）与废弃元数据批量清理（`prune-metadata-only`），返回规范化目标、安全影响摘要和 fingerprint；预览不修改元数据、权限、授权版本、缓存或 Route Catalog。

## 工作台集成

管理工作台已落地 `/apis` 页面（需要 `admin.apis.get`），支持按 `route_state` 筛选与展示 Route Catalog 期望对照（`expected_need_auth`、`expected_permission_code`），并提供路由同步、权限同步、单条与批量授权漂移对齐及 `metadata_only` 批量清理的预览确认与提交闭环。

## API 文档

自动化 API 文档由 `internal/apidoc` 根据 Route Catalog 和 API Metadata Snapshot 生成：

```text
GET /docs
GET /docs/openapi.json
```

具体导入和使用方式见 [api-documentation.md](../runbooks/api-documentation.md)。
