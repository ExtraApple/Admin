# 管理工作台前端约定与回归清单（`web/`）

> 本文记录 React 管理工作台的 API Client 协议、会话安全、Scoped RBAC UI 约束、Radix Portal 样式陷阱与前端验证门禁。行为契约以 [`openspec/specs/admin-workbench/spec.md`](../../openspec/specs/admin-workbench/spec.md) 与 [`openspec/specs/api-response-contract/spec.md`](../../openspec/specs/api-response-contract/spec.md) 为准。

## 技术栈与入口边界

- **技术栈**：React 19、TypeScript、Vite、Tailwind CSS 4、Radix UI / shadcn/ui、TanStack Table、Vitest（版本以 `web/package.json` 为准）。
- **正式入口**：运行时入口为 `web/index.html`（`web/src/App.tsx`）；`web/preview.html` 仅为静态视觉参考，不是登录或业务数据入口。

## API Client 与会话安全契约

- **唯一业务 JSON Client**：所有业务 JSON 请求必须经 `web/src/lib/api.ts`（`api.get/post/put/delete`）发起：
  - 仅接受 `{code, error_code, msg, data}` 四字段信封，且 HTTP 状态码须与 `code` 一致，成功要求 `error_code === ""` 与 `msg === "success"`。
  - 禁止保留旧信封兼容层、字段别名或按英文错误文案分支判断。
  - 文件下载走 `api.blob`，头像走 `api.image`，原始 OpenAPI 文档走 `api.raw`；仅允许同源路径，公开认证/头像/文档入口不得附加 `Bearer` Token。
- **错误码映射与脱敏**：稳定 `errorCode` 统一在 `web/src/lib/errors.ts` 映射为中文提示（如修改共享错误文案，必须同步更新 `testsupport/testdata/api-response-contract.json`，前后端单测均会逐字断言）；422 的 `data.fields[]` 按 JSON 字段名映射（支持同字段多项错误）。严禁在页面展示原始异常对象、内部 cause、堆栈、密码、Token 或被拒绝的敏感输入值。
- **内存会话与 Cookie 协议**（`web/src/lib/session.tsx`）：
  - Access Token 与用户上下文仅驻留内存；Refresh Token 仅由 HttpOnly Cookie 承载，控制请求必须携带 `X-Admin-Request: 1`，`/api/refresh` 另须携带不可预测的 `X-Refresh-Attempt-ID`。
  - `localStorage`（`admin-workbench.auth.*`）仅用于跨标签协调非凭据事件，严禁持久化 Token、用户资料或权限列表。
  - Logout 失败必须跨刷新保留退出待确认标记并展示重试入口，未获服务端确认前不得宣称退出成功。

## 模块所有权与 Scoped RBAC 前端不变量

- **严格分离写入所有权**：用户定向角色绑定写入（`PUT /api/admin/users/:id/role-bindings`，页面 `/users/:id/role-bindings`）归属 Authorization；用户人事组织归属写入（`PUT /api/admin/users/:id/organizations`）归属 Organization。前端不得通过读取整组成员后整组覆盖来模拟逐人修改。
- **受保护用户判定**：统一读取 `AdminUser` / `DeletedAdminUser` 的 `user.protected` 布尔字段，**禁止**扫描 `user.role_bindings` 中是否存在 `role_code === 'admin'`（区域管理员不会收到被隐藏的 `global` 绑定）。
- **范围外绑定与 409 冲突重载**：
  - `UserRoleBindingsForm` 须将可见的 `manageable === false` 绑定隔离为只读区，且提交 `bindings[]` 时绝不带上它们；缺少 `admin.organizations.tree.get` 权限时跳过请求 `/api/admin/organizations/tree`。
  - 发生 `409 AUTHZ_CONFLICT` 重载最新数据后，若草稿中某角色已由 `scoped` 改为 `global` 而草稿行仍保留非 `global` 作用域，**禁止**渲染成“禁用态且伪装为 `global`”的假选择器——必须保持选择器可交互并如实展示不匹配项，直到用户手动切换为 `global`（并自动归零 `organization_id`）。
- **异步确认弹窗防竞态**：诸如 `useRoleDelete` 在删除确认框内异步拉取 `/api/admin/roles/:id/bindings` 的 Hook，必须在发起变更前与组件卸载时递增/失效请求序号，防止晚到响应覆写错误态或已卸载状态。
- **只读核对视图**：`/authorization-overview` 与 `/authorization-risks` 不得直接执行修复写入；`ScopeBand` 必须按 `scope.scope_mode`（`global` / `scoped` / `self`）渲染范围边界。

## Radix Portal、CSS 变量与响应式陷阱

- **`:root` 变量作用域**：Radix UI Portal 挂载在 `document.body` 下，脱离页面局部容器类。凡下拉菜单、选择器、弹窗、抽屉用到的 `--mg-*`、背景色、边框色与 `--popover-shadow` 变量，必须全部声明在 `:root`，防止浮层变透明或丢失对比度。
- **浮层对齐与防溢出**：操作浮层须显式声明对齐方向（桌面右对齐、窄屏左对齐）并启用视口碰撞翻转，防止裁切；桌面端下拉/选择项须保留左侧指示器缩进。
- **响应式断点与触控高度**：
  - 桌面侧栏固定 `228px`；`<= 850px` 切换为导航 Sheet；操作按钮桌面端保持 `32px` 紧凑高度，`<= 850px` 放宽至 `>= 44px` 触控目标。
  - `<= 520px` 元数据与详情网格回退为单列堆叠；抽屉头部右侧预留安全间距（如 `48px`），避免标题与关闭按钮重叠。
- **结构化详情与瞬态状态重置**：
  - 合法 JSON 对象/数组使用 2 空格缩进并设置安全折叠/截断阈值；复制失败提示放在独立的 `role="alert"` 区域。
  - 切换选中记录或重新打开抽屉/弹窗时，必须重置复制提示、展开折叠态与局部表单错误；保持未保存编辑导航拦截、Escape 关闭与触发器焦点恢复在桌面端及移动端 Sheet 中一致可用。

## 前端验证门禁

前端每次最终修改后必跑：

```powershell
npm --prefix web run typecheck
npm --prefix web run test
npm --prefix web run build
```

- 任何 UI Bug 修复或交互功能变更，都必须同步补充或更新 `web/src/pages/` 或 `web/src/components/` 下对应的 `*.test.tsx` 回归测试。
- 涉及布局、浮层或 CSS 变量调整时，有浏览器运行环境应做实页验证；无可用浏览器环境时须显式说明未覆盖的视觉项。
