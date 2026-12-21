// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { createMemoryRouter, RouterProvider } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AuthorizationOverview, AuthorizationRiskPage, UserContext } from '@/lib/models';
import { AuthorizationOverviewPage, AuthorizationRisksPage } from './AuthorizationOverviewPages';

const session = vi.hoisted(() => ({
  context: null as UserContext | null,
}));

vi.mock('@/lib/session', () => ({
  useSession: () => ({
    context: session.context,
    can: (permission: string) => !!session.context && (session.context.roles.includes('admin') || session.context.permissions.includes(permission)),
  }),
}));

const adminContext: UserContext = {
  user: { id: 1, username: 'admin', nickname: '超管', avatar: '', email: 'admin@example.com', role: 'admin', status: 1 },
  roles: ['admin'],
  permissions: ['admin.authorization.overview.get', 'admin.authorization.risks.get'],
  menus: [],
};

const scopedContext: UserContext = {
  user: { id: 2, username: 'regional', nickname: '区域管理员', avatar: '', email: 'regional@example.com', role: 'user', status: 1 },
  roles: ['regional_admin'],
  permissions: ['admin.authorization.risks.get'],
  menus: [],
};

function envelope(data: unknown, status = 200, errorCode = '', msg = 'success') {
  return new Response(JSON.stringify({ code: status, data, error_code: errorCode, msg }), {
    status,
    headers: new Headers({ 'Content-Type': 'application/json' }),
  });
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
  session.context = adminContext;
  container = document.createElement('div');
  document.body.append(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
  vi.unstubAllGlobals();
});

describe('AuthorizationOverviewPages ScopeBand', () => {
  it('renders global scope_mode label with primary badge and visible organization count', async () => {
    const overview: AuthorizationOverview = {
      scope: { scope_mode: 'global', organization_count: 6 },
      summary: {
        roles: { total: 4, enabled: 4, used: 3 },
        users: { total: 12, enabled: 11, without_role: 1 },
        organizations: { total: 6, enabled: 6, manageable: 6 },
      },
      risks: { items: [], total: 0, limit: 10, has_more: false },
    };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/admin/authorization-overview') return envelope(overview);
      throw new Error(`Unexpected ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/authorization-overview', element: <AuthorizationOverviewPage /> },
    ], { initialEntries: ['/authorization-overview'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    const scopeBand = container.querySelector('.mg-overview-scope')!;
    expect(scopeBand).not.toBeNull();
    expect(scopeBand.textContent).toContain('全局范围');
    expect(scopeBand.textContent).toContain('6 个可见组织');
    const badge = scopeBand.querySelector('.ui-badge')!;
    expect(badge.classList.contains('ui-badge-default')).toBe(true);
  });

  it.each([
    { scopeMode: 'scoped' as const, orgCount: 3, expectedLabel: '受限组织范围' },
    { scopeMode: 'self' as const, orgCount: 0, expectedLabel: '仅本人范围' },
  ])('renders $scopeMode scope_mode label with secondary badge on AuthorizationRisksPage', async ({ scopeMode, orgCount, expectedLabel }) => {
    session.context = scopedContext;
    const riskPage: AuthorizationRiskPage = {
      scope: { scope_mode: scopeMode, organization_count: orgCount },
      list: [],
      total: 0,
      page: 1,
      size: 10,
    };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.startsWith('/api/admin/authorization-risks')) return envelope(riskPage);
      throw new Error(`Unexpected ${url}`);
    }));

    const router = createMemoryRouter([
      { path: '/authorization-risks', element: <AuthorizationRisksPage /> },
    ], { initialEntries: ['/authorization-risks'] });
    await act(async () => root.render(<RouterProvider router={router} />));
    await flush();
    await flush();

    const scopeBand = container.querySelector('.mg-overview-scope')!;
    expect(scopeBand).not.toBeNull();
    expect(scopeBand.textContent).toContain(expectedLabel);
    expect(scopeBand.textContent).toContain(`${orgCount} 个可见组织`);
    const badge = scopeBand.querySelector('.ui-badge')!;
    expect(badge.classList.contains('ui-badge-secondary')).toBe(true);
  });
});
