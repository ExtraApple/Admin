// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { createMemoryRouter, RouterProvider } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Page, Role, RoleBindingsView, UserContext } from '@/lib/models';
import { RoleCreate, RoleDetail, RolesList } from './RolePages';

const session = vi.hoisted(() => ({
  context: null as UserContext | null,
}));

vi.mock('@/lib/session', () => ({
  useSession: () => ({
    context: session.context,
    can: (permission: string) => session.context?.permissions.includes(permission) ?? false,
  }),
}));

const baseContext: UserContext = {
  user: { id: 1, username: 'admin', nickname: '超管', avatar: '', email: 'admin@example.com', role: 'user', status: 1 },
  roles: ['admin'],
  permissions: [
    'admin.roles.get',
    'admin.roles.id.get',
    'admin.roles.post',
    'admin.roles.id.delete',
    'admin.roles.id.bindings.get',
    'admin.roles.id.permissions.get',
    'admin.roles.id.permissions.post',
    'admin.permissions.get',
    'admin.roles.id.menus.get',
    'admin.roles.id.menus.post',
    'admin.menus.get',
  ],
  menus: [],
};

function envelope(data: unknown, status = 200, errorCode = '', msg = 'success') {
  return new Response(JSON.stringify({ code: status, data, error_code: errorCode, msg }), {
    status,
    headers: new Headers({ 'Content-Type': 'application/json' }),
  });
}

function setNativeValue(element: HTMLInputElement | HTMLSelectElement, value: string) {
  const proto = element instanceof HTMLSelectElement ? HTMLSelectElement.prototype : HTMLInputElement.prototype;
  const setter = Object.getOwnPropertyDescriptor(proto, 'value')?.set;
  setter?.call(element, value);
  element.dispatchEvent(new Event(element instanceof HTMLSelectElement ? 'change' : 'input', { bubbles: true }));
}

let container: HTMLDivElement;
let root: Root;

async function flush() {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  session.context = { ...baseContext, permissions: [...baseContext.permissions] };
  vi.stubGlobal('matchMedia', vi.fn(() => ({
    matches: false,
    media: '',
    onchange: null,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    dispatchEvent: vi.fn(),
  })));
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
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

describe('RolePages create, detail bindings, and delete', () => {
  it('creates a role with default scope_level=scoped and redirects to detail', async () => {
    const requests: { url: string; method: string; body: unknown }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method || 'GET';
      const body = init?.body ? JSON.parse(String(init.body)) : null;
      requests.push({ url, method, body });
      if (url === '/api/admin/roles' && method === 'POST') {
        return envelope({ id: 19, name: '运维', code: 'ops', description: '', sort: 0, status: 1, scope_level: 'scoped' });
      }
      if (url === '/api/admin/roles/19' && method === 'GET') {
        return envelope({ id: 19, name: '运维', code: 'ops', description: '', sort: 0, status: 1, scope_level: 'scoped' });
      }
      if (url === '/api/admin/roles/19/permissions' || url === '/api/admin/roles/19/menus') return envelope([]);
      if (url === '/api/admin/roles/19/bindings') {
        return envelope({ role_id: 19, binding_count: 0, user_count: 0, has_unmanaged_bindings: false, bindings: [] });
      }
      throw new Error(`Unexpected ${method} ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/roles/new', element: <RoleCreate /> },
      { path: '/roles/:id', element: <RoleDetail /> },
    ], { initialEntries: ['/roles/new'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();

    const inputs = container.querySelectorAll<HTMLInputElement>('input');
    await act(async () => {
      setNativeValue(inputs[0], '运维');
      setNativeValue(inputs[1], 'ops');
    });
    const submit = container.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    await act(async () => { submit.click(); });
    await flush();
    await flush();

    expect(requests[0]).toEqual({
      url: '/api/admin/roles',
      method: 'POST',
      body: { name: '运维', code: 'ops', description: '', sort: 0, status: 1, scope_level: 'scoped' },
    });
    expect(router.state.location.pathname).toBe('/roles/19');
  });

  it('allows switching RoleCreate scope_level to global and submits global template payload', async () => {
    const requests: { url: string; method: string; body: unknown }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method || 'GET';
      const body = init?.body ? JSON.parse(String(init.body)) : null;
      requests.push({ url, method, body });
      if (url === '/api/admin/roles' && method === 'POST') {
        return envelope({ id: 21, name: '全局审计员', code: 'global_auditor', description: '全量只读', sort: 0, status: 1, scope_level: 'global' });
      }
      if (url === '/api/admin/roles/21') {
        return envelope({ id: 21, name: '全局审计员', code: 'global_auditor', description: '全量只读', sort: 0, status: 1, scope_level: 'global' });
      }
      if (url === '/api/admin/roles/21/permissions' || url === '/api/admin/roles/21/menus') return envelope([]);
      if (url === '/api/admin/roles/21/bindings') {
        return envelope({ role_id: 21, binding_count: 0, user_count: 0, has_unmanaged_bindings: false, bindings: [] });
      }
      throw new Error(`Unexpected ${method} ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/roles/new', element: <RoleCreate /> },
      { path: '/roles/:id', element: <RoleDetail /> },
    ], { initialEntries: ['/roles/new'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();

    const inputs = container.querySelectorAll<HTMLInputElement>('input');
    const globalRadio = container.querySelector<HTMLButtonElement>('#create-role-scope-level-global')!;
    await act(async () => {
      setNativeValue(inputs[0], '全局审计员');
      setNativeValue(inputs[1], 'global_auditor');
      setNativeValue(inputs[2], '全量只读');
      globalRadio.click();
    });
    const submit = container.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    await act(async () => { submit.click(); });
    await flush();
    await flush();

    expect(requests[0]).toEqual({
      url: '/api/admin/roles',
      method: 'POST',
      body: { name: '全局审计员', code: 'global_auditor', description: '全量只读', sort: 0, status: 1, scope_level: 'global' },
    });
    expect(router.state.location.pathname).toBe('/roles/21');
  });

  it('renders scope_level in RolesList, loads /bindings count and unmanaged warning on delete, and steps back page when last item deleted', async () => {
    const page1: Page<Role> = {
      list: [
        { id: 1, name: '超管', code: 'admin', description: '系统管理员', sort: 0, status: 1, scope_level: 'global' },
      ],
      total: 20,
      page: 1,
      size: 20,
    };
    const singleDeletablePage2: Page<Role> = {
      list: [
        { id: 8, name: '审阅员', code: 'reviewer', description: '', sort: 1, status: 1, scope_level: 'scoped' },
      ],
      total: 21,
      page: 2,
      size: 20,
    };
    const bindingsView: RoleBindingsView = {
      role_id: 8,
      binding_count: 3,
      user_count: 2,
      has_unmanaged_bindings: true,
      bindings: [
        { user_id: 2, username: 'alice', nickname: '爱丽丝', user_status: 1, scope_type: 'org_tree', organization_id: 5, organization_name: '华东区' },
      ],
    };
    let deleted = false;
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method || 'GET';
      if (url.startsWith('/api/admin/roles?page=2')) return envelope(singleDeletablePage2);
      if (url.startsWith('/api/admin/roles?page=1')) return envelope(page1);
      if (url === '/api/admin/roles/8/bindings') return envelope(bindingsView);
      if (url === '/api/admin/roles/8' && method === 'DELETE') {
        deleted = true;
        return envelope(null);
      }
      throw new Error(`Unexpected ${method} ${url}`);
    }));

    const router = createMemoryRouter([{ path: '/roles', element: <RolesList /> }], { initialEntries: ['/roles?page=2&size=20'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    expect(container.textContent).toContain('模板层级');
    expect(container.textContent).toContain('作用域模板');
    expect(container.querySelector('a[href="/roles/new"]')?.textContent).toBe('新建角色');
    const trigger = container.querySelector<HTMLButtonElement>('button[aria-label="审阅员的操作"]')!;
    await act(async () => {
      trigger.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
    await flush();
    const deleteItem = Array.from(document.body.querySelectorAll('[role="menuitem"]')).find(node => node.textContent?.includes('删除角色')) as HTMLElement;
    await act(async () => { deleteItem.click(); });
    await flush();
    await flush();

    expect(document.body.textContent).toContain('当前可见绑定：3 条，涉及 2 名用户');
    expect(document.body.textContent).toContain('存在当前范围之外或不可见的绑定');
    expect(document.body.textContent).not.toContain('数据范围');
    const confirmBtn = Array.from(document.body.querySelectorAll('button')).find(button => button.textContent === '确认删除')!;
    await act(async () => { confirmBtn.click(); });
    await flush();
    await flush();

    expect(deleted).toBe(true);
    expect(router.state.location.search).toContain('page=1');
    expect(container.textContent).toContain('全局模板');
  });

  it('renders RoleProfile with permissions, menus, and read-only bindings card without data-scope editor', async () => {
    const bindingsView: RoleBindingsView = {
      role_id: 8,
      binding_count: 2,
      user_count: 2,
      has_unmanaged_bindings: true,
      bindings: [
        { user_id: 10, username: 'alice', nickname: '爱丽丝', user_status: 1, scope_type: 'org_tree', organization_id: 5, organization_name: '华东区' },
        { user_id: 11, username: 'bob', nickname: '', user_status: 0, scope_type: 'self', organization_id: 0, organization_name: '' },
      ],
    };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/admin/roles/8') {
        return envelope({ id: 8, name: '审阅员', code: 'reviewer', description: '区域审阅', sort: 1, status: 1, scope_level: 'scoped' });
      }
      if (url === '/api/admin/roles/8/permissions') {
        return envelope([{ id: 1, name: '查看用户', code: 'admin.users.get', group: '用户', sort: 1 }]);
      }
      if (url === '/api/admin/roles/8/menus') {
        return envelope([{ id: 2, parent_id: 0, name: '用户管理', path: '/system/users', component: '', icon: '', permission_code: 'admin.users.get', sort: 1, type: 2, status: 1 }]);
      }
      if (url === '/api/admin/roles/8/bindings') return envelope(bindingsView);
      throw new Error(`Unexpected ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/roles/:id', element: <RoleDetail /> },
    ], { initialEntries: ['/roles/8'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    expect(container.textContent).toContain('作用域模板');
    expect(container.textContent).toContain('当前角色绑定');
    expect(container.textContent).toContain('可见绑定 2 条 · 涉及 2 名用户');
    expect(container.textContent).toContain('存在范围外或不可见的角色绑定');
    expect(container.textContent).toContain('爱丽丝');
    expect(container.textContent).toContain('组织及下级 · 华东区');
    expect(container.textContent).toContain('bob · 仅本人');
    expect(container.querySelector('a[href="/roles/8/permissions"]')).not.toBeNull();
    expect(container.querySelector('a[href="/roles/8/menus"]')).not.toBeNull();
    expect(container.querySelector('a[href="/roles/8/data-scope"]')).toBeNull();
    expect(container.textContent).not.toContain('编辑当前角色绑定');
  });

  it('skips /bindings request in RoleProfile when admin.roles.id.bindings.get permission is absent', async () => {
    session.context = {
      ...baseContext,
      permissions: ['admin.roles.get', 'admin.roles.id.get'],
    };
    const fetchMock = vi.fn(async (url: string) => {
      if (url === '/api/admin/roles/8') {
        return envelope({ id: 8, name: '审阅员', code: 'reviewer', description: '', sort: 1, status: 1, scope_level: 'scoped' });
      }
      throw new Error(`Unexpected ${url}`);
    });
    vi.stubGlobal('fetch', fetchMock);

    const router = createMemoryRouter([{ path: '/roles/:id', element: <RoleDetail /> }], { initialEntries: ['/roles/8'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    expect(container.textContent).toContain('没有读取当前角色绑定的权限');
    expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/bindings'))).toBe(false);
  });

  it('shows warning instead of 0 when affected bindings lookup fails during role deletion', async () => {
    session.context = {
      ...baseContext,
      permissions: ['admin.roles.get', 'admin.roles.id.get', 'admin.roles.id.delete', 'admin.roles.id.bindings.get'],
    };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/admin/roles/8') return envelope({ id: 8, name: '审阅员', code: 'reviewer', description: '', sort: 1, status: 1, scope_level: 'scoped' });
      if (url === '/api/admin/roles/8/bindings') return envelope(null, 500, 'AUTHZ_INTERNAL_ERROR', 'failed');
      throw new Error(`Unexpected ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/roles/:id', element: <RoleDetail /> },
      { path: '/roles', element: <div>roles</div> },
    ], { initialEntries: ['/roles/8'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    const deleteBtn = Array.from(container.querySelectorAll('button')).find(btn => btn.textContent === '删除角色')!;
    await act(async () => { deleteBtn.click(); });
    await flush();
    await flush();

    expect(document.body.textContent).toContain('暂时无法核对当前角色绑定数与影响用户数');
    expect(document.body.textContent).not.toContain('当前可见绑定：0 条');
  });
});
