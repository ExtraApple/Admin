// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { createMemoryRouter, RouterProvider } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError, api } from '@/lib/api';
import { MessageSyncProvider } from '@/lib/message-sync';
import type { UserMessage, UserMessageCategory } from '@/lib/models';
import { MessagesPage } from './MessagesPage';

class PageMockWebSocket {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSING = 2;
  static readonly CLOSED = 3;
  static instances: PageMockWebSocket[] = [];
  readyState = 0;
  onopen: ((event: Event) => void) | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;
  constructor(public url: string) { PageMockWebSocket.instances.push(this); }
  open() { this.readyState = 1; this.onopen?.(new Event('open')); }
  push(data: unknown) { this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(data) })); }
  close() { this.readyState = 3; }
}

const categories: UserMessageCategory[] = [
  { id: 1, organization_id: 10, organization_name: '总部', code: 'ops', name: '运维公告', sort: 1, enabled: true },
  { id: 2, organization_id: 20, organization_name: '华东分部', code: 'ops', name: '运维公告', sort: 1, enabled: true },
  { id: 3, organization_id: 10, organization_name: '总部', code: 'legacy', name: '历史通告', sort: 2, enabled: false },
];

const unreadPublished: UserMessage = {
  id: 101,
  logical_id: 'logical-101',
  organization_id: 10,
  organization_name: '总部',
  sender_id: 1,
  category_id: 1,
  category_name: '运维公告',
  kind: 'announcement',
  status: 'published',
  title: '核心系统升级窗口说明',
  body_html: '<p>升级前请阅读 <a href="https://status.example.test">状态页</a></p>',
  image_ids: [501, 502],
  publish_at: '2026-11-30T10:00:00Z',
  read: false,
  aggregate_version: 1,
};

const revokedMessage: UserMessage = {
  id: 102,
  logical_id: 'logical-102',
  organization_id: 20,
  organization_name: '华东分部',
  sender_id: 1,
  category_id: 2,
  category_name: '运维公告',
  kind: 'announcement',
  status: 'revoked',
  title: '已撤销测试公告',
  body_html: '',
  publish_at: '2026-11-29T10:00:00Z',
  revoked_at: '2026-11-29T12:00:00Z',
  read: true,
  aggregate_version: 2,
};

const expiredMessage: UserMessage = {
  id: 103,
  logical_id: 'logical-103',
  organization_id: 10,
  organization_name: '总部',
  sender_id: 1,
  category_id: 3,
  category_name: '历史通告',
  kind: 'announcement',
  status: 'expired',
  title: '季度演练过期公告',
  body_html: '',
  publish_at: '2026-11-01T10:00:00Z',
  expires_at: '2026-11-10T10:00:00Z',
  read: true,
  aggregate_version: 1,
};

describe('MessagesPage', () => {
  let container: HTMLDivElement;
  let root: Root;
  let createdUrls: string[];
  let revokedUrls: string[];

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    PageMockWebSocket.instances = [];
    vi.stubGlobal('WebSocket', PageMockWebSocket as unknown as typeof WebSocket);
    createdUrls = [];
    revokedUrls = [];
    vi.spyOn(URL, 'createObjectURL').mockImplementation(() => {
      const url = `blob:mock-${createdUrls.length + 1}`;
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

  function renderPage(initialEntries: string[]) {
    const router = createMemoryRouter([
      { path: '/messages', element: <MessageSyncProvider active={true}><MessagesPage /></MessageSyncProvider> },
      { path: '/messages/:id', element: <MessageSyncProvider active={true}><MessagesPage /></MessageSyncProvider> },
    ], { initialEntries });
    return {
      router,
      render: () => act(async () => root.render(<RouterProvider router={router} />)),
    };
  }

  it('syncs filters to URL, formats cross-org categories, and shows 100-item retention window footer', async () => {
    vi.spyOn(api.messages, 'unreadCount').mockResolvedValue({ announcement: 1, total: 1 });
    vi.spyOn(api.messages, 'issueWebSocketTicket').mockResolvedValue({ ticket: 't-1', expires_in: 60 });
    vi.spyOn(api.messages, 'categories').mockResolvedValue({ items: categories, total: categories.length });
    const listSpy = vi.spyOn(api.messages, 'list').mockResolvedValue({
      items: [unreadPublished, revokedMessage, expiredMessage],
      total: 3,
      offset: 0,
      limit: 20,
    });

    const { router, render } = renderPage(['/messages']);
    await render();

    expect(container.querySelector('.msg-inbox-shell')?.getAttribute('data-mobile-view')).toBe('list');
    expect(container.textContent).toContain('收件箱保留最近 100 条通知');

    const options = Array.from(container.querySelectorAll<HTMLOptionElement>('.msg-filter-select option')).map(o => o.textContent);
    expect(options).toEqual(['全部分类', '运维公告 · 总部', '运维公告 · 华东分部', '历史通告 · 总部（已停用）']);

    // Click unread filter -> updates URL search to ?read=false
    const unreadBtn = Array.from(container.querySelectorAll<HTMLButtonElement>('.msg-seg-btn')).find(b => b.textContent?.includes('未读'))!;
    await act(async () => { unreadBtn.click(); });
    expect(router.state.location.search).toBe('?read=false');
    expect(listSpy).toHaveBeenLastCalledWith(expect.objectContaining({ read: false, page: 1 }), expect.any(Object));
  });

  it('auto-marks unread published announcement read, retries on failure, loads authenticated attachments with lightbox & URL revocation', async () => {
    vi.spyOn(api.messages, 'unreadCount').mockResolvedValue({ announcement: 1, total: 1 });
    vi.spyOn(api.messages, 'issueWebSocketTicket').mockResolvedValue({ ticket: 't-2', expires_in: 60 });
    vi.spyOn(api.messages, 'categories').mockResolvedValue({ items: categories, total: categories.length });
    vi.spyOn(api.messages, 'list').mockResolvedValue({ items: [unreadPublished], total: 1, offset: 0, limit: 20 });
    vi.spyOn(api.messages, 'get').mockResolvedValue(unreadPublished);
    const markReadSpy = vi.spyOn(api.messages, 'markRead')
      .mockRejectedValueOnce(new ApiError(500, 'MSG_INTERNAL_ERROR', 'failed'))
      .mockResolvedValueOnce(undefined);
    const imageSpy = vi.spyOn(api, 'image')
      .mockResolvedValueOnce(new Blob(['img-1'], { type: 'image/png' }))
      .mockRejectedValueOnce(new ApiError(500, 'MSG_INTERNAL_ERROR', 'img fail'))
      .mockResolvedValueOnce(new Blob(['img-2'], { type: 'image/png' }));

    const { render } = renderPage(['/messages/101']);
    await render();

    // Detail mobile view & back link
    expect(container.querySelector('.msg-inbox-shell')?.getAttribute('data-mobile-view')).toBe('detail');
    expect(container.querySelector('.msg-mobile-back')?.textContent).toContain('返回通知列表');

    // External link hardened
    const extLink = container.querySelector<HTMLAnchorElement>('.msg-prose a')!;
    expect(extLink.getAttribute('target')).toBe('_blank');
    expect(extLink.getAttribute('rel')).toBe('noopener noreferrer');

    // First markRead failed -> stays unread with retry button while body remains readable
    expect(markReadSpy).toHaveBeenCalledTimes(1);
    expect(container.textContent).toContain('重试标为已读');
    expect(container.querySelector('.msg-prose')?.textContent).toContain('升级前请阅读');

    const retryReadBtn = container.querySelector<HTMLButtonElement>('.msg-read-retry-box button')!;
    await act(async () => { retryReadBtn.click(); });
    expect(markReadSpy).toHaveBeenCalledTimes(2);
    expect(container.querySelector('.msg-read-retry-box')).toBeNull();

    // Attachments fetched via api.image without tokens in URL; second failed and retries cleanly
    expect(imageSpy).toHaveBeenNthCalledWith(1, '/api/user/messages/101/images/501', expect.any(Object));
    expect(imageSpy).toHaveBeenNthCalledWith(2, '/api/user/messages/101/images/502', expect.any(Object));
    const retryImgBtn = container.querySelector<HTMLButtonElement>('.msg-gallery-retry')!;
    await act(async () => { retryImgBtn.click(); });
    expect(imageSpy).toHaveBeenNthCalledWith(3, '/api/user/messages/101/images/502', expect.any(Object));
    expect(createdUrls).toEqual(['blob:mock-1', 'blob:mock-2']);

    // Lightbox opens, ArrowRight switches image, Escape closes and restores focus
    const firstThumb = container.querySelectorAll<HTMLButtonElement>('.msg-gallery-thumb')[0];
    await act(async () => { firstThumb.click(); });
    expect(container.querySelector('.msg-lightbox-dialog')?.textContent).toContain('1 / 2');

    await act(async () => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true })); });
    expect(container.querySelector('.msg-lightbox-dialog')?.textContent).toContain('2 / 2');

    await act(async () => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })); });
    expect(container.querySelector('.msg-lightbox-dialog')).toBeNull();

    // Unmount revokes all allocated Blob ObjectURLs
    act(() => root.unmount());
    expect(revokedUrls).toEqual(['blob:mock-1', 'blob:mock-2']);
  });

  it('shows non-intrusive update banner on live revision and immediately switches to controlled placeholder on live revocation', async () => {
    vi.spyOn(api.messages, 'unreadCount').mockResolvedValue({ announcement: 0, total: 0 });
    vi.spyOn(api.messages, 'issueWebSocketTicket').mockResolvedValue({ ticket: 't-3', expires_in: 60 });
    vi.spyOn(api.messages, 'categories').mockResolvedValue({ items: categories, total: categories.length });
    const readPublished: UserMessage = { ...unreadPublished, read: true, image_ids: [501] };
    vi.spyOn(api.messages, 'list').mockResolvedValue({ items: [readPublished], total: 1, offset: 0, limit: 20 });
    const getSpy = vi.spyOn(api.messages, 'get')
      .mockResolvedValueOnce(readPublished)
      .mockResolvedValueOnce({ ...readPublished, aggregate_version: 2, body_html: '<p>修订后的最新正文</p>' })
      .mockResolvedValueOnce({ ...readPublished, status: 'revoked', body_html: '', image_ids: undefined, aggregate_version: 3 });
    vi.spyOn(api, 'image').mockResolvedValue(new Blob(['img'], { type: 'image/png' }));

    const { render } = renderPage(['/messages/101']);
    await render();
    await act(async () => { PageMockWebSocket.instances[0].open(); });

    // Live revision event -> banner appears without overwriting body until user clicks
    await act(async () => {
      PageMockWebSocket.instances[0].push({ type: 'inbox.refresh', event_id: 'rev-v2', cursor: 'c-1', message_copy_id: 101, aggregate_version: 2 });
    });
    expect(getSpy).toHaveBeenCalledTimes(2);
    expect(container.querySelector('.msg-live-banner')?.textContent).toContain('公告内容已更新');
    expect(container.querySelector('.msg-prose')?.textContent).toContain('升级前请阅读');

    await act(async () => {
      container.querySelector<HTMLButtonElement>('.msg-live-banner button')!.click();
    });
    expect(container.querySelector('.msg-prose')?.textContent).toContain('修订后的最新正文');
    expect(container.querySelector('.msg-live-banner')).toBeNull();

    // Live revocation event -> immediately replaces body with revoked placeholder and revokes attachment Blob URL
    await act(async () => {
      PageMockWebSocket.instances[0].push({ type: 'inbox.refresh', event_id: 'rev-v3', cursor: 'c-2', message_copy_id: 101, aggregate_version: 3 });
    });
    expect(container.querySelector('.msg-prose')).toBeNull();
    expect(container.querySelector('.msg-gallery-section')).toBeNull();
    expect(container.textContent).toContain('该通知公告已被撤销');
    expect(revokedUrls).toContain('blob:mock-1');
  });

  it('renders controlled placeholders without markRead for revoked/expired announcements and clear 404 eviction state', async () => {
    vi.spyOn(api.messages, 'unreadCount').mockResolvedValue({ announcement: 0, total: 0 });
    vi.spyOn(api.messages, 'issueWebSocketTicket').mockRejectedValue(new Error('offline'));
    vi.spyOn(api.messages, 'categories').mockResolvedValue({ items: categories, total: categories.length });
    vi.spyOn(api.messages, 'list').mockResolvedValue({ items: [revokedMessage, expiredMessage], total: 2, offset: 0, limit: 20 });
    const markReadSpy = vi.spyOn(api.messages, 'markRead').mockResolvedValue(undefined);

    vi.spyOn(api.messages, 'get').mockResolvedValueOnce(expiredMessage);
    const first = renderPage(['/messages/103']);
    await first.render();
    expect(container.textContent).toContain('该通知公告已过期');
    expect(container.querySelector('.msg-prose')).toBeNull();
    expect(markReadSpy).not.toHaveBeenCalled();

    // 404 evicted / unauthorized deep link
    vi.spyOn(api.messages, 'get').mockRejectedValueOnce(new ApiError(404, 'MSG_NOT_FOUND', 'message resource was not found'));
    await act(async () => first.router.navigate('/messages/999'));
    expect(container.textContent).toContain('已超出最近 100 条收件箱保留窗口');
    expect(container.querySelector('a[href="/messages"]')).not.toBeNull();
  });
});
