import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { api } from './api';

export type MessageConnectionState = 'connecting' | 'live' | 'reconnecting' | 'offline';

export interface MessageRefreshSignal {
  seq: number;
  fullRefresh: boolean;
  eventId?: string;
  cursor?: string;
  messageCopyId?: number;
  aggregateVersion?: number;
}

export interface MessageSyncValue {
  unreadCount: number;
  unreadLoaded: boolean;
  unreadError: unknown;
  connectionState: MessageConnectionState;
  syncVersion: number;
  lastSignal: MessageRefreshSignal | null;
  refreshUnread: () => Promise<number | null>;
  triggerManualRefresh: () => Promise<void>;
  applyLocalMarkRead: (messageId: number) => void;
}

const BACKOFF_MS = [1000, 2000, 4000, 8000, 16000, 30000] as const;
const SEEN_EVENT_LIMIT = 500;

interface RawWebSocketFrame {
  type?: unknown;
  event_id?: unknown;
  cursor?: unknown;
  message_copy_id?: unknown;
  aggregate_version?: unknown;
}

export function buildMessageWebSocketUrl(
  ticket: string,
  cursor?: string,
  loc: Pick<Location, 'protocol' | 'host'> = window.location,
): string {
  const scheme = loc.protocol === 'https:' ? 'wss:' : 'ws:';
  const params = new URLSearchParams({ ticket });
  if (cursor) params.set('cursor', cursor);
  return `${scheme}//${loc.host}/api/user/messages/ws?${params.toString()}`;
}

const noopSyncValue: MessageSyncValue = {
  unreadCount: 0,
  unreadLoaded: false,
  unreadError: null,
  connectionState: 'offline',
  syncVersion: 0,
  lastSignal: null,
  refreshUnread: async () => null,
  triggerManualRefresh: async () => {},
  applyLocalMarkRead: () => {},
};

const MessageSyncContext = createContext<MessageSyncValue>(noopSyncValue);

export function MessageSyncProvider({
  active,
  children,
}: {
  active: boolean;
  children: ReactNode;
}) {
  const [unreadCount, setUnreadCount] = useState(0);
  const [unreadLoaded, setUnreadLoaded] = useState(false);
  const [unreadError, setUnreadError] = useState<unknown>(null);
  const [connectionState, setConnectionState] = useState<MessageConnectionState>(active ? 'connecting' : 'offline');
  const [syncVersion, setSyncVersion] = useState(0);
  const [lastSignal, setLastSignal] = useState<MessageRefreshSignal | null>(null);

  const activeRef = useRef(active);
  activeRef.current = active;

  const generationRef = useRef(0);
  const socketRef = useRef<WebSocket | null>(null);
  const reconnectTimerRef = useRef<number | undefined>(undefined);
  const ticketAbortRef = useRef<AbortController | null>(null);
  const unreadAbortRef = useRef<AbortController | null>(null);
  const attemptRef = useRef(0);
  const hasDisconnectedBeforeRef = useRef(false);
  const cursorRef = useRef('');
  const seenSetRef = useRef<Set<string>>(new Set());
  const seenQueueRef = useRef<string[]>([]);
  const signalSeqRef = useRef(0);
  const connectFnRef = useRef<() => void>(() => {});

  const clearTransport = useCallback(() => {
    clearTimeout(reconnectTimerRef.current);
    reconnectTimerRef.current = undefined;
    if (ticketAbortRef.current) {
      ticketAbortRef.current.abort();
      ticketAbortRef.current = null;
    }
    if (unreadAbortRef.current) {
      unreadAbortRef.current.abort();
      unreadAbortRef.current = null;
    }
    if (socketRef.current) {
      const ws = socketRef.current;
      socketRef.current = null;
      ws.onopen = null;
      ws.onmessage = null;
      ws.onerror = null;
      ws.onclose = null;
      try {
        if (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING) {
          ws.close();
        }
      } catch {
        // Ignore close errors during teardown.
      }
    }
  }, []);

  const refreshUnread = useCallback(async (): Promise<number | null> => {
    if (!activeRef.current) return null;
    unreadAbortRef.current?.abort();
    const controller = new AbortController();
    unreadAbortRef.current = controller;
    const gen = generationRef.current;
    try {
      const result = await api.messages.unreadCount({ signal: controller.signal });
      if (!activeRef.current || gen !== generationRef.current) return null;
      const total = typeof result.total === 'number' && Number.isFinite(result.total) ? Math.max(0, result.total) : 0;
      setUnreadCount(total);
      setUnreadLoaded(true);
      setUnreadError(null);
      return total;
    } catch (error) {
      if (controller.signal.aborted || !activeRef.current || gen !== generationRef.current) return null;
      setUnreadError(error);
      return null;
    }
  }, []);

  const recordSeenEvent = useCallback((eventId: string): boolean => {
    if (seenSetRef.current.has(eventId)) return false;
    seenSetRef.current.add(eventId);
    seenQueueRef.current.push(eventId);
    if (seenQueueRef.current.length > SEEN_EVENT_LIMIT) {
      const evicted = seenQueueRef.current.shift();
      if (evicted !== undefined) seenSetRef.current.delete(evicted);
    }
    return true;
  }, []);

  useEffect(() => {
    const gen = ++generationRef.current;
    clearTransport();
    attemptRef.current = 0;
    hasDisconnectedBeforeRef.current = false;

    if (!active) {
      cursorRef.current = '';
      seenSetRef.current.clear();
      seenQueueRef.current = [];
      setUnreadCount(0);
      setUnreadLoaded(false);
      setUnreadError(null);
      setLastSignal(null);
      setConnectionState('offline');
      return;
    }

    function scheduleReconnect() {
      if (!activeRef.current || gen !== generationRef.current) return;
      hasDisconnectedBeforeRef.current = true;
      const attempt = attemptRef.current;
      attemptRef.current = attempt + 1;
      setConnectionState(attempt < 2 ? 'reconnecting' : 'offline');
      const delay = BACKOFF_MS[Math.min(attempt, BACKOFF_MS.length - 1)];
      clearTimeout(reconnectTimerRef.current);
      reconnectTimerRef.current = window.setTimeout(() => {
        reconnectTimerRef.current = undefined;
        void connect();
      }, delay);
    }

    async function connect() {
      if (!activeRef.current || gen !== generationRef.current) return;
      if (typeof WebSocket === 'undefined') {
        setConnectionState('offline');
        return;
      }
      clearTimeout(reconnectTimerRef.current);
      reconnectTimerRef.current = undefined;
      ticketAbortRef.current?.abort();
      const controller = new AbortController();
      ticketAbortRef.current = controller;

      setConnectionState(attemptRef.current > 0 ? 'reconnecting' : 'connecting');

      let ticket: string;
      try {
        const issued = await api.messages.issueWebSocketTicket({ signal: controller.signal });
        if (!activeRef.current || gen !== generationRef.current) return;
        ticket = issued.ticket;
        if (!ticket) {
          scheduleReconnect();
          return;
        }
      } catch {
        if (controller.signal.aborted || !activeRef.current || gen !== generationRef.current) return;
        scheduleReconnect();
        return;
      }

      let ws: WebSocket;
      try {
        ws = new WebSocket(buildMessageWebSocketUrl(ticket, cursorRef.current || undefined));
      } catch {
        scheduleReconnect();
        return;
      }

      if (!activeRef.current || gen !== generationRef.current) {
        try { ws.close(); } catch { /* noop */ }
        return;
      }
      socketRef.current = ws;

      ws.onopen = () => {
        if (!activeRef.current || gen !== generationRef.current || socketRef.current !== ws) return;
        const wasReconnecting = hasDisconnectedBeforeRef.current;
        attemptRef.current = 0;
        hasDisconnectedBeforeRef.current = false;
        setConnectionState('live');
        if (wasReconnecting) {
          void refreshUnread();
        }
      };

      ws.onmessage = event => {
        if (!activeRef.current || gen !== generationRef.current || socketRef.current !== ws) return;
        if (typeof event.data !== 'string') return;
        let frame: RawWebSocketFrame;
        try {
          frame = JSON.parse(event.data) as RawWebSocketFrame;
        } catch {
          return;
        }
        if (frame.type === 'inbox.full_refresh_required') {
          cursorRef.current = '';
          const seq = ++signalSeqRef.current;
          setLastSignal({ seq, fullRefresh: true });
          setSyncVersion(v => v + 1);
          void refreshUnread();
          return;
        }
        if (frame.type === 'inbox.refresh') {
          const eventId = typeof frame.event_id === 'string' && frame.event_id ? frame.event_id : undefined;
          if (eventId && !recordSeenEvent(eventId)) return;
          const cursor = typeof frame.cursor === 'string' && frame.cursor ? frame.cursor : undefined;
          if (cursor) cursorRef.current = cursor;
          const messageCopyId = typeof frame.message_copy_id === 'number' && frame.message_copy_id > 0 ? frame.message_copy_id : undefined;
          const aggregateVersion = typeof frame.aggregate_version === 'number' && frame.aggregate_version > 0 ? frame.aggregate_version : undefined;
          const seq = ++signalSeqRef.current;
          setLastSignal({ seq, fullRefresh: false, eventId, cursor, messageCopyId, aggregateVersion });
          setSyncVersion(v => v + 1);
          void refreshUnread();
        }
      };

      ws.onerror = () => {
        // Close event drives unified reconnect scheduling.
      };

      ws.onclose = () => {
        if (socketRef.current !== ws) return;
        socketRef.current = null;
        if (!activeRef.current || gen !== generationRef.current) return;
        scheduleReconnect();
      };
    }

    connectFnRef.current = () => {
      if (!activeRef.current || gen !== generationRef.current) return;
      const ws = socketRef.current;
      if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) return;
      attemptRef.current = 0;
      void connect();
    };

    void refreshUnread();
    void connect();

    return () => {
      generationRef.current += 1;
      connectFnRef.current = () => {};
      clearTransport();
    };
  }, [active, clearTransport, recordSeenEvent, refreshUnread]);

  const triggerManualRefresh = useCallback(async () => {
    if (!activeRef.current) return;
    const seq = ++signalSeqRef.current;
    setLastSignal({ seq, fullRefresh: true });
    setSyncVersion(v => v + 1);
    connectFnRef.current();
    await refreshUnread();
  }, [refreshUnread]);

  const applyLocalMarkRead = useCallback((_messageId: number) => {
    if (!activeRef.current) return;
    setUnreadCount(current => Math.max(0, current - 1));
    void refreshUnread();
  }, [refreshUnread]);

  const value = useMemo<MessageSyncValue>(() => ({
    unreadCount,
    unreadLoaded,
    unreadError,
    connectionState,
    syncVersion,
    lastSignal,
    refreshUnread,
    triggerManualRefresh,
    applyLocalMarkRead,
  }), [
    unreadCount,
    unreadLoaded,
    unreadError,
    connectionState,
    syncVersion,
    lastSignal,
    refreshUnread,
    triggerManualRefresh,
    applyLocalMarkRead,
  ]);

  return <MessageSyncContext.Provider value={value}>{children}</MessageSyncContext.Provider>;
}

export function useMessageSync(): MessageSyncValue {
  return useContext(MessageSyncContext);
}
