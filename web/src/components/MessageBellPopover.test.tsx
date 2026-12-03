// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { createMemoryRouter, RouterProvider } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/lib/api';
import { MessageSyncProvider } from '@/lib/message-sync';
import type { UserMessage } from '@/lib/models';
import { UnsavedGuard } from '@/components/management/shared';
import { MessageBellPopover } from './MessageBellPopover';

const sampleMessages: UserMessage[] = [
  {
    id: 11,
    logical_id: 'log-11',
    organization_id: 1,
    organization_name: '总部',
    sender_id: 1,
    category_id: 2,
    category_name: '运维公告',
    kind: 'announcement',
    status: 'published',
    title: '周末数据库例行维护通知',
    body_html: '<p>维护详情</p>',
    publish_at: '2026-11-30T08:00:00Z',
    read: false,
    aggregate_version: 1,
  },
  {
    id: 12,
    logical_id: 'log-12',
    organization_id: 1,
    organization_name: '总部',
    sender_id: 1,
    category_id: 3,
    category_name: '安全通告',
    kind: 'announcement',
    status: 'revoked',
    title: '已撤销测试通告',
    body_html: '',
    publish_at: '2026-11-29T08:00:00Z',
    read: true,
    aggregate_version: 2,
  },
];

describe('MessageBellPopover', () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    vi.stubGlobal('WebSocket', undefined);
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

  it('shows silent zero-unread state when unread count is 0 and displays cutout dot when unread > 0', async () => {
    vi.spyOn(api.messages, 'unreadCount').mockResolvedValueOnce({ announcement: 0, total: 0 });
    vi.spyOn(api.messages, 'list').mockResolvedValue({ items: [], total: 0, offset: 0, limit: 8 });

    const router = createMemoryRouter([{ path: '/', element: <MessageSyncProvider active={true}><MessageBellPopover /></MessageSyncProvider> }]);
    await act(async () => root.render(<RouterProvider router={router} />));

    const trigger = container.querySelector<HTMLButtonElement>('.msg-bell-trigger')!;
    expect(trigger.dataset.unread).toBe('false');
    expect(trigger.textContent?.trim()).toBe('');
    expect(trigger.querySelector('[data-testid="message-bell-dot"]')).toBeNull();
    expect(trigger.getAttribute('aria-label')).toBe('通知公告，暂无未读');
  });

  it('opens preview popover, toggles all/unread filter, closes on Escape restoring focus, and navigates to /messages/:id', async () => {
    vi.spyOn(api.messages, 'unreadCount').mockResolvedValue({ announcement: 1, total: 1 });
    const listSpy = vi.spyOn(api.messages, 'list').mockImplementation(async query => ({
      items: query?.read === false ? [sampleMessages[0]] : sampleMessages,
      total: query?.read === false ? 1 : 2,
      offset: 0,
      limit: 8,
    }));

    const router = createMemoryRouter([
      { path: '/', element: <MessageSyncProvider active={true}><MessageBellPopover /></MessageSyncProvider> },
      { path: '/messages', element: <h1>全部通知页</h1> },
      { path: '/messages/:id', element: <h1>单条通知页</h1> },
    ]);
    await act(async () => root.render(<RouterProvider router={router} />));

    const trigger = container.querySelector<HTMLButtonElement>('.msg-bell-trigger')!;
    expect(trigger.dataset.unread).toBe('true');
    expect(trigger.querySelector('[data-testid="message-bell-dot"]')).not.toBeNull();

    await act(async () => { trigger.click(); });
    expect(container.querySelector('[role="dialog"]')).not.toBeNull();
    expect(listSpy).toHaveBeenCalledWith({ page: 1, size: 8, read: undefined }, expect.any(Object));
    expect(container.querySelectorAll('.msg-popover-item')).toHaveLength(2);

    // Switch to unread filter
    const unreadBtn = Array.from(container.querySelectorAll<HTMLButtonElement>('.msg-seg-sm button')).find(b => b.textContent === '未读')!;
    await act(async () => { unreadBtn.click(); });
    expect(listSpy).toHaveBeenLastCalledWith({ page: 1, size: 8, read: false }, expect.any(Object));
    expect(container.querySelectorAll('.msg-popover-item')).toHaveLength(1);

    // Escape closes popover and returns focus to trigger
    await act(async () => {
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    });
    expect(container.querySelector('[role="dialog"]')).toBeNull();
    expect(document.activeElement).toBe(trigger);

    // Reopen and click item -> closes popover and navigates to /messages/11
    await act(async () => { trigger.click(); });
    const firstItem = container.querySelector<HTMLAnchorElement>('.msg-popover-item')!;
    await act(async () => { firstItem.click(); });
    expect(router.state.location.pathname).toBe('/messages/11');
  });

  it('respects UnsavedGuard when navigating from popover during dirty edit', async () => {
    vi.spyOn(api.messages, 'unreadCount').mockResolvedValue({ announcement: 1, total: 1 });
    vi.spyOn(api.messages, 'list').mockResolvedValue({ items: [sampleMessages[0]], total: 1, offset: 0, limit: 8 });

    const router = createMemoryRouter([
      {
        path: '/edit',
        element: (
          <MessageSyncProvider active={true}>
            <UnsavedGuard dirty={true} />
            <MessageBellPopover />
          </MessageSyncProvider>
        ),
      },
      { path: '/messages', element: <h1>全部通知页</h1> },
    ], { initialEntries: ['/edit'] });

    await act(async () => root.render(<RouterProvider router={router} />));
    await act(async () => { container.querySelector<HTMLButtonElement>('.msg-bell-trigger')!.click(); });
    await act(async () => { container.querySelector<HTMLAnchorElement>('.msg-popover-foot-link')!.click(); });

    // UnsavedGuard intercepts and stays on /edit until confirmed
    expect(router.state.location.pathname).toBe('/edit');
    expect(document.body.textContent).toContain('放弃未保存的修改');
  });
});
