# 使用 OpenSpec 作为系统行为的事实来源

## 状态

已接受并持续生效；**Trellis Mode A 修订注记**：`openspec/specs/` 仍为当前系统行为的唯一事实来源，但原变更草案/归档工作区 `openspec/changes/` 已停用（不再新建 `openspec/changes/` 目录），任务规划与执行统一改由 `.trellis/tasks/` 承担，行为变更直接更新 `openspec/specs/` 并通过 `openspec validate --specs --no-interactive` 校验。

## 决策记录（历史原文）

项目将 `openspec/specs/` 作为当前系统行为的唯一事实来源并纳入版本控制；`openspec/changes/` 仅作为本地开发阶段的变更草案与归档工作区（已加入 `.gitignore`，不纳入公开仓库），变更验收完成后须同步回 `openspec/specs/`。外部讨论、请求或缺陷记录渠道不构成实现规格；`docs/` 只补充实现、运维、测试和背景信息，以避免多套需求文档同时描述行为而逐渐不一致。
