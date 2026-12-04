// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { createMemoryRouter, RouterProvider } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError } from '@/lib/api';
import type { MessageCategoryOptions, UserContext, UserMessageCategory } from '@/lib/models';
import { MessageCategoriesPage, MessageCategoryGuard } from './MessageCategoryPages';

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

function setInputValue(el: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  setter.call(el, value);
  el.dispatchEvent(new Event('input', { bubbles: true }));
  el.dispatchEvent(new Event('change', { bubbles: true }));
}

function setSelectValue(el: HTMLSelectElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value')!.set!;
  setter.call(el, value);
  el.dispatchEvent(new Event('change', { bubbles: true }));
}

const categoryManagerContext: UserContext = {
  user: { id: 5, username: 'cat-mgr', nickname: '分类管理员', avatar: '', email: '', role: 'manager', status: 1 },
  roles: ['manager'],
  permissions: ['admin.messages.category.manage'],
  menus: [],
};

const optionsFixture: MessageCategoryOptions = {
  all_organizations: false,
  organizations: [
    { id: 10, parent_id: 0, name: '总部', code: 'hq', sort: 1, status: 1 },
    { id: 20, parent_id: 10, name: '华东分部', code: 'east', sort: 2, status: 1 },
  ],
};

const categoriesFixture: UserMessageCategory[] = [
  { id: 1, organization_id: 10, organization_name: '总部', code: 'ops', name: '运维公告', sort: 1, enabled: true },
  { id: 2, organization_id: 20, organization_name: '华东分部', code: 'security', name: '安全通告', sort: 2, enabled: false },
];

describe('MessageCategoryPages', () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    sessionMock.context = categoryManagerContext;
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

  function renderPage(initialEntries = ['/message-categories']) {
    const router = createMemoryRouter([
      { path: '/message-categories', element: <MessageCategoryGuard><MessageCategoriesPage /></MessageCategoryGuard> },
    ], { initialEntries });
    return {
      router,
      render: () => act(async () => root.render(<RouterProvider router={router} />)),
    };
  }

  it('blocks users lacking admin.messages.category.manage permission', async () => {
    sessionMock.context = { ...categoryManagerContext, permissions: ['admin.messages.announcement.manage'] };
    const optionsSpy = vi.spyOn(api.adminMessageCategories, 'options');
    const { render } = renderPage();
    await render();

    expect(container.textContent).toContain('没有访问权限');
    expect(optionsSpy).not.toHaveBeenCalled();
  });

  it('filters categories by org/status, reuses existing code across orgs, preserves input on 409 conflict, and edits read-only org/code', async () => {
    vi.spyOn(api.adminMessageCategories, 'options').mockResolvedValue(optionsFixture);
    vi.spyOn(api.adminMessageCategories, 'list').mockResolvedValue({
      items: categoriesFixture,
      total: 2,
    });
    const createSpy = vi.spyOn(api.adminMessageCategories, 'create')
      .mockRejectedValueOnce(new ApiError(409, 'MSG_STATE_CONFLICT', 'duplicate category code'))
      .mockResolvedValueOnce({ id: 3, organization_id: 20, organization_name: '华东分部', code: 'ops', name: '运维公告', sort: 1, enabled: true });
    const updateSpy = vi.spyOn(api.adminMessageCategories, 'update').mockResolvedValue({
      ...categoriesFixture[0],
      name: '运维升级公告',
      enabled: false,
    });

    const { router, render } = renderPage();
    await render();

    expect(container.textContent).toContain('运维公告');
    expect(container.textContent).toContain('安全通告');

    // Filter by organization syncs URL
    const orgFilter = container.querySelector<HTMLSelectElement>('select[aria-label="按组织筛选分类"]')!;
    await act(async () => { setSelectValue(orgFilter, '10'); });
    expect(router.state.location.search).toContain('organization_id=10');

    // Open Create Dialog and select "复用已有编码" -> auto-fills code and name
    const createBtn = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find(b => b.textContent?.includes('新建分类'))!;
    await act(async () => { createBtn.click(); });

    const dialog = document.querySelector('[role="dialog"]')!;
    const reuseSelect = dialog.querySelector<HTMLSelectElement>('select[aria-label="复用已有编码"]')!;
    await act(async () => { setSelectValue(reuseSelect, 'ops'); });

    const codeInput = dialog.querySelector<HTMLInputElement>('input[placeholder*="notice"]')!;
    const nameInput = dialog.querySelector<HTMLInputElement>('input[placeholder*="系统通知"]')!;
    expect(codeInput.value).toBe('ops');
    expect(nameInput.value).toBe('运维公告');

    // Submit against org 10 -> 409 conflict preserves input and displays localized conflict notice
    await act(async () => {
      dialog.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    });
    expect(createSpy).toHaveBeenCalledTimes(1);
    expect(dialog.textContent).toContain('该组织下已存在相同的分类编码');
    expect(codeInput.value).toBe('ops');

    // Switch target org to 20 and resubmit -> succeeds and closes dialog
    const modalOrgSelect = dialog.querySelector<HTMLSelectElement>('select[aria-label="所属组织"]')!;
    await act(async () => { setSelectValue(modalOrgSelect, '20'); });
    await act(async () => {
      dialog.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    });
    expect(createSpy).toHaveBeenLastCalledWith({
      organization_id: 20,
      code: 'ops',
      name: '运维公告',
      sort: 0,
      enabled: true,
    });
    expect(document.querySelector('[role="dialog"]')).toBeNull();

    // Edit existing category -> org and code stay read-only; updating name submits PUT
    const editBtn = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find(b => b.textContent?.trim() === '编辑')!;
    await act(async () => { editBtn.click(); });

    const editDialog = document.querySelector('[role="dialog"]')!;
    const editCodeInput = editDialog.querySelector<HTMLInputElement>('input[value="ops"]')!;
    expect(editCodeInput.disabled).toBe(true);
    const editNameInput = editDialog.querySelector<HTMLInputElement>('input[value="运维公告"]')!;
    await act(async () => { setInputValue(editNameInput, '运维升级公告'); });
    await act(async () => {
      editDialog.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    });
    expect(updateSpy).toHaveBeenCalledWith(1, { name: '运维升级公告', sort: 1, enabled: true });
  });

  it('handles both clean deletion and 409 MSG_CATEGORY_IN_USE disable guidance', async () => {
    vi.spyOn(api.adminMessageCategories, 'options').mockResolvedValue(optionsFixture);
    vi.spyOn(api.adminMessageCategories, 'list').mockResolvedValue({
      items: categoriesFixture,
      total: 2,
    });
    const deleteSpy = vi.spyOn(api.adminMessageCategories, 'delete')
      .mockRejectedValueOnce(new ApiError(409, 'MSG_CATEGORY_IN_USE', 'category in use'))
      .mockResolvedValueOnce(undefined);

    const { render } = renderPage();
    await render();

    // Trigger delete on first row -> confirm in AlertDialog -> 409 MSG_CATEGORY_IN_USE shows disable guidance
    const deleteBtns = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).filter(b => b.textContent?.trim() === '删除');
    await act(async () => { deleteBtns[0].click(); });
    const confirmBtn = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="alertdialog"] button')).find(b => b.textContent?.includes('确认删除'))!;
    await act(async () => { confirmBtn.click(); });

    expect(deleteSpy).toHaveBeenCalledWith(1);
    expect(container.textContent).toContain('已被现有公告引用，无法删除');

    // Clicking "前往编辑并停用" opens edit dialog pre-unchecked (disabled)
    const disableGuideBtn = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find(b => b.textContent?.includes('前往编辑并停用'))!;
    await act(async () => { disableGuideBtn.click(); });
    const editDialog = document.querySelector('[role="dialog"]')!;
    expect(editDialog.textContent).toContain('编辑消息分类');
    const enabledCheckbox = editDialog.querySelector<HTMLButtonElement>('button[role="checkbox"]')!;
    expect(enabledCheckbox.getAttribute('aria-checked')).toBe('false');

    // Close edit dialog and delete second (unreferenced) category cleanly
    const cancelEdit = Array.from(editDialog.querySelectorAll<HTMLButtonElement>('button')).find(b => b.textContent?.trim() === '取消')!;
    await act(async () => { cancelEdit.click(); });

    const secondDeleteBtns = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).filter(b => b.textContent?.trim() === '删除');
    await act(async () => { secondDeleteBtns[1].click(); });
    const confirmSecond = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="alertdialog"] button')).find(b => b.textContent?.includes('确认删除'))!;
    await act(async () => { confirmSecond.click(); });
    expect(deleteSpy).toHaveBeenCalledWith(2);
    expect(container.textContent).toContain('已删除消息分类');
  });
});
