import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom';
import { AlertTriangle, ArrowLeft, Clock, Inbox, Paperclip, RefreshCw, Search, X } from 'lucide-react';
import { ApiError, api, errorMessage } from '@/lib/api';
import { enhanceSanitizedMessageHtml } from '@/lib/message-html';
import {
  MESSAGE_PAGE_SIZE,
  MESSAGE_RETENTION_LIMIT,
  formatAbsoluteMessageTime,
  formatCategoryOptionLabel,
  formatRelativeMessageTime,
  hasCrossOrganizationCategories,
  parseMessageInboxQuery,
  parseMessageRouteId,
  serializeMessageInboxQuery,
  toApiMessageQuery,
  type MessageInboxQueryState,
} from '@/lib/message-query';
import { useMessageSync, type MessageConnectionState } from '@/lib/message-sync';
import type { UserMessage, UserMessageCategory } from '@/lib/models';
import { MessageAttachments } from '@/components/MessageAttachments';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Skeleton } from '@/components/ui/skeleton';

const SYNC_STATUS_LABEL: Record<MessageConnectionState, string> = {
  connecting: '正在连接…',
  live: '实时同步',
  reconnecting: '重连中…',
  offline: '实时通道离线',
};

function isNotFoundError(error: unknown): boolean {
  return error instanceof ApiError && (error.status === 404 || error.errorCode === 'MSG_NOT_FOUND');
}

export function MessagesPage() {
  const location = useLocation();
  const navigate = useNavigate();
  const { id: rawId } = useParams();
  const { unreadCount, connectionState, syncVersion, lastSignal, triggerManualRefresh, applyLocalMarkRead } = useMessageSync();

  const selectedId = parseMessageRouteId(rawId);
  const invalidRouteId = rawId !== undefined && selectedId === null;
  const query = useMemo(() => parseMessageInboxQuery(location.search), [location.search]);

  const [keywordInput, setKeywordInput] = useState(query.keyword);
  const [categories, setCategories] = useState<UserMessageCategory[]>([]);
  const [items, setItems] = useState<UserMessage[]>([]);
  const [total, setTotal] = useState(0);
  const [listLoading, setListLoading] = useState(true);
  const [listError, setListError] = useState<unknown>(null);

  const [detail, setDetail] = useState<UserMessage | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailNotFound, setDetailNotFound] = useState(false);
  const [detailError, setDetailError] = useState<unknown>(null);
  const [pendingRevision, setPendingRevision] = useState<UserMessage | null>(null);
  const [markReadBusy, setMarkReadBusy] = useState(false);
  const [markReadError, setMarkReadError] = useState('');

  const [manualReloadToken, setManualReloadToken] = useState(0);

  const activeSelectedIdRef = useRef<number | null>(selectedId);
  activeSelectedIdRef.current = selectedId;

  const detailRef = useRef<UserMessage | null>(detail);
  detailRef.current = detail;

  const attemptedMarkReadKeyRef = useRef('');
  const handledSignalSeqRef = useRef(0);

  useEffect(() => {
    setKeywordInput(query.keyword);
  }, [query.keyword]);

  const updateQuery = useCallback((patch: Partial<MessageInboxQueryState>) => {
    const next: MessageInboxQueryState = {
      read: patch.read ?? query.read,
      categoryId: patch.categoryId ?? query.categoryId,
      keyword: patch.keyword ?? query.keyword,
      page: patch.page ?? 1,
    };
    const serialized = serializeMessageInboxQuery(next).toString();
    navigate({ pathname: location.pathname, search: serialized ? `?${serialized}` : '' });
  }, [query, location.pathname, navigate]);

  // Load user-visible categories (enabled org categories + disabled ones referenced in 100-item window)
  useEffect(() => {
    const controller = new AbortController();
    void api.messages
      .categories({ signal: controller.signal })
      .then(result => {
        if (!controller.signal.aborted) {
          setCategories(result.items);
        }
      })
      .catch(() => {
        // Categories dropdown degrades gracefully when unavailable; list remains usable.
      });
    return () => controller.abort();
  }, [manualReloadToken, syncVersion]);

  // Load paginated inbox list driven by URL query and sync version
  useEffect(() => {
    const controller = new AbortController();
    setListLoading(true);
    setListError(null);
    void api.messages
      .list(toApiMessageQuery(query, MESSAGE_PAGE_SIZE), { signal: controller.signal })
      .then(result => {
        if (controller.signal.aborted) return;
        setItems(result.items);
        setTotal(result.total);
        setListLoading(false);
      })
      .catch(reason => {
        if (controller.signal.aborted) return;
        setListError(reason);
        setListLoading(false);
      });
    return () => controller.abort();
  }, [query, syncVersion, manualReloadToken]);

  // Load selected announcement detail
  useEffect(() => {
    setPendingRevision(null);
    setMarkReadError('');
    setMarkReadBusy(false);
    setDetailError(null);
    setDetailNotFound(false);

    if (selectedId === null) {
      setDetail(null);
      setDetailLoading(false);
      attemptedMarkReadKeyRef.current = '';
      return;
    }

    const controller = new AbortController();
    setDetail(null);
    setDetailLoading(true);

    void api.messages
      .get(selectedId, { signal: controller.signal })
      .then(message => {
        if (controller.signal.aborted) return;
        setDetail(message);
        setDetailLoading(false);
      })
      .catch(reason => {
        if (controller.signal.aborted) return;
        setDetail(null);
        setDetailLoading(false);
        if (isNotFoundError(reason)) {
          setDetailNotFound(true);
        } else {
          setDetailError(reason);
        }
      });

    return () => controller.abort();
  }, [selectedId, manualReloadToken]);

  const markMessageRead = useCallback(async (messageId: number) => {
    setMarkReadBusy(true);
    setMarkReadError('');
    try {
      await api.messages.markRead(messageId);
      if (activeSelectedIdRef.current !== messageId) return;
      const nowIso = new Date().toISOString();
      setDetail(current => (current && current.id === messageId ? { ...current, read: true, read_at: current.read_at ?? nowIso } : current));
      setItems(current => current.map(item => (item.id === messageId ? { ...item, read: true, read_at: item.read_at ?? nowIso } : item)));
      applyLocalMarkRead(messageId);
    } catch (reason) {
      if (activeSelectedIdRef.current !== messageId) return;
      setMarkReadError(errorMessage(reason));
    } finally {
      if (activeSelectedIdRef.current === messageId) {
        setMarkReadBusy(false);
      }
    }
  }, [applyLocalMarkRead]);

  // Automatically mark unread published announcements as read upon opening
  useEffect(() => {
    if (!detail || detail.id !== selectedId) return;
    if (detail.status !== 'published' || detail.read) return;
    const key = `${detail.id}:${detail.aggregate_version}`;
    if (attemptedMarkReadKeyRef.current === key) return;
    attemptedMarkReadKeyRef.current = key;
    void markMessageRead(detail.id);
  }, [detail, selectedId, markMessageRead]);

  // React to live WebSocket revision / revocation / window-eviction signals for the open message
  useEffect(() => {
    if (!lastSignal || selectedId === null) return;
    if (lastSignal.seq <= handledSignalSeqRef.current) return;
    const currentDetail = detailRef.current;
    if (!currentDetail || currentDetail.id !== selectedId) return;
    if (!lastSignal.fullRefresh && lastSignal.messageCopyId !== selectedId) return;

    handledSignalSeqRef.current = lastSignal.seq;
    const controller = new AbortController();

    void api.messages
      .get(selectedId, { signal: controller.signal })
      .then(latest => {
        if (controller.signal.aborted || activeSelectedIdRef.current !== selectedId) return;
        const active = detailRef.current;
        if (!active || active.id !== selectedId) return;

        if (latest.status === 'revoked' || latest.status === 'expired') {
          setDetail(latest);
          setPendingRevision(null);
          setMarkReadError('');
          setItems(list => list.map(item => (item.id === latest.id ? { ...item, ...latest } : item)));
          return;
        }

        if (latest.status === 'published' && latest.aggregate_version > active.aggregate_version) {
          setPendingRevision(latest);
          return;
        }

        if (latest.read !== active.read) {
          setDetail(prev => (prev && prev.id === latest.id ? { ...prev, read: latest.read, read_at: latest.read_at } : prev));
        }
      })
      .catch(reason => {
        if (controller.signal.aborted || activeSelectedIdRef.current !== selectedId) return;
        if (isNotFoundError(reason)) {
          setDetail(null);
          setPendingRevision(null);
          setDetailNotFound(true);
        }
      });

    return () => controller.abort();
  }, [lastSignal, selectedId]);

  const multiOrgCategories = useMemo(() => hasCrossOrganizationCategories(categories), [categories]);
  const enhancedBodyHtml = useMemo(
    () => (detail && detail.status === 'published' ? enhanceSanitizedMessageHtml(detail.body_html) : ''),
    [detail],
  );

  const totalPages = Math.max(1, Math.ceil(total / MESSAGE_PAGE_SIZE));
  const mobileView = rawId !== undefined ? 'detail' : 'list';
  const syncWarn = connectionState === 'reconnecting' || connectionState === 'offline';

  function handleSearchSubmit(event: FormEvent) {
    event.preventDefault();
    updateQuery({ keyword: keywordInput.trim(), page: 1 });
  }

  function handleManualRefresh() {
    setManualReloadToken(token => token + 1);
    void triggerManualRefresh();
  }

  function applyPendingRevision() {
    if (!pendingRevision) return;
    setDetail(pendingRevision);
    setPendingRevision(null);
    setItems(list => list.map(item => (item.id === pendingRevision.id ? { ...item, ...pendingRevision } : item)));
  }

  return (
    <section className="msg-page" aria-label="我的通知">
      <div className="msg-inbox-shell" data-mobile-view={mobileView}>
        {/* Integrated Top Filter Toolbar */}
        <div className="msg-inbox-toolbar">
          <div className="msg-toolbar-left">
            <div className="msg-seg-group" role="group" aria-label="通知阅读状态筛选">
              <button
                type="button"
                className="msg-seg-btn"
                aria-pressed={query.read === 'all'}
                onClick={() => updateQuery({ read: 'all', page: 1 })}
              >
                <span>全部</span>
              </button>
              <button
                type="button"
                className="msg-seg-btn"
                aria-pressed={query.read === 'unread'}
                onClick={() => updateQuery({ read: 'unread', page: 1 })}
              >
                <span>未读</span>
                {unreadCount > 0 && <span className="msg-seg-pill">{unreadCount}</span>}
              </button>
            </div>

            <select
              className="msg-filter-select"
              aria-label="按分类筛选"
              value={query.categoryId > 0 ? String(query.categoryId) : ''}
              onChange={event => {
                const nextId = event.target.value ? Number(event.target.value) : 0;
                updateQuery({ categoryId: nextId, page: 1 });
              }}
            >
              <option value="">全部分类</option>
              {categories.map(category => (
                <option key={category.id} value={String(category.id)}>
                  {formatCategoryOptionLabel(category, multiOrgCategories)}
                </option>
              ))}
            </select>

            <form className="msg-search-box" role="search" onSubmit={handleSearchSubmit}>
              <Search className="msg-search-icon" size={15} aria-hidden="true" />
              <input
                type="search"
                className="msg-search-input"
                aria-label="搜索公告标题"
                placeholder="搜索公告标题…"
                value={keywordInput}
                onChange={event => setKeywordInput(event.target.value)}
              />
              {keywordInput && (
                <button
                  type="button"
                  className="msg-search-clear"
                  aria-label="清除搜索关键词"
                  onClick={() => {
                    setKeywordInput('');
                    if (query.keyword) updateQuery({ keyword: '', page: 1 });
                  }}
                >
                  <X size={14} aria-hidden="true" />
                </button>
              )}
            </form>
          </div>

          <div className="msg-toolbar-right">
            <span
              className={`msg-sync-status${syncWarn ? ' warn' : ''}`}
              role="status"
              aria-live="polite"
            >
              <span className="msg-sync-dot" aria-hidden="true" />
              <span>{SYNC_STATUS_LABEL[connectionState]}</span>
            </span>
            <button
              type="button"
              className="msg-btn-ghost-sm"
              aria-label="刷新通知列表"
              onClick={handleManualRefresh}
            >
              <RefreshCw size={14} aria-hidden="true" />
              <span>刷新</span>
            </button>
          </div>
        </div>

        {/* Master-Detail Split Body */}
        <div className="msg-inbox-body">
          {/* Left Master List Pane */}
          <div className="msg-list-pane" aria-label="通知公告列表">
            {listLoading && items.length === 0 ? (
              <div className="msg-list-loading" aria-busy="true">
                <Skeleton className="msg-list-skeleton" />
                <Skeleton className="msg-list-skeleton" />
                <Skeleton className="msg-list-skeleton" />
                <Skeleton className="msg-list-skeleton" />
              </div>
            ) : listError ? (
              <div className="msg-list-feedback">
                <Alert variant="destructive">
                  <AlertDescription>{errorMessage(listError)}</AlertDescription>
                </Alert>
                <Button variant="outline" size="sm" onClick={handleManualRefresh}>
                  重新加载列表
                </Button>
              </div>
            ) : items.length === 0 ? (
              <div className="msg-list-empty">
                <Inbox size={26} aria-hidden="true" />
                <p>
                  {query.read === 'unread'
                    ? '当前筛选下没有未读通知'
                    : query.keyword || query.categoryId > 0
                      ? '当前筛选条件下没有匹配的通知公告'
                      : `最近 ${MESSAGE_RETENTION_LIMIT} 条收件箱窗口内暂无通知公告`}
                </p>
                {(query.read !== 'all' || query.categoryId > 0 || query.keyword) && (
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => updateQuery({ read: 'all', categoryId: 0, keyword: '', page: 1 })}
                  >
                    重置筛选条件
                  </Button>
                )}
              </div>
            ) : (
              <ul className="msg-list-scroll">
                {items.map(item => {
                  const isUnread = !item.read && item.status === 'published';
                  const isDimmed = item.status === 'revoked' || item.status === 'expired';
                  const isSelected = selectedId === item.id;
                  const imageCount = item.status === 'published' ? (item.image_ids?.length ?? 0) : 0;
                  return (
                    <li key={item.id}>
                      <Link
                        to={`/messages/${item.id}${location.search}`}
                        className={`msg-row${isUnread ? ' unread' : ''}${isDimmed ? ' dimmed' : ''}`}
                        aria-current={isSelected ? 'true' : undefined}
                      >
                        <div className="msg-row-top">
                          <span className="msg-row-tags">
                            <span className="msg-cat-label">{item.category_name || '通知公告'}</span>
                            {item.status === 'revoked' && <span className="msg-badge msg-badge-revoked">已撤销</span>}
                            {item.status === 'expired' && <span className="msg-badge msg-badge-expired">已过期</span>}
                          </span>
                          <time dateTime={item.publish_at} title={formatAbsoluteMessageTime(item.publish_at)}>
                            {formatRelativeMessageTime(item.publish_at)}
                          </time>
                        </div>
                        <span className="msg-row-title">{item.title}</span>
                        <div className="msg-row-bottom">
                          <span className="msg-org">{item.organization_name || `组织 #${item.organization_id}`}</span>
                          {imageCount > 0 && (
                            <span className="msg-attach-indicator">
                              <Paperclip size={12} aria-hidden="true" />
                              {imageCount} 图
                            </span>
                          )}
                        </div>
                      </Link>
                    </li>
                  );
                })}
              </ul>
            )}

            <div className="msg-list-footer">
              <span className="msg-window-note">
                收件箱保留最近 {MESSAGE_RETENTION_LIMIT} 条通知 · 共 {total} 条
              </span>
              <div className="msg-pager">
                <button
                  type="button"
                  disabled={query.page <= 1 || listLoading}
                  onClick={() => updateQuery({ page: Math.max(1, query.page - 1) })}
                >
                  上一页
                </button>
                <span className="msg-pager-page">{query.page} / {totalPages}</span>
                <button
                  type="button"
                  disabled={query.page >= totalPages || listLoading}
                  onClick={() => updateQuery({ page: Math.min(totalPages, query.page + 1) })}
                >
                  下一页
                </button>
              </div>
            </div>
          </div>

          {/* Right Editorial Reading Pane */}
          <div className="msg-reader-pane" aria-label="通知公告阅读区">
            <div className="msg-mobile-reader-bar">
              <Link to={`/messages${location.search}`} className="msg-mobile-back">
                <ArrowLeft size={16} aria-hidden="true" />
                <span>返回通知列表</span>
              </Link>
              {selectedId !== null && <span className="msg-mobile-id">#{selectedId}</span>}
            </div>

            {pendingRevision && (
              <div className="msg-live-banner" role="status" aria-live="polite">
                <span>公告内容已更新，当前仍保留你正在阅读的版本。</span>
                <button type="button" onClick={applyPendingRevision}>
                  加载最新内容
                </button>
              </div>
            )}

            {invalidRouteId || detailNotFound ? (
              <div className="msg-reader-empty">
                <div className="msg-reader-empty-icon" aria-hidden="true">
                  <AlertTriangle size={22} />
                </div>
                <h2>无法查看该通知公告</h2>
                <p>该公告不存在、当前账号无权访问，或已超出最近 {MESSAGE_RETENTION_LIMIT} 条收件箱保留窗口。</p>
                <Button asChild size="sm">
                  <Link to="/messages">返回通知列表</Link>
                </Button>
              </div>
            ) : selectedId === null ? (
              <div className="msg-reader-empty">
                <div className="msg-reader-empty-icon" aria-hidden="true">
                  <Inbox size={22} />
                </div>
                <h2>选择左侧通知公告开始阅读</h2>
                <p>收件箱按发布时间倒序保留最近 {MESSAGE_RETENTION_LIMIT} 条可见通知公告，打开未读公告将自动标记为已读。</p>
              </div>
            ) : detailLoading && !detail ? (
              <div className="msg-reader-article" aria-busy="true">
                <Skeleton className="msg-reader-skeleton-title" />
                <Skeleton className="msg-reader-skeleton-line" />
                <Skeleton className="msg-reader-skeleton-line" />
                <Skeleton className="msg-reader-skeleton-block" />
              </div>
            ) : detailError ? (
              <div className="msg-reader-empty">
                <Alert variant="destructive">
                  <AlertDescription>{errorMessage(detailError)}</AlertDescription>
                </Alert>
                <div className="detail-actions">
                  <Button variant="outline" size="sm" onClick={handleManualRefresh}>
                    重新加载
                  </Button>
                  <Button asChild variant="ghost" size="sm">
                    <Link to="/messages">返回通知列表</Link>
                  </Button>
                </div>
              </div>
            ) : detail ? (
              <article className="msg-reader-article">
                <div className="msg-doc-meta-row">
                  <span className="msg-badge msg-badge-category">{detail.category_name || '通知公告'}</span>
                  <span className="msg-doc-meta-item">{detail.organization_name || `组织 #${detail.organization_id}`}</span>
                  {detail.status === 'published' && (
                    <span className={`msg-badge ${detail.read ? 'msg-badge-read' : 'msg-badge-unread'}`}>
                      {detail.read ? '已读' : '未读'}
                    </span>
                  )}
                  {detail.status === 'revoked' && <span className="msg-badge msg-badge-revoked">已撤销</span>}
                  {detail.status === 'expired' && <span className="msg-badge msg-badge-expired">已过期</span>}
                </div>

                <h1 className="msg-doc-title">{detail.title}</h1>

                <div className="msg-doc-submeta">
                  <div className="msg-doc-timestamps">
                    <span>发布时间：{formatAbsoluteMessageTime(detail.publish_at)}</span>
                    {detail.expires_at && detail.status === 'published' && (
                      <span>有效期至：{formatAbsoluteMessageTime(detail.expires_at)}</span>
                    )}
                    {detail.status === 'revoked' && detail.revoked_at && (
                      <span>撤销时间：{formatAbsoluteMessageTime(detail.revoked_at)}</span>
                    )}
                    {detail.status === 'expired' && detail.expires_at && (
                      <span>过期时间：{formatAbsoluteMessageTime(detail.expires_at)}</span>
                    )}
                  </div>

                  {markReadError && detail.status === 'published' && !detail.read && (
                    <div className="msg-read-retry-box" role="alert">
                      <span>标为已读失败：{markReadError}</span>
                      <button
                        type="button"
                        disabled={markReadBusy}
                        onClick={() => void markMessageRead(detail.id)}
                      >
                        {markReadBusy ? '重试中…' : '重试标为已读'}
                      </button>
                    </div>
                  )}
                </div>

                {detail.status === 'revoked' ? (
                  <div className="msg-placeholder-card revoked" role="status">
                    <h2>
                      <AlertTriangle size={17} aria-hidden="true" />
                      该通知公告已被撤销
                    </h2>
                    <p>管理员已撤销此公告。系统保留该条目的收件记录与基础元数据，原正文与附件图片已不再展示。</p>
                  </div>
                ) : detail.status === 'expired' ? (
                  <div className="msg-placeholder-card" role="status">
                    <h2>
                      <Clock size={17} aria-hidden="true" />
                      该通知公告已过期
                    </h2>
                    <p>此公告已超过有效期，系统仅保留受控标题与时间记录，原正文与附件图片已停止展示。</p>
                  </div>
                ) : (
                  <>
                    <div
                      className="msg-prose"
                      dangerouslySetInnerHTML={{ __html: enhancedBodyHtml }}
                    />
                    <MessageAttachments messageId={detail.id} imageIds={detail.image_ids ?? []} />
                  </>
                )}
              </article>
            ) : null}
          </div>
        </div>
      </div>
    </section>
  );
}
