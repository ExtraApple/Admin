import { Fragment, useEffect, useMemo, useRef, useState, type Dispatch, type SetStateAction } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import type { ColumnDef } from '@tanstack/react-table';
import { api, ApiError } from '@/lib/api';
import type {
  AdminUser,
  AdminUserCreateInput,
  BindingScopeType,
  DeletedAdminUser,
  Organization,
  Page,
  Role,
  UserRoleBindingInput,
} from '@/lib/models';
import { passwordRequirementsText, validateNewPassword } from '@/lib/password-policy';
import { useSession } from '@/lib/session';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import {
  allPages,
  bindingScopeLabels,
  Choice,
  Confirm,
  DataTable,
  ErrorNotice,
  flattenTree,
  formatBindingScope,
  Guard,
  ListFilters,
  Notice,
  OrganizationChoices,
  OrganizationsText,
  PageHeading,
  Pagination,
  protectedReason,
  ResourceState,
  RoleBindingsText,
  roleScopeLevelLabels,
  sameIds,
  SelectionSummary,
  Status,
  UnsavedGuard,
  useListQuery,
  useObjectId,
  useResource,
  useSavedNavigation,
} from '@/components/management/shared';

type UserAction = 'status' | 'kick' | 'delete';
const actionPermissions: Record<UserAction, string> = { status: 'admin.users.id.status.put', kick: 'admin.users.id.kick.put', delete: 'admin.users.id.delete' };

function useUserActions(onChanged: (user: AdminUser, action: UserAction, status?: number) => void, resetKey?: number | null) {
  const { context, can } = useSession();
  const [pending, setPending] = useState<{ user: AdminUser; action: UserAction } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [message, setMessage] = useState('');
  useEffect(() => {
    setPending(null);
    setError(null);
    setMessage('');
  }, [resetKey]);
  const choose = (user: AdminUser, action: UserAction) => {
    if (busy || pending || protectedReason(user, context?.user.id) || !can(actionPermissions[action])) return;
    setError(null);
    setMessage('');
    setPending({ user, action });
  };
  const execute = async () => {
    if (busy || !pending || protectedReason(pending.user, context?.user.id) || !can(actionPermissions[pending.action])) return;
    setBusy(true);
    setError(null);
    try {
      const path = `/api/admin/users/${pending.user.id}`;
      let status: number | undefined;
      if (pending.action === 'delete') await api.delete(path);
      else if (pending.action === 'status') status = (await api.put<{ status: number }>(`${path}/status`)).status;
      else await api.put(`${path}/kick`);
      setMessage(pending.action === 'kick' ? '已强制下线；用户资料与状态未改变。' : pending.action === 'delete' ? '用户已软删除并移入已删除用户回收站。' : `用户已${status === 1 ? '启用' : '停用'}。`);
      onChanged(pending.user, pending.action, status);
      setPending(null);
    } catch (failure) {
      setError(failure);
      setPending(null);
    } finally {
      setBusy(false);
    }
  };
  const label = pending ? pending.action === 'status' ? pending.user.status === 1 ? '停用' : '启用' : pending.action === 'kick' ? '强制下线' : '删除' : '';
  const feedback = <>
    <ErrorNotice error={error} />
    {message && <p className="mg-success" role="status">{message}</p>}
    <Confirm open={!!pending} onOpenChange={open => { if (!open) setPending(null); }} busy={busy} title={`确认${label}${pending?.user.nickname || pending?.user.username || ''}？`} label={`确认${label}`} onConfirm={execute}>
      <p>对象：{pending?.user.nickname || pending?.user.username} · {pending?.user.username}</p>
      <p>{pending?.action === 'delete' ? '此操作将软删除用户，不是停用：账号会移入已删除用户回收站，旧会话与待验证邮箱立即失效；在恢复或彻底注销前仍保留用户名与邮箱占用。' : pending?.action === 'kick' ? '使该用户的旧会话失效；资料和状态保持不变。' : '切换该用户启用状态；旧会话将在后续请求失效。'}</p>
    </Confirm>
  </>;
  return { choose, feedback, busy };
}

function UserMenu({ user, open, setOpen, onAction, disabled, align }: { user: AdminUser; open: number | null; setOpen: Dispatch<SetStateAction<number | null>>; onAction: (user: AdminUser, action: UserAction) => void; disabled: boolean; align: 'start' | 'end' }) {
  const { context, can } = useSession();
  const reason = protectedReason(user, context?.user.id);
  if (reason) return <span className="mg-protected" title={reason}>受保护{user.id === context?.user.id ? ' · 本人' : ' · admin'}</span>;
  const actions = (['status', 'kick', 'delete'] as UserAction[]).filter(action => can(actionPermissions[action]));
  if (!actions.length) return <span className="mg-hint">无可用动作</span>;
  return <DropdownMenu modal={false} open={open === user.id} onOpenChange={value => setOpen(current => value ? user.id : current === user.id ? null : current)}>
    <DropdownMenuTrigger asChild><Button variant="outline" disabled={disabled} aria-label={`${user.nickname || user.username}的操作`}>操作</Button></DropdownMenuTrigger>
    <DropdownMenuContent className="mg-action-menu" side="bottom" align={align}>
      {actions.map(action => <Fragment key={action}>
        {action === 'delete' && actions.length > 1 && <DropdownMenuSeparator />}
        <DropdownMenuItem disabled={disabled} className={action === 'delete' ? 'mg-danger' : ''} onSelect={() => { setOpen(null); onAction(user, action); }}>
          {action === 'status' ? user.status === 1 ? '停用用户' : '启用用户' : action === 'kick' ? '强制下线' : '删除用户'}
        </DropdownMenuItem>
      </Fragment>)}
    </DropdownMenuContent>
  </DropdownMenu>;
}

export function UsersList() {
  const list = useListQuery();
  const { can } = useSession();
  const resource = useResource(`users:${list.query}`, () => api.get<Page<AdminUser>>(`/api/admin/users?${list.query}`));
  const actions = useUserActions((_user, action) => { if (action !== 'kick') resource.reload(); });
  const [open, setOpen] = useState<number | null>(null);
  const [compact, setCompact] = useState(() => window.matchMedia('(max-width: 1100px)').matches);
  useEffect(() => {
    const media = window.matchMedia('(max-width: 1100px)');
    const change = () => { setCompact(media.matches); setOpen(null); };
    media.addEventListener('change', change);
    return () => media.removeEventListener('change', change);
  }, []);
  useEffect(() => { const close = () => setOpen(null); window.addEventListener('scroll', close, true); return () => window.removeEventListener('scroll', close, true); }, []);
  useEffect(() => setOpen(null), [list.query, resource.loading, actions.busy]);

  const identity = (user: AdminUser) => <>{can('admin.users.id.get') ? <Link className="mg-list-link" to={`/users/${user.id}`}>{user.nickname || user.username}</Link> : <strong>{user.nickname || user.username}</strong>}<small className="mg-row-sub">{user.username}</small></>;
  const columns: ColumnDef<AdminUser>[] = [
    { id: 'user', header: '用户', cell: ({ row }) => identity(row.original) },
    { id: 'role_bindings', header: '角色绑定', cell: ({ row }) => <RoleBindingsText bindings={row.original.role_bindings} hasUnmanaged={row.original.has_unmanaged_role_bindings} /> },
    { id: 'organizations', header: '范围内组织', cell: ({ row }) => <OrganizationsText user={row.original} /> },
    { id: 'status', header: '状态', cell: ({ row }) => <Status value={row.original.status} /> },
    { id: 'actions', header: '操作', cell: ({ row }) => <UserMenu user={row.original} open={open} setOpen={setOpen} disabled={actions.busy} onAction={actions.choose} align="end" /> },
  ];
  const headingActions = (can('admin.deleted-users.get') || can('admin.users.post')) ? <>
    {can('admin.deleted-users.get') && <Button variant="outline" asChild><Link to="/users/deleted">已删除用户</Link></Button>}
    {can('admin.users.post') && <Button asChild><Link to="/users/new">新建用户</Link></Button>}
  </> : undefined;

  return <>
    <PageHeading title="用户管理" intro="核对角色绑定、状态及当前范围内的组织归属。列表只统计可管理范围内的结果。" actions={headingActions} />
    {actions.feedback}
    <Card className="mg-list mg-user-list">
      <div className="mg-toolbar"><strong>范围内用户</strong><ListFilters list={list} label="搜索用户名或昵称" /></div>
      <ResourceState {...resource} />
      {resource.data && <>
        {resource.data.list.length ? compact ? (
          <div className="mg-user-cards">
            {resource.data.list.map(user => (
              <article className="mg-person-card" key={user.id}>
                <div className="mg-card-head"><div>{identity(user)}</div><Status value={user.status} /></div>
                <p>角色绑定 · <RoleBindingsText bindings={user.role_bindings} hasUnmanaged={user.has_unmanaged_role_bindings} /></p>
                <p>可见组织 · <OrganizationsText user={user} /></p>
                <div className="mg-card-actions"><UserMenu user={user} open={open} setOpen={setOpen} disabled={actions.busy} onAction={actions.choose} align="start" /></div>
              </article>
            ))}
          </div>
        ) : (
          <DataTable columns={columns} data={resource.data.list} caption="范围内真实用户列表" />
        ) : (
          <Notice title="没有符合条件的用户">换个用户名、昵称或状态试试。</Notice>
        )}
        <Pagination list={list} total={resource.data.total} loading={resource.loading} />
      </>}
    </Card>
  </>;
}

export function UserCreate() {
  const { can } = useSession();
  const [username, setUsername] = useState('');
  const [email, setEmail] = useState('');
  const [nickname, setNickname] = useState('');
  const [status, setStatus] = useState(1);
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [validationError, setValidationError] = useState('');
  const navigation = useSavedNavigation('/users');
  const dirty = !navigation.saved && (username !== '' || email !== '' || nickname !== '' || status !== 1 || password !== '' || confirmPassword !== '');

  const submit = async () => {
    if (busy) return;
    const usernameLength = [...username].length;
    if (!username.trim() || usernameLength < 3 || usernameLength > 100) {
      setValidationError('用户名需要 3–100 个字符，且不能全为空白。');
      return;
    }
    if (!email.trim() || [...email].length > 100) {
      setValidationError('请填写有效的邮箱地址（不超过 100 个字符）。');
      return;
    }
    if (nickname !== '' && (!nickname.trim() || [...nickname].length > 100)) {
      setValidationError('昵称不能全为空白，且不能超过 100 个字符。');
      return;
    }
    const passwordIssue = validateNewPassword(password, username);
    if (passwordIssue) {
      setValidationError(passwordIssue);
      return;
    }
    if (password !== confirmPassword) {
      setValidationError('两次输入的密码不一致。');
      return;
    }
    setValidationError('');
    setError(null);
    setBusy(true);
    try {
      const payload: AdminUserCreateInput = { username, email, password, nickname, status };
      const created = await api.post<AdminUser>('/api/admin/users', payload);
      navigation.finish(can('admin.users.id.get') ? `/users/${created.id}` : '/users', '用户已创建。');
    } catch (failure) {
      setError(failure);
    } finally {
      setBusy(false);
    }
  };

  return <>
    <PageHeading title="新建用户" back={{ to: '/users', label: '返回用户列表' }} intro="创建纯用户身份；仅具备全局范围的管理员可提交，创建后可前往用户详情页分别配置角色绑定与组织归属。" />
    <UnsavedGuard dirty={dirty} busy={busy} />
    <Card className="mg-panel mg-create-panel">
      <form className="mg-menu-form" onSubmit={event => { event.preventDefault(); void submit(); }}>
        <fieldset disabled={busy} className="mg-fieldset">
          <legend className="sr-only">新建用户信息</legend>
          <div className="mg-form-grid">
            <label>用户名<Input value={username} required minLength={3} maxLength={100} autoComplete="off" placeholder="3–100 个字符" onChange={event => setUsername(event.target.value)} /></label>
            <label>邮箱<Input type="email" value={email} required maxLength={100} autoComplete="off" placeholder="name@example.com" onChange={event => setEmail(event.target.value)} /></label>
            <label>昵称<Input value={nickname} maxLength={100} placeholder="可选" onChange={event => setNickname(event.target.value)} /></label>
            <label>状态<select value={status} onChange={event => setStatus(Number(event.target.value))}><option value={1}>启用</option><option value={0}>停用</option></select></label>
            <label>初始密码<Input type="password" value={password} required minLength={8} autoComplete="new-password" onChange={event => setPassword(event.target.value)} /></label>
            <label>确认密码<Input type="password" value={confirmPassword} required minLength={8} autoComplete="new-password" onChange={event => setConfirmPassword(event.target.value)} /></label>
          </div>
          <p className="mg-hint">{passwordRequirementsText}</p>
          <p className="mg-hint">新建账号不会自动发送验证邮件，初始邮箱为未验证状态；角色绑定与组织归属需创建后在详情页按权限分别分配。</p>
        </fieldset>
        <ErrorNotice error={error} />
        {validationError && <div className="mg-error" role="alert"><p>{validationError}</p></div>}
        <div className="mg-edit-footer">
          <Button asChild variant="outline" disabled={busy}><Link to="/users">取消</Link></Button>
          <Button type="submit" disabled={busy}>{busy ? '正在创建…' : '创建用户'}</Button>
        </div>
      </form>
    </Card>
  </>;
}

export function UserDetail() {
  const id = useObjectId();
  const resource = useResource(`user:${id}`, () => id ? api.get<AdminUser>(`/api/admin/users/${id}`) : Promise.reject(new Error('用户 ID 无效')));
  const navigate = useNavigate();
  const actions = useUserActions((_user, action) => {
    if (action === 'delete') navigate('/users', { state: { message: '用户已软删除并移入已删除用户回收站。' } });
    else if (action === 'status') resource.reload();
  }, id);
  const { can, context } = useSession();
  const user = resource.data;
  const reason = user ? protectedReason(user, context?.user.id) : '';
  return <>
    <PageHeading title="用户详情" back={{ to: '/users', label: '返回用户列表' }} />
    <ResourceState {...resource} />
    {actions.feedback}
    {user && <>
      <Card className="mg-detail-hero">
        <div>
          <span className="mg-eyebrow">用户身份</span>
          <h1>{user.nickname || user.username}</h1>
          <p>{user.username} · {user.email || '未设置邮箱'}</p>
          <code>用户 ID {user.id}</code>
        </div>
        <Status value={user.status} />
      </Card>
      <div className="mg-info-grid">
        <Card className="mg-panel">
          <h2>角色绑定</h2>
          {user.role_bindings.length ? (
            <ul className="mg-detail-list">
              {user.role_bindings.map(binding => (
                <li key={`${binding.role_id}:${binding.scope_type}:${binding.organization_id}`}>
                  {binding.role_name}
                  <Status value={binding.role_status} />
                  <code>{binding.role_code} · {roleScopeLevelLabels[binding.role_scope_level] || binding.role_scope_level} · {formatBindingScope(binding.scope_type, binding.organization_id, binding.organization_name)}</code>
                  {!binding.manageable && <small className="mg-hint">只读 · 超出当前管辖范围</small>}
                </li>
              ))}
            </ul>
          ) : (
            <p>{user.has_unmanaged_role_bindings ? '当前范围内无可见角色绑定' : '未分配角色绑定'}</p>
          )}
          {user.has_unmanaged_role_bindings && (
            <p className="mg-warning-inline">该用户另有不可管辖或范围外的角色绑定，编辑时将由服务器自动保留。</p>
          )}
          {!reason && can('admin.users.id.role-bindings.put') && can('admin.roles.get') && (
            <div className="mg-inline-actions">
              <Button variant="outline" asChild><Link to={`/users/${user.id}/role-bindings`}>编辑角色绑定</Link></Button>
            </div>
          )}
        </Card>
        <Card className="mg-panel">
          <h2>范围内组织归属</h2>
          <OrganizationsText user={user} />
          <p className="mg-hint">这里只展示当前操作者可管理的组织，不表示用户的完整归属。</p>
          {!reason && can('admin.users.id.organizations.put') && can('admin.organizations.tree.get') && (
            <div className="mg-inline-actions">
              <Button variant="outline" asChild><Link to={`/users/${user.id}/organizations`}>编辑组织归属</Link></Button>
            </div>
          )}
        </Card>
      </div>
      {reason ? (
        <p className="mg-warning">{reason}</p>
      ) : (
        <div className="mg-detail-actions">
          {(['status', 'kick', 'delete'] as UserAction[]).filter(action => can(actionPermissions[action])).map(action => (
            <Button key={action} variant="outline" className={action === 'delete' ? 'mg-danger' : ''} disabled={actions.busy} onClick={() => actions.choose(user, action)}>
              {action === 'status' ? user.status === 1 ? '停用用户' : '启用用户' : action === 'kick' ? '强制下线' : '删除用户'}
            </Button>
          ))}
        </div>
      )}
    </>}
  </>;
}

interface UserEditData {
  user: AdminUser;
  roles: Role[];
  tree: Organization[];
  canLoadOrgTree: boolean;
}
type EditKind = 'role-bindings' | 'organizations';

export function UserEditor({ kind }: { kind: EditKind }) {
  const id = useObjectId();
  const { context, can } = useSession();
  const canLoadOrgTree = can('admin.organizations.tree.get');
  const resource = useResource(`user-editor:${id}:${kind}:${canLoadOrgTree}`, async (): Promise<UserEditData> => {
    if (!id) throw new Error('用户 ID 无效');
    const user = await api.get<AdminUser>(`/api/admin/users/${id}`);
    if (protectedReason(user, context?.user.id)) return { user, roles: [], tree: [], canLoadOrgTree };
    if (kind === 'role-bindings') {
      const [roles, tree] = await Promise.all([
        allPages<Role>('/api/admin/roles'),
        canLoadOrgTree ? api.get<Organization[]>('/api/admin/organizations/tree') : Promise.resolve([]),
      ]);
      return { user, roles, tree, canLoadOrgTree };
    }
    const tree = await api.get<Organization[]>('/api/admin/organizations/tree');
    return { user, roles: [], tree, canLoadOrgTree: true };
  });
  const reason = resource.data ? protectedReason(resource.data.user, context?.user.id) : '';
  return <>
    <PageHeading
      title={`编辑用户${kind === 'role-bindings' ? '角色绑定' : '组织归属'}`}
      back={{ to: `/users/${id || ''}`, label: '返回用户详情' }}
      intro="只修改当前用户的这一项归属，其他用户及另一维度不会被覆盖。"
    />
    <ResourceState {...resource} />
    {resource.data && (reason ? (
      <Notice title="用户受保护">{reason}</Notice>
    ) : kind === 'role-bindings' ? (
      <UserRoleBindingsForm key={`${id}:role-bindings`} data={resource.data} />
    ) : (
      <UserOrganizationsForm key={`${id}:organizations`} data={resource.data} />
    ))}
  </>;
}

interface DraftBindingRow {
  key: string;
  role_id: number;
  scope_type: BindingScopeType;
  organization_id: number;
}

interface FlatOrgNode {
  node: Organization;
  depth: number;
}

function flattenOrgWithDepth(nodes: Organization[], depth = 0): FlatOrgNode[] {
  return nodes.flatMap(node => [{ node, depth }, ...flattenOrgWithDepth(node.children || [], depth + 1)]);
}

function normalizeBindingInput(row: Pick<UserRoleBindingInput, 'role_id' | 'scope_type' | 'organization_id'>): UserRoleBindingInput {
  return {
    role_id: row.role_id,
    scope_type: row.scope_type,
    organization_id: row.scope_type === 'org' || row.scope_type === 'org_tree' ? row.organization_id : 0,
  };
}

function bindingKey(binding: UserRoleBindingInput): string {
  return `${binding.role_id}:${binding.scope_type}:${binding.organization_id}`;
}

function sameBindingList(a: UserRoleBindingInput[], b: UserRoleBindingInput[]): boolean {
  if (a.length !== b.length) return false;
  const sortedA = a.map(bindingKey).sort();
  const sortedB = b.map(bindingKey).sort();
  return sortedA.every((key, index) => key === sortedB[index]);
}

function BindingDiffSummary({
  before,
  after,
  formatBinding,
}: {
  before: UserRoleBindingInput[];
  after: UserRoleBindingInput[];
  formatBinding: (item: UserRoleBindingInput) => string;
}) {
  const beforeKeys = new Set(before.map(bindingKey));
  const afterKeys = new Set(after.map(bindingKey));
  const added = after.filter(item => !beforeKeys.has(bindingKey(item)));
  const removed = before.filter(item => !afterKeys.has(bindingKey(item)));
  const renderList = (items: UserRoleBindingInput[]) => (items.length ? items.map(formatBinding).join('、') : '无');
  return (
    <dl className="mg-summary">
      <div><dt>新增绑定</dt><dd>{renderList(added)}</dd></div>
      <div><dt>移除绑定</dt><dd>{renderList(removed)}</dd></div>
      <div><dt>保存后可管辖绑定</dt><dd>{renderList(after)}</dd></div>
    </dl>
  );
}

const allScopeTypes: BindingScopeType[] = ['global', 'self', 'org', 'org_tree'];

function UserRoleBindingsForm({ data }: { data: UserEditData }) {
  const { context } = useSession();
  const rowSeq = useRef(0);
  const [user, setUser] = useState(data.user);
  const [roles, setRoles] = useState(data.roles);
  const [tree, setTree] = useState(data.tree);
  const [rows, setRows] = useState<DraftBindingRow[]>(() =>
    data.user.role_bindings
      .filter(binding => binding.manageable)
      .map(binding => ({
        key: `init-${++rowSeq.current}`,
        role_id: binding.role_id,
        scope_type: binding.scope_type,
        organization_id: binding.organization_id,
      })),
  );
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [conflict, setConflict] = useState(false);
  const [latest, setLatest] = useState<AdminUser | null>(null);
  const [reviewed, setReviewed] = useState(false);
  const [reloading, setReloading] = useState(false);
  const navigation = useSavedNavigation(`/users/${data.user.id}`);

  const canLoadOrgTree = data.canLoadOrgTree;
  const selectableRoles = useMemo(() => roles.filter(role => role.code !== 'admin'), [roles]);
  const roleById = useMemo(() => new Map(selectableRoles.map(role => [role.id, role])), [selectableRoles]);
  const flatOrgs = useMemo(() => flattenOrgWithDepth(tree), [tree]);
  const orgById = useMemo(() => new Map(flatOrgs.map(item => [item.node.id, item.node])), [flatOrgs]);
  const initialOrgById = useMemo(
    () => new Map(flattenOrgWithDepth(data.tree).map(item => [item.node.id, item.node])),
    [data.tree],
  );
  const manageableOrgIds = useMemo(
    () => new Set(flatOrgs.filter(item => item.node.manageable).map(item => item.node.id)),
    [flatOrgs],
  );

  const manageableCurrent = useMemo(() => user.role_bindings.filter(binding => binding.manageable), [user.role_bindings]);
  const readonlyCurrent = useMemo(() => user.role_bindings.filter(binding => !binding.manageable), [user.role_bindings]);
  const baselineInputs = useMemo(() => manageableCurrent.map(normalizeBindingInput), [manageableCurrent]);
  const draftInputs = useMemo(() => rows.map(normalizeBindingInput), [rows]);

  const knownRoleName = (roleId: number) => {
    const role = roles.find(item => item.id === roleId) ?? data.roles.find(item => item.id === roleId);
    if (role) return role.name;
    const existing = user.role_bindings.find(item => item.role_id === roleId)
      ?? data.user.role_bindings.find(item => item.role_id === roleId);
    if (existing) return existing.role_name;
    return `角色 ID ${roleId}`;
  };

  const knownOrgName = (orgId: number) => {
    const node = orgById.get(orgId) ?? initialOrgById.get(orgId);
    if (node) return node.name;
    const existing = user.role_bindings.find(item => item.organization_id === orgId)
      ?? data.user.role_bindings.find(item => item.organization_id === orgId);
    if (existing?.organization_name) return existing.organization_name;
    return `组织 ID ${orgId}`;
  };

  const formatBindingInput = (item: UserRoleBindingInput) => {
    const roleName = item.role_id > 0 ? knownRoleName(item.role_id) : '未选择角色';
    const scopeText = formatBindingScope(item.scope_type, item.organization_id, item.organization_id > 0 ? knownOrgName(item.organization_id) : undefined);
    return `${roleName}（${scopeText}）`;
  };

  const duplicateKeys = useMemo(() => {
    const counts = new Map<string, number>();
    for (const row of rows) {
      const normalized = normalizeBindingInput(row);
      const needsOrg = normalized.scope_type === 'org' || normalized.scope_type === 'org_tree';
      if (normalized.role_id <= 0 || (needsOrg && normalized.organization_id <= 0)) continue;
      const key = bindingKey(normalized);
      counts.set(key, (counts.get(key) || 0) + 1);
    }
    return new Set(Array.from(counts.entries()).filter(([, count]) => count > 1).map(([key]) => key));
  }, [rows]);

  const rowIssues = useMemo(() => {
    const baselineKeySet = new Set(baselineInputs.map(bindingKey));
    return rows.map(row => {
      const issues: string[] = [];
      const selectedRole = roleById.get(row.role_id);
      if (row.role_id <= 0) {
        issues.push('请选择角色。');
      } else if (!selectedRole) {
        issues.push('所选角色不可分配或已不存在，请移除或重新选择。');
      } else if (selectedRole.scope_level === 'global' && row.scope_type !== 'global') {
        issues.push('全局模板角色仅允许使用全局作用域。');
      }

      const needsOrg = row.scope_type === 'org' || row.scope_type === 'org_tree';
      if (needsOrg) {
        if (row.organization_id <= 0) {
          issues.push('请选择目标组织。');
        } else if (canLoadOrgTree && !manageableOrgIds.has(row.organization_id)) {
          issues.push('所选组织不在当前可管理范围内，请重新选择或移除。');
        } else if (!canLoadOrgTree && !baselineKeySet.has(bindingKey(normalizeBindingInput(row)))) {
          issues.push('缺少组织树读取权限，无法新增或修改组织作用域绑定。');
        }
      }

      const normalized = normalizeBindingInput(row);
      if (normalized.role_id > 0 && (!needsOrg || normalized.organization_id > 0) && duplicateKeys.has(bindingKey(normalized))) {
        issues.push('存在重复的角色绑定（角色、作用域与组织完全相同），请去重后再保存。');
      }
      return issues;
    });
  }, [baselineInputs, canLoadOrgTree, duplicateKeys, manageableOrgIds, roleById, rows]);

  const invalid = rowIssues.some(issues => issues.length > 0);
  const dirty = !navigation.saved && (!sameBindingList(draftInputs, baselineInputs) || conflict);
  const reason = protectedReason(latest || user, context?.user.id);

  const addRow = () => {
    if (busy || reloading || !!reason || selectableRoles.length === 0) return;
    setRows(current => [...current, { key: `draft-${++rowSeq.current}`, role_id: 0, scope_type: 'self', organization_id: 0 }]);
    setReviewed(false);
  };

  const updateRow = (key: string, updater: (row: DraftBindingRow) => DraftBindingRow) => {
    setRows(current => current.map(row => (row.key === key ? updater(row) : row)));
    setReviewed(false);
  };

  const removeRow = (key: string) => {
    setRows(current => current.filter(row => row.key !== key));
    setReviewed(false);
  };

  const clearRows = () => {
    setRows([]);
    setReviewed(false);
  };

  const handleRoleChange = (key: string, nextRoleId: number) => {
    const nextRole = roleById.get(nextRoleId);
    updateRow(key, row => {
      if (nextRole?.scope_level === 'global') {
        return { ...row, role_id: nextRoleId, scope_type: 'global', organization_id: 0 };
      }
      return { ...row, role_id: nextRoleId };
    });
  };

  const handleScopeChange = (key: string, nextScope: BindingScopeType) => {
    updateRow(key, row => ({
      ...row,
      scope_type: nextScope,
      organization_id: nextScope === 'org' || nextScope === 'org_tree' ? row.organization_id : 0,
    }));
  };

  const reload = async () => {
    if (reloading || busy) return;
    setReloading(true);
    setError(null);
    setReviewed(false);
    setLatest(null);
    try {
      const current = await api.get<AdminUser>(`/api/admin/users/${user.id}`);
      if (!protectedReason(current, context?.user.id)) {
        const [latestRoles, latestTree] = await Promise.all([
          allPages<Role>('/api/admin/roles'),
          canLoadOrgTree ? api.get<Organization[]>('/api/admin/organizations/tree') : Promise.resolve([]),
        ]);
        setRoles(latestRoles);
        setTree(latestTree);
      }
      setLatest(current);
      setUser(current);
    } catch (failure) {
      setError(failure);
    } finally {
      setReloading(false);
    }
  };

  const save = async () => {
    if (busy || reloading || reason || invalid || (conflict && (!latest || !reviewed))) return;
    setBusy(true);
    setError(null);
    try {
      await api.put<{ access_version: number }>(`/api/admin/users/${user.id}/role-bindings`, {
        bindings: draftInputs,
        expected_access_version: user.access_version,
      });
      setConfirm(false);
      navigation.finish();
    } catch (failure) {
      setError(failure);
      setConfirm(false);
      if (failure instanceof ApiError && failure.status === 409) {
        setConflict(true);
        setLatest(null);
        setReviewed(false);
      }
    } finally {
      setBusy(false);
    }
  };

  return <>
    <UnsavedGuard dirty={dirty} busy={busy} />
    <ErrorNotice error={error} />
    {conflict && (
      <Card className="mg-conflict">
        <h2>角色绑定已被修改，请重载并核对</h2>
        <p>您当前编辑的角色绑定草稿已保留，不会自动覆盖其他管理员的更改。</p>
        <Button variant="outline" disabled={reloading || busy} onClick={reload}>
          {reloading ? '正在重载…' : '重新读取最新资料'}
        </Button>
        {latest && <>
          <h3>最新服务器可管辖绑定 → 您保留的草稿</h3>
          <BindingDiffSummary before={baselineInputs} after={draftInputs} formatBinding={formatBindingInput} />
          <Choice
            checked={reviewed}
            disabled={!!reason}
            onChange={setReviewed}
            label="已核对最新角色绑定，按当前草稿重新提交"
            description={`最新授权版本 ${latest.access_version}`}
          />
        </>}
      </Card>
    )}
    {reason && <p className="mg-warning" role="alert">{reason}</p>}
    <div className="mg-edit-layout">
      <Card className="mg-panel">
        <div className="mg-binding-toolbar">
          <div>
            <h2>{user.nickname || user.username}</h2>
            <p className="mg-hint">配置当前操作者可管辖的角色绑定；角色模板决定可选作用域。</p>
          </div>
          <div className="mg-binding-toolbar-actions">
            <Button type="button" variant="outline" disabled={busy || reloading || !!reason || selectableRoles.length === 0} onClick={addRow}>
              添加角色绑定
            </Button>
            <Button type="button" variant="outline" className="mg-danger" disabled={busy || reloading || !!reason || rows.length === 0} onClick={clearRows}>
              清空可管辖绑定
            </Button>
          </div>
        </div>
        {user.has_unmanaged_role_bindings && (
          <p className="mg-warning">
            该用户存在不可管辖或当前范围之外的角色绑定。本次提交仅更新您的可管辖绑定集合，其余绑定将由服务器自动保留，不会被移除。
          </p>
        )}
        {!canLoadOrgTree && (
          <p className="mg-hint">
            当前账号缺少组织树读取权限，可继续编辑全局与仅本人作用域绑定；指定组织与组织及下级选项已禁用。
          </p>
        )}
        <fieldset disabled={busy || reloading || !!reason} className="mg-fieldset">
          <legend className="sr-only">编辑可管辖角色绑定</legend>
          {selectableRoles.length === 0 && (
            <p className="mg-hint">暂无可分配的非 admin 角色模板。</p>
          )}
          {rows.length > 0 ? (
            <div className="mg-binding-list">
              {rows.map((row, index) => {
                const selectedRole = roleById.get(row.role_id) ?? null;
                const lockedGlobal = selectedRole?.scope_level === 'global';
                const scopeLocked = lockedGlobal && row.scope_type === 'global';
                const scopeOptions: BindingScopeType[] = lockedGlobal ? ['global'] : allScopeTypes;
                const needsOrg = row.scope_type === 'org' || row.scope_type === 'org_tree';
                const issues = rowIssues[index];
                return (
                  <div key={row.key} className={`mg-binding-row${issues.length ? ' mg-binding-row-invalid' : ''}`}>
                    <div className="mg-binding-fields">
                      <label className="mg-binding-field">
                        <span>角色模板</span>
                        <select
                          aria-label={`第 ${index + 1} 条角色模板`}
                          value={row.role_id}
                          onChange={event => handleRoleChange(row.key, Number(event.target.value))}
                        >
                          <option value={0}>请选择角色</option>
                          {row.role_id > 0 && !selectedRole && (
                            <option value={row.role_id} disabled>{knownRoleName(row.role_id)}（不可用，请移除）</option>
                          )}
                          {selectableRoles.map(role => (
                            <option key={role.id} value={role.id}>
                              {role.name}（{role.code} · {roleScopeLevelLabels[role.scope_level]}{role.status !== 1 ? ' · 已停用' : ''}）
                            </option>
                          ))}
                        </select>
                      </label>
                      <label className="mg-binding-field">
                        <span>作用域</span>
                        <select
                          aria-label={`第 ${index + 1} 条作用域`}
                          value={row.scope_type}
                          disabled={scopeLocked}
                          onChange={event => handleScopeChange(row.key, event.target.value as BindingScopeType)}
                        >
                          {lockedGlobal && row.scope_type !== 'global' && (
                            <option value={row.scope_type} disabled>{bindingScopeLabels[row.scope_type]}（全局模板不可用）</option>
                          )}
                          {scopeOptions.map(option => {
                            const disabledScope = (option === 'org' || option === 'org_tree') && !canLoadOrgTree;
                            return (
                              <option key={option} value={option} disabled={disabledScope}>
                                {bindingScopeLabels[option]}{disabledScope ? '（缺少组织树权限）' : ''}
                              </option>
                            );
                          })}
                        </select>
                      </label>
                      <label className="mg-binding-field">
                        <span>目标组织</span>
                        <select
                          aria-label={`第 ${index + 1} 条目标组织`}
                          value={needsOrg ? row.organization_id : 0}
                          disabled={!needsOrg || !canLoadOrgTree}
                          onChange={event => updateRow(row.key, current => ({ ...current, organization_id: Number(event.target.value) }))}
                        >
                          {!needsOrg ? (
                            <option value={0}>无需组织（{bindingScopeLabels[row.scope_type]}）</option>
                          ) : !canLoadOrgTree ? (
                            row.organization_id > 0 ? (
                              <option value={row.organization_id}>{knownOrgName(row.organization_id)}（缺少组织树权限）</option>
                            ) : (
                              <option value={0}>缺少组织树权限</option>
                            )
                          ) : (
                            <>
                              <option value={0}>请选择可管理组织</option>
                              {row.organization_id > 0 && !orgById.has(row.organization_id) && (
                                <option value={row.organization_id} disabled>{knownOrgName(row.organization_id)}（不在当前组织树中）</option>
                              )}
                              {flatOrgs.map(({ node, depth }) => (
                                <option key={node.id} value={node.id} disabled={!node.manageable}>
                                  {'\u3000'.repeat(depth)}{depth > 0 ? '└ ' : ''}{node.name}{!node.manageable ? '（仅供定位 · 不可选）' : ''}
                                </option>
                              ))}
                            </>
                          )}
                        </select>
                      </label>
                      <div className="mg-binding-row-actions">
                        <Button
                          type="button"
                          variant="outline"
                          className="mg-danger"
                          aria-label={`移除第 ${index + 1} 条角色绑定`}
                          onClick={() => removeRow(row.key)}
                        >
                          移除
                        </Button>
                      </div>
                    </div>
                    {scopeLocked && <small className="mg-hint">全局模板角色仅允许使用全局作用域，已自动锁定。</small>}
                    {issues.length > 0 && (
                      <p className="mg-warning-inline" role="alert">{issues.join(' ')}</p>
                    )}
                  </div>
                );
              })}
            </div>
          ) : (
            <p className="mg-hint">
              当前未保留任何可管辖角色绑定；提交后将清空该用户在当前管辖范围内的角色绑定。
              {user.has_unmanaged_role_bindings && '不可管辖或范围外的绑定仍由服务器保留。'}
            </p>
          )}
        </fieldset>
        {invalid && (
          <p className="mg-warning" role="alert">存在未完成、重复或超出管理范围的角色绑定配置，请修正标注项后再提交。</p>
        )}
        {readonlyCurrent.length > 0 && (
          <section className="mg-binding-readonly" aria-label="只读角色绑定">
            <h3>只读角色绑定（当前不可管辖）</h3>
            <p className="mg-hint">以下绑定可见但超出当前操作者的授权或组织管辖范围，保存时将由服务器自动保留。</p>
            <ul className="mg-detail-list">
              {readonlyCurrent.map(binding => (
                <li key={`${binding.role_id}:${binding.scope_type}:${binding.organization_id}`}>
                  {binding.role_name}
                  <Status value={binding.role_status} />
                  <code>{binding.role_code} · {roleScopeLevelLabels[binding.role_scope_level] || binding.role_scope_level} · {formatBindingScope(binding.scope_type, binding.organization_id, binding.organization_name)}</code>
                </li>
              ))}
            </ul>
          </section>
        )}
        <div className="mg-edit-footer">
          <Button asChild variant="outline" disabled={busy}><Link to={`/users/${user.id}`}>取消</Link></Button>
          <Button
            disabled={!dirty || busy || reloading || !!reason || invalid || (conflict && (!latest || !reviewed))}
            onClick={() => setConfirm(true)}
          >
            保存角色绑定
          </Button>
        </div>
      </Card>
      <Card className="mg-panel mg-edit-aside">
        <h2>变更影响</h2>
        <p>只保存此用户在当前管辖范围内的角色绑定集合。</p>
        <p className="mg-hint">保存后目标用户的旧会话将在后续请求失效。空集合表示清空当前可管辖的角色绑定，不影响不可管辖或范围外绑定。</p>
      </Card>
    </div>
    <Confirm
      open={confirm}
      onOpenChange={setConfirm}
      busy={busy}
      title={`确认更新${user.nickname || user.username}的角色绑定？`}
      onConfirm={save}
    >
      <BindingDiffSummary before={baselineInputs} after={draftInputs} formatBinding={formatBindingInput} />
      <p>仅更新当前操作者可管辖的角色绑定；目标用户的旧会话将在后续请求失效。不可管辖或范围外绑定不会被移除。</p>
    </Confirm>
  </>;
}

function UserOrganizationsForm({ data }: { data: UserEditData }) {
  const { context } = useSession();
  const [user, setUser] = useState(data.user);
  const [selected, setSelected] = useState(() => data.user.organizations.map(org => org.id));
  const [tree, setTree] = useState(data.tree);
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [conflict, setConflict] = useState(false);
  const [latest, setLatest] = useState<AdminUser | null>(null);
  const [reviewed, setReviewed] = useState(false);
  const [reloading, setReloading] = useState(false);
  const navigation = useSavedNavigation(`/users/${data.user.id}`);
  const baseline = user.organizations.map(org => org.id);
  const options = flattenTree(tree);
  const dirty = !navigation.saved && (!sameIds(selected, baseline) || conflict);
  const reason = protectedReason(latest || user, context?.user.id);
  const invalid = selected.some(id => !options.some(node => node.id === id && node.manageable));

  const reload = async () => {
    if (reloading || busy) return;
    setReloading(true);
    setError(null);
    setReviewed(false);
    setLatest(null);
    try {
      const current = await api.get<AdminUser>(`/api/admin/users/${user.id}`);
      if (!protectedReason(current, context?.user.id)) {
        setTree(await api.get<Organization[]>('/api/admin/organizations/tree'));
      }
      setLatest(current);
      setUser(current);
    } catch (failure) {
      setError(failure);
    } finally {
      setReloading(false);
    }
  };

  const save = async () => {
    if (busy || reloading || reason || invalid || (conflict && (!latest || !reviewed))) return;
    setBusy(true);
    setError(null);
    try {
      await api.put<{ access_version: number }>(`/api/admin/users/${user.id}/organizations`, {
        organization_ids: selected,
        expected_access_version: user.access_version,
      });
      setConfirm(false);
      navigation.finish();
    } catch (failure) {
      setError(failure);
      setConfirm(false);
      if (failure instanceof ApiError && failure.status === 409) {
        setConflict(true);
        setLatest(null);
        setReviewed(false);
      }
    } finally {
      setBusy(false);
    }
  };

  return <>
    <UnsavedGuard dirty={dirty} busy={busy} />
    <ErrorNotice error={error} />
    {conflict && (
      <Card className="mg-conflict">
        <h2>归属已被修改，请重载并核对</h2>
        <p>您的选择已保留，不会自动覆盖其他管理员的更改。</p>
        <Button variant="outline" disabled={reloading || busy} onClick={reload}>{reloading ? '正在重载…' : '重新读取最新资料'}</Button>
        {latest && <>
          <h3>最新服务器归属 → 您保留的选择</h3>
          <SelectionSummary before={baseline} after={selected} options={options} />
          <Choice checked={reviewed} disabled={!!reason} onChange={setReviewed} label="已核对最新归属，按当前选择重新提交" description={`最新授权版本 ${latest.access_version}`} />
        </>}
      </Card>
    )}
    {reason && <p className="mg-warning">{reason}</p>}
    <div className="mg-edit-layout">
      <Card className="mg-panel">
        <h2>{user.nickname || user.username}</h2>
        {user.has_unmanaged_organizations && <p className="mg-warning">该用户还有不可见的组织归属。本次只编辑可管理集合，范围外关系由服务器保留，不会被移除。</p>}
        <fieldset disabled={busy || reloading || !!reason} className="mg-fieldset">
          <legend className="sr-only">选择可管理组织</legend>
          <OrganizationChoices tree={tree} selected={selected} onChange={ids => { setSelected(ids); setReviewed(false); }} disabled={busy || reloading || !!reason} />
        </fieldset>
        {invalid && <p className="mg-warning" role="alert">选择中包含当前不可用或不可管理的组织，请移除并重新核对。</p>}
        <div className="mg-edit-footer">
          <Button asChild variant="outline" disabled={busy}><Link to={`/users/${user.id}`}>取消</Link></Button>
          <Button disabled={!dirty || busy || reloading || !!reason || invalid || (conflict && (!latest || !reviewed))} onClick={() => setConfirm(true)}>保存组织归属</Button>
        </div>
      </Card>
      <Card className="mg-panel mg-edit-aside">
        <h2>变更影响</h2>
        <p>只保存此用户的可管理组织集合。</p>
        <p className="mg-hint">保存后目标用户的旧会话将在后续请求失效。空选择表示清空当前可编辑集合。</p>
      </Card>
    </div>
    <Confirm open={confirm} onOpenChange={setConfirm} busy={busy} title={`确认更新${user.nickname || user.username}的组织归属？`} onConfirm={save}>
      <SelectionSummary before={baseline} after={selected} options={options} />
      <p>仅修改当前维度。目标用户旧会话将在后续请求失效。范围外组织归属不会被移除。</p>
    </Confirm>
  </>;
}

export function GuardedUserEditor({ kind }: { kind: EditKind }) {
  return (
    <Guard
      module="users"
      permissions={[
        'admin.users.id.get',
        `admin.users.id.${kind}.put`,
        kind === 'role-bindings' ? 'admin.roles.get' : 'admin.organizations.tree.get',
      ]}
    >
      <UserEditor kind={kind} />
    </Guard>
  );
}

function formatDeletedAt(value: string): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

export function DeletedUsersList() {
  const list = useListQuery();
  const { context, can } = useSession();
  const [draftKeyword, setDraftKeyword] = useState(list.keyword);
  useEffect(() => setDraftKeyword(list.keyword), [list.keyword]);

  const params = new URLSearchParams({ page: String(list.page), size: String(list.size) });
  if (list.keyword) params.set('keyword', list.keyword);
  const query = params.toString();
  const resource = useResource(`deleted-users:${query}`, () => api.get<Page<DeletedAdminUser>>(`/api/admin/deleted-users?${query}`));

  const [compact, setCompact] = useState(() => window.matchMedia('(max-width: 1100px)').matches);
  useEffect(() => {
    const media = window.matchMedia('(max-width: 1100px)');
    const change = () => setCompact(media.matches);
    media.addEventListener('change', change);
    return () => media.removeEventListener('change', change);
  }, []);

  const [restoreTarget, setRestoreTarget] = useState<DeletedAdminUser | null>(null);
  const [anonymizeTarget, setAnonymizeTarget] = useState<DeletedAdminUser | null>(null);
  const [confirmUsername, setConfirmUsername] = useState('');
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState<unknown>(null);
  const [dialogError, setDialogError] = useState<unknown>(null);
  const [feedback, setFeedback] = useState<{ text: string; restoredId?: number } | null>(null);

  const canRestore = can('admin.users.id.restore.post');
  const canAnonymize = can('admin.users.id.anonymize.post');
  const canViewDetail = can('admin.users.id.get');
  const scopeDenied = resource.error instanceof ApiError && resource.error.status === 403 && resource.error.errorCode === 'IDENTITY_PERMISSION_DENIED';

  const refreshAfterMutation = () => {
    if (resource.data && resource.data.list.length <= 1 && list.page > 1) {
      list.update({ page: list.page - 1 });
    } else {
      resource.reload();
    }
  };

  const openRestore = (user: DeletedAdminUser) => {
    if (busy || user.protected || user.id === context?.user.id || !canRestore) return;
    setActionError(null);
    setDialogError(null);
    setFeedback(null);
    setRestoreTarget(user);
  };

  const openAnonymize = (user: DeletedAdminUser) => {
    if (busy || user.protected || user.id === context?.user.id || !canAnonymize) return;
    setActionError(null);
    setDialogError(null);
    setFeedback(null);
    setConfirmUsername('');
    setAnonymizeTarget(user);
  };

  const executeRestore = async () => {
    if (busy || !restoreTarget) return;
    setBusy(true);
    setActionError(null);
    setDialogError(null);
    try {
      const restored = await api.post<AdminUser>(`/api/admin/users/${restoreTarget.id}/restore`, undefined);
      setFeedback({ text: `已恢复用户 ${restored.nickname || restored.username}（${restored.username}）。`, restoredId: restored.id });
      setRestoreTarget(null);
      refreshAfterMutation();
    } catch (failure) {
      setDialogError(failure);
    } finally {
      setBusy(false);
    }
  };

  const executeAnonymize = async () => {
    if (busy || !anonymizeTarget || confirmUsername !== anonymizeTarget.username) return;
    setBusy(true);
    setActionError(null);
    setDialogError(null);
    try {
      await api.post<void>(`/api/admin/users/${anonymizeTarget.id}/anonymize`, { confirm_username: confirmUsername });
      setFeedback({ text: `已彻底注销（匿名化）${anonymizeTarget.username}，原用户名与邮箱已释放。` });
      setAnonymizeTarget(null);
      setConfirmUsername('');
      refreshAfterMutation();
    } catch (failure) {
      setDialogError(failure);
    } finally {
      setBusy(false);
    }
  };

  const renderActions = (user: DeletedAdminUser) => {
    if (user.protected || user.id === context?.user.id) {
      return <span className="mg-protected" title="受保护身份由系统初始化规则托管，不支持在回收站恢复或彻底注销">受保护 · {user.id === context?.user.id ? '本人' : 'admin'}（系统托管）</span>;
    }
    if (!canRestore && !canAnonymize) {
      return <span className="mg-hint">无可用动作</span>;
    }
    return <div className="mg-deleted-actions">
      {canRestore && <Button variant="outline" disabled={busy} onClick={() => openRestore(user)}>恢复用户</Button>}
      {canAnonymize && <Button variant="outline" className="mg-danger" disabled={busy} onClick={() => openAnonymize(user)}>彻底注销</Button>}
    </div>;
  };

  const columns: ColumnDef<DeletedAdminUser>[] = [
    { id: 'user', header: '用户', cell: ({ row }) => <><strong>{row.original.nickname || row.original.username}</strong><small className="mg-row-sub">{row.original.username} · {row.original.email}</small></> },
    { id: 'deleted_at', header: '删除时间', cell: ({ row }) => <span className="mg-num">{formatDeletedAt(row.original.deleted_at)}</span> },
    { id: 'role_bindings', header: '保留角色绑定', cell: ({ row }) => <RoleBindingsText bindings={row.original.role_bindings} emptyLabel="无" /> },
    { id: 'organizations', header: '保留组织', cell: ({ row }) => row.original.organizations.map(org => org.name).join('、') || '无' },
    { id: 'actions', header: '操作', cell: ({ row }) => renderActions(row.original) },
  ];

  return <>
    <PageHeading
      title="已删除用户"
      back={{ to: '/users', label: '返回用户列表' }}
      intro="展示处于可恢复软删除状态的用户（仅具备全局范围的管理员可访问）。恢复将沿用已失效的授权版本；彻底注销（匿名化）会释放原用户名与邮箱并保留墓碑以维持审计、文件与消息引用完整。"
    />
    <ErrorNotice error={actionError} />
    {feedback && <p className="mg-success" role="status">
      {feedback.text}
      {feedback.restoredId && canViewDetail && <> <Link to={`/users/${feedback.restoredId}`}>查看用户详情</Link></>}
    </p>}
    <Card className="mg-list mg-deleted-user-list">
      <div className="mg-toolbar">
        <strong>可恢复软删除用户</strong>
        <form className="mg-filters" onSubmit={event => { event.preventDefault(); list.update({ keyword: draftKeyword.trim(), page: 1 }); }}>
          <label className="sr-only" htmlFor="deleted-users-search">搜索用户名、昵称或邮箱</label>
          <Input id="deleted-users-search" type="search" value={draftKeyword} onChange={event => setDraftKeyword(event.target.value)} placeholder="搜索用户名、昵称或邮箱" />
          <Button type="submit" variant="outline">搜索</Button>
        </form>
      </div>
      {scopeDenied ? (
        <Notice title="需要全局范围权限">
          <p>已删除用户回收站仅具备全局范围的管理员可访问与操作。当前账号不具备全局范围，无法读取或处置已软删除用户。</p>
        </Notice>
      ) : (
        <>
          <ResourceState {...resource} />
          {resource.data && <>
            {resource.data.list.length ? compact ? (
              <div className="mg-user-cards">
                {resource.data.list.map(user => (
                  <article className="mg-person-card" key={user.id}>
                    <div className="mg-card-head">
                      <div>
                        <strong>{user.nickname || user.username}</strong>
                        <small className="mg-row-sub">{user.username} · {user.email}</small>
                      </div>
                      <Status value={user.status} />
                    </div>
                    <p>删除时间 · <span className="mg-num">{formatDeletedAt(user.deleted_at)}</span></p>
                    <p>保留角色绑定 · <RoleBindingsText bindings={user.role_bindings} emptyLabel="无" /></p>
                    <p>保留组织 · {user.organizations.map(org => org.name).join('、') || '无'}</p>
                    <div className="mg-card-actions">{renderActions(user)}</div>
                  </article>
                ))}
              </div>
            ) : (
              <DataTable columns={columns} data={resource.data.list} caption="已软删除用户列表" />
            ) : (
              <Notice title="没有可恢复的已删除用户">当前没有处于可恢复软删除状态的匹配记录。已完成彻底注销（匿名化）的墓碑记录不会在此显示。</Notice>
            )}
            <Pagination list={list} total={resource.data.total} loading={resource.loading} />
          </>}
        </>
      )}
    </Card>

    <Confirm
      open={!!restoreTarget}
      onOpenChange={open => { if (!open && !busy) { setRestoreTarget(null); setDialogError(null); } }}
      busy={busy}
      title={`确认恢复 ${restoreTarget?.nickname || restoreTarget?.username || ''}？`}
      label="确认恢复"
      onConfirm={executeRestore}
    >
      <p>对象：{restoreTarget?.nickname || restoreTarget?.username} · {restoreTarget?.username}（{restoreTarget?.email}）</p>
      <p>恢复后该用户将回到正常用户列表，保留其当前状态与仍存在的角色绑定及组织关系。</p>
      <p>删除前签发的登录会话与邮箱验证链接仍保持永久失效，用户需重新登录；软删除期间已被清理的角色或组织归属不会自动恢复。</p>
      <ErrorNotice error={dialogError} />
    </Confirm>

    <Confirm
      open={!!anonymizeTarget}
      onOpenChange={open => { if (!open && !busy) { setAnonymizeTarget(null); setConfirmUsername(''); setDialogError(null); } }}
      busy={busy}
      confirmDisabled={!anonymizeTarget || confirmUsername !== anonymizeTarget.username}
      title={`确认彻底注销（匿名化）${anonymizeTarget?.nickname || anonymizeTarget?.username || ''}？`}
      label="确认彻底注销"
      onConfirm={executeAnonymize}
    >
      <p>对象：{anonymizeTarget?.nickname || anonymizeTarget?.username} · <code>{anonymizeTarget?.username}</code>（{anonymizeTarget?.email}）</p>
      <div className="mg-warning">
        <p>此操作不可撤销，执行后无法恢复该用户：</p>
        <ul className="mg-confirm-list">
          <li>改写用户名与邮箱为不可逆墓碑占位，立即释放原用户名与原邮箱供重新使用；</li>
          <li>清除密码、昵称、待验证邮箱、未消费验证凭据，并删除私有存储中的可信自定义头像；</li>
          <li>移除该用户全部角色绑定与组织归属，并提升且保留授权版本记录；</li>
          <li>保留用户 ID 墓碑以维持历史审计日志、文件与消息引用完整（不会改写历史审计日志）。</li>
        </ul>
      </div>
      <label className="mg-confirm-input">
        <span>请输入目标用户名 <code>{anonymizeTarget?.username}</code> 以解锁提交</span>
        <Input
          value={confirmUsername}
          autoComplete="off"
          disabled={busy}
          placeholder={anonymizeTarget?.username || ''}
          onChange={event => setConfirmUsername(event.target.value)}
        />
      </label>
      <ErrorNotice error={dialogError} />
    </Confirm>
  </>;
}
