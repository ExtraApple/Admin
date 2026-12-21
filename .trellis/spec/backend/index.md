# Backend Development Guidelines

> Project-specific backend conventions for Go (`internal/`, `main.go`, `testsupport/`).

## Guidelines Index

| Guide | Covers |
| --- | --- |
| [Architecture & Naming](./architecture-and-naming.md) | 14 `internal/` modules, thin `internal/app` composition root, Route Descriptor, response envelope, 24-char AST naming limit, GORM `Limit(1).Find` & sanitized logging |
| [Scoped RBAC & Lock Order](./scoped-rbac-and-locking.md) | `user_role_bindings`, `roles.scope_level`, per-permission `Resolve*Scope`, Scope/Grant Ceiling, canonical InnoDB lock order, audit classification |
| [Verification Gates](./verification-gates.md) | Mandatory architecture/AST tests, route catalog tests, module tests, real MySQL/Redis/MinIO/RabbitMQ gates, OpenSpec validation |

## Pre-Development Checklist

- [ ] Read `docs/module-navigation.md` for affected module ownership and entrypoints.
- [ ] Confirm cross-module calls use caller-owned minimal interfaces in `contracts.go`, wired by `internal/app`.
- [ ] Check [Architecture & Naming](./architecture-and-naming.md) before introducing new exported types, functions, methods, routes, or GORM queries.
- [ ] If observable behavior changes, read the matching `openspec/specs/<capability>/spec.md` (or `{TASK_DIR}/research/behavior-contract.md` for specs > 24 KB) and `CONTEXT.md`.

## Quality Check

- [ ] No business orchestration, cross-module aggregation, or direct business-table queries/writes added to `internal/app/`.
- [ ] Every new/changed HTTP endpoint is declared via `internal/routecatalog` Route Descriptor with Access Level, default permission code, audit category, and OpenAPI schema.
- [ ] Every new production function/method/interface method in `internal/**` and `main.go` obeys the 24-character AST gate and standard short terms (`Org`, `DLQ`, `Perm`, `Auth`, `Msg`, `WS`).
- [ ] Existence/Seed GORM queries use `Limit(1).Find` instead of `First`; no unredacted secrets or noisy `record not found` logs.
- [ ] All gates in [Verification Gates](./verification-gates.md) pass after the final edit.
