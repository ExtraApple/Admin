import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type CSSProperties } from 'react';
import { Link } from 'react-router-dom';
import { Bell, RefreshCw } from 'lucide-react';
import { api, errorMessage } from '@/lib/api';
import { formatRelativeMessageTime } from '@/lib/message-query';
import { useMessageSync, type MessageConnectionState } from '@/lib/message-sync';
import type { UserMessage } from '@/lib/models';
import { Skeleton } from '@/components/ui/skeleton';

const CONNECTION_LABELS: Record<MessageConnectionState, string> = {
  connecting: '正在连接实时通道…',
  live: '实时同步中',
  reconnecting: '实时通道重连中…',
  offline: '实时通道离线',
};

export function MessageBellPopover({ onNavigate }: { onNavigate?: () => void }) {
  const { unreadCount, connectionState, syncVersion, triggerManualRefresh } = useMessageSync();
  const [open, setOpen] = useState(false);
  const [filter, setFilter] = useState<'all' | 'unread'>('all');
  const [items, setItems] = useState<UserMessage[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [pulsing, setPulsing] = useState(false);
  const [popoverTop, setPopoverTop] = useState<number | null>(null);

  const wrapRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const prevUnreadRef = useRef(unreadCount);
  const popoverId = useId();
  const tooltipId = useId();

  useEffect(() => {
    if (unreadCount > prevUnreadRef.current) {
      setPulsing(true);
      const timer = setTimeout(() => setPulsing(false), 500);
      prevUnreadRef.current = unreadCount;
      return () => clearTimeout(timer);
    }
    prevUnreadRef.current = unreadCount;
  }, [unreadCount]);

  const loadPreview = useCallback((signal: AbortSignal) => {
    setLoading(true);
    setError(null);
    return api.messages
      .list({ page: 1, size: 8, read: filter === 'unread' ? false : undefined }, { signal })
      .then(page => {
        if (signal.aborted) return;
        setItems(page.items);
        setLoading(false);
      })
      .catch(reason => {
        if (signal.aborted) return;
        setError(reason);
        setLoading(false);
      });
  }, [filter]);

  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    void loadPreview(controller.signal);
    return () => controller.abort();
  }, [open, loadPreview, syncVersion]);

  useLayoutEffect(() => {
    if (!open) {
      setPopoverTop(null);
      return;
    }
    const updatePosition = () => {
      const trigger = triggerRef.current;
      if (!trigger) return;
      const anchor = trigger.closest('.topbar, .workbench-header') ?? trigger;
      const rect = anchor.getBoundingClientRect();
      if (rect.bottom > 0) {
        setPopoverTop(Math.round(rect.bottom + 8));
      }
    };
    updatePosition();
    window.addEventListener('resize', updatePosition);
    window.addEventListener('scroll', updatePosition, { passive: true });
    return () => {
      window.removeEventListener('resize', updatePosition);
      window.removeEventListener('scroll', updatePosition);
    };
  }, [open]);

  useEffect(() => {
    if (!open) return;
    function handlePointerDown(event: PointerEvent) {
      if (wrapRef.current && !wrapRef.current.contains(event.target as Node)) {
        setOpen(false);
      }
    }
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        event.preventDefault();
        setOpen(false);
        triggerRef.current?.focus();
      }
    }
    document.addEventListener('pointerdown', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('pointerdown', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [open]);

  const hasUnread = unreadCount > 0;
  const tooltipText = hasUnread ? `${unreadCount} 条未读通知` : '暂无未读通知';
  const ariaLabel = hasUnread ? `通知公告，${unreadCount} 条未读` : '通知公告，暂无未读';
  const statusWarn = connectionState === 'reconnecting' || connectionState === 'offline';

  return (
    <div ref={wrapRef} className="msg-bell-wrap">
      <button
        ref={triggerRef}
        type="button"
        className="msg-bell-trigger"
        data-unread={hasUnread ? 'true' : 'false'}
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-controls={popoverId}
        aria-describedby={tooltipId}
        aria-label={ariaLabel}
        title={tooltipText}
        onClick={() => setOpen(current => !current)}
      >
        <span className="msg-bell-icon-box" aria-hidden="true">
          <Bell size={18} />
          {hasUnread && <span className={pulsing ? 'msg-bell-dot pulse' : 'msg-bell-dot'} data-testid="message-bell-dot" />}
        </span>
      </button>
      <span id={tooltipId} className="msg-bell-tooltip" role="tooltip">
        {tooltipText}
      </span>

      {open && (
        <section
          id={popoverId}
          className="msg-popover"
          role="dialog"
          aria-label="通知公告预览"
          style={popoverTop !== null ? ({ '--msg-popover-top': `${popoverTop}px` } as CSSProperties) : undefined}
        >
          <div className="msg-popover-head">
            <div className="msg-popover-title-wrap">
              <h2 className="msg-popover-title">通知公告</h2>
              <span className="msg-popover-unread-note">{hasUnread ? `${unreadCount} 条未读` : '全部已读'}</span>
            </div>
            <div className="msg-popover-controls">
              <div className="msg-seg-sm" role="group" aria-label="通知预览筛选">
                <button
                  type="button"
                  aria-pressed={filter === 'all'}
                  onClick={() => setFilter('all')}
                >
                  全部
                </button>
                <button
                  type="button"
                  aria-pressed={filter === 'unread'}
                  onClick={() => setFilter('unread')}
                >
                  未读
                </button>
              </div>
              <button
                type="button"
                className="msg-popover-refresh"
                aria-label="刷新通知预览"
                title="刷新通知"
                disabled={loading}
                onClick={() => void triggerManualRefresh()}
              >
                <RefreshCw size={14} aria-hidden="true" />
              </button>
            </div>
          </div>

          {loading && items.length === 0 ? (
            <div className="msg-popover-loading" aria-busy="true">
              <Skeleton className="msg-popover-skeleton" />
              <Skeleton className="msg-popover-skeleton" />
              <Skeleton className="msg-popover-skeleton" />
            </div>
          ) : error ? (
            <div className="msg-popover-empty" role="alert">
              <p>{errorMessage(error)}</p>
              <button
                type="button"
                className="msg-popover-retry"
                onClick={() => void triggerManualRefresh()}
              >
                重新加载
              </button>
            </div>
          ) : items.length === 0 ? (
            <div className="msg-popover-empty">
              {filter === 'unread' ? '暂无未读通知公告' : '最近 100 条窗口内暂无通知公告'}
            </div>
          ) : (
            <ul className="msg-popover-list">
              {items.map(item => {
                const isUnread = !item.read && item.status === 'published';
                const isDimmed = item.status === 'revoked' || item.status === 'expired';
                return (
                  <li key={item.id}>
                    <Link
                      to={`/messages/${item.id}`}
                      className={`msg-popover-item${isUnread ? ' unread' : ''}${isDimmed ? ' dimmed' : ''}`}
                      onClick={() => {
                        setOpen(false);
                        onNavigate?.();
                      }}
                    >
                      <div className="msg-popover-item-meta">
                        <span className="msg-popover-item-tags">
                          <span className="msg-cat-label">{item.category_name || '通知公告'}</span>
                          {item.status === 'revoked' && <span className="msg-badge msg-badge-revoked">已撤销</span>}
                          {item.status === 'expired' && <span className="msg-badge msg-badge-expired">已过期</span>}
                        </span>
                        <time dateTime={item.publish_at}>{formatRelativeMessageTime(item.publish_at)}</time>
                      </div>
                      <span className="msg-popover-item-title">{item.title}</span>
                      {item.organization_name && (
                        <span className="msg-popover-item-org">{item.organization_name}</span>
                      )}
                    </Link>
                  </li>
                );
              })}
            </ul>
          )}

          <div className="msg-popover-foot">
            <span className={`msg-popover-sync${statusWarn ? ' warn' : ''}`}>
              <span className="msg-sync-dot" aria-hidden="true" />
              <span>{CONNECTION_LABELS[connectionState]}</span>
            </span>
            <Link
              to="/messages"
              className="msg-popover-foot-link"
              onClick={() => {
                setOpen(false);
                onNavigate?.();
              }}
            >
              查看全部通知 →
            </Link>
          </div>
        </section>
      )}
    </div>
  );
}
