# 历史归档索引（只读）

> **只读声明**：`docs/archive/` 仅用于保存早期架构演进摘要、已退役迁移记录与历史时点评审／验收证据，**不构成当前系统行为或开发规范的事实来源**。

查找现行有效文档，请转至：

- **文档总入口与维护约定**：[`docs/README.md`](../README.md)
- **系统当前可观察行为**：[`openspec/specs/`](../../openspec/specs/)
- **代码导航、架构编码约定与验证门禁**：[`docs/module-navigation.md`](../module-navigation.md)

## 归档内容

| 路径 | 类型 | 说明 |
| --- | --- | --- |
| [`architecture-decisions.md`](architecture-decisions.md) | 历史决策摘要 | 从已退役的 `docs/adr/`（16 份历史架构决策记录，编号 `0001`–`0017`）提炼的核心决策、被否决方案与取舍理由 |
| [`architecture-evolution.md`](architecture-evolution.md) | 演进摘要 | 从已删除的 `docs/modify/`（7 篇历史重构、对比与路线图草稿）提炼的 4 阶段早期架构演进背景，以及已退役根目录 `TODO.md` 遗留远期设想附注 |
| [`access-version-storage-switch.md`](access-version-storage-switch.md) | 历史迁移记录 | 原 `docs/runbooks/` 下的 `user_access_versions` 停机切换与 `users.token_version` 退出记录（已完成并退役，非日常运维入口） |
| [`reviews/`](reviews/) | 只读评审快照 | 原 `docs/reviews/` 整体迁入，包含 19 篇时点性架构／契约评审报告（2026-09 至 2026-10）及 [`reviews/evidence/`](reviews/evidence/) 下的联合验收记录（2 篇验收报告、25 份脱敏 JSON 证据与 2 组截图，2026-10 至 2026-11） |

## 归档维护说明

- `reviews/` 保留原始时点记录以维持历史溯源，不按后续迭代改写内容；其中提及的旧规格计数或已退役本地变更目录均属当时快照。
- 已退役的 `docs/adr/`、`docs/modify/` 原稿与根目录 `TODO.md` 均完整保留于 Git 历史，需要核对原文细节时可通过 `git log` 检出。
