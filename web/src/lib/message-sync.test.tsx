// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from './api';
import { MessageSyncProvider, useMessageSync, type MessageSyncValue } from './message-sync';

class MockWebSocket {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSING = 2;
  static readonly CLOSED = 3;
  static instances: MockWebSocket[] = [];

  readonly CONNECTING = 0;
  readonly OPEN = 1;
  readonly CLOSING = 2;
  readonly CLOSED = 3;
  readyState = MockWebSocket.CONNECTING;
  url: string;
  onopen: ((event: Event) => void) | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;
  closed = false;

  constructor(url: string) {
    this.url = url;
    MockWebSocket.instances.push(this);
  }

  open() {
    this.readyState = MockWebSocket.OPEN;
    this.onopen?.(new Event('open'));
  }

  emitMessage(payload: unknown) {
    this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(payload) }));
  }

  emitClose() {
    this.readyState = MockWebSocket.CLOSED;
    this.onclose?.(new CloseEvent('close'));
  }

  close() {
    this.closed = true;
    this.readyState = MockWebSocket.CLOSED;
  }
}

describe('MessageSyncProvider', () => {
  let container: HTMLDivElement;
  let root: Root;
  let latest: MessageSyncValue | null = null;

  function Probe() {
    latest = useMessageSync();
    return <output data-state={latest.connectionState} data-unread={latest.unreadCount} data-version={latest.syncVersion} />;
  }

  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    MockWebSocket.instances = [];
    vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket);
    localStorage.clear();
    sessionStorage.clear();
    container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    latest = null;
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it('connects with one-time ticket, deduplicates event_id, tracks cursor across reconnect, and resets on full refresh or suspend', async () => {
    let unread = 3;
    const unreadSpy = vi.spyOn(api.messages, 'unreadCount').mockImplementation(async () => ({ announcement: unread, total: unread }));
    const ticketSpy = vi.spyOn(api.messages, 'issueWebSocketTicket')
      .mockResolvedValueOnce({ ticket: 'ticket-1', expires_in: 60 })
      .mockResolvedValueOnce({ ticket: 'ticket-2', expires_in: 60 });

    await act(async () => {
      root.render(<MessageSyncProvider active={true}><Probe /></MessageSyncProvider>);
    });

    expect(unreadSpy).toHaveBeenCalledTimes(1);
    expect(ticketSpy).toHaveBeenCalledTimes(1);
    expect(MockWebSocket.instances).toHaveLength(1);
    expect(MockWebSocket.instances[0].url).toContain('/api/user/messages/ws?ticket=ticket-1');
    expect(latest?.unreadCount).toBe(3);

    await act(async () => { MockWebSocket.instances[0].open(); });
    expect(latest?.connectionState).toBe('live');

    // First refresh frame updates cursor, increments syncVersion, and refreshes unread.
    unread = 4;
    await act(async () => {
      MockWebSocket.instances[0].emitMessage({
        type: 'inbox.refresh',
        event_id: 'evt-1',
        cursor: '1700000-0',
        message_copy_id: 55,
        aggregate_version: 2,
      });
    });
    expect(latest?.syncVersion).toBe(1);
    expect(latest?.unreadCount).toBe(4);
    expect(latest?.lastSignal?.messageCopyId).toBe(55);

    // Duplicate event_id is ignored idempotently.
    await act(async () => {
      MockWebSocket.instances[0].emitMessage({
        type: 'inbox.refresh',
        event_id: 'evt-1',
        cursor: '1700000-0',
        message_copy_id: 55,
      });
    });
    expect(latest?.syncVersion).toBe(1);

    // Disconnect triggers reconnecting state and reconnects after 1000ms carrying cursor.
    await act(async () => { MockWebSocket.instances[0].emitClose(); });
    expect(latest?.connectionState).toBe('reconnecting');

    await act(async () => { await vi.advanceTimersByTimeAsync(1000); });
    expect(MockWebSocket.instances).toHaveLength(2);
    expect(MockWebSocket.instances[1].url).toContain('ticket=ticket-2');
    expect(MockWebSocket.instances[1].url).toContain('cursor=1700000-0');

    // Full refresh resets cursor and broadcasts fullRefresh signal.
    await act(async () => { MockWebSocket.instances[1].open(); });
    await act(async () => {
      MockWebSocket.instances[1].emitMessage({ type: 'inbox.full_refresh_required' });
    });
    expect(latest?.lastSignal?.fullRefresh).toBe(true);

    // Leaving authenticated phase closes socket and wipes memory state; nothing written to Web Storage.
    await act(async () => {
      root.render(<MessageSyncProvider active={false}><Probe /></MessageSyncProvider>);
    });
    expect(MockWebSocket.instances[1].closed).toBe(true);
    expect(latest?.unreadCount).toBe(0);
    expect(latest?.connectionState).toBe('offline');
    expect(localStorage.length).toBe(0);
    expect(sessionStorage.length).toBe(0);
  });

  it('degrades cleanly to offline with exponential backoff when ws-ticket is unavailable and supports manual refresh', async () => {
    vi.spyOn(api.messages, 'unreadCount').mockResolvedValue({ announcement: 1, total: 1 });
    const ticketSpy = vi.spyOn(api.messages, 'issueWebSocketTicket').mockRejectedValue(new Error('503 unavailable'));

    await act(async () => {
      root.render(<MessageSyncProvider active={true}><Probe /></MessageSyncProvider>);
    });
    expect(latest?.connectionState).toBe('reconnecting');

    await act(async () => { await vi.advanceTimersByTimeAsync(1000); });
    expect(latest?.connectionState).toBe('reconnecting');

    await act(async () => { await vi.advanceTimersByTimeAsync(2000); });
    expect(latest?.connectionState).toBe('offline');
    expect(ticketSpy).toHaveBeenCalledTimes(3);

    // Manual refresh triggers immediate reconnect attempt and unread fetch.
    ticketSpy.mockResolvedValueOnce({ ticket: 'recovered', expires_in: 60 });
    await act(async () => { await latest?.triggerManualRefresh(); });
    expect(MockWebSocket.instances).toHaveLength(1);
    expect(MockWebSocket.instances[0].url).toContain('ticket=recovered');
  });
});
