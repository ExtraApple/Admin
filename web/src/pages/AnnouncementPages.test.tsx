// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { createMemoryRouter, RouterProvider } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError } from '@/lib/api';
import type { AdminAnnouncement, AnnouncementOptions, UserContext } from '@/lib/models';
import {
  AnnouncementCreatePage,
  AnnouncementDetailPage,
  AnnouncementEditPage,
  AnnouncementGuard,
  AnnouncementListPage,
  canRevokeAnnouncement,
  getEffectiveAnnouncementStatus,
} from './AnnouncementPages';

const sessionMock = vi.hoisted(() => ({
  context: null as UserContext | null,
  phase: 'authenticated' as const,
  sessionId: 1,
  notice: '',
  userRevision: 0,
}));

vi.mock('@/lib/session', () => ({
  useSession: () => ({
    ...sessionMock,
    can: (permission: string) => Boolean(
      sessionMock.context && (sessionMock.context.roles.includes('admin') || sessionMock.context.permissions.includes(permission)),
    ),
    refresh: vi.fn(async () => {}),
    reloadContext: vi.fn(async () => sessionMock.context!),
    logout: vi.fn(async () => {}),
    retryLogout: vi.fn(async () => {}),
    login: vi.fn(async () => {}),
    beginLogin: vi.fn(),
  }),
}));

function setInputValue(el: HTMLInputElement | HTMLTextAreaElement, value: string) {
  const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
  const setter = Object.getOwnPropertyDescriptor(proto, 'value')!.set!;
  setter.call(el, value);
  el.dispatchEvent(new Event('input', { bubbles: true }));
  el.dispatchEvent(new Event('change', { bubbles: true }));
}

function setSelectValue(el: HTMLSelectElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value')!.set!;
  setter.call(el, value);
  el.dispatchEvent(new Event('change', { bubbles: true }));
}

const superAdminContext: UserContext = {
  user: { id: 1, username: 'admin', nickname: '系统管理员', avatar: '', email: '', role: 'admin', status: 1 },
  roles: ['admin'],
  permissions: ['admin.messages.announcement.manage', 'admin.messages.category.manage', 'admin.messages.revoke.all'],
  menus: [],
};

const orgAdminContext: UserContext = {
  user: { id: 9, username: 'org-mgr', nickname: '组织管理员', avatar: '', email: '', role: 'manager', status: 1 },
  roles: ['manager'],
  permissions: ['admin.messages.announcement.manage', 'admin.messages.revoke.all'],
  menus: [],
};

const sampleOptions: AnnouncementOptions = {
  all_organizations: true,
  organizations: [
    { id: 10, parent_id: 0, name: '总部', code: 'hq', sort: 1, status: 1 },
    { id: 20, parent_id: 10, name: '华东分部', code: 'east', sort: 2, status: 1 },
    { id: 30, parent_id: 10, name: '西北分部', code: 'west', sort: 3, status: 1 },
  ],
  categories: [
    { id: 1, organization_id: 10, organization_name: '总部', code: 'ops', name: '运维公告', sort: 1, enabled: true },
    { id: 2, organization_id: 20, organization_name: '华东分部', code: 'ops', name: '运维通知', sort: 1, enabled: true },
    { id: 3, organization_id: 10, organization_name: '总部', code: 'security', name: '安全通告', sort: 2, enabled: true },
  ],
  roles: [
    { id: 101, name: '运维工程师', code: 'ops_eng', sort: 1 },
    { id: 102, name: '值班主管', code: 'duty_lead', sort: 2 },
  ],
};

const publishedCopy: AdminAnnouncement = {
  id: 42,
  logical_id: 'batch-uuid-42',
  organization_id: 10,
  organization_name: '总部',
  sender_id: 1,
  sender_name: '系统管理员',
  category_id: 1,
  category_name: '运维公告',
  category_code: 'ops',
  kind: 'announcement',
  status: 'published',
  title: '核心网关夜间维护通知',
  body_html: '<h2>维护窗口</h2><p>请提前阅读 <a href="https://status.example.test">状态页</a>。</p>',
  image_ids: [501],
  audiences: [{ organization_id: 10, type: 'all' }],
  publish_at: '2026-12-01T10:00:00Z',
  expires_at: '2099-12-31T23:59:59Z',
  read: false,
  aggregate_version: 2,
};

const scheduledCopy: AdminAnnouncement = {
  ...publishedCopy,
  id: 43,
  organization_id: 20,
  organization_name: '华东分部',
  status: 'scheduled',
  title: '核心网关夜间维护通知',
  publish_at: '2099-06-01T08:00:00Z',
  image_ids: [],
  audiences: [{ organization_id: 20, type: 'role', role_id: 101, role_name: '运维工程师' }],
};

const draftCopy: AdminAnnouncement = {
  ...publishedCopy,
  id: 44,
  logical_id: 'batch-uuid-44',
  status: 'draft',
  title: '年度安全演练草稿',
  publish_at: undefined,
  expires_at: undefined,
  image_ids: [],
};

const revokedCopy: AdminAnnouncement = {
  ...publishedCopy,
  id: 45,
  logical_id: 'batch-uuid-45',
  status: 'revoked',
  title: '已撤销测试通告',
  revoked_at: '2026-12-02T09:00:00Z',
  body_html: '<p>管理端仍可复核完整历史正文</p>',
  image_ids: [],
};

describe('AnnouncementPages pure permission & status helpers', () => {
  it('detects client-side expired published copies and gates revoke accurately', () => {
    const expiredPublished: AdminAnnouncement = {
      ...publishedCopy,
      expires_at: '2020-01-01T00:00:00Z',
    };
    expect(getEffectiveAnnouncementStatus(expiredPublished, Date.parse('2026-12-03T00:00:00Z'))).toBe('expired');

    const nonAllOptions: AnnouncementOptions = { ...sampleOptions, all_organizations: false };
    // Super-admin (all_organizations: true) with revoke permission can revoke other senders' published announcements
    expect(canRevokeAnnouncement(superAdminContext, sampleOptions, { ...publishedCopy, sender_id: 99 })).toBe(true);
    // Scoped org admin with revoke permission can only revoke their own published announcements
    expect(canRevokeAnnouncement(orgAdminContext, nonAllOptions, { ...publishedCopy, sender_id: 9 })).toBe(true);
    expect(canRevokeAnnouncement(orgAdminContext, nonAllOptions, { ...publishedCopy, sender_id: 1 })).toBe(false);
    // Without admin.messages.revoke.all, even the sender cannot revoke
    const noRevokeCtx: UserContext = { ...orgAdminContext, permissions: ['admin.messages.announcement.manage'] };
    expect(canRevokeAnnouncement(noRevokeCtx, nonAllOptions, { ...publishedCopy, sender_id: 9 })).toBe(false);
    // Expired or draft copies cannot be revoked
    expect(canRevokeAnnouncement(superAdminContext, sampleOptions, expiredPublished)).toBe(false);
    expect(canRevokeAnnouncement(superAdminContext, sampleOptions, draftCopy)).toBe(false);
  });
});

describe('AnnouncementPages UI workflows', () => {
  let container: HTMLDivElement;
  let root: Root;
  let createdUrls: string[];
  let revokedUrls: string[];

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    sessionMock.context = superAdminContext;
    createdUrls = [];
    revokedUrls = [];
    vi.spyOn(URL, 'createObjectURL').mockImplementation(() => {
      const url = `blob:ann-${createdUrls.length + 1}`;
      createdUrls.push(url);
      return url;
    });
    vi.spyOn(URL, 'revokeObjectURL').mockImplementation(url => {
      revokedUrls.push(url);
    });
    container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  function renderRoutes(initialEntries: string[]) {
    const router = createMemoryRouter([
      { path: '/announcements', element: <AnnouncementGuard><AnnouncementListPage /></AnnouncementGuard> },
      { path: '/announcements/new', element: <AnnouncementGuard><AnnouncementCreatePage /></AnnouncementGuard> },
      { path: '/announcements/:id', element: <AnnouncementGuard><AnnouncementDetailPage /></AnnouncementGuard> },
      { path: '/announcements/:id/edit', element: <AnnouncementGuard><AnnouncementEditPage /></AnnouncementGuard> },
      { path: '/message-categories', element: <h1>消息分类页</h1> },
    ], { initialEntries });
    return {
      router,
      render: () => act(async () => root.render(<RouterProvider router={router} />)),
    };
  }

  it('blocks unauthorized users in AnnouncementGuard without calling management APIs', async () => {
    sessionMock.context = { ...orgAdminContext, permissions: [] };
    const optionsSpy = vi.spyOn(api.adminAnnouncements, 'options');
    const { render } = renderRoutes(['/announcements']);
    await render();

    expect(container.textContent).toContain('没有访问权限');
    expect(optionsSpy).not.toHaveBeenCalled();
  });

  it('lists copies row by row, syncs filters and logical_id batch clicks to URL, and executes lifecycle actions', async () => {
    vi.spyOn(api.adminAnnouncements, 'options').mockResolvedValue(sampleOptions);
    const listSpy = vi.spyOn(api.adminAnnouncements, 'list').mockResolvedValue({
      items: [publishedCopy, scheduledCopy, draftCopy],
      total: 3,
      offset: 0,
      limit: 20,
    });
    const unscheduleSpy = vi.spyOn(api.adminAnnouncements, 'unschedule').mockResolvedValue({ ...scheduledCopy, status: 'draft' });
    const deleteSpy = vi.spyOn(api.adminAnnouncements, 'delete').mockResolvedValue(undefined);

    const { router, render } = renderRoutes(['/announcements']);
    await render();

    expect(listSpy).toHaveBeenCalledWith({ page: 1, size: 20 });
    expect(container.textContent).toContain('核心网关夜间维护通知');
    expect(container.textContent).toContain('年度安全演练草稿');

    // Clicking batch button filters by logical_id in URL
    const batchBtn = container.querySelector<HTMLButtonElement>('.ann-batch-btn')!;
    await act(async () => { batchBtn.click(); });
    expect(router.state.location.search).toContain('logical_id=batch-uuid-42');
    expect(container.textContent).toContain('当前仅展示批次');

    // Clicking "退回草稿" calls unschedule immediately
    const unscheduleBtn = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find(b => b.textContent?.trim() === '退回草稿')!;
    await act(async () => { unscheduleBtn.click(); });
    expect(unscheduleSpy).toHaveBeenCalledWith(43);

    // Clicking "删除" on draft opens AlertDialog confirmation before calling delete
    const deleteBtn = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find(b => b.textContent?.trim() === '删除')!;
    await act(async () => { deleteBtn.click(); });
    expect(deleteSpy).not.toHaveBeenCalled();
    const confirmDelete = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="alertdialog"] button')).find(b => b.textContent?.includes('确认删除'))!;
    await act(async () => { confirmDelete.click(); });
    expect(deleteSpy).toHaveBeenCalledWith(44);
  });

  it('computes cross-org category intersection in real time, warns on missing orgs, supports image upload/removal, and submits scheduled/immediate create', async () => {
    vi.spyOn(api.adminAnnouncements, 'options').mockResolvedValue(sampleOptions);
    const uploadSpy = vi.spyOn(api.adminAnnouncements, 'uploadImage').mockResolvedValue({
      id: 901,
      expires_at: new Date(Date.now() + 14 * 60_000).toISOString(),
    });
    const createSpy = vi.spyOn(api.adminAnnouncements, 'create').mockResolvedValue([publishedCopy]);
    vi.spyOn(api.adminAnnouncements, 'get').mockResolvedValue(publishedCopy);
    vi.spyOn(api.adminAnnouncements, 'list').mockResolvedValue({ items: [publishedCopy], total: 1, offset: 0, limit: 100 });
    vi.spyOn(api, 'image').mockResolvedValue(new Blob(['img'], { type: 'image/png' }));

    const { router, render } = renderRoutes(['/announcements/new']);
    await render();

    // Select all 3 orgs (org 30 has zero enabled categories) -> no shared category, submit disabled, missing org named + link shown
    const selectAllBtn = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find(b => b.textContent?.includes('全选组织'))!;
    await act(async () => { selectAllBtn.click(); });

    expect(container.textContent).toContain('所选目标组织没有共同可用的已启用分类编码');
    expect(container.textContent).toContain('西北分部');
    expect(container.querySelector('a[href="/message-categories"]')).not.toBeNull();
    const submitBtn = container.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    expect(submitBtn.disabled).toBe(true);

    // Uncheck org 30 (third checkbox in org list) -> org 10 + 20 share 'ops'
    const orgCheckboxes = container.querySelectorAll<HTMLButtonElement>('.ann-org-check button[role="checkbox"]');
    await act(async () => { orgCheckboxes[2].click(); });

    const catSelect = container.querySelector<HTMLSelectElement>('select[aria-label="公告分类"]')!;
    expect(Array.from(catSelect.options).map(o => o.value)).toEqual(['', 'ops']);
    expect(container.textContent).toContain('security');
    expect(container.textContent).toContain('华东分部');
    await act(async () => { setSelectValue(catSelect, 'ops'); });

    // Switch to scheduled mode -> hourly maintenance hint appears
    const scheduledRadio = container.querySelector<HTMLInputElement>('input[name="publish-mode"][value="scheduled"]')!;
    await act(async () => { scheduledRadio.click(); });
    expect(container.textContent).toContain('约每小时');

    // Switch to immediate mode and fill title + markdown
    const immediateRadio = container.querySelector<HTMLInputElement>('input[name="publish-mode"][value="immediate"]')!;
    await act(async () => { immediateRadio.click(); });

    const titleInput = container.querySelector<HTMLInputElement>('input[placeholder*="公告标题"]')!;
    const mdTextarea = container.querySelector<HTMLTextAreaElement>('#ann-create-markdown')!;
    await act(async () => {
      setInputValue(titleInput, '跨组织即时公告');
      // Typing heading prefix + space (e.g. "# " / "## ") must not freeze or throw during live preview/validation
      setInputValue(mdTextarea, '# ');
    });
    await act(async () => {
      setInputValue(mdTextarea, '## ');
    });
    await act(async () => {
      setInputValue(mdTextarea, '## 正文\n请访问 [内网](http://legacy.example.test)');
    });
    // Non-https warning surfaces without blocking submission
    expect(container.textContent).toContain('https://');

    // Upload temporary image and verify countdown badge renders
    const fileInput = container.querySelector<HTMLInputElement>('input[type="file"]')!;
    const pngFile = new File(['png-bytes'], 'diagram.png', { type: 'image/png' });
    Object.defineProperty(fileInput, 'files', { value: [pngFile], configurable: true });
    await act(async () => { fileInput.dispatchEvent(new Event('change', { bubbles: true })); });
    expect(uploadSpy).toHaveBeenCalledTimes(1);
    expect(container.textContent).toContain('#901');
    expect(container.textContent).toContain('剩余');

    // Submit form -> sends atomic immediate payload with targets and uploaded image ID
    await act(async () => {
      container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    });
    expect(createSpy).toHaveBeenCalledWith(expect.objectContaining({
      category_code: 'ops',
      title: '跨组织即时公告',
      publish_mode: 'immediate',
      image_ids: [901],
      targets: [
        { organization_id: 10, type: 'organization' },
        { organization_id: 20, type: 'organization' },
      ],
    }));
    expect(router.state.location.pathname).toBe('/announcements/42');
  });

  it('renders full detail for revoked and scheduled copies, authenticates admin attachment gallery, and confirms immediate publish/revoke', async () => {
    vi.spyOn(api.adminAnnouncements, 'options').mockResolvedValue(sampleOptions);
    vi.spyOn(api.adminAnnouncements, 'get').mockImplementation(async id => (id === 45 ? revokedCopy : id === 43 ? scheduledCopy : publishedCopy));
    vi.spyOn(api.adminAnnouncements, 'list').mockResolvedValue({
      items: [publishedCopy, scheduledCopy],
      total: 2,
      offset: 0,
      limit: 100,
    });
    const imageSpy = vi.spyOn(api, 'image').mockResolvedValue(new Blob(['img'], { type: 'image/png' }));
    const publishSpy = vi.spyOn(api.adminAnnouncements, 'publish').mockResolvedValue({ ...scheduledCopy, status: 'published' });
    const revokeSpy = vi.spyOn(api.adminAnnouncements, 'revoke').mockResolvedValue({ ...publishedCopy, status: 'revoked' });

    // 1. Published copy with sibling switcher + authenticated admin image gallery + revoke confirmation
    const { router, render } = renderRoutes(['/announcements/42']);
    await render();

    expect(container.textContent).toContain('核心网关夜间维护通知');
    expect(container.textContent).toContain('同批次兄弟副本');
    expect(imageSpy).toHaveBeenCalledWith('/api/admin/announcements/42/images/501', expect.any(Object));

    const revokeBtn = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find(b => b.textContent?.includes('撤销公告'))!;
    await act(async () => { revokeBtn.click(); });
    const confirmRevoke = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="alertdialog"] button')).find(b => b.textContent?.includes('确认撤销'))!;
    await act(async () => { confirmRevoke.click(); });
    expect(revokeSpy).toHaveBeenCalledWith(42);

    // 2. Scheduled copy -> explicit immediate: true publish confirmation
    await act(async () => router.navigate('/announcements/43'));
    expect(container.textContent).toContain('约每小时');
    const immediatePubBtn = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find(b => b.textContent?.includes('立即发布'))!;
    await act(async () => { immediatePubBtn.click(); });
    const confirmPub = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="alertdialog"] button')).find(b => b.textContent?.includes('确认发布'))!;
    await act(async () => { confirmPub.click(); });
    expect(publishSpy).toHaveBeenCalledWith(43, { immediate: true });

    // 3. Revoked copy -> full body still shown to admin, read-only banner shown, no edit/revoke buttons
    await act(async () => router.navigate('/announcements/45'));
    expect(container.textContent).toContain('管理端仍可复核完整历史正文');
    expect(container.textContent).toContain('属于只读终态');
    expect(container.textContent).not.toContain('公告已立即发布');
    expect(container.querySelector('a[href="/announcements/45/edit"]')).toBeNull();
    expect(Array.from(container.querySelectorAll('button')).some(b => b.textContent?.includes('撤销公告'))).toBe(false);
  });

  it('restores HTML to Markdown as clean edit baseline, triggers UnsavedGuard on edits, and handles 409 conflict on save', async () => {
    vi.spyOn(api.adminAnnouncements, 'options').mockResolvedValue(sampleOptions);
    vi.spyOn(api.adminAnnouncements, 'get').mockResolvedValue(publishedCopy);
    vi.spyOn(api.adminAnnouncements, 'list').mockResolvedValue({ items: [publishedCopy], total: 1, offset: 0, limit: 100 });
    vi.spyOn(api, 'image').mockResolvedValue(new Blob(['img'], { type: 'image/png' }));
    const updateSpy = vi.spyOn(api.adminAnnouncements, 'update')
      .mockRejectedValueOnce(new ApiError(409, 'MSG_STATE_CONFLICT', 'conflict'))
      .mockResolvedValueOnce({ ...publishedCopy, title: '修订后的维护通知', aggregate_version: 3 });

    const { router, render } = renderRoutes(['/announcements/42/edit']);
    await render();

    const mdTextarea = container.querySelector<HTMLTextAreaElement>('#ann-edit-markdown')!;
    expect(mdTextarea.value).toContain('## 维护窗口');
    expect(mdTextarea.value).toContain('[状态页](https://status.example.test)');
    expect(container.textContent).toContain('已绑定历史图片');
    expect(container.textContent).toContain('不支持解绑或删除');

    // Clean baseline: navigating away does NOT trigger UnsavedGuard
    await act(async () => router.navigate('/announcements/42'));
    expect(document.querySelector('[role="alertdialog"]')).toBeNull();
    expect(router.state.location.pathname).toBe('/announcements/42');

    // Return to edit, mutate title -> UnsavedGuard blocks navigation until cancelled
    await act(async () => router.navigate('/announcements/42/edit'));
    const titleInput = container.querySelector<HTMLInputElement>('input[value="核心网关夜间维护通知"]')!;
    await act(async () => { setInputValue(titleInput, '修订后的维护通知'); });

    await act(async () => router.navigate('/announcements/42'));
    expect(document.querySelector('[role="alertdialog"]')).not.toBeNull();
    const cancelLeave = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="alertdialog"] button')).find(b => b.textContent?.includes('取消'))!;
    await act(async () => { cancelLeave.click(); });
    expect(router.state.location.pathname).toBe('/announcements/42/edit');

    // First submit returns 409 MSG_STATE_CONFLICT -> conflict banner displayed
    await act(async () => {
      container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    });
    expect(container.textContent).toContain('409 冲突');

    // Second submit succeeds -> navigates back to detail page
    await act(async () => {
      container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    });
    expect(updateSpy).toHaveBeenCalledTimes(2);
    expect(router.state.location.pathname).toBe('/announcements/42');
  });
});
