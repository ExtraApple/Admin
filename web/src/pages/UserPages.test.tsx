// @vitest-environment jsdom
import { act, useSyncExternalStore } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { createMemoryRouter, RouterProvider } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from 'vitest';
import type { AdminUser, DeletedAdminUser, Menu, Organization, Page, Role, UserContext } from '@/lib/models';
import type { SessionSnapshot } from '@/lib/session-state';
import { managementRoutes } from './ManagementPages';
import { DeletedUsersList, UserCreate, UserDetail, UserEditor, UsersList } from './UserPages';

interface FixtureSession extends SessionSnapshot {
  logout(): Promise<void>;
  reloadContext(): Promise<UserContext>;
  can(permission: string): boolean;
}

const sessionFixture = vi.hoisted(() => ({ current: {} as FixtureSession, listeners: new Set<() => void>() }));

vi.mock('@/lib/session', () => ({
  useSession: () => useSyncExternalStore(
    (listener: () => void) => { sessionFixture.listeners.add(listener); return () => sessionFixture.listeners.delete(listener); },
    () => sessionFixture.current,
  ),
}));
vi.mock('@/lib/session-state', () => ({ sessionState: { getSnapshot: () => sessionFixture.current } }));

const usersMenu: Menu = {
  id: 2,
  parent_id: 1,
  name: '用户管理',
  path: '/system/users',
  component: 'system/users/index',
  icon: '',
  permission_code: 'admin.users.get',
  sort: 10,
  type: 2,
  status: 1,
};

const baseContext: UserContext = {
  user: { id: 1, username: 'operator', nickname: '操作员', avatar: '', email: 'op@example.com', role: 'operator', status: 1 },
  roles: ['operator'],
  permissions: [
    'admin.users.get',
    'admin.users.id.get',
    'admin.users.id.status.put',
    'admin.users.id.kick.put',
    'admin.users.id.delete',
  ],
  menus: [usersMenu],
};

function setSessionContext(context: UserContext | null) {
  sessionFixture.current = {
    phase: context ? 'authenticated' : 'anonymous',
    context,
    sessionId: context ? 'sess-1' : null,
    userRevision: 1,
    notice: null,
    logout: async () => {},
    reloadContext: async () => context!,
    can: (permission: string) => !!context && (context.roles.includes('admin') || context.permissions.includes(permission)),
  };
  sessionFixture.listeners.forEach(listener => listener());
}

const usersPage: Page<AdminUser> = {
  list: [
    {
      id: 1,
      username: 'operator',
      nickname: '操作员',
      avatar: '',
      email: 'op@example.com',
      status: 1,
      access_version: 1,
      role_bindings: [
        { role_id: 2, role_code: 'operator', role_name: '运营', role_status: 1, role_scope_level: 'scoped', scope_type: 'org_tree', organization_id: 1, organization_name: '总部', manageable: true },
      ],
      has_unmanaged_role_bindings: false,
      protected: false,
      organizations: [{ id: 1, name: '总部' }],
      has_unmanaged_organizations: false,
    },
    {
      id: 2,
      username: 'rootadmin',
      nickname: '超管',
      avatar: '',
      email: 'admin@example.com',
      status: 1,
      access_version: 1,
      role_bindings: [],
      has_unmanaged_role_bindings: true,
      protected: true,
      organizations: [{ id: 1, name: '总部' }],
      has_unmanaged_organizations: false,
    },
    {
      id: 3,
      username: 'alice',
      nickname: '爱丽丝',
      avatar: '',
      email: 'alice@example.com',
      status: 1,
      access_version: 4,
      role_bindings: [
        { role_id: 3, role_code: 'member', role_name: '成员', role_status: 1, role_scope_level: 'scoped', scope_type: 'org', organization_id: 1, organization_name: '总部', manageable: true },
      ],
      has_unmanaged_role_bindings: false,
      protected: false,
      organizations: [{ id: 1, name: '总部' }],
      has_unmanaged_organizations: false,
    },
  ],
  total: 3,
  page: 1,
  size: 20,
};

const sampleDeleted: DeletedAdminUser[] = [
  {
    id: 16,
    username: 'alice_del',
    nickname: '爱丽丝',
    avatar: '/api/avatars/default',
    email: 'alice@example.test',
    status: 1,
    deleted_at: '2026-11-25T10:53:06Z',
    protected: false,
    role_bindings: [
      { role_id: 2, role_code: 'user', role_name: '普通用户', role_status: 1, role_scope_level: 'scoped', scope_type: 'self', organization_id: 0, organization_name: '', manageable: true },
    ],
    organizations: [{ id: 5, name: '研发部' }],
    access_version: 3,
  },
  {
    id: 2,
    username: 'superadmin',
    nickname: '超管',
    avatar: '/api/avatars/default',
    email: 'admin@example.test',
    status: 0,
    deleted_at: '2026-11-25T09:00:00Z',
    protected: true,
    role_bindings: [
      { role_id: 1, role_code: 'admin', role_name: '超级管理员', role_status: 1, role_scope_level: 'global', scope_type: 'global', organization_id: 0, organization_name: '', manageable: false },
    ],
    organizations: [],
    access_version: 7,
  },
];

function envelope(data: unknown, status = 200, errorCode = '', msg = status === 200 ? 'success' : 'Request failed.') {
  return new Response(JSON.stringify({ code: status, data, error_code: errorCode, msg }), {
    status,
    headers: new Headers({ 'Content-Type': 'application/json' }),
  });
}

let container: HTMLDivElement;
let root: Root;
let compactMatches: boolean;
let mediaListeners: Set<() => void>;
let fetchMock: Mock<(path: string, init?: RequestInit) => Promise<Response>>;

async function flush() {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

function setInputValue(input: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
  setter?.call(input, value);
  input.dispatchEvent(new Event('input', { bubbles: true }));
}

async function mountUsers(initialEntry = '/users') {
  const router = createMemoryRouter([
    { path: '/users', element: <UsersList /> },
    { path: '/users/deleted', element: <DeletedUsersList /> },
    { path: '/users/new', element: <UserCreate /> },
    { path: '/users/:id', element: <div data-testid="user-detail">详情</div> },
  ], { initialEntries: [initialEntry] });
  await act(async () => root.render(<RouterProvider router={router} />));
  await flush();
  await flush();
  return router;
}

async function openMenu(label: string) {
  const trigger = container.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`);
  if (!trigger) throw new Error(`Missing trigger ${label}`);
  await act(async () => {
    trigger.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
  });
  await flush();
  return trigger;
}

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  setSessionContext({ ...baseContext, permissions: [...baseContext.permissions] });
  compactMatches = false;
  mediaListeners = new Set();
  vi.stubGlobal('matchMedia', vi.fn((query: string) => ({
    get matches() { return query.includes('1100px') ? compactMatches : false; },
    media: query,
    onchange: null,
    addEventListener: (_event: string, listener: () => void) => mediaListeners.add(listener),
    removeEventListener: (_event: string, listener: () => void) => mediaListeners.delete(listener),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    dispatchEvent: vi.fn(),
  })));
  fetchMock = vi.fn(async (path: string) => {
    const pathname = new URL(path, 'http://localhost').pathname;
    if (pathname === '/api/admin/users') return envelope(usersPage);
    if (pathname === '/api/admin/deleted-users') return envelope({ list: sampleDeleted, total: sampleDeleted.length, page: 1, size: 20 });
    throw new Error(`Unexpected request ${path}`);
  });
  vi.stubGlobal('fetch', fetchMock);
  container = document.createElement('div');
  document.body.append(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
  document.body.innerHTML = '';
  vi.unstubAllGlobals();
});

describe('UsersList action menu', () => {
  it('opens bottom end-aligned menu in desktop table, separates destructive delete, and closes on scroll', async () => {
    await mountUsers();

    expect(container.querySelector('.mg-table-desktop')).not.toBeNull();
    expect(container.querySelector('.mg-action-reserve')).toBeNull();
    expect(container.querySelector('button[aria-label="操作员的操作"]')).toBeNull();
    expect(container.querySelector('button[aria-label="超管的操作"]')).toBeNull();

    await openMenu('爱丽丝的操作');
    const menu = document.querySelector<HTMLElement>('.mg-action-menu[role="menu"]');
    expect(menu).not.toBeNull();
    expect(menu?.dataset.side).toBe('bottom');
    expect(menu?.dataset.align).toBe('end');

    const items = Array.from(menu!.querySelectorAll<HTMLElement>('[role="menuitem"]'));
    expect(items.map(item => item.textContent?.trim())).toEqual(['停用用户', '强制下线', '删除用户']);
    expect(menu!.querySelector('[role="separator"]')).not.toBeNull();
    expect(items[2].classList.contains('mg-danger')).toBe(true);

    // Scrolling dismisses the open menu without triggering any confirmation dialog.
    await act(async () => {
      window.dispatchEvent(new Event('scroll'));
    });
    await flush();
    expect(document.querySelector('.mg-action-menu[role="menu"]')).toBeNull();
    expect(document.querySelector('.mg-dialog')).toBeNull();
  });

  it('opens bottom start-aligned menu in compact cards and transitions into confirmation dialog with synced soft-delete copy', async () => {
    compactMatches = true;
    await mountUsers();

    expect(container.querySelector('.mg-user-cards')).not.toBeNull();
    expect(container.querySelector('.mg-card-actions')).not.toBeNull();

    await openMenu('爱丽丝的操作');
    const menu = document.querySelector<HTMLElement>('.mg-action-menu[role="menu"]');
    expect(menu).not.toBeNull();
    expect(menu?.dataset.side).toBe('bottom');
    expect(menu?.dataset.align).toBe('start');

    const deleteItem = Array.from(menu!.querySelectorAll<HTMLElement>('[role="menuitem"]')).find(
      item => item.textContent?.trim() === '删除用户',
    )!;
    await act(async () => { deleteItem.click(); });
    await flush();

    expect(document.querySelector('.mg-action-menu[role="menu"]')).toBeNull();
    const dialog = document.querySelector<HTMLElement>('.mg-dialog[role="alertdialog"]');
    expect(dialog).not.toBeNull();
    expect(dialog?.textContent).toContain('确认删除爱丽丝？');
    expect(dialog?.textContent).toContain('账号会移入已删除用户回收站');
    expect(dialog?.textContent).toContain('在恢复或彻底注销前仍保留用户名与邮箱占用');
  });

  it('omits separator when delete is the only permitted action and closes menu on viewport switch', async () => {
    setSessionContext({
      ...baseContext,
      permissions: ['admin.users.get', 'admin.users.id.delete'],
    });
    await mountUsers();

    await openMenu('爱丽丝的操作');
    const menu = document.querySelector<HTMLElement>('.mg-action-menu[role="menu"]')!;
    expect(Array.from(menu.querySelectorAll('[role="menuitem"]')).map(el => el.textContent?.trim())).toEqual(['删除用户']);
    expect(menu.querySelector('[role="separator"]')).toBeNull();

    await act(async () => {
      compactMatches = true;
      mediaListeners.forEach(listener => listener());
    });
    await flush();
    expect(document.querySelector('.mg-action-menu[role="menu"]')).toBeNull();
    expect(container.querySelector('.mg-user-cards')).not.toBeNull();
  });
});

describe('UserCreate and create button gating', () => {
  it('shows create user link only when admin.users.post permission is granted', async () => {
    await mountUsers();
    expect(container.querySelector('a[href="/users/new"]')).toBeNull();

    setSessionContext({ ...baseContext, permissions: [...baseContext.permissions, 'admin.users.post'] });
    await mountUsers();
    expect(container.querySelector('a[href="/users/new"]')?.textContent).toBe('新建用户');
  });

  it('validates password confirmation locally, submits pure identity payload, and redirects to detail', async () => {
    setSessionContext({ ...baseContext, permissions: [...baseContext.permissions, 'admin.users.post'] });
    const calls: { url: string; method: string; body: unknown }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method || 'GET';
      const body = init?.body ? JSON.parse(String(init.body)) : null;
      calls.push({ url, method, body });
      if (url === '/api/admin/users' && method === 'POST') {
        return envelope({
          id: 55, username: 'new_ops', nickname: '新成员', avatar: '/api/avatars/default',
          email: 'new.ops@example.com', status: 1, role_bindings: [], has_unmanaged_role_bindings: false, protected: false,
          organizations: [], has_unmanaged_organizations: false, access_version: 1,
        });
      }
      throw new Error(`Unexpected ${method} ${url}`);
    }));

    const router = await mountUsers('/users/new');

    const inputs = container.querySelectorAll<HTMLInputElement>('input');
    await act(async () => {
      setInputValue(inputs[0], 'new_ops');
      setInputValue(inputs[1], 'new.ops@example.com');
      setInputValue(inputs[2], '新成员');
      setInputValue(inputs[3], 'Password1!');
      setInputValue(inputs[4], 'Mismatch1!');
    });
    const submit = container.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    await act(async () => { submit.click(); });
    await flush();
    expect(calls).toHaveLength(0);
    expect(container.textContent).toContain('两次输入的密码不一致');

    await act(async () => { setInputValue(inputs[4], 'Password1!'); });
    await act(async () => { submit.click(); });
    await flush();
    await flush();

    expect(calls).toEqual([{
      url: '/api/admin/users',
      method: 'POST',
      body: { username: 'new_ops', email: 'new.ops@example.com', password: 'Password1!', nickname: '新成员', status: 1 },
    }]);
    expect(router.state.location.pathname).toBe('/users/55');
  });

  it('blocks short, whitespace, and username-containing passwords locally before submitting POST /api/admin/users', async () => {
    setSessionContext({ ...baseContext, permissions: [...baseContext.permissions, 'admin.users.post'] });
    const calls: { url: string; method: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, method: init?.method || 'GET' });
      throw new Error(`Unexpected ${init?.method || 'GET'} ${url}`);
    }));

    await mountUsers('/users/new');
    const inputs = container.querySelectorAll<HTMLInputElement>('input');
    const submit = container.querySelector<HTMLButtonElement>('button[type="submit"]')!;

    expect(inputs[3].minLength).toBe(8);
    expect(inputs[4].minLength).toBe(8);

    await act(async () => {
      setInputValue(inputs[0], 'AliceOps');
      setInputValue(inputs[1], 'alice.ops@example.com');
      setInputValue(inputs[2], '新成员');
      setInputValue(inputs[3], 'Aa1!界界界');
      setInputValue(inputs[4], 'Aa1!界界界');
    });
    await act(async () => { submit.click(); });
    await flush();
    expect(calls).toHaveLength(0);
    expect(container.textContent).toContain('密码至少需要 8 个字符');

    await act(async () => {
      setInputValue(inputs[3], 'Valid Pass1!');
      setInputValue(inputs[4], 'Valid Pass1!');
    });
    await act(async () => { submit.click(); });
    await flush();
    expect(calls).toHaveLength(0);
    expect(container.textContent).toContain('密码不能包含空白字符或控制字符');

    await act(async () => {
      setInputValue(inputs[3], 'Myaliceops1!');
      setInputValue(inputs[4], 'Myaliceops1!');
    });
    await act(async () => { submit.click(); });
    await flush();
    expect(calls).toHaveLength(0);
    expect(container.textContent).toContain('密码不能包含用户名');
  });
});

describe('DeletedUsersList and recycle bin flows', () => {
  beforeEach(() => {
    setSessionContext({
      ...baseContext,
      permissions: [
        'admin.users.get',
        'admin.users.id.get',
        'admin.deleted-users.get',
        'admin.users.id.restore.post',
        'admin.users.id.anonymize.post',
      ],
    });
  });

  it('enforces admin.deleted-users.get route guard on /users/deleted before /users/:id', async () => {
    await act(async () => {
      setSessionContext({ ...baseContext, permissions: ['admin.users.get'] });
      const deniedRouter = createMemoryRouter([{ path: '/', children: managementRoutes }], { initialEntries: ['/users/deleted'] });
      root.render(<RouterProvider router={deniedRouter} />);
    });
    await flush();
    expect(container.textContent).toContain('没有访问权限');
    expect(fetchMock).not.toHaveBeenCalled();

    await act(async () => {
      setSessionContext({ ...baseContext, permissions: ['admin.users.get', 'admin.deleted-users.get'] });
      const allowedRouter = createMemoryRouter([{ path: '/', children: managementRoutes }], { initialEntries: ['/users/deleted'] });
      root.render(<RouterProvider router={allowedRouter} />);
    });
    await flush();
    expect(container.textContent).toContain('已删除用户');
    expect(container.textContent).toContain('alice_del');
  });

  it('syncs URL keyword and pagination, renders compact cards on narrow viewports, and steps back when tail page empties', async () => {
    compactMatches = true;
    let page2Items: DeletedAdminUser[] = [sampleDeleted[0]];
    fetchMock.mockImplementation(async (path, init) => {
      const url = new URL(path, 'http://localhost');
      if (url.pathname === '/api/admin/deleted-users') {
        const page = Number(url.searchParams.get('page') || '1');
        const keyword = url.searchParams.get('keyword') || '';
        if (keyword === 'alice') {
          return envelope({ list: [sampleDeleted[0]], total: 1, page: 1, size: 10 });
        }
        if (page === 2) {
          return envelope({ list: page2Items, total: 10 + page2Items.length, page: 2, size: 10 });
        }
        return envelope({ list: [sampleDeleted[1]], total: 10 + page2Items.length, page: 1, size: 10 });
      }
      if (url.pathname === '/api/admin/users/16/restore' && init?.method === 'POST') {
        page2Items = [];
        return envelope({
          id: 16, username: 'alice_del', nickname: '爱丽丝', avatar: '/api/avatars/default',
          email: 'alice@example.test', status: 1, role_bindings: [], has_unmanaged_role_bindings: false, protected: false,
          organizations: [], has_unmanaged_organizations: false, access_version: 3,
        });
      }
      throw new Error(`Unexpected ${path}`);
    });

    const router = await mountUsers('/users/deleted?page=2&size=10');
    expect(container.querySelector('.mg-user-cards')).not.toBeNull();
    expect(fetchMock).toHaveBeenCalledWith('/api/admin/deleted-users?page=2&size=10', expect.anything());

    // Restoring the last item on page 2 steps URL back to page 1.
    const restoreBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '恢复用户') as HTMLButtonElement;
    await act(async () => { restoreBtn.click(); });
    const confirmBtn = Array.from(document.body.querySelectorAll('button')).find(btn => btn.textContent === '确认恢复') as HTMLButtonElement;
    await act(async () => { confirmBtn.click(); });
    await flush();
    expect(router.state.location.search).toContain('page=1');

    // Submitting search keyword updates URL query and resets to page 1.
    const searchInput = container.querySelector<HTMLInputElement>('#deleted-users-search')!;
    await act(async () => { setInputValue(searchInput, 'alice'); });
    const searchBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '搜索') as HTMLButtonElement;
    await act(async () => { searchBtn.click(); });
    await flush();
    expect(router.state.location.search).toContain('keyword=alice');
    expect(fetchMock).toHaveBeenCalledWith('/api/admin/deleted-users?page=1&size=10&keyword=alice', expect.anything());
  });

  it('shows protected badge without restore/anonymize actions, confirms restore with feedback link, and surfaces restore failures', async () => {
    let failOnce = true;
    let items = [...sampleDeleted];
    fetchMock.mockImplementation(async (path, init) => {
      if (path.startsWith('/api/admin/deleted-users')) {
        return envelope({ list: items, total: items.length, page: 1, size: 20 });
      }
      if (path === '/api/admin/users/16/restore' && init?.method === 'POST') {
        if (failOnce) {
          failOnce = false;
          return envelope(null, 409, 'IDENTITY_CONFLICT', 'conflict');
        }
        items = items.filter(item => item.id !== 16);
        const restored: AdminUser = {
          id: 16, username: 'alice_del', nickname: '爱丽丝', avatar: '/api/avatars/default',
          email: 'alice@example.test', status: 1, role_bindings: sampleDeleted[0].role_bindings,
          has_unmanaged_role_bindings: false, protected: false,
          organizations: sampleDeleted[0].organizations, has_unmanaged_organizations: false, access_version: 3,
        };
        return envelope(restored);
      }
      return envelope(null, 404, 'HTTP_NOT_FOUND');
    });

    await mountUsers('/users/deleted');

    expect(container.textContent).toContain('alice_del');
    expect(container.textContent).toContain('受保护 · admin（系统托管）');
    const restoreButtons = Array.from(container.querySelectorAll('button')).filter(btn => btn.textContent === '恢复用户');
    expect(restoreButtons).toHaveLength(1);
    const anonymizeButtons = Array.from(container.querySelectorAll('button')).filter(btn => btn.textContent === '彻底注销');
    expect(anonymizeButtons).toHaveLength(1);

    await act(async () => { restoreButtons[0].click(); });
    expect(document.body.textContent).toContain('删除前签发的登录会话与邮箱验证链接仍保持永久失效');
    expect(document.body.textContent).toContain('软删除期间已被清理的角色或组织归属不会自动恢复');

    // First attempt returns 409: error shown inside dialog, no fake success.
    const confirmBtn = Array.from(document.body.querySelectorAll('button')).find(btn => btn.textContent === '确认恢复') as HTMLButtonElement;
    await act(async () => { confirmBtn.click(); });
    await flush();
    expect(document.body.textContent).toContain('资料与现有记录冲突，请核对后重试。');
    expect(container.textContent).not.toContain('已恢复用户');

    // Retry succeeds and shows link to /users/16.
    await act(async () => { confirmBtn.click(); });
    await flush();
    expect(fetchMock).toHaveBeenCalledWith('/api/admin/users/16/restore', expect.objectContaining({ method: 'POST' }));
    expect(container.textContent).toContain('已恢复用户 爱丽丝（alice_del）');
    expect(container.querySelector('a[href="/users/16"]')).not.toBeNull();
  });

  it('requires exact username input to unlock anonymize and surfaces server errors without faking success', async () => {
    let failOnce = true;
    let items = [sampleDeleted[0]];
    fetchMock.mockImplementation(async (path, init) => {
      if (path.startsWith('/api/admin/deleted-users')) {
        return envelope({ list: items, total: items.length, page: 1, size: 20 });
      }
      if (path === '/api/admin/users/16/anonymize' && init?.method === 'POST') {
        if (failOnce) {
          failOnce = false;
          return envelope({ fields: [{ field: 'confirm_username', error_code: 'IDENTITY_CONFIRM_USERNAME_MISMATCH', message: 'mismatch' }] }, 422, 'IDENTITY_VALIDATION_INVALID');
        }
        items = [];
        return envelope(null);
      }
      return envelope(null, 404, 'HTTP_NOT_FOUND');
    });

    await mountUsers('/users/deleted');

    const anonymizeBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '彻底注销') as HTMLButtonElement;
    await act(async () => { anonymizeBtn.click(); });

    const submitBtn = Array.from(document.body.querySelectorAll('button')).find(btn => btn.textContent === '确认彻底注销') as HTMLButtonElement;
    expect(submitBtn.disabled).toBe(true);

    const input = document.body.querySelector('input[placeholder="alice_del"]') as HTMLInputElement;
    await act(async () => { setInputValue(input, 'wrong_name'); });
    expect(submitBtn.disabled).toBe(true);

    await act(async () => { setInputValue(input, 'alice_del'); });
    expect(submitBtn.disabled).toBe(false);

    // First attempt returns 422: dialog remains open with localized field error, no fake success.
    await act(async () => { submitBtn.click(); });
    await flush();
    expect(document.body.textContent).toContain('输入的确认用户名与目标用户不一致');
    expect(container.textContent).not.toContain('已彻底注销');

    // Second attempt succeeds.
    await act(async () => { submitBtn.click(); });
    await flush();
    expect(fetchMock).toHaveBeenCalledWith('/api/admin/users/16/anonymize', expect.objectContaining({
      method: 'POST',
      body: JSON.stringify({ confirm_username: 'alice_del' }),
    }));
    expect(container.textContent).toContain('已彻底注销（匿名化）alice_del');
  });

  it('shows explicit global-scope permission notice on 403 IDENTITY_PERMISSION_DENIED instead of empty state', async () => {
    fetchMock.mockImplementation(async () => envelope(null, 403, 'IDENTITY_PERMISSION_DENIED'));
    await mountUsers('/users/deleted');
    expect(container.textContent).toContain('需要全局范围权限');
    expect(container.textContent).not.toContain('没有可恢复的已删除用户');
  });

  it('conditionally renders recycle bin link in UsersList according to admin.deleted-users.get permission', async () => {
    fetchMock.mockImplementation(async () => envelope(usersPage));
    await mountUsers('/users');
    expect(container.querySelector('a[href="/users/deleted"]')).not.toBeNull();

    setSessionContext({ ...baseContext, permissions: ['admin.users.get'] });
    await mountUsers('/users');
    expect(container.querySelector('a[href="/users/deleted"]')).toBeNull();
  });
});

function setSelectValue(select: HTMLSelectElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value')?.set;
  setter?.call(select, value);
  select.dispatchEvent(new Event('change', { bubbles: true }));
}

const sampleRoles: Role[] = [
  { id: 1, name: '超级管理员', code: 'admin', description: '系统管理员', sort: 0, status: 1, scope_level: 'global' },
  { id: 2, name: '区域运营', code: 'regional_ops', description: '组织运营', sort: 1, status: 1, scope_level: 'scoped' },
  { id: 3, name: '全局审计', code: 'global_auditor', description: '全局只读', sort: 2, status: 1, scope_level: 'global' },
  { id: 4, name: '普通成员', code: 'member', description: '基础角色', sort: 3, status: 1, scope_level: 'scoped' },
];

const sampleOrgTree: Organization[] = [
  {
    id: 1,
    parent_id: 0,
    name: '集团总部',
    code: 'hq',
    remark: '',
    sort: 0,
    status: 1,
    manageable: false,
    children: [
      {
        id: 2,
        parent_id: 1,
        name: '华东大区',
        code: 'east',
        remark: '',
        sort: 1,
        status: 1,
        manageable: true,
        children: [
          { id: 3, parent_id: 2, name: '上海分部', code: 'shanghai', remark: '', sort: 2, status: 1, manageable: true },
        ],
      },
    ],
  },
];

describe('UserDetail and UserRoleBindingsForm (Scoped RBAC)', () => {
  beforeEach(() => {
    setSessionContext({
      ...baseContext,
      permissions: [
        'admin.users.get',
        'admin.users.id.get',
        'admin.users.id.role-bindings.put',
        'admin.roles.get',
        'admin.organizations.tree.get',
      ],
    });
  });

  it('recognizes protected users from user.protected even when role_bindings hides admin role', async () => {
    const hiddenAdmin: AdminUser = {
      id: 2,
      username: 'rootadmin',
      nickname: '隐藏超管',
      avatar: '',
      email: 'root@example.com',
      status: 1,
      role_bindings: [],
      has_unmanaged_role_bindings: true,
      protected: true,
      organizations: [],
      has_unmanaged_organizations: false,
      access_version: 2,
    };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/admin/users/2') return envelope(hiddenAdmin);
      throw new Error(`Unexpected ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/users/:id', element: <UserDetail /> },
      { path: '/users/:id/role-bindings', element: <UserEditor kind="role-bindings" /> },
    ], { initialEntries: ['/users/2'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    expect(container.textContent).toContain('具有 admin 角色的用户受保护');
    expect(container.textContent).toContain('当前范围内无可见角色绑定');
    expect(container.querySelector('a[href="/users/2/role-bindings"]')).toBeNull();

    await act(async () => router.navigate('/users/2/role-bindings'));
    await flush();
    await flush();
    expect(container.textContent).toContain('用户受保护');
    expect(container.textContent).toContain('具有 admin 角色的用户受保护');
  });

  it('enforces global template lock, duplicate detection, manageable org options, and submits PUT /api/admin/users/:id/role-bindings', async () => {
    const alice: AdminUser = {
      id: 3,
      username: 'alice',
      nickname: '爱丽丝',
      avatar: '',
      email: 'alice@example.com',
      status: 1,
      role_bindings: [
        { role_id: 2, role_code: 'regional_ops', role_name: '区域运营', role_status: 1, role_scope_level: 'scoped', scope_type: 'org', organization_id: 2, organization_name: '华东大区', manageable: true },
        { role_id: 3, role_code: 'global_auditor', role_name: '全局审计', role_status: 1, role_scope_level: 'global', scope_type: 'global', organization_id: 0, organization_name: '', manageable: false },
      ],
      has_unmanaged_role_bindings: true,
      protected: false,
      organizations: [{ id: 2, name: '华东大区' }],
      has_unmanaged_organizations: false,
      access_version: 4,
    };
    const submitted: { url: string; method: string; body: unknown }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method || 'GET';
      if (url === '/api/admin/users/3' && method === 'GET') return envelope(alice);
      if (url.startsWith('/api/admin/roles?')) return envelope({ list: sampleRoles, total: sampleRoles.length, page: 1, size: 100 });
      if (url === '/api/admin/organizations/tree') return envelope(sampleOrgTree);
      if (url === '/api/admin/users/3/role-bindings' && method === 'PUT') {
        submitted.push({ url, method, body: JSON.parse(String(init?.body)) });
        return envelope({ access_version: 5 });
      }
      throw new Error(`Unexpected ${method} ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/users/:id', element: <UserDetail /> },
      { path: '/users/:id/role-bindings', element: <UserEditor kind="role-bindings" /> },
    ], { initialEntries: ['/users/3/role-bindings'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    // Unmanaged read-only section & retention notice visible; admin role excluded from dropdown options.
    expect(container.textContent).toContain('只读角色绑定（当前不可管辖）');
    expect(container.textContent).toContain('全局审计');
    expect(container.textContent).toContain('其余绑定将由服务器自动保留');
    const firstRoleSelect = container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条角色模板"]')!;
    expect(Array.from(firstRoleSelect.options).some(opt => opt.textContent?.includes('超级管理员'))).toBe(false);

    // Non-manageable org ancestor is disabled in target org selector.
    const firstOrgSelect = container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条目标组织"]')!;
    const hqOption = Array.from(firstOrgSelect.options).find(opt => opt.value === '1')!;
    expect(hqOption.disabled).toBe(true);

    // Add duplicate binding -> blocks save button and shows duplicate warning.
    const addBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '添加角色绑定') as HTMLButtonElement;
    await act(async () => { addBtn.click(); });
    await act(async () => {
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 2 条角色模板"]')!, '2');
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 2 条作用域"]')!, 'org');
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 2 条目标组织"]')!, '2');
    });
    expect(container.textContent).toContain('存在重复的角色绑定');
    const saveBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '保存角色绑定') as HTMLButtonElement;
    expect(saveBtn.disabled).toBe(true);

    // Switch row 2 to a global template role -> locks scope_type to global and resets org_id to 0.
    await act(async () => {
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 2 条角色模板"]')!, '3');
    });
    const secondScopeSelect = container.querySelector<HTMLSelectElement>('select[aria-label="第 2 条作用域"]')!;
    const secondOrgSelect = container.querySelector<HTMLSelectElement>('select[aria-label="第 2 条目标组织"]')!;
    expect(secondScopeSelect.value).toBe('global');
    expect(secondScopeSelect.disabled).toBe(true);
    expect(secondOrgSelect.value).toBe('0');
    expect(secondOrgSelect.disabled).toBe(true);
    expect(saveBtn.disabled).toBe(false);

    // Open confirm dialog -> verify diff summary -> confirm submit.
    await act(async () => { saveBtn.click(); });
    await flush();
    expect(document.body.textContent).toContain('全局审计（全局）');
    const confirmBtn = Array.from(document.body.querySelectorAll('button')).find(btn => btn.textContent === '确认提交') as HTMLButtonElement;
    await act(async () => { confirmBtn.click(); });
    await flush();
    await flush();

    expect(submitted).toEqual([{
      url: '/api/admin/users/3/role-bindings',
      method: 'PUT',
      body: {
        bindings: [
          { role_id: 2, scope_type: 'org', organization_id: 2 },
          { role_id: 3, scope_type: 'global', organization_id: 0 },
        ],
        expected_access_version: 4,
      },
    }]);
    expect(router.state.location.pathname).toBe('/users/3');
  });

  it('supports clearing all manageable bindings while submitting empty array and keeping unmanaged notice', async () => {
    const alice: AdminUser = {
      id: 3,
      username: 'alice',
      nickname: '爱丽丝',
      avatar: '',
      email: 'alice@example.com',
      status: 1,
      role_bindings: [
        { role_id: 4, role_code: 'member', role_name: '普通成员', role_status: 1, role_scope_level: 'scoped', scope_type: 'self', organization_id: 0, organization_name: '', manageable: true },
      ],
      has_unmanaged_role_bindings: true,
      protected: false,
      organizations: [],
      has_unmanaged_organizations: false,
      access_version: 6,
    };
    const submitted: unknown[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method || 'GET';
      if (url === '/api/admin/users/3' && method === 'GET') return envelope(alice);
      if (url.startsWith('/api/admin/roles?')) return envelope({ list: sampleRoles, total: sampleRoles.length, page: 1, size: 100 });
      if (url === '/api/admin/organizations/tree') return envelope(sampleOrgTree);
      if (url === '/api/admin/users/3/role-bindings' && method === 'PUT') {
        submitted.push(JSON.parse(String(init?.body)));
        return envelope({ access_version: 7 });
      }
      throw new Error(`Unexpected ${method} ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/users/:id', element: <div>detail</div> },
      { path: '/users/:id/role-bindings', element: <UserEditor kind="role-bindings" /> },
    ], { initialEntries: ['/users/3/role-bindings'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    const clearBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '清空可管辖绑定') as HTMLButtonElement;
    await act(async () => { clearBtn.click(); });
    expect(container.textContent).toContain('提交后将清空该用户在当前管辖范围内的角色绑定');

    const saveBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '保存角色绑定') as HTMLButtonElement;
    await act(async () => { saveBtn.click(); });
    await flush();
    const confirmBtn = Array.from(document.body.querySelectorAll('button')).find(btn => btn.textContent === '确认提交') as HTMLButtonElement;
    await act(async () => { confirmBtn.click(); });
    await flush();
    await flush();

    expect(submitted).toEqual([{ bindings: [], expected_access_version: 6 }]);
  });

  it('allows editing global/self bindings without admin.organizations.tree.get while disabling org scopes', async () => {
    setSessionContext({
      ...baseContext,
      permissions: ['admin.users.get', 'admin.users.id.get', 'admin.users.id.role-bindings.put', 'admin.roles.get'],
    });
    const bob: AdminUser = {
      id: 4,
      username: 'bob',
      nickname: '鲍勃',
      avatar: '',
      email: 'bob@example.com',
      status: 1,
      role_bindings: [],
      has_unmanaged_role_bindings: false,
      protected: false,
      organizations: [],
      has_unmanaged_organizations: false,
      access_version: 2,
    };
    const requestedUrls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      requestedUrls.push(url);
      const method = init?.method || 'GET';
      if (url === '/api/admin/users/4' && method === 'GET') return envelope(bob);
      if (url.startsWith('/api/admin/roles?')) return envelope({ list: sampleRoles, total: sampleRoles.length, page: 1, size: 100 });
      if (url === '/api/admin/users/4/role-bindings' && method === 'PUT') return envelope({ access_version: 3 });
      throw new Error(`Unexpected ${method} ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/users/:id', element: <div>detail</div> },
      { path: '/users/:id/role-bindings', element: <UserEditor kind="role-bindings" /> },
    ], { initialEntries: ['/users/4/role-bindings'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    expect(requestedUrls.some(url => url.includes('/organizations/tree'))).toBe(false);
    expect(container.textContent).toContain('缺少组织树读取权限');

    const addBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '添加角色绑定') as HTMLButtonElement;
    await act(async () => { addBtn.click(); });
    await act(async () => {
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条角色模板"]')!, '4');
    });
    const scopeSelect = container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条作用域"]')!;
    expect(Array.from(scopeSelect.options).find(opt => opt.value === 'org')?.disabled).toBe(true);
    expect(Array.from(scopeSelect.options).find(opt => opt.value === 'org_tree')?.disabled).toBe(true);
    expect(Array.from(scopeSelect.options).find(opt => opt.value === 'self')?.disabled).toBe(false);

    const saveBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '保存角色绑定') as HTMLButtonElement;
    expect(saveBtn.disabled).toBe(false);
    await act(async () => { saveBtn.click(); });
    await flush();
    const confirmBtn = Array.from(document.body.querySelectorAll('button')).find(btn => btn.textContent === '确认提交') as HTMLButtonElement;
    await act(async () => { confirmBtn.click(); });
    await flush();
    await flush();
    expect(router.state.location.pathname).toBe('/users/4');
  });

  it('recovers from 409 AUTHZ_CONFLICT by preserving draft, reloading latest bindings, requiring review, and resubmitting with latest access_version', async () => {
    let userFetches = 0;
    let putCalls = 0;
    const versions: number[] = [];
    const initialUser: AdminUser = {
      id: 3,
      username: 'alice',
      nickname: '爱丽丝',
      avatar: '',
      email: 'alice@example.com',
      status: 1,
      role_bindings: [
        { role_id: 4, role_code: 'member', role_name: '普通成员', role_status: 1, role_scope_level: 'scoped', scope_type: 'self', organization_id: 0, organization_name: '', manageable: true },
      ],
      has_unmanaged_role_bindings: false,
      protected: false,
      organizations: [],
      has_unmanaged_organizations: false,
      access_version: 4,
    };
    const latestUser: AdminUser = {
      ...initialUser,
      role_bindings: [
        { role_id: 2, role_code: 'regional_ops', role_name: '区域运营', role_status: 1, role_scope_level: 'scoped', scope_type: 'org_tree', organization_id: 2, organization_name: '华东大区', manageable: true },
      ],
      access_version: 9,
    };

    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method || 'GET';
      if (url === '/api/admin/users/3' && method === 'GET') {
        userFetches += 1;
        return envelope(userFetches === 1 ? initialUser : latestUser);
      }
      if (url.startsWith('/api/admin/roles?')) return envelope({ list: sampleRoles, total: sampleRoles.length, page: 1, size: 100 });
      if (url === '/api/admin/organizations/tree') return envelope(sampleOrgTree);
      if (url === '/api/admin/users/3/role-bindings' && method === 'PUT') {
        putCalls += 1;
        const body = JSON.parse(String(init?.body)) as { expected_access_version: number };
        versions.push(body.expected_access_version);
        if (putCalls === 1) return envelope(null, 409, 'AUTHZ_CONFLICT', 'conflict');
        return envelope({ access_version: 10 });
      }
      throw new Error(`Unexpected ${method} ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/users/:id', element: <div>detail</div> },
      { path: '/users/:id/role-bindings', element: <UserEditor kind="role-bindings" /> },
    ], { initialEntries: ['/users/3/role-bindings'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    // Edit draft: change row 1 to global_auditor (global).
    await act(async () => {
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条角色模板"]')!, '3');
    });
    const saveBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '保存角色绑定') as HTMLButtonElement;
    await act(async () => { saveBtn.click(); });
    await flush();
    let confirmBtn = Array.from(document.body.querySelectorAll('button')).find(btn => btn.textContent === '确认提交') as HTMLButtonElement;
    await act(async () => { confirmBtn.click(); });
    await flush();
    await flush();

    // Conflict banner appears, draft preserved, save disabled until reload + review.
    expect(container.textContent).toContain('角色绑定已被修改，请重载并核对');
    expect(container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条角色模板"]')?.value).toBe('3');
    expect(saveBtn.disabled).toBe(true);

    // Reload latest server bindings -> diff shown, save still disabled until checkbox checked.
    const reloadBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '重新读取最新资料') as HTMLButtonElement;
    await act(async () => { reloadBtn.click(); });
    await flush();
    await flush();
    expect(container.textContent).toContain('最新服务器可管辖绑定 → 您保留的草稿');
    expect(container.textContent).toContain('区域运营（组织及下级 · 华东大区）');
    expect(container.textContent).toContain('最新授权版本 9');
    expect(saveBtn.disabled).toBe(true);

    // Check review box -> save unlocks -> resubmits with expected_access_version: 9.
    const reviewCheckbox = container.querySelector<HTMLButtonElement>('.mg-conflict button[role="checkbox"]')!;
    await act(async () => { reviewCheckbox.click(); });
    expect(saveBtn.disabled).toBe(false);

    await act(async () => { saveBtn.click(); });
    await flush();
    confirmBtn = Array.from(document.body.querySelectorAll('button')).find(btn => btn.textContent === '确认提交') as HTMLButtonElement;
    await act(async () => { confirmBtn.click(); });
    await flush();
    await flush();

    expect(versions).toEqual([4, 9]);
    expect(router.state.location.pathname).toBe('/users/3');
  });

  it('keeps Save disabled when bindings are reordered or reverted to baseline, and rejects incomplete org rows', async () => {
    const alice: AdminUser = {
      id: 3,
      username: 'alice',
      nickname: '爱丽丝',
      avatar: '',
      email: 'alice@example.com',
      status: 1,
      role_bindings: [
        { role_id: 2, role_code: 'regional_ops', role_name: '区域运营', role_status: 1, role_scope_level: 'scoped', scope_type: 'org', organization_id: 2, organization_name: '华东大区', manageable: true },
        { role_id: 4, role_code: 'member', role_name: '普通成员', role_status: 1, role_scope_level: 'scoped', scope_type: 'self', organization_id: 0, organization_name: '', manageable: true },
      ],
      has_unmanaged_role_bindings: false,
      protected: false,
      organizations: [],
      has_unmanaged_organizations: false,
      access_version: 5,
    };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/admin/users/3') return envelope(alice);
      if (url.startsWith('/api/admin/roles?')) return envelope({ list: sampleRoles, total: sampleRoles.length, page: 1, size: 100 });
      if (url === '/api/admin/organizations/tree') return envelope(sampleOrgTree);
      throw new Error(`Unexpected ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/users/:id/role-bindings', element: <UserEditor kind="role-bindings" /> },
    ], { initialEntries: ['/users/3/role-bindings'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    const saveBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '保存角色绑定') as HTMLButtonElement;
    expect(saveBtn.disabled).toBe(true);

    // Swap rows 1 and 2 to identical set in reverse order -> NOT dirty.
    await act(async () => {
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条角色模板"]')!, '4');
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条作用域"]')!, 'self');
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 2 条角色模板"]')!, '2');
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 2 条作用域"]')!, 'org');
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 2 条目标组织"]')!, '2');
    });
    expect(saveBtn.disabled).toBe(true);

    // Add incomplete row (role_id=0, then org with organization_id=0) -> invalid, blocks Save; removing it restores clean baseline.
    const addBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '添加角色绑定') as HTMLButtonElement;
    await act(async () => { addBtn.click(); });
    expect(container.textContent).toContain('请选择角色。');
    expect(saveBtn.disabled).toBe(true);

    await act(async () => {
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 3 条角色模板"]')!, '2');
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 3 条作用域"]')!, 'org_tree');
    });
    expect(container.textContent).toContain('请选择目标组织。');
    expect(saveBtn.disabled).toBe(true);

    const removeThirdBtn = container.querySelector<HTMLButtonElement>('button[aria-label="移除第 3 条角色绑定"]')!;
    await act(async () => { removeThirdBtn.click(); });
    expect(saveBtn.disabled).toBe(true);
  });

  it('preserves pre-existing manageable org binding without org tree permission while blocking role edits on org rows', async () => {
    setSessionContext({
      ...baseContext,
      permissions: ['admin.users.get', 'admin.users.id.get', 'admin.users.id.role-bindings.put', 'admin.roles.get'],
    });
    const bob: AdminUser = {
      id: 4,
      username: 'bob',
      nickname: '鲍勃',
      avatar: '',
      email: 'bob@example.com',
      status: 1,
      role_bindings: [
        { role_id: 2, role_code: 'regional_ops', role_name: '区域运营', role_status: 1, role_scope_level: 'scoped', scope_type: 'org', organization_id: 2, organization_name: '华东大区', manageable: true },
      ],
      has_unmanaged_role_bindings: false,
      protected: false,
      organizations: [],
      has_unmanaged_organizations: false,
      access_version: 3,
    };
    const submitted: unknown[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method || 'GET';
      if (url === '/api/admin/users/4' && method === 'GET') return envelope(bob);
      if (url.startsWith('/api/admin/roles?')) return envelope({ list: sampleRoles, total: sampleRoles.length, page: 1, size: 100 });
      if (url === '/api/admin/users/4/role-bindings' && method === 'PUT') {
        submitted.push(JSON.parse(String(init?.body)));
        return envelope({ access_version: 4 });
      }
      throw new Error(`Unexpected ${method} ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/users/:id', element: <div>detail</div> },
      { path: '/users/:id/role-bindings', element: <UserEditor kind="role-bindings" /> },
    ], { initialEntries: ['/users/4/role-bindings'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    // Changing role on existing org row without org tree permission is rejected.
    await act(async () => {
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条角色模板"]')!, '4');
    });
    expect(container.textContent).toContain('缺少组织树读取权限，无法新增或修改组织作用域绑定');
    const saveBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '保存角色绑定') as HTMLButtonElement;
    expect(saveBtn.disabled).toBe(true);

    // Reverting row 1 back to baseline org binding and adding a self binding succeeds cleanly.
    await act(async () => {
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条角色模板"]')!, '2');
    });
    const addBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '添加角色绑定') as HTMLButtonElement;
    await act(async () => { addBtn.click(); });
    await act(async () => {
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 2 条角色模板"]')!, '4');
    });
    expect(saveBtn.disabled).toBe(false);

    await act(async () => { saveBtn.click(); });
    await flush();
    const confirmBtn = Array.from(document.body.querySelectorAll('button')).find(btn => btn.textContent === '确认提交') as HTMLButtonElement;
    await act(async () => { confirmBtn.click(); });
    await flush();
    await flush();

    expect(submitted).toEqual([{
      bindings: [
        { role_id: 2, scope_type: 'org', organization_id: 2 },
        { role_id: 4, scope_type: 'self', organization_id: 0 },
      ],
      expected_access_version: 3,
    }]);
  });

  it('unlocks scope correction after 409 reload when a drafted role switches from scoped to global', async () => {
    let userFetches = 0;
    let roleFetches = 0;
    let putCalls = 0;
    const submitted: unknown[] = [];
    const alice: AdminUser = {
      id: 3,
      username: 'alice',
      nickname: '爱丽丝',
      avatar: '',
      email: 'alice@example.com',
      status: 1,
      role_bindings: [],
      has_unmanaged_role_bindings: false,
      protected: false,
      organizations: [],
      has_unmanaged_organizations: false,
      access_version: 2,
    };
    const promotedRoles: Role[] = sampleRoles.map(role => (role.id === 2 ? { ...role, scope_level: 'global' } : role));

    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method || 'GET';
      if (url === '/api/admin/users/3' && method === 'GET') {
        userFetches += 1;
        return envelope(userFetches === 1 ? alice : { ...alice, access_version: 5 });
      }
      if (url.startsWith('/api/admin/roles?')) {
        roleFetches += 1;
        const list = roleFetches === 1 ? sampleRoles : promotedRoles;
        return envelope({ list, total: list.length, page: 1, size: 100 });
      }
      if (url === '/api/admin/organizations/tree') return envelope(sampleOrgTree);
      if (url === '/api/admin/users/3/role-bindings' && method === 'PUT') {
        putCalls += 1;
        submitted.push(JSON.parse(String(init?.body)));
        if (putCalls === 1) return envelope(null, 409, 'AUTHZ_CONFLICT', 'conflict');
        return envelope({ access_version: 6 });
      }
      throw new Error(`Unexpected ${method} ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/users/:id', element: <div>detail</div> },
      { path: '/users/:id/role-bindings', element: <UserEditor kind="role-bindings" /> },
    ], { initialEntries: ['/users/3/role-bindings'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    // Draft role 2 (currently scoped) with org scope -> submit hits 409.
    const addBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '添加角色绑定') as HTMLButtonElement;
    await act(async () => { addBtn.click(); });
    await act(async () => {
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条角色模板"]')!, '2');
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条作用域"]')!, 'org');
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条目标组织"]')!, '2');
    });
    const saveBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '保存角色绑定') as HTMLButtonElement;
    await act(async () => { saveBtn.click(); });
    await flush();
    await act(async () => {
      (Array.from(document.body.querySelectorAll('button')).find(btn => btn.textContent === '确认提交') as HTMLButtonElement).click();
    });
    await flush();
    await flush();

    // Reload -> role 2 is now global template, while draft still has scope_type='org'.
    const reloadBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '重新读取最新资料') as HTMLButtonElement;
    await act(async () => { reloadBtn.click(); });
    await flush();
    await flush();

    const scopeSelect = container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条作用域"]')!;
    expect(scopeSelect.value).toBe('org');
    expect(scopeSelect.disabled).toBe(false);
    expect(container.textContent).toContain('全局模板角色仅允许使用全局作用域');
    expect(saveBtn.disabled).toBe(true);

    // User switches scope to global -> resets org_id to 0, locks scope, checks review, and resubmits.
    await act(async () => { setSelectValue(scopeSelect, 'global'); });
    expect(scopeSelect.value).toBe('global');
    expect(scopeSelect.disabled).toBe(true);
    expect(container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条目标组织"]')?.value).toBe('0');

    const reviewCheckbox = container.querySelector<HTMLButtonElement>('.mg-conflict button[role="checkbox"]')!;
    await act(async () => { reviewCheckbox.click(); });
    expect(saveBtn.disabled).toBe(false);

    await act(async () => { saveBtn.click(); });
    await flush();
    await act(async () => {
      (Array.from(document.body.querySelectorAll('button')).find(btn => btn.textContent === '确认提交') as HTMLButtonElement).click();
    });
    await flush();
    await flush();

    expect(submitted[1]).toEqual({
      bindings: [{ role_id: 2, scope_type: 'global', organization_id: 0 }],
      expected_access_version: 5,
    });
    expect(router.state.location.pathname).toBe('/users/3');
  });

  it('blocks resubmission after 409 reload when the target user becomes protected', async () => {
    let userFetches = 0;
    const alice: AdminUser = {
      id: 3,
      username: 'alice',
      nickname: '爱丽丝',
      avatar: '',
      email: 'alice@example.com',
      status: 1,
      role_bindings: [],
      has_unmanaged_role_bindings: false,
      protected: false,
      organizations: [],
      has_unmanaged_organizations: false,
      access_version: 2,
    };

    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method || 'GET';
      if (url === '/api/admin/users/3' && method === 'GET') {
        userFetches += 1;
        return envelope(userFetches === 1 ? alice : { ...alice, protected: true, has_unmanaged_role_bindings: true, access_version: 6 });
      }
      if (url.startsWith('/api/admin/roles?')) return envelope({ list: sampleRoles, total: sampleRoles.length, page: 1, size: 100 });
      if (url === '/api/admin/organizations/tree') return envelope(sampleOrgTree);
      if (url === '/api/admin/users/3/role-bindings' && method === 'PUT') {
        return envelope(null, 409, 'AUTHZ_CONFLICT', 'conflict');
      }
      throw new Error(`Unexpected ${method} ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/users/:id/role-bindings', element: <UserEditor kind="role-bindings" /> },
    ], { initialEntries: ['/users/3/role-bindings'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    const addBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '添加角色绑定') as HTMLButtonElement;
    await act(async () => { addBtn.click(); });
    await act(async () => {
      setSelectValue(container.querySelector<HTMLSelectElement>('select[aria-label="第 1 条角色模板"]')!, '4');
    });
    const saveBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '保存角色绑定') as HTMLButtonElement;
    await act(async () => { saveBtn.click(); });
    await flush();
    await act(async () => {
      (Array.from(document.body.querySelectorAll('button')).find(btn => btn.textContent === '确认提交') as HTMLButtonElement).click();
    });
    await flush();
    await flush();

    const reloadBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '重新读取最新资料') as HTMLButtonElement;
    await act(async () => { reloadBtn.click(); });
    await flush();
    await flush();

    expect(container.querySelector('[role="alert"]')?.textContent).toBeDefined();
    expect(container.textContent).toContain('具有 admin 角色的用户受保护，不允许管理端修改。');
    const reviewCheckbox = container.querySelector<HTMLButtonElement>('.mg-conflict button[role="checkbox"]')!;
    expect(reviewCheckbox.disabled).toBe(true);
    expect(saveBtn.disabled).toBe(true);
  });
});
