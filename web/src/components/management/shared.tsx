import { useCallback, useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { Link, useBlocker, useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { flexRender, getCoreRowModel, useReactTable, type ColumnDef } from '@tanstack/react-table';
import { api, ApiError, errorMessage, fieldMessages } from '@/lib/api';
import type { AdminUser, ApiImpactTargetDetails, BindingScopeType, ImpactPreview, ManagementConflictCode, Organization, OverviewScopeMode, Page, RoleScopeLevel, UserRoleBinding } from '@/lib/models';
import { useSession } from '@/lib/session';
import { authorizationOverviewPermission, authorizationRisksPermission, canAccessAuthorizationOverview, canAccessAuthorizationRisks, canAccessModule } from '@/lib/navigation';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Checkbox } from '@/components/ui/checkbox';
import { Card } from '@/components/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog';

export function Guard({ module, permissions, children }: { module: 'roles' | 'users' | 'organizations' | 'menus' | 'apis'; permissions: string[]; children: ReactNode }) {
  const { context, can } = useSession();
  if (!context || !canAccessModule(context, module) || !permissions.every(can)) return <div className="management"><Notice title="没有访问权限">当前可见菜单或操作权限不允许打开此页面。请联系管理员核对授权。</Notice></div>;
  return <div className="management">{children}</div>;
}

export function AuthorizationGuard({ permission, children }: { permission: typeof authorizationOverviewPermission | typeof authorizationRisksPermission; children: ReactNode }) {
  const { context } = useSession();
  const allowed = permission === authorizationOverviewPermission ? canAccessAuthorizationOverview(context) : canAccessAuthorizationRisks(context);
  if (!allowed) return <div className="management"><Notice title="没有访问权限">当前账号没有读取该授权页面的权限。</Notice></div>;
  return <div className="management">{children}</div>;
}

export function useObjectId() {
  const { id } = useParams();
  return id && /^[1-9]\d*$/.test(id) && Number.isSafeInteger(Number(id)) ? Number(id) : null;
}

export function useResource<T>(key: string, load: () => Promise<T>) {
  const loader = useRef(load);
  loader.current = load;
  const [revision, setRevision] = useState(0);
  const [state, setState] = useState<{ key: string; revision: number; data: T | null; error: unknown; loading: boolean }>({ key, revision, data: null, error: null, loading: true });
  useEffect(() => {
    let active = true;
    setState({ key, revision, data: null, error: null, loading: true });
    loader.current().then(data => { if (active) setState({ key, revision, data, error: null, loading: false }); }, error => { if (active) setState({ key, revision, data: null, error, loading: false }); });
    return () => { active = false; };
  }, [key, revision]);
  const current = state.key === key && state.revision === revision;
  return { data: current ? state.data : null, error: current ? state.error : null, loading: !current || state.loading, reload: useCallback(() => setRevision(value => value + 1), []) };
}

export async function allPages<T>(path: string): Promise<T[]> {
  const result: T[] = [];
  let page = 1;
  for (;;) {
    const response = await api.get<Page<T>>(`${path}${path.includes('?') ? '&' : '?'}page=${page}&size=100`);
    result.push(...response.list);
    if (!response.list.length || response.page * response.size >= response.total) return result;
    page = response.page + 1;
  }
}

export function ResourceState({ loading, error, reload }: { loading: boolean; error: unknown; reload: () => void }) {
  if (loading) return <div className="mg-loading" role="status" aria-live="polite"><span className="mg-loading-line" />正在读取服务器数据…</div>;
  if (error) return <Notice title="读取失败"><ErrorNotice error={error} onRetry={reload} retryLabel="重新读取" /></Notice>;
  return null;
}

export function ErrorNotice({ error, onRetry, retryLabel = '重新尝试' }: { error: unknown; onRetry?: () => void; retryLabel?: string }) {
  if (!error) return null;
  const fields = fieldMessages(error);
  return <div className="mg-error" role="alert"><p>{errorMessage(error)}</p>{Object.keys(fields).length > 0 && <ul>{Object.entries(fields).map(([field, messages]) => <li key={field}><strong>{field}</strong>：{messages.join('；')}</li>)}</ul>}{onRetry && <Button variant="outline" onClick={onRetry}>{retryLabel}</Button>}</div>;
}

export function Notice({ title, children }: { title: string; children?: ReactNode }) {
  return <Card className="mg-notice"><h2>{title}</h2>{children && <div>{children}</div>}</Card>;
}
export function PageHeading({ title, intro, eyebrow, back, actions }: { title: string; intro?: string; eyebrow?: string; back?: { to: string; label: string }; actions?: ReactNode }) {
  const location = useLocation();
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => { heading.current?.focus({ preventScroll: true }); }, [location.pathname]);
  const message = location.state && typeof location.state.message === 'string' ? location.state.message : '';
  return <header className="mg-heading">{back && <Link className="mg-back" to={back.to}>← {back.label}</Link>}<div className="mg-heading-row"><div className="mg-heading-main">{eyebrow && <span className="mg-eyebrow">{eyebrow}</span>}<h1 ref={heading} tabIndex={-1}>{title}</h1>{intro && <p>{intro}</p>}</div>{actions && <div className="mg-heading-actions">{actions}</div>}</div>{message && <p className="mg-success" role="status">{message}</p>}</header>;
}
export function Status({ value }: { value: number }) { return <span className={`mg-status ${value === 1 ? '' : 'mg-off'}`}>{value === 1 ? '已启用' : '已停用'}</span>; }
export const roleScopeLevelLabels: Record<RoleScopeLevel, string> = {
  global: '全局模板',
  scoped: '作用域模板',
};
export const bindingScopeLabels: Record<BindingScopeType, string> = {
  global: '全局',
  self: '仅本人',
  org: '指定组织',
  org_tree: '组织及下级',
};
export const overviewScopeLabels: Record<OverviewScopeMode, string> = {
  global: '全局范围',
  scoped: '受限组织范围',
  self: '仅本人范围',
};
export function formatBindingScope(scopeType: BindingScopeType, organizationId: number, organizationName?: string): string {
  const base = bindingScopeLabels[scopeType] || scopeType;
  if (scopeType === 'org' || scopeType === 'org_tree') {
    return `${base} · ${organizationName || `组织 ID ${organizationId}`}`;
  }
  return base;
}
export function formatUserRoleBinding(binding: UserRoleBinding): string {
  const scopeText = formatBindingScope(binding.scope_type, binding.organization_id, binding.organization_name);
  return `${binding.role_name}（${scopeText}${binding.role_status !== 1 ? ' · 已停用' : ''}）`;
}
export function sameIds(a: number[], b: number[]) { return a.length === b.length && a.every(id => b.includes(id)); }
export function toggleId(ids: number[], id: number, checked: boolean) { return checked ? [...ids.filter(value => value !== id), id] : ids.filter(value => value !== id); }
export function protectedReason(user: Pick<AdminUser, 'id' | 'protected'>, self: number | undefined) {
  return user.id === self
    ? '本人受保护，不能通过管理端修改自己的授权、状态或会话。'
    : user.protected
      ? '具有 admin 角色的用户受保护，不允许管理端修改。'
      : '';
}
export function RoleBindingsText({ bindings, hasUnmanaged = false, emptyLabel = '未分配角色绑定' }: { bindings: UserRoleBinding[]; hasUnmanaged?: boolean; emptyLabel?: string }) {
  const text = bindings.map(formatUserRoleBinding).join('、');
  return <><span>{text || (hasUnmanaged ? '当前范围内无可见角色绑定' : emptyLabel)}</span>{hasUnmanaged && <small className="mg-warning-inline">另有不可管辖或范围外的角色绑定</small>}</>;
}
export function OrganizationsText({ user }: { user: AdminUser }) {
  return <><span>{user.organizations.map(org => org.name).join('、') || (user.has_unmanaged_organizations ? '当前范围内无可见归属' : '未分配组织')}</span>{user.has_unmanaged_organizations && <small className="mg-warning-inline">另有不可见的组织归属</small>}</>;
}

export function Confirm({ open, onOpenChange, title, children, onConfirm, busy = false, label = '确认提交', confirmDisabled = false }: { open: boolean; onOpenChange: (open: boolean) => void; title: string; children: ReactNode; onConfirm: () => void; busy?: boolean; label?: string; confirmDisabled?: boolean }) {
  return <AlertDialog open={open} onOpenChange={value => { if (!busy) onOpenChange(value); }}><AlertDialogContent className="mg-dialog"><AlertDialogHeader><AlertDialogTitle>{title}</AlertDialogTitle><AlertDialogDescription asChild><div className="mg-confirm-summary">{children}</div></AlertDialogDescription></AlertDialogHeader><AlertDialogFooter><AlertDialogCancel disabled={busy}>取消</AlertDialogCancel><AlertDialogAction disabled={busy || confirmDisabled} onClick={event => { event.preventDefault(); onConfirm(); }}>{busy ? '正在提交…' : label}</AlertDialogAction></AlertDialogFooter></AlertDialogContent></AlertDialog>;
}

export function ImpactPreviewDialog<T>({ open, onOpenChange, preview, title, onConfirm, busy = false, label = '确认提交', blockedReason = '' }: { open: boolean; onOpenChange: (open: boolean) => void; preview: ImpactPreview<T> | null; title: string; onConfirm: () => void; busy?: boolean; label?: string; blockedReason?: string }) {
  // Keep the last preview mounted while the dialog closes so the close
  // lifecycle (and its focus restoration) can finish after a reset.
  const lastPreview = useRef(preview);
  if (preview) lastPreview.current = preview;
  const shown = preview ?? lastPreview.current;
  if (!shown) return null;
  const summary = shown.summary;
  const target = (shown.normalized_target && typeof shown.normalized_target === 'object') ? shown.normalized_target as ApiImpactTargetDetails : null;
  const alignItems = target?.align_items ?? [];
  const clearItems = target?.clear_items ?? [];
  const pruneItems = target?.prune_items ?? [];
  const blockedItems = target?.blocked_items ?? [];
  const ids = (values?: number[]) => values?.length ? values.join('、') : '无';
  const authLabel = (value: number) => value === 1 ? '需要认证' : '公开接口';
  const codeLabel = (value: string) => value || '空';
  const conflicting = (summary.conflict_count ?? 0) > 0;
  return <Confirm open={open} onOpenChange={onOpenChange} title={title} onConfirm={onConfirm} busy={busy} confirmDisabled={conflicting || !!blockedReason} label={label}>
    <p>服务器已生成只读影响预览。确认后才会提交本次变更，提交时仍会校验 fingerprint。</p>
    <dl className="mg-summary">
      <div><dt>受影响菜单 ID</dt><dd>{ids(summary.affected_menu_ids)}</dd></div>
      <div><dt>受影响接口 ID</dt><dd>{ids(summary.affected_api_ids)}</dd></div>
      <div><dt>受影响角色 / 用户</dt><dd>{summary.affected_role_count} / {summary.affected_user_count}</dd></div>
      {summary.created_count !== undefined && <div><dt>同步新增</dt><dd>{summary.created_count}</dd></div>}
      {summary.skipped_count !== undefined && <div><dt>跳过 / 阻塞</dt><dd>{summary.skipped_count}</dd></div>}
      {summary.conflict_count !== undefined && <div><dt>同步冲突</dt><dd>{summary.conflict_count}</dd></div>}
      <div><dt>授权版本</dt><dd>{summary.access_version_change ? '确认后会变化' : '不会变化'}</dd></div>
    </dl>
    {alignItems.length > 0 && <div>
      <strong>待按 Catalog 对齐（{alignItems.length} 项）</strong>
      <ul className="mg-confirm-list">{alignItems.map(item => <li key={item.api_id}><code>{item.method} {item.path}</code>（NeedAuth：{authLabel(item.current_need_auth)} → {authLabel(item.expected_need_auth)}；权限码：{codeLabel(item.current_permission_code)} → {codeLabel(item.expected_permission_code)}）</li>)}</ul>
    </div>}
    {clearItems.length > 0 && <div>
      <strong>待清空历史污染权限码（{clearItems.length} 项）</strong>
      <ul className="mg-confirm-list">{clearItems.map(item => <li key={item.api_id}><code>{item.method} {item.path}</code>（清空 <code>{item.permission_code}</code>）</li>)}</ul>
    </div>}
    {pruneItems.length > 0 && <div>
      <strong>待硬删除仅 Metadata 接口（{pruneItems.length} 项）</strong>
      <ul className="mg-confirm-list">{pruneItems.map(item => <li key={item.api_id}><code>{item.method} {item.path}</code>（ID {item.api_id}{item.permission_code ? ` · 权限码 ${item.permission_code}` : ''}）</li>)}</ul>
    </div>}
    {blockedItems.length > 0 && <div className="mg-warning" role="status">
      <strong>以下 {blockedItems.length} 项因存在菜单绑定被阻塞（本次不会自动解绑）：</strong>
      <ul className="mg-confirm-list">{blockedItems.map(item => <li key={item.api_id}><code>{item.method} {item.path}</code> → 关联菜单：{item.menus.map(menu => `#${menu.id} ${menu.name}`).join('、')}</li>)}</ul>
    </div>}
    {(conflicting || blockedReason) && <p className="mg-error" role="alert">{blockedReason || `预览存在 ${summary.conflict_count} 项冲突，禁止提交。请先修正路由目录或解除关联菜单绑定后再重新预览。`}</p>}
    <p className="mg-warning">安全提示：预览不是提交。若其他管理员已修改配置，提交会返回冲突并保留当前草稿，不会自动重放。</p>
  </Confirm>;
}

export type ImpactMutationPhase = 'idle' | 'previewing' | 'awaiting_confirmation' | 'submitting' | 'success' | 'conflict' | 'error';
export interface ImpactMutationState<TCandidate, TResult> {
  phase: ImpactMutationPhase;
  candidate: TCandidate | null;
  preview: ImpactPreview | null;
  result: TResult | null;
  error: unknown;
  conflictCode: ManagementConflictCode | null;
}

export function managementConflict(error: unknown): ManagementConflictCode | null {
  if (!(error instanceof ApiError)) return null;
  return error.errorCode === 'NAV_CONFLICT' || error.errorCode === 'API_META_CONFLICT' ? error.errorCode : null;
}

export function useImpactMutation<TCandidate, TResult>(previewRequest: (candidate: TCandidate) => Promise<ImpactPreview>, commitRequest: (candidate: TCandidate, fingerprint: string) => Promise<TResult>) {
  const [state, setState] = useState<ImpactMutationState<TCandidate, TResult>>({ phase: 'idle', candidate: null, preview: null, result: null, error: null, conflictCode: null });
  const stateRef = useRef(state);
  const requestSerial = useRef(0);
  const submitting = useRef(false);
  const opener = useRef<HTMLElement | null>(null);
  stateRef.current = state;

  const prepare = useCallback(async (candidate: TCandidate) => {
    opener.current = typeof document !== 'undefined' && document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const serial = ++requestSerial.current;
    const next: ImpactMutationState<TCandidate, TResult> = { phase: 'previewing', candidate, preview: null, result: null, error: null, conflictCode: null };
    stateRef.current = next;
    setState(next);
    try {
      const preview = await previewRequest(candidate);
      if (serial !== requestSerial.current) return null;
      const ready: ImpactMutationState<TCandidate, TResult> = { ...next, phase: 'awaiting_confirmation', preview };
      stateRef.current = ready;
      setState(ready);
      return preview;
    } catch (error) {
      if (serial !== requestSerial.current) return null;
      const failed: ImpactMutationState<TCandidate, TResult> = { ...next, phase: managementConflict(error) ? 'conflict' : 'error', error, conflictCode: managementConflict(error) };
      stateRef.current = failed;
      setState(failed);
      return null;
    }
  }, [previewRequest]);

  const confirm = useCallback(async () => {
    const current = stateRef.current;
    if (submitting.current || current.phase !== 'awaiting_confirmation' || !current.preview || current.candidate === null) return null;
    submitting.current = true;
    const submittingState: ImpactMutationState<TCandidate, TResult> = { ...current, phase: 'submitting', error: null, conflictCode: null };
    stateRef.current = submittingState;
    setState(submittingState);
    try {
      const result = await commitRequest(current.candidate, current.preview.preview_fingerprint);
      const completed: ImpactMutationState<TCandidate, TResult> = { ...submittingState, phase: 'success', result };
      stateRef.current = completed;
      setState(completed);
      return result;
    } catch (error) {
      const conflictCode = managementConflict(error);
      const failed: ImpactMutationState<TCandidate, TResult> = { ...submittingState, phase: conflictCode ? 'conflict' : 'error', error, conflictCode };
      stateRef.current = failed;
      setState(failed);
      return null;
    } finally {
      submitting.current = false;
    }
  }, [commitRequest]);

  const reset = useCallback(() => {
    requestSerial.current += 1;
    const next: ImpactMutationState<TCandidate, TResult> = { phase: 'idle', candidate: null, preview: null, result: null, error: null, conflictCode: null };
    stateRef.current = next;
    setState(next);
    // Radix focuses body when no Dialog.Trigger owns focus; the button that
    // opened the preview is the correct target after cancel, escape or success.
    const previous = opener.current;
    opener.current = null;
    if (previous?.isConnected) requestAnimationFrame(() => { if (previous.isConnected) previous.focus(); });
  }, []);

  return { state, prepare, confirm, reset };
}

export function UnsavedGuard({ dirty, busy = false }: { dirty: boolean; busy?: boolean }) {
  const blocker = useBlocker(dirty || busy);
  useEffect(() => {
    if (!dirty && !busy) return;
    const beforeUnload = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = ''; };
    window.addEventListener('beforeunload', beforeUnload);
    return () => window.removeEventListener('beforeunload', beforeUnload);
  }, [dirty, busy]);
  return <Confirm open={blocker.state === 'blocked'} onOpenChange={open => { if (!open && blocker.state === 'blocked') blocker.reset(); }} title={busy ? '提交尚未结束' : '放弃未保存的修改？'} label="放弃修改并离开" busy={busy} onConfirm={() => { if (blocker.state === 'blocked') blocker.proceed(); }}>当前选择尚未保存。留在此页可以继续编辑。</Confirm>;
}

export function useSavedNavigation(defaultTo: string) {
  const navigate = useNavigate();
  const [pending, setPending] = useState<{ to: string; message: string } | null>(null);
  useEffect(() => { if (pending) navigate(pending.to, { state: { message: pending.message } }); }, [pending, navigate]);
  return {
    saved: !!pending,
    finish: (to = defaultTo, message = '已保存，服务器已确认本次变更。') => setPending({ to, message }),
  };
}

export function Choice({ checked, onChange, disabled, label, description }: { checked: boolean; onChange: (checked: boolean) => void; disabled?: boolean; label: ReactNode; description?: ReactNode }) {
  const id = useId();
  return <div className="mg-choice" aria-disabled={disabled || undefined}><Checkbox id={id} checked={checked} disabled={disabled} onCheckedChange={value => onChange(value === true)} /><label htmlFor={id}><span>{label}</span>{description && <small>{description}</small>}</label></div>;
}

export function SelectionSummary({ before, after, options }: { before: number[]; after: number[]; options: { id: number; name: string }[] }) {
  const names = (ids: number[]) => ids.map(id => options.find(item => item.id === id)?.name || `ID ${id}`).join('、') || '无';
  return <dl className="mg-summary"><div><dt>新增</dt><dd>{names(after.filter(id => !before.includes(id)))}</dd></div><div><dt>移除</dt><dd>{names(before.filter(id => !after.includes(id)))}</dd></div><div><dt>保存后</dt><dd>{names(after)}</dd></div></dl>;
}

export function flattenTree<T extends { children?: T[] }>(tree: T[]): T[] { return tree.flatMap(node => [node, ...flattenTree(node.children || [])]); }
export function orgPath(id: number, nodes: Organization[]) {
  const names: string[] = [];
  const visited = new Set<number>();
  while (id && !visited.has(id)) {
    visited.add(id);
    const node = nodes.find(item => item.id === id);
    if (!node) break;
    names.unshift(node.name); id = node.parent_id;
  }
  return names.join(' / ');
}
export function OrganizationChoices({ tree, selected, onChange, disabled = false }: { tree: Organization[]; selected: number[]; onChange: (ids: number[]) => void; disabled?: boolean }) {
  const render = (nodes: Organization[]): ReactNode => <ul className="mg-tree-choices">{nodes.map(node => <li key={node.id}><Choice checked={selected.includes(node.id)} disabled={disabled || !node.manageable} onChange={checked => onChange(toggleId(selected, node.id, checked))} label={node.name} description={node.manageable ? node.code : '仅供层级定位，不可选择'} />{node.children?.length ? render(node.children) : null}</li>)}</ul>;
  const all = flattenTree(tree);
  const unavailable = selected.filter(id => !all.some(node => node.id === id && node.manageable));
  return <><p className="mg-hint">独立选择：勾选上级只包含该单位，不自动包含下级。</p>{render(tree)}{unavailable.length > 0 && <div className="mg-warning"><p>以下保留选择不在当前可管理范围中，请明确移除后再保存。用户范围外的现有归属仍由服务器保留。</p>{unavailable.map(id => <Button key={id} variant="outline" disabled={disabled} onClick={() => onChange(selected.filter(value => value !== id))}>移除选择：{all.find(node => node.id === id)?.name || `组织 ID ${id}`}</Button>)}</div>}<div className="mg-selected" aria-live="polite">已明确选择：{selected.map(id => all.find(node => node.id === id)?.name || `ID ${id}`).join('、') || '无'}</div></>;
}

export function DataTable<T>({ columns, data, caption }: { columns: ColumnDef<T>[]; data: T[]; caption: string }) {
  const table = useReactTable({ data, columns, getCoreRowModel: getCoreRowModel(), manualPagination: true });
  return <div className="mg-table-desktop"><Table><caption className="sr-only">{caption}</caption><TableHeader>{table.getHeaderGroups().map(group => <TableRow key={group.id}>{group.headers.map(header => <TableHead scope="col" key={header.id}>{header.isPlaceholder ? null : flexRender(header.column.columnDef.header, header.getContext())}</TableHead>)}</TableRow>)}</TableHeader><TableBody>{table.getRowModel().rows.map(row => <TableRow key={row.id}>{row.getVisibleCells().map(cell => <TableCell key={cell.id}>{flexRender(cell.column.columnDef.cell, cell.getContext())}</TableCell>)}</TableRow>)}</TableBody></Table></div>;
}

export interface ListQuery {
  page: number;
  size: number;
  keyword: string;
  status: string;
  query: string;
  update: (changes: Record<string, string | number>) => void;
}
export function useListQuery(): ListQuery {
  const [params, setParams] = useSearchParams();
  const rawPage = Number(params.get('page') || 1);
  const rawSize = Number(params.get('size') || 20);
  const page = Number.isSafeInteger(rawPage) && rawPage > 0 ? rawPage : 1;
  const size = [10, 20, 50].includes(rawSize) ? rawSize : 20;
  const keyword = params.get('keyword') || '';
  const status = ['0', '1'].includes(params.get('status') || '') ? params.get('status')! : '';
  const update = (changes: Record<string, string | number>) => { const next = new URLSearchParams(params); Object.entries(changes).forEach(([key, value]) => { if (value === '') next.delete(key); else next.set(key, String(value)); }); setParams(next); };
  const query = new URLSearchParams({ page: String(page), size: String(size) });
  if (keyword) query.set('keyword', keyword);
  if (status) query.set('status', status);
  return { page, size, keyword, status, update, query: query.toString() };
}
export function ListFilters({ list, label }: { list: ListQuery; label: string }) {
  const [draft, setDraft] = useState(list.keyword);
  useEffect(() => setDraft(list.keyword), [list.keyword]);
  const id = useId();
  return <form className="mg-filters" onSubmit={event => { event.preventDefault(); list.update({ keyword: draft.trim(), page: 1 }); }}><label className="sr-only" htmlFor={`${id}-search`}>{label}</label><Input id={`${id}-search`} type="search" value={draft} onChange={event => setDraft(event.target.value)} placeholder={label} /><label className="sr-only" htmlFor={`${id}-status`}>按状态筛选</label><select id={`${id}-status`} value={list.status} onChange={event => list.update({ status: event.target.value, page: 1 })}><option value="">全部状态</option><option value="1">已启用</option><option value="0">已停用</option></select><Button type="submit" variant="outline">搜索</Button></form>;
}
export function Pagination({ list, total, loading }: { list: ListQuery; total: number; loading: boolean }) {
  const pages = Math.max(1, Math.ceil(total / list.size));
  return <nav className="mg-pagination" aria-label="列表分页"><span className="mg-num">范围内共 {total} 项 · 第 {list.page} / {pages} 页</span><div><label>每页 <select value={list.size} onChange={event => list.update({ size: event.target.value, page: 1 })}>{[10, 20, 50].map(size => <option key={size} value={size}>{size}</option>)}</select></label><Button variant="outline" disabled={loading || list.page <= 1} onClick={() => list.update({ page: list.page - 1 })}>上一页</Button><Button variant="outline" disabled={loading || list.page >= pages} onClick={() => list.update({ page: list.page + 1 })}>下一页</Button></div></nav>;
}
