import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import {
  ArrowLeft,
  CalendarClock,
  Clock,
  Layers,
  Paperclip,
  Pencil,
  Plus,
  RotateCcw,
  Send,
  ShieldAlert,
  Trash2,
  Undo2,
} from 'lucide-react';
import { api, ApiError } from '@/lib/api';
import {
  countRunes,
  htmlToAnnouncementMarkdown,
  MAX_ANNOUNCEMENT_TITLE_RUNES,
  validateAnnouncementMarkdown,
} from '@/lib/announcement-markdown';
import {
  computeCategoryCodeIntersection,
  formatOrgOptionHierarchy,
  fromLocalDateTimeInput,
  parseAnnouncementListQuery,
  serializeAnnouncementListQuery,
  toApiAnnouncementQuery,
  toLocalDateTimeInput,
  type AnnouncementListQueryState,
} from '@/lib/announcement-query';
import { enhanceSanitizedMessageHtml } from '@/lib/message-html';
import {
  formatAbsoluteMessageTime,
  formatCategoryOptionLabel,
  hasCrossOrganizationCategories,
} from '@/lib/message-query';
import type {
  AdminAnnouncement,
  AnnouncementAudienceRule,
  AnnouncementOptions,
  AnnouncementPublishMode,
  DynamicAudienceTargetInput,
  MessageStatus,
  UserContext,
} from '@/lib/models';
import { canAccessAnnouncementManagement, canAccessMessageCategories, hasPermission } from '@/lib/navigation';
import { useSession } from '@/lib/session';
import { AnnouncementImageUploader, formatRemainingTtl, type PendingUploadedImage } from '@/components/AnnouncementImageUploader';
import { AnnouncementMarkdownEditor } from '@/components/AnnouncementMarkdownEditor';
import { MessageAttachments } from '@/components/MessageAttachments';
import {
  Confirm,
  ErrorNotice,
  Notice,
  PageHeading,
  ResourceState,
  UnsavedGuard,
  useObjectId,
  useResource,
  useSavedNavigation,
} from '@/components/management/shared';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';

const STATUS_META: Record<MessageStatus, { label: string; className: string }> = {
  draft: { label: '草稿', className: 'ann-badge-draft' },
  scheduled: { label: '定时待发', className: 'ann-badge-scheduled' },
  published: { label: '已发布', className: 'ann-badge-published' },
  expired: { label: '已过期', className: 'ann-badge-expired' },
  revoked: { label: '已撤销', className: 'ann-badge-revoked' },
};

const REVOKE_ALL_PERMISSION = 'admin.messages.revoke.all';

export function getEffectiveAnnouncementStatus(item: AdminAnnouncement, nowMs = Date.now()): MessageStatus {
  if (item.status === 'published' && item.expires_at) {
    const exp = Date.parse(item.expires_at);
    if (Number.isFinite(exp) && exp <= nowMs) {
      return 'expired';
    }
  }
  return item.status;
}

export function isAnnouncementEditable(item: AdminAnnouncement, nowMs = Date.now()): boolean {
  const effective = getEffectiveAnnouncementStatus(item, nowMs);
  return effective === 'draft' || effective === 'scheduled' || effective === 'published';
}

export function canRevokeAnnouncement(
  context: UserContext | null,
  options: AnnouncementOptions | null,
  item: AdminAnnouncement,
  nowMs = Date.now(),
): boolean {
  if (!context || !hasPermission(context, REVOKE_ALL_PERMISSION)) return false;
  if (getEffectiveAnnouncementStatus(item, nowMs) !== 'published') return false;
  return Boolean(options?.all_organizations || item.sender_id === context.user.id);
}

function isFutureTimestamp(iso?: string, nowMs = Date.now()): boolean {
  if (!iso) return false;
  const ts = Date.parse(iso);
  return Number.isFinite(ts) && ts > nowMs;
}

function formatAudienceLabel(rule: AnnouncementAudienceRule, orgName?: string): string {
  if (rule.type === 'all') {
    return orgName ? `全体用户（${orgName} 副本）` : '全体用户';
  }
  if (rule.type === 'organization') {
    return orgName ? `${orgName} · 全部成员` : `组织 #${rule.organization_id} · 全部成员`;
  }
  const roleLabel = rule.role_name || (rule.role_id ? `角色 #${rule.role_id}` : '指定角色');
  return orgName ? `${orgName} · ${roleLabel}` : roleLabel;
}

function summarizeAudiences(item: AdminAnnouncement): string {
  const rules = item.audiences ?? [];
  if (rules.length === 0) return '—';
  if (rules.some(rule => rule.type === 'all')) return '全体用户';
  if (rules.some(rule => rule.type === 'organization')) return '组织全部成员';
  const roleLabels = rules.map(rule => rule.role_name || `角色 #${rule.role_id ?? ''}`);
  return roleLabels.length <= 2
    ? `角色：${roleLabels.join('、')}`
    : `角色：${roleLabels.slice(0, 2).join('、')} 等 ${roleLabels.length} 个`;
}

function AnnouncementStatusBadge({ item }: { item: AdminAnnouncement }) {
  const status = getEffectiveAnnouncementStatus(item);
  const meta = STATUS_META[status];
  return <span className={`ann-status-badge ${meta.className}`}>{meta.label}</span>;
}

export function AnnouncementGuard({ children }: { children: ReactNode }) {
  const { context } = useSession();
  if (!canAccessAnnouncementManagement(context)) {
    return (
      <div className="management">
        <Notice title="没有访问权限">
          当前账号没有公告管理权限（admin.messages.announcement.manage）。请联系管理员核对授权。
        </Notice>
      </div>
    );
  }
  return <div className="management">{children}</div>;
}

type ListActionConfirm =
  | { kind: 'publish'; item: AdminAnnouncement; immediate: boolean }
  | { kind: 'delete'; item: AdminAnnouncement }
  | { kind: 'revoke'; item: AdminAnnouncement };

export function AnnouncementListPage() {
  const { context } = useSession();
  const [searchParams, setSearchParams] = useSearchParams();
  const query = useMemo(() => parseAnnouncementListQuery(searchParams), [searchParams]);

  const [keywordDraft, setKeywordDraft] = useState(query.keyword);
  useEffect(() => {
    setKeywordDraft(query.keyword);
  }, [query.keyword]);

  const [flash, setFlash] = useState('');
  const [actionError, setActionError] = useState<unknown>(null);
  const [conflictAlert, setConflictAlert] = useState(false);
  const [actionBusyId, setActionBusyId] = useState<number | null>(null);
  const [confirmAction, setConfirmAction] = useState<ListActionConfirm | null>(null);
  const [revision, setRevision] = useState(0);

  const optionsResource = useResource<AnnouncementOptions>(
    'admin-announcement-options',
    () => api.adminAnnouncements.options(),
  );

  const listKey = useMemo(
    () => `admin-announcements:${serializeAnnouncementListQuery(query).toString()}:r=${revision}`,
    [query, revision],
  );
  const listResource = useResource(listKey, () => api.adminAnnouncements.list(toApiAnnouncementQuery(query)));

  const orgOptions = useMemo(
    () => formatOrgOptionHierarchy(optionsResource.data?.organizations ?? []),
    [optionsResource.data],
  );

  const filteredCategories = useMemo(() => {
    const all = optionsResource.data?.categories ?? [];
    if (query.organizationId > 0) {
      return all.filter(cat => cat.organization_id === query.organizationId);
    }
    return all;
  }, [optionsResource.data, query.organizationId]);

  const showCategoryOrg = useMemo(
    () => query.organizationId === 0 && hasCrossOrganizationCategories(filteredCategories),
    [query.organizationId, filteredCategories],
  );

  const updateQuery = useCallback(
    (patch: Partial<AnnouncementListQueryState>) => {
      const next: AnnouncementListQueryState = { ...query, ...patch };
      setSearchParams(serializeAnnouncementListQuery(next));
    },
    [query, setSearchParams],
  );

  const hasFilters = Boolean(
    query.status || query.organizationId || query.categoryId || query.logicalId || query.keyword,
  );

  function handleSearchSubmit(event: FormEvent) {
    event.preventDefault();
    updateQuery({ keyword: keywordDraft.trim(), page: 1 });
  }

  function handleResetFilters() {
    setKeywordDraft('');
    setSearchParams(new URLSearchParams());
  }

  async function handleUnschedule(item: AdminAnnouncement) {
    setActionBusyId(item.id);
    setActionError(null);
    setConflictAlert(false);
    setFlash('');
    try {
      await api.adminAnnouncements.unschedule(item.id);
      setFlash(`公告「${item.title}」已退回草稿，原计划发布时间已保留。`);
      setRevision(v => v + 1);
    } catch (reason) {
      if (reason instanceof ApiError && reason.errorCode === 'MSG_STATE_CONFLICT') {
        setConflictAlert(true);
      } else {
        setActionError(reason);
      }
    } finally {
      setActionBusyId(null);
    }
  }

  async function handleConfirmAction() {
    if (!confirmAction) return;
    const { item, kind } = confirmAction;
    setActionBusyId(item.id);
    setActionError(null);
    setConflictAlert(false);
    setFlash('');
    try {
      if (kind === 'publish') {
        const updated = await api.adminAnnouncements.publish(item.id, { immediate: confirmAction.immediate });
        setFlash(
          updated.status === 'scheduled'
            ? `公告「${item.title}」已按计划进入定时待发状态。`
            : `公告「${item.title}」已立即发布并生效。`,
        );
      } else if (kind === 'delete') {
        await api.adminAnnouncements.delete(item.id);
        setFlash(`草稿副本「${item.title}」已删除。`);
      } else if (kind === 'revoke') {
        await api.adminAnnouncements.revoke(item.id);
        setFlash(`公告「${item.title}」已撤销，收件人端将立即隐藏正文与附件。`);
      }
      setConfirmAction(null);
      setRevision(v => v + 1);
    } catch (reason) {
      setConfirmAction(null);
      if (reason instanceof ApiError && reason.errorCode === 'MSG_STATE_CONFLICT') {
        setConflictAlert(true);
      } else {
        setActionError(reason);
      }
    } finally {
      setActionBusyId(null);
    }
  }

  const items = listResource.data?.items ?? [];
  const total = listResource.data?.total ?? 0;
  const pages = Math.max(1, Math.ceil(total / query.size));
  const canManageCategories = canAccessMessageCategories(context);

  const renderRowActions = (item: AdminAnnouncement) => {
    const effective = getEffectiveAnnouncementStatus(item);
    const editable = isAnnouncementEditable(item);
    const revocable = canRevokeAnnouncement(context, optionsResource.data, item);
    const busy = actionBusyId === item.id;
    const draftHasFutureSchedule = effective === 'draft' && isFutureTimestamp(item.publish_at);

    return (
      <div className="ann-row-actions">
        <Link className="ann-link-btn" to={`/announcements/${item.id}`}>查看</Link>
        {editable && (
          <Link className="ann-link-btn" to={`/announcements/${item.id}/edit`}>编辑</Link>
        )}
        {effective === 'draft' && (
          <>
            <button
              type="button"
              className="ann-link-btn"
              disabled={busy}
              onClick={() => setConfirmAction({ kind: 'publish', item, immediate: false })}
            >
              {draftHasFutureSchedule ? '按计划发布' : '发布'}
            </button>
            <button
              type="button"
              className="ann-link-btn is-danger"
              disabled={busy}
              onClick={() => setConfirmAction({ kind: 'delete', item })}
            >
              删除
            </button>
          </>
        )}
        {effective === 'scheduled' && (
          <>
            <button
              type="button"
              className="ann-link-btn"
              disabled={busy}
              onClick={() => setConfirmAction({ kind: 'publish', item, immediate: true })}
            >
              立即发布
            </button>
            <button
              type="button"
              className="ann-link-btn"
              disabled={busy}
              onClick={() => void handleUnschedule(item)}
            >
              退回草稿
            </button>
          </>
        )}
        {revocable && (
          <button
            type="button"
            className="ann-link-btn is-danger"
            disabled={busy}
            onClick={() => setConfirmAction({ kind: 'revoke', item })}
          >
            撤销
          </button>
        )}
      </div>
    );
  };

  return (
    <section className="management-page">
      <PageHeading
        eyebrow="消息中心 · 公告管理"
        title="公告管理"
        intro="按组织副本逐行管理通知公告的起草、定时、发布、修订与撤销；跨组织创建的副本共享同一批次标识。"
        actions={
          <>
            {canManageCategories && (
              <Button asChild variant="outline">
                <Link to="/message-categories">消息分类</Link>
              </Button>
            )}
            <Button asChild>
              <Link to="/announcements/new">
                <Plus size={15} aria-hidden="true" />
                新建公告
              </Link>
            </Button>
          </>
        }
      />

      {flash && <p className="mg-success" role="status">{flash}</p>}

      {conflictAlert && (
        <div className="mg-warning ann-conflict-banner" role="alert">
          <p>公告状态已发生变更（可能已被其他操作或后台维护任务更新），请刷新查看最新状态。</p>
          <Button type="button" variant="outline" size="sm" onClick={() => { setConflictAlert(false); setRevision(v => v + 1); }}>
            刷新列表
          </Button>
        </div>
      )}

      <ErrorNotice error={actionError} />

      <Card className="ann-filter-card">
        <form className="ann-filters" onSubmit={handleSearchSubmit}>
          <label className="ann-filter-field">
            <span className="sr-only">按状态筛选</span>
            <select
              aria-label="按状态筛选"
              value={query.status}
              onChange={event => updateQuery({ status: event.target.value as MessageStatus | '', page: 1 })}
            >
              <option value="">全部状态</option>
              <option value="draft">草稿</option>
              <option value="scheduled">定时待发</option>
              <option value="published">已发布</option>
              <option value="expired">已过期</option>
              <option value="revoked">已撤销</option>
            </select>
          </label>

          <label className="ann-filter-field">
            <span className="sr-only">按所属组织筛选</span>
            <select
              aria-label="按所属组织筛选"
              value={query.organizationId || ''}
              onChange={event => {
                const orgId = Number(event.target.value) || 0;
                updateQuery({ organizationId: orgId, categoryId: 0, page: 1 });
              }}
            >
              <option value="">全部管辖组织</option>
              {orgOptions.map(org => (
                <option key={org.id} value={org.id}>{org.displayLabel}</option>
              ))}
            </select>
          </label>

          <label className="ann-filter-field">
            <span className="sr-only">按分类筛选</span>
            <select
              aria-label="按分类筛选"
              value={query.categoryId || ''}
              onChange={event => updateQuery({ categoryId: Number(event.target.value) || 0, page: 1 })}
            >
              <option value="">全部分类</option>
              {filteredCategories.map(cat => (
                <option key={cat.id} value={cat.id}>
                  {formatCategoryOptionLabel(cat, showCategoryOrg)}
                </option>
              ))}
            </select>
          </label>

          <label className="ann-filter-search">
            <span className="sr-only">按标题关键词搜索</span>
            <Input
              type="search"
              value={keywordDraft}
              placeholder="按标题关键词搜索"
              onChange={event => setKeywordDraft(event.target.value)}
            />
          </label>

          <div className="ann-filter-buttons">
            <Button type="submit" variant="outline">筛选</Button>
            {hasFilters && (
              <Button type="button" variant="ghost" onClick={handleResetFilters}>
                <RotateCcw size={14} aria-hidden="true" />
                重置
              </Button>
            )}
          </div>
        </form>

        {query.logicalId && (
          <div className="ann-batch-chip" role="status">
            <Layers size={14} aria-hidden="true" />
            <span>
              当前仅展示批次 <code>{query.logicalId}</code> 的同批组织副本
            </span>
            <button
              type="button"
              className="ann-link-btn"
              onClick={() => updateQuery({ logicalId: '', page: 1 })}
            >
              查看全部批次
            </button>
          </div>
        )}
      </Card>

      <ResourceState
        loading={listResource.loading && !listResource.data}
        error={listResource.error}
        reload={() => setRevision(v => v + 1)}
      />

      {!listResource.error && !(listResource.loading && !listResource.data) && (
        items.length === 0 ? (
          <Notice title={hasFilters ? '没有符合筛选条件的公告副本' : '暂无通知公告'}>
            {hasFilters
              ? '请尝试调整状态、组织、分类或清除批次筛选条件。'
              : '点击右上角「新建公告」创建第一条组织通知公告。'}
          </Notice>
        ) : (
          <Card className="mg-list ann-list-card">
        <div className="mg-table-desktop">
          <Table>
            <caption className="sr-only">管理端通知公告副本列表</caption>
            <TableHeader>
              <TableRow>
                <TableHead scope="col">标题与受众</TableHead>
                <TableHead scope="col">所属组织</TableHead>
                <TableHead scope="col">分类</TableHead>
                <TableHead scope="col">状态</TableHead>
                <TableHead scope="col">发布者</TableHead>
                <TableHead scope="col">发布 / 过期时间</TableHead>
                <TableHead scope="col">批次</TableHead>
                <TableHead scope="col">操作</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map(item => (
                <TableRow key={item.id}>
                  <TableCell>
                    <div className="ann-title-cell">
                      <Link to={`/announcements/${item.id}`} className="ann-title-link">
                        {item.title}
                      </Link>
                      <div className="ann-title-sub">
                        <span>{summarizeAudiences(item)}</span>
                        {(item.image_ids?.length ?? 0) > 0 && (
                          <span className="ann-attach-pill">
                            <Paperclip size={11} aria-hidden="true" />
                            {item.image_ids!.length} 图
                          </span>
                        )}
                      </div>
                    </div>
                  </TableCell>
                  <TableCell>{item.organization_name || `组织 #${item.organization_id}`}</TableCell>
                  <TableCell>
                    <div className="ann-cat-cell">
                      <span>{item.category_name || `分类 #${item.category_id}`}</span>
                      {item.category_code && <code className="ann-code-inline">{item.category_code}</code>}
                    </div>
                  </TableCell>
                  <TableCell>
                    <AnnouncementStatusBadge item={item} />
                  </TableCell>
                  <TableCell>{item.sender_name || `用户 #${item.sender_id}`}</TableCell>
                  <TableCell>
                    <div className="ann-time-cell">
                      <span>发：{formatAbsoluteMessageTime(item.publish_at)}</span>
                      <span>止：{item.expires_at ? formatAbsoluteMessageTime(item.expires_at) : '长期有效'}</span>
                    </div>
                  </TableCell>
                  <TableCell>
                    <button
                      type="button"
                      className="ann-batch-btn"
                      title={`按批次 ${item.logical_id} 筛选同批副本`}
                      onClick={() => updateQuery({ logicalId: item.logical_id, page: 1 })}
                    >
                      <code>{item.logical_id.slice(0, 8)}</code>
                    </button>
                  </TableCell>
                  <TableCell>{renderRowActions(item)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>

        <div className="mg-mobile-cards" aria-label="通知公告副本列表">
          {items.map(item => (
            <Card key={item.id} className="mg-mobile-card ann-mobile-card">
              <div className="ann-mobile-head">
                <Link to={`/announcements/${item.id}`} className="ann-title-link">
                  {item.title}
                </Link>
                <AnnouncementStatusBadge item={item} />
              </div>
              <dl className="mg-summary ann-mobile-meta">
                <div><dt>所属组织</dt><dd>{item.organization_name || `#${item.organization_id}`}</dd></div>
                <div><dt>分类</dt><dd>{item.category_name || `#${item.category_id}`}</dd></div>
                <div><dt>受众</dt><dd>{summarizeAudiences(item)}</dd></div>
                <div><dt>发布者</dt><dd>{item.sender_name || `#${item.sender_id}`}</dd></div>
                <div><dt>发布时间</dt><dd>{formatAbsoluteMessageTime(item.publish_at)}</dd></div>
                <div>
                  <dt>批次</dt>
                  <dd>
                    <button
                      type="button"
                      className="ann-batch-btn"
                      onClick={() => updateQuery({ logicalId: item.logical_id, page: 1 })}
                    >
                      <code>{item.logical_id.slice(0, 8)}</code>
                    </button>
                  </dd>
                </div>
              </dl>
              {renderRowActions(item)}
            </Card>
          ))}
        </div>

        <nav className="mg-pagination" aria-label="公告列表分页">
          <span className="mg-num">
            范围内共 {total} 条副本 · 第 {query.page} / {pages} 页
          </span>
          <div>
            <label>
              每页{' '}
              <select
                aria-label="每页显示条数"
                value={query.size}
                onChange={event => updateQuery({ size: Number(event.target.value), page: 1 })}
              >
                {[10, 20, 50].map(size => (
                  <option key={size} value={size}>{size}</option>
                ))}
              </select>
            </label>
            <Button
              type="button"
              variant="outline"
              disabled={listResource.loading || query.page <= 1}
              onClick={() => updateQuery({ page: query.page - 1 })}
            >
              上一页
            </Button>
            <Button
              type="button"
              variant="outline"
              disabled={listResource.loading || query.page >= pages}
              onClick={() => updateQuery({ page: query.page + 1 })}
            >
              下一页
            </Button>
          </div>
        </nav>
          </Card>
        )
      )}

      <Confirm
        open={Boolean(confirmAction)}
        onOpenChange={open => { if (!open && actionBusyId === null) setConfirmAction(null); }}
        title={
          confirmAction?.kind === 'delete'
            ? '确认删除草稿副本？'
            : confirmAction?.kind === 'revoke'
              ? '确认撤销通知公告？'
              : confirmAction?.kind === 'publish' && confirmAction.immediate
                ? '确认提前立即发布？'
                : '确认发布草稿公告？'
        }
        label={
          confirmAction?.kind === 'delete'
            ? '确认删除'
            : confirmAction?.kind === 'revoke'
              ? '确认撤销'
              : '确认发布'
        }
        busy={actionBusyId !== null}
        onConfirm={() => void handleConfirmAction()}
      >
        {confirmAction?.kind === 'delete' && (
          <p>
            仅删除草稿副本「{confirmAction.item.title}」（{confirmAction.item.organization_name || `组织 #${confirmAction.item.organization_id}`}），不会影响同批次的其他组织副本。删除后无法恢复。
          </p>
        )}
        {confirmAction?.kind === 'revoke' && (
          <p>
            撤销后，收件人端将立即隐藏公告「{confirmAction.item.title}」的正文与附件图片且不可恢复。是否确认撤销？
          </p>
        )}
        {confirmAction?.kind === 'publish' && (
          <p>
            {confirmAction.immediate
              ? `将忽略原定定时计划，立即发布「${confirmAction.item.title}」并推送给目标收件人。`
              : isFutureTimestamp(confirmAction.item.publish_at)
                ? `草稿「${confirmAction.item.title}」设置了未来计划发布时间（${formatAbsoluteMessageTime(confirmAction.item.publish_at)}），确认后将转为「定时待发」状态（随约每小时一次的后台维护任务自动生效）。`
                : `确认立即发布「${confirmAction.item.title}」并向目标收件人展示？`}
          </p>
        )}
      </Confirm>
    </section>
  );
}

interface OrgTargetSelection {
  scope: 'organization' | 'role';
  roleIds: number[];
}

export function AnnouncementCreatePage() {
  const { context } = useSession();
  const savedNav = useSavedNavigation('/announcements');

  const optionsResource = useResource<AnnouncementOptions>(
    'admin-announcement-options',
    () => api.adminAnnouncements.options(),
  );

  const [audienceMode, setAudienceMode] = useState<'all' | 'custom'>('custom');
  const [orgTargets, setOrgTargets] = useState<Record<number, OrgTargetSelection>>({});
  const [categoryCode, setCategoryCode] = useState('');
  const [title, setTitle] = useState('');
  const [markdown, setMarkdown] = useState('');
  const [publishMode, setPublishMode] = useState<AnnouncementPublishMode>('draft');
  const [publishAtLocal, setPublishAtLocal] = useState('');
  const [expiresAtLocal, setExpiresAtLocal] = useState('');
  const [pendingImages, setPendingImages] = useState<PendingUploadedImage[]>([]);
  const [submitting, setSubmitting] = useState(false);
  const [validationError, setValidationError] = useState('');
  const [submitError, setSubmitError] = useState<unknown>(null);

  const pendingImagesRef = useRef(pendingImages);
  pendingImagesRef.current = pendingImages;
  useEffect(() => () => {
    for (const item of pendingImagesRef.current) {
      URL.revokeObjectURL(item.previewUrl);
    }
  }, []);

  const options = optionsResource.data;
  const orgOptions = useMemo(
    () => formatOrgOptionHierarchy(options?.organizations ?? []),
    [options],
  );
  const orgNameMap = useMemo(() => {
    const map = new Map<number, string>();
    for (const org of options?.organizations ?? []) {
      map.set(org.id, org.name);
    }
    return map;
  }, [options]);

  const selectedOrgIds = useMemo(
    () => Object.keys(orgTargets).map(Number).filter(id => id > 0),
    [orgTargets],
  );

  const targetOrgIds = useMemo(() => {
    if (!options) return [];
    if (audienceMode === 'all' && options.all_organizations) {
      return options.organizations.map(org => org.id);
    }
    return selectedOrgIds;
  }, [audienceMode, options, selectedOrgIds]);

  const categoryIntersection = useMemo(
    () => computeCategoryCodeIntersection(targetOrgIds, options?.categories ?? []),
    [targetOrgIds, options?.categories],
  );

  useEffect(() => {
    if (categoryCode && !categoryIntersection.shared.some(item => item.code === categoryCode)) {
      setCategoryCode('');
    }
  }, [categoryCode, categoryIntersection.shared]);

  const contentIssues = useMemo(
    () => validateAnnouncementMarkdown(title, markdown),
    [title, markdown],
  );

  const dirty = Boolean(
    audienceMode === 'all'
    || selectedOrgIds.length > 0
    || categoryCode
    || title
    || markdown
    || publishMode !== 'draft'
    || publishAtLocal
    || expiresAtLocal
    || pendingImages.length > 0,
  );

  function toggleOrganization(orgId: number, checked: boolean) {
    setOrgTargets(current => {
      if (!checked) {
        const next = { ...current };
        delete next[orgId];
        return next;
      }
      return {
        ...current,
        [orgId]: current[orgId] ?? { scope: 'organization', roleIds: [] },
      };
    });
  }

  function setOrgScope(orgId: number, scope: 'organization' | 'role') {
    setOrgTargets(current => {
      const existing = current[orgId];
      if (!existing) return current;
      return { ...current, [orgId]: { ...existing, scope } };
    });
  }

  function toggleOrgRole(orgId: number, roleId: number, checked: boolean) {
    setOrgTargets(current => {
      const existing = current[orgId];
      if (!existing) return current;
      const roleIds = checked
        ? Array.from(new Set([...existing.roleIds, roleId]))
        : existing.roleIds.filter(id => id !== roleId);
      return { ...current, [orgId]: { ...existing, roleIds } };
    });
  }

  function selectAllManagedOrgs() {
    if (!options) return;
    const next: Record<number, OrgTargetSelection> = {};
    for (const org of options.organizations) {
      next[org.id] = orgTargets[org.id] ?? { scope: 'organization', roleIds: [] };
    }
    setOrgTargets(next);
  }

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();
    setValidationError('');
    setSubmitError(null);

    if (!options) return;

    const useAllUsers = audienceMode === 'all' && options.all_organizations;
    const targets: DynamicAudienceTargetInput[] = [];
    if (!useAllUsers) {
      if (selectedOrgIds.length === 0) {
        setValidationError('请至少选择一个目标组织。');
        return;
      }
      for (const orgId of selectedOrgIds) {
        const cfg = orgTargets[orgId];
        if (!cfg) continue;
        if (cfg.scope === 'organization') {
          targets.push({ organization_id: orgId, type: 'organization' });
        } else {
          if (cfg.roleIds.length === 0) {
            setValidationError(`组织「${orgNameMap.get(orgId) ?? `#${orgId}`}」已切换为按角色发送，请至少选择一个角色。`);
            return;
          }
          for (const roleId of cfg.roleIds) {
            targets.push({ organization_id: orgId, type: 'role', role_id: roleId });
          }
        }
      }
    }

    if (!categoryCode || !categoryIntersection.shared.some(item => item.code === categoryCode)) {
      setValidationError('请选择目标组织共同拥有的已启用公告分类。');
      return;
    }

    const blockingIssues = contentIssues.filter(issue => issue.severity === 'error');
    if (blockingIssues.length > 0) {
      setValidationError(blockingIssues[0].message);
      return;
    }

    const nowMs = Date.now();
    const publishAtIso = publishMode === 'immediate' ? undefined : fromLocalDateTimeInput(publishAtLocal);
    const expiresAtIso = fromLocalDateTimeInput(expiresAtLocal);

    if (publishMode === 'scheduled') {
      if (!publishAtIso) {
        setValidationError('定时发布必须填写计划发布时间。');
        return;
      }
      if (Date.parse(publishAtIso) <= nowMs) {
        setValidationError('定时发布时间必须晚于当前时间。');
        return;
      }
    }

    if (expiresAtIso) {
      const expMs = Date.parse(expiresAtIso);
      if (expMs <= nowMs) {
        setValidationError('过期时间必须晚于当前时间。');
        return;
      }
      if (publishAtIso && expMs <= Date.parse(publishAtIso)) {
        setValidationError('过期时间必须晚于计划发布时间。');
        return;
      }
    }

    const expiredPending = pendingImages.find(item => formatRemainingTtl(item.expiresAt, nowMs).expired);
    if (expiredPending) {
      setValidationError(`临时图片「${expiredPending.name}」已超过 15 分钟未绑定有效期，请先移除并重新上传。`);
      return;
    }

    setSubmitting(true);
    try {
      const created = await api.adminAnnouncements.create({
        category_code: categoryCode,
        title: title.trim(),
        markdown,
        targets: useAllUsers ? [] : targets,
        all_users: useAllUsers || undefined,
        publish_mode: publishMode,
        publish_at: publishAtIso,
        expires_at: expiresAtIso,
        image_ids: pendingImages.length > 0 ? pendingImages.map(item => item.id) : undefined,
      });

      const modeText = publishMode === 'immediate'
        ? '已立即发布'
        : publishMode === 'scheduled'
          ? '已设为定时待发'
          : '已保存为草稿';

      if (created.length === 1) {
        savedNav.finish(`/announcements/${created[0].id}`, `公告「${created[0].title}」${modeText}。`);
      } else if (created.length > 1) {
        savedNav.finish(
          `/announcements?logical_id=${encodeURIComponent(created[0].logical_id)}`,
          `已按所选受众生成 ${created.length} 个组织副本（${modeText}），以下为同批次副本列表。`,
        );
      } else {
        savedNav.finish('/announcements', `公告${modeText}。`);
      }
    } catch (reason) {
      setSubmitError(reason);
    } finally {
      setSubmitting(false);
    }
  }

  const titleRuneCount = countRunes(title);
  const canManageCategories = canAccessMessageCategories(context);
  const formatOrgNames = (ids: number[]) => ids.map(id => orgNameMap.get(id) ?? `组织 #${id}`).join('、');

  return (
    <section className="management-page">
      <UnsavedGuard dirty={!savedNav.saved && dirty} busy={submitting} />

      <PageHeading
        eyebrow="消息中心 · 公告管理"
        title="新建公告"
        intro="按「受众目标 → 公告分类 → 标题与正文 → 发布方式 → 附件图片」顺序配置；跨组织发布将为每个目标组织生成独立副本。"
        actions={
          <Button asChild variant="outline">
            <Link to="/announcements">
              <ArrowLeft size={15} aria-hidden="true" />
              返回列表
            </Link>
          </Button>
        }
      />

      <ResourceState
        loading={optionsResource.loading}
        error={optionsResource.error}
        reload={optionsResource.reload}
      />

      {!optionsResource.loading && !optionsResource.error && (
        !options || options.organizations.length === 0 ? (
          <Notice title="当前没有可用的管辖组织">
            当前账号数据范围内没有已启用的可管辖组织，无法创建组织公告。
          </Notice>
        ) : (
          <form className="ann-editor-form" onSubmit={event => void handleSubmit(event)}>
            {/* 1. 受众目标 */}
            <Card className="mg-card ann-section-card">
              <div className="ann-section-head">
                <span className="ann-step-num">1</span>
                <div>
                  <h2>受众目标</h2>
                  <p>先确定发送范围，系统将实时校验所有目标组织共同拥有的公告分类。</p>
                </div>
              </div>

              <div className="ann-mode-row" role="radiogroup" aria-label="受众范围模式">
                {options.all_organizations && (
                  <label className={`ann-radio-card ${audienceMode === 'all' ? 'is-selected' : ''}`}>
                    <input
                      type="radio"
                      name="audience-mode"
                      value="all"
                      checked={audienceMode === 'all'}
                      disabled={submitting}
                      onChange={() => setAudienceMode('all')}
                    />
                    <div>
                      <strong>全体用户</strong>
                      <small>向全部 {options.organizations.length} 个管辖组织各生成一条全员副本</small>
                    </div>
                  </label>
                )}
                <label className={`ann-radio-card ${audienceMode === 'custom' ? 'is-selected' : ''}`}>
                  <input
                    type="radio"
                    name="audience-mode"
                    value="custom"
                    checked={audienceMode === 'custom'}
                    disabled={submitting}
                    onChange={() => setAudienceMode('custom')}
                  />
                  <div>
                    <strong>指定组织 / 角色</strong>
                    <small>勾选一个或多个管辖组织，按整组织或指定角色精准触达</small>
                  </div>
                </label>
              </div>

              {audienceMode === 'custom' && (
                <div className="ann-org-picker">
                  <div className="ann-org-picker-head">
                    <span>可管辖组织（已选 {selectedOrgIds.length} / {options.organizations.length}）</span>
                    {options.organizations.length > 1 && (
                      <div className="ann-org-picker-actions">
                        <Button type="button" variant="ghost" size="sm" disabled={submitting} onClick={selectAllManagedOrgs}>
                          全选组织
                        </Button>
                        {selectedOrgIds.length > 0 && (
                          <Button type="button" variant="ghost" size="sm" disabled={submitting} onClick={() => setOrgTargets({})}>
                            清空选择
                          </Button>
                        )}
                      </div>
                    )}
                  </div>

                  <div className="ann-org-list">
                    {orgOptions.map(org => {
                      const selection = orgTargets[org.id];
                      const checked = Boolean(selection);
                      return (
                        <div key={org.id} className={`ann-org-item ${checked ? 'is-selected' : ''}`}>
                          <div className="ann-org-item-head">
                            <label className="ann-org-check">
                              <Checkbox
                                checked={checked}
                                disabled={submitting}
                                onCheckedChange={value => toggleOrganization(org.id, value === true)}
                              />
                              <span className="ann-org-name">{org.displayLabel}</span>
                              <code className="ann-code-inline">{org.code}</code>
                            </label>

                            {checked && selection && (
                              <div className="ann-scope-toggle" role="group" aria-label={`${org.name} 成员范围`}>
                                <button
                                  type="button"
                                  className={`ann-scope-pill ${selection.scope === 'organization' ? 'is-active' : ''}`}
                                  aria-pressed={selection.scope === 'organization'}
                                  disabled={submitting}
                                  onClick={() => setOrgScope(org.id, 'organization')}
                                >
                                  全部成员
                                </button>
                                <button
                                  type="button"
                                  className={`ann-scope-pill ${selection.scope === 'role' ? 'is-active' : ''}`}
                                  aria-pressed={selection.scope === 'role'}
                                  disabled={submitting}
                                  onClick={() => setOrgScope(org.id, 'role')}
                                >
                                  指定角色
                                </button>
                              </div>
                            )}
                          </div>

                          {checked && selection?.scope === 'role' && (
                            <div className="ann-role-grid" aria-label={`${org.name} 目标角色`}>
                              {options.roles.length === 0 ? (
                                <span className="ann-muted-note">暂无可用启用角色</span>
                              ) : (
                                options.roles.map(role => {
                                  const roleChecked = selection.roleIds.includes(role.id);
                                  return (
                                    <label key={role.id} className="ann-role-chip">
                                      <Checkbox
                                        checked={roleChecked}
                                        disabled={submitting}
                                        onCheckedChange={value => toggleOrgRole(org.id, role.id, value === true)}
                                      />
                                      <span>{role.name}</span>
                                    </label>
                                  );
                                })
                              )}
                            </div>
                          )}
                        </div>
                      );
                    })}
                  </div>
                </div>
              )}

              <p className="ann-selection-summary" aria-live="polite">
                当前将生成 <strong>{targetOrgIds.length}</strong> 个组织副本
                {targetOrgIds.length > 0 ? `：${formatOrgNames(targetOrgIds)}` : '（请先选择受众组织）'}
              </p>
            </Card>

            {/* 2. 公告分类 */}
            <Card className="mg-card ann-section-card">
              <div className="ann-section-head">
                <span className="ann-step-num">2</span>
                <div>
                  <h2>公告分类</h2>
                  <p>按所选受众组织实时计算共同拥有的已启用分类编码交集，避免提交时因部分组织缺分类导致整批失败。</p>
                </div>
              </div>

              {targetOrgIds.length === 0 ? (
                <p className="ann-muted-note">请先在「1. 受众目标」中选择至少一个组织或全体用户。</p>
              ) : categoryIntersection.shared.length > 0 ? (
                <>
                  <label className="ann-form-field ann-category-select-wrap">
                    <span>共同可用的已启用分类</span>
                    <select
                      aria-label="公告分类"
                      required
                      disabled={submitting}
                      value={categoryCode}
                      onChange={event => setCategoryCode(event.target.value)}
                    >
                      <option value="">请选择分类编码</option>
                      {categoryIntersection.shared.map(cat => (
                        <option key={cat.code} value={cat.code}>
                          {cat.name}（{cat.code}）
                        </option>
                      ))}
                    </select>
                  </label>

                  {categoryIntersection.partialGaps.length > 0 && (
                    <div className="ann-partial-note">
                      <span>
                        另有 {categoryIntersection.partialGaps.length} 个分类编码未覆盖全部所选组织（未列入上方选项）：
                      </span>
                      <ul>
                        {categoryIntersection.partialGaps.slice(0, 4).map(gap => (
                          <li key={gap.code}>
                            <code>{gap.code}</code>（{gap.name}）：缺少 {formatOrgNames(gap.missingOrgIds)}
                          </li>
                        ))}
                      </ul>
                      {canManageCategories && (
                        <Link to="/message-categories" className="ann-inline-link">
                          前往消息分类补充同编码分类
                        </Link>
                      )}
                    </div>
                  )}
                </>
              ) : (
                <div className="mg-warning ann-gap-alert" role="alert">
                  <p>
                    <strong>所选目标组织没有共同可用的已启用分类编码</strong>，暂时无法提交本批公告。
                  </p>
                  {categoryIntersection.emptyCategoryOrgIds.length > 0 && (
                    <p>
                      尚未配置任何启用分类的组织：{formatOrgNames(categoryIntersection.emptyCategoryOrgIds)}
                    </p>
                  )}
                  {categoryIntersection.partialGaps.length > 0 && (
                    <ul>
                      {categoryIntersection.partialGaps.slice(0, 5).map(gap => (
                        <li key={gap.code}>
                          编码 <code>{gap.code}</code>（{gap.name}）缺失于：{formatOrgNames(gap.missingOrgIds)}
                        </li>
                      ))}
                    </ul>
                  )}
                  {canManageCategories ? (
                    <p>
                      <Link to="/message-categories" className="ann-inline-link">
                        前往消息分类管理补充同编码分类 →
                      </Link>
                    </p>
                  ) : (
                    <p>请联系拥有消息分类管理权限的管理员为缺失组织补充同编码的已启用分类。</p>
                  )}
                </div>
              )}
            </Card>

            {/* 3. 标题与正文 */}
            <Card className="mg-card ann-section-card">
              <div className="ann-section-head">
                <span className="ann-step-num">3</span>
                <div>
                  <h2>标题与正文</h2>
                  <p>支持轻量 Markdown 排版与同策略实时预览。</p>
                </div>
              </div>

              <label className="ann-form-field">
                <div className="ann-label-row">
                  <span>公告标题</span>
                  <span className={`ann-md-counter ${titleRuneCount > MAX_ANNOUNCEMENT_TITLE_RUNES ? 'is-over' : ''}`}>
                    {titleRuneCount} / {MAX_ANNOUNCEMENT_TITLE_RUNES}
                  </span>
                </div>
                <Input
                  value={title}
                  required
                  disabled={submitting}
                  placeholder="输入清晰、易检索的公告标题（最多 100 字）"
                  onChange={event => setTitle(event.target.value)}
                />
              </label>

              <div className="ann-form-field">
                <label htmlFor="ann-create-markdown">公告正文（Markdown）</label>
                <AnnouncementMarkdownEditor
                  id="ann-create-markdown"
                  value={markdown}
                  onChange={setMarkdown}
                  disabled={submitting}
                  issues={contentIssues}
                />
              </div>
            </Card>

            {/* 4. 发布方式与有效期 */}
            <Card className="mg-card ann-section-card">
              <div className="ann-section-head">
                <span className="ann-step-num">4</span>
                <div>
                  <h2>发布方式与有效期</h2>
                  <p>同一事务内完成创建与状态落库；任一组织失败将整批回滚。</p>
                </div>
              </div>

              <div className="ann-mode-row ann-mode-three" role="radiogroup" aria-label="发布方式">
                <label className={`ann-radio-card ${publishMode === 'draft' ? 'is-selected' : ''}`}>
                  <input
                    type="radio"
                    name="publish-mode"
                    value="draft"
                    checked={publishMode === 'draft'}
                    disabled={submitting}
                    onChange={() => setPublishMode('draft')}
                  />
                  <div>
                    <strong>保存草稿</strong>
                    <small>仅管理员可见，可继续修改或后续发布</small>
                  </div>
                </label>

                <label className={`ann-radio-card ${publishMode === 'immediate' ? 'is-selected' : ''}`}>
                  <input
                    type="radio"
                    name="publish-mode"
                    value="immediate"
                    checked={publishMode === 'immediate'}
                    disabled={submitting}
                    onChange={() => setPublishMode('immediate')}
                  />
                  <div>
                    <strong>立即发布</strong>
                    <small>提交后立即生效并实时推送给在线收件人</small>
                  </div>
                </label>

                <label className={`ann-radio-card ${publishMode === 'scheduled' ? 'is-selected' : ''}`}>
                  <input
                    type="radio"
                    name="publish-mode"
                    value="scheduled"
                    checked={publishMode === 'scheduled'}
                    disabled={submitting}
                    onChange={() => setPublishMode('scheduled')}
                  />
                  <div>
                    <strong>定时发布</strong>
                    <small>按计划发布时间进入定时待发队列</small>
                  </div>
                </label>
              </div>

              {publishMode === 'scheduled' && (
                <div className="ann-schedule-note" role="status">
                  <CalendarClock size={16} aria-hidden="true" />
                  <span>
                    定时发布说明：到期公告随后台维护任务（约每小时）自动生效，非精确到分钟发布；如需马上触达，请在创建后使用「立即发布」。
                  </span>
                </div>
              )}

              <div className="ann-form-row-two">
                {publishMode !== 'immediate' && (
                  <label className="ann-form-field">
                    <span>
                      计划发布时间{publishMode === 'scheduled' ? '（必填，须晚于当前时间）' : '（可选，供后续按计划发布）'}
                    </span>
                    <Input
                      type="datetime-local"
                      value={publishAtLocal}
                      required={publishMode === 'scheduled'}
                      disabled={submitting}
                      onChange={event => setPublishAtLocal(event.target.value)}
                    />
                  </label>
                )}

                <label className="ann-form-field">
                  <span>过期时间（可选，留空表示长期有效）</span>
                  <Input
                    type="datetime-local"
                    value={expiresAtLocal}
                    disabled={submitting}
                    onChange={event => setExpiresAtLocal(event.target.value)}
                  />
                </label>
              </div>
            </Card>

            {/* 5. 独立附件图片 */}
            <Card className="mg-card ann-section-card">
              <div className="ann-section-head">
                <span className="ann-step-num">5</span>
                <div>
                  <h2>附件图片（可选）</h2>
                  <p>附件图片独立于正文画廊展示，经后端受控鉴权读取；未绑定临时图有效期 15 分钟。</p>
                </div>
              </div>

              <AnnouncementImageUploader
                pendingImages={pendingImages}
                onPendingChange={setPendingImages}
                disabled={submitting}
              />
            </Card>

            {validationError && (
              <div className="mg-error" role="alert">
                <p>{validationError}</p>
              </div>
            )}
            <ErrorNotice error={submitError} />

            <div className="mg-edit-footer ann-submit-footer">
              <Button asChild variant="outline">
                <Link to="/announcements">取消</Link>
              </Button>
              <Button type="submit" disabled={submitting || categoryIntersection.shared.length === 0}>
                {submitting
                  ? '正在提交…'
                  : publishMode === 'immediate'
                    ? '立即发布公告'
                    : publishMode === 'scheduled'
                      ? '创建并定时发布'
                      : '保存为草稿'}
              </Button>
            </div>
          </form>
        )
      )}
    </section>
  );
}

type DetailConfirmAction =
  | { kind: 'publish'; immediate: boolean }
  | { kind: 'delete' }
  | { kind: 'revoke' };

export function AnnouncementDetailPage() {
  const id = useObjectId();
  const { context } = useSession();
  const navigate = useNavigate();

  const [flash, setFlash] = useState('');
  const [actionError, setActionError] = useState<unknown>(null);
  const [conflictAlert, setConflictAlert] = useState(false);
  const [busy, setBusy] = useState(false);
  const [confirmAction, setConfirmAction] = useState<DetailConfirmAction | null>(null);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    setFlash('');
    setActionError(null);
    setConflictAlert(false);
    setConfirmAction(null);
  }, [id]);
  const detailResource = useResource<AdminAnnouncement>(
    id ? `admin-announcement:${id}:r=${revision}` : 'admin-announcement:invalid',
    () => (id ? api.adminAnnouncements.get(id) : Promise.reject(new ApiError(400, 'HTTP_REQUEST_INVALID', 'Invalid ID'))),
  );
  const optionsResource = useResource<AnnouncementOptions>(
    'admin-announcement-options',
    () => api.adminAnnouncements.options(),
  );

  const logicalId = detailResource.data?.logical_id ?? '';
  const siblingsResource = useResource(
    logicalId ? `admin-announcement-siblings:${logicalId}:r=${revision}` : 'admin-announcement-siblings:empty',
    () => (logicalId
      ? api.adminAnnouncements.list({ logical_id: logicalId, page: 1, size: 100 })
      : Promise.resolve({ items: [], total: 0, offset: 0, limit: 100 })),
  );

  const safeBodyHtml = useMemo(
    () => enhanceSanitizedMessageHtml(detailResource.data?.body_html ?? ''),
    [detailResource.data?.body_html],
  );

  if (!id) {
    return (
      <section className="management-page">
        <Notice title="公告编号无效">
          无法识别该公告地址。请返回公告管理列表重新选择。
        </Notice>
        <Button asChild variant="outline">
          <Link to="/announcements">返回公告管理</Link>
        </Button>
      </section>
    );
  }

  const item = detailResource.data;
  const effectiveStatus = item ? getEffectiveAnnouncementStatus(item) : null;
  const editable = item ? isAnnouncementEditable(item) : false;
  const revocable = item ? canRevokeAnnouncement(context, optionsResource.data, item) : false;
  const draftHasFutureSchedule = Boolean(item && effectiveStatus === 'draft' && isFutureTimestamp(item.publish_at));
  const siblings = siblingsResource.data?.items ?? [];

  async function handleUnschedule() {
    if (!item) return;
    setBusy(true);
    setActionError(null);
    setConflictAlert(false);
    setFlash('');
    try {
      await api.adminAnnouncements.unschedule(item.id);
      setFlash('已退回草稿，原计划发布时间已保留，可继续调整后重新发布。');
      setRevision(v => v + 1);
    } catch (reason) {
      if (reason instanceof ApiError && reason.errorCode === 'MSG_STATE_CONFLICT') {
        setConflictAlert(true);
      } else {
        setActionError(reason);
      }
    } finally {
      setBusy(false);
    }
  }

  async function handleConfirm() {
    if (!item || !confirmAction) return;
    setBusy(true);
    setActionError(null);
    setConflictAlert(false);
    setFlash('');
    try {
      if (confirmAction.kind === 'publish') {
        const updated = await api.adminAnnouncements.publish(item.id, { immediate: confirmAction.immediate });
        setFlash(
          updated.status === 'scheduled'
            ? '公告已按计划进入定时待发状态。'
            : '公告已立即发布，在线收件人将实时收到通知。',
        );
        setConfirmAction(null);
        setRevision(v => v + 1);
      } else if (confirmAction.kind === 'revoke') {
        await api.adminAnnouncements.revoke(item.id);
        setFlash('公告已撤销，收件人端将立即隐藏正文与附件；管理端仍保留完整归档复核记录。');
        setConfirmAction(null);
        setRevision(v => v + 1);
      } else if (confirmAction.kind === 'delete') {
        await api.adminAnnouncements.delete(item.id);
        setConfirmAction(null);
        navigate('/announcements', {
          replace: true,
          state: { message: `草稿副本「${item.title}」已删除。` },
        });
      }
    } catch (reason) {
      setConfirmAction(null);
      if (reason instanceof ApiError && reason.errorCode === 'MSG_STATE_CONFLICT') {
        setConflictAlert(true);
      } else {
        setActionError(reason);
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="management-page">
      <PageHeading
        eyebrow={`消息中心 · 公告详情 #${id}`}
        title={item ? item.title : `公告详情 #${id}`}
        actions={
          <Button asChild variant="outline">
            <Link to="/announcements">
              <ArrowLeft size={15} aria-hidden="true" />
              返回列表
            </Link>
          </Button>
        }
      />

      {flash && <p className="mg-success" role="status">{flash}</p>}

      {conflictAlert && (
        <div className="mg-warning ann-conflict-banner" role="alert">
          <p>该公告副本的状态已发生变更，请刷新查看最新状态后再操作。</p>
          <Button type="button" variant="outline" size="sm" onClick={() => { setConflictAlert(false); setRevision(v => v + 1); }}>
            刷新最新状态
          </Button>
        </div>
      )}

      <ErrorNotice error={actionError} />

      <ResourceState
        loading={detailResource.loading && !item}
        error={detailResource.error}
        reload={() => setRevision(v => v + 1)}
      />

      {!detailResource.error && !(detailResource.loading && !item) && (
        !item || !effectiveStatus ? (
          <Notice title="找不到该公告副本">
            公告可能已被删除或不在当前管辖组织范围内。
          </Notice>
        ) : (
          <div className="ann-detail-layout">
            {/* Lifecycle Action Bar */}
            <Card className="mg-card ann-detail-action-bar">
              <div className="ann-detail-status-group">
                <AnnouncementStatusBadge item={item} />
                <span className="ann-version-tag">版本 v{item.aggregate_version}</span>
                <span className="ann-org-tag">{item.organization_name || `组织 #${item.organization_id}`}</span>
              </div>

              <div className="ann-detail-buttons">
                {editable && (
                  <Button asChild variant="outline">
                    <Link to={`/announcements/${item.id}/edit`}>
                      <Pencil size={14} aria-hidden="true" />
                      编辑公告
                    </Link>
                  </Button>
                )}

                {effectiveStatus === 'draft' && (
                  <>
                    <Button
                      type="button"
                      disabled={busy}
                      onClick={() => setConfirmAction({ kind: 'publish', immediate: false })}
                    >
                      <Send size={14} aria-hidden="true" />
                      {draftHasFutureSchedule ? '按计划发布' : '发布公告'}
                    </Button>
                    {draftHasFutureSchedule && (
                      <Button
                        type="button"
                        variant="outline"
                        disabled={busy}
                        onClick={() => setConfirmAction({ kind: 'publish', immediate: true })}
                      >
                        忽略定时立即发布
                      </Button>
                    )}
                    <Button
                      type="button"
                      variant="destructive"
                      disabled={busy}
                      onClick={() => setConfirmAction({ kind: 'delete' })}
                    >
                      <Trash2 size={14} aria-hidden="true" />
                      删除草稿
                    </Button>
                  </>
                )}

                {effectiveStatus === 'scheduled' && (
                  <>
                    <Button
                      type="button"
                      disabled={busy}
                      onClick={() => setConfirmAction({ kind: 'publish', immediate: true })}
                    >
                      <Send size={14} aria-hidden="true" />
                      立即发布
                    </Button>
                    <Button
                      type="button"
                      variant="outline"
                      disabled={busy}
                      onClick={() => void handleUnschedule()}
                    >
                      <Undo2 size={14} aria-hidden="true" />
                      退回草稿
                    </Button>
                  </>
                )}

                {revocable && (
                  <Button
                    type="button"
                    variant="destructive"
                    disabled={busy}
                    onClick={() => setConfirmAction({ kind: 'revoke' })}
                  >
                    <ShieldAlert size={14} aria-hidden="true" />
                    撤销公告
                  </Button>
                )}
              </div>
            </Card>

            {effectiveStatus === 'scheduled' && (
              <div className="ann-schedule-note" role="status">
                <CalendarClock size={16} aria-hidden="true" />
                <span>
                  定时待发中（计划时间：{formatAbsoluteMessageTime(item.publish_at)}）。系统后台维护任务约每小时扫描一次自动发布，非精确到分钟生效；如需立即生效，可点击「立即发布」。
                </span>
              </div>
            )}

            {(effectiveStatus === 'expired' || effectiveStatus === 'revoked') && (
              <div className="ann-terminal-note" role="status">
                <Clock size={16} aria-hidden="true" />
                <span>
                  {effectiveStatus === 'revoked'
                    ? `本公告已于 ${formatAbsoluteMessageTime(item.revoked_at)} 撤销，属于只读终态。收件人端已隐藏正文与附件，管理端保留完整正文与附件供审计复核。`
                    : `本公告已过期（过期时间：${formatAbsoluteMessageTime(item.expires_at)}），属于只读终态，不可再编辑或撤销。管理端仍保留完整正文与附件供复核。`}
                </span>
              </div>
            )}

            {/* Metadata & Audience */}
            <Card className="mg-card ann-meta-card">
              <dl className="mg-summary">
                <div>
                  <dt>所属组织</dt>
                  <dd>{item.organization_name || `组织 #${item.organization_id}`}</dd>
                </div>
                <div>
                  <dt>公告分类</dt>
                  <dd>
                    {item.category_name || `分类 #${item.category_id}`}
                    {item.category_code && <> · <code className="ann-code-inline">{item.category_code}</code></>}
                  </dd>
                </div>
                <div>
                  <dt>发布者</dt>
                  <dd>{item.sender_name || `用户 #${item.sender_id}`}</dd>
                </div>
                <div>
                  <dt>发布时间</dt>
                  <dd>{formatAbsoluteMessageTime(item.publish_at)}</dd>
                </div>
                <div>
                  <dt>过期时间</dt>
                  <dd>{item.expires_at ? formatAbsoluteMessageTime(item.expires_at) : '长期有效'}</dd>
                </div>
                {item.revoked_at && (
                  <div>
                    <dt>撤销时间</dt>
                    <dd>{formatAbsoluteMessageTime(item.revoked_at)}</dd>
                  </div>
                )}
                <div>
                  <dt>批次标识（logical_id）</dt>
                  <dd className="ann-logical-cell">
                    <code>{item.logical_id}</code>
                    <Link
                      to={`/announcements?logical_id=${encodeURIComponent(item.logical_id)}`}
                      className="ann-inline-link"
                    >
                      列表查看同批次
                    </Link>
                  </dd>
                </div>
              </dl>

              <div className="ann-audience-block">
                <h3>目标受众规则</h3>
                {(item.audiences?.length ?? 0) === 0 ? (
                  <p className="ann-muted-note">暂无受众记录</p>
                ) : (
                  <ul className="ann-audience-tags">
                    {item.audiences!.map((rule, index) => (
                      <li key={`${rule.organization_id}-${rule.type}-${rule.role_id ?? index}`} className="ann-audience-tag">
                        {formatAudienceLabel(rule, item.organization_name)}
                      </li>
                    ))}
                  </ul>
                )}
              </div>

              {siblings.length > 1 && (
                <div className="ann-siblings-block">
                  <h3>同批次兄弟副本（共 {siblings.length} 个组织）</h3>
                  <div className="ann-siblings-list">
                    {siblings.map(sibling => (
                      <Link
                        key={sibling.id}
                        to={`/announcements/${sibling.id}`}
                        className={`ann-sibling-pill ${sibling.id === item.id ? 'is-current' : ''}`}
                        aria-current={sibling.id === item.id ? 'page' : undefined}
                      >
                        <span>{sibling.organization_name || `组织 #${sibling.organization_id}`}</span>
                        <AnnouncementStatusBadge item={sibling} />
                      </Link>
                    ))}
                  </div>
                </div>
              )}
            </Card>

            {/* Full Content Review */}
            <Card className="mg-card ann-body-card">
              <div className="ann-body-head">
                <h2>公告正文</h2>
                <span className="ann-muted-note">管理端全状态完整视图</span>
              </div>
              <div
                className="msg-prose ann-detail-body"
                dangerouslySetInnerHTML={{ __html: safeBodyHtml }}
              />
              {(item.image_ids?.length ?? 0) > 0 && (
                <MessageAttachments
                  messageId={item.id}
                  imageIds={item.image_ids!}
                  imageUrlBuilder={api.adminAnnouncements.imageUrl}
                />
              )}
            </Card>
          </div>
        )
      )}

      <Confirm
        open={Boolean(confirmAction)}
        onOpenChange={open => { if (!open && !busy) setConfirmAction(null); }}
        title={
          confirmAction?.kind === 'delete'
            ? '确认删除草稿副本？'
            : confirmAction?.kind === 'revoke'
              ? '确认撤销通知公告？'
              : confirmAction?.kind === 'publish' && confirmAction.immediate
                ? '确认立即发布公告？'
                : '确认发布草稿公告？'
        }
        label={
          confirmAction?.kind === 'delete'
            ? '确认删除'
            : confirmAction?.kind === 'revoke'
              ? '确认撤销'
              : '确认发布'
        }
        busy={busy}
        onConfirm={() => void handleConfirm()}
      >
        {confirmAction?.kind === 'delete' && item && (
          <p>
            仅删除草稿副本「{item.title}」（{item.organization_name || `组织 #${item.organization_id}`}），不影响同批次的其他组织副本。删除后无法恢复。
          </p>
        )}
        {confirmAction?.kind === 'revoke' && item && (
          <p>
            撤销后，收件人端将立即隐藏公告「{item.title}」的正文与附件且不可恢复。是否确认撤销？
          </p>
        )}
        {confirmAction?.kind === 'publish' && item && (
          <p>
            {confirmAction.immediate
              ? `将忽略原定定时计划，立即发布「${item.title}」并向在线收件人推送。`
              : draftHasFutureSchedule
                ? `该草稿设置了未来发布时间（${formatAbsoluteMessageTime(item.publish_at)}），确认后将进入「定时待发」状态（随约每小时一次的后台维护任务自动生效）。`
                : `确认立即发布「${item.title}」并向目标收件人展示？`}
          </p>
        )}
      </Confirm>
    </section>
  );
}

interface EditFormSnapshot {
  categoryCode: string;
  title: string;
  markdown: string;
  audienceType: 'all' | 'organization' | 'role';
  roleIds: number[];
  publishAtLocal: string;
  expiresAtLocal: string;
}

function buildEditSnapshot(detail: AdminAnnouncement): EditFormSnapshot {
  const rules = detail.audiences ?? [];
  let audienceType: 'all' | 'organization' | 'role' = 'organization';
  let roleIds: number[] = [];

  if (rules.some(rule => rule.type === 'all')) {
    audienceType = 'all';
  } else if (rules.some(rule => rule.type === 'role')) {
    audienceType = 'role';
    roleIds = Array.from(new Set(rules.filter(r => r.type === 'role' && r.role_id).map(r => r.role_id!))).sort((a, b) => a - b);
  }

  return {
    categoryCode: detail.category_code ?? '',
    title: detail.title,
    markdown: htmlToAnnouncementMarkdown(detail.body_html),
    audienceType,
    roleIds,
    publishAtLocal: toLocalDateTimeInput(detail.publish_at),
    expiresAtLocal: toLocalDateTimeInput(detail.expires_at),
  };
}

function snapshotsEqual(a: EditFormSnapshot, b: EditFormSnapshot): boolean {
  return (
    a.categoryCode === b.categoryCode
    && a.title === b.title
    && a.markdown === b.markdown
    && a.audienceType === b.audienceType
    && a.publishAtLocal === b.publishAtLocal
    && a.expiresAtLocal === b.expiresAtLocal
    && a.roleIds.length === b.roleIds.length
    && a.roleIds.every((id, index) => id === b.roleIds[index])
  );
}

export function AnnouncementEditPage() {
  const id = useObjectId();
  const savedNav = useSavedNavigation(id ? `/announcements/${id}` : '/announcements');
  const [reloadTick, setReloadTick] = useState(0);

  const detailResource = useResource<AdminAnnouncement>(
    id ? `admin-announcement-edit:${id}:r=${reloadTick}` : 'admin-announcement-edit:invalid',
    () => (id ? api.adminAnnouncements.get(id) : Promise.reject(new ApiError(400, 'HTTP_REQUEST_INVALID', 'Invalid ID'))),
  );
  const optionsResource = useResource<AnnouncementOptions>(
    'admin-announcement-options',
    () => api.adminAnnouncements.options(),
  );

  const [baseline, setBaseline] = useState<EditFormSnapshot | null>(null);
  const [form, setForm] = useState<EditFormSnapshot | null>(null);
  const [pendingImages, setPendingImages] = useState<PendingUploadedImage[]>([]);
  const [submitting, setSubmitting] = useState(false);
  const [validationError, setValidationError] = useState('');
  const [submitError, setSubmitError] = useState<unknown>(null);
  const [conflictAlert, setConflictAlert] = useState(false);

  const pendingImagesRef = useRef(pendingImages);
  pendingImagesRef.current = pendingImages;
  useEffect(() => () => {
    for (const item of pendingImagesRef.current) {
      URL.revokeObjectURL(item.previewUrl);
    }
  }, []);

  const detail = detailResource.data;
  const options = optionsResource.data;

  useEffect(() => {
    if (!detail) return;
    const initial = buildEditSnapshot(detail);
    setBaseline(initial);
    setForm(initial);
    setValidationError('');
    setSubmitError(null);
    setConflictAlert(false);
    setPendingImages(current => {
      for (const item of current) URL.revokeObjectURL(item.previewUrl);
      return [];
    });
  }, [detail]);

  const orgCategories = useMemo(() => {
    if (!detail || !options) return [];
    return options.categories.filter(cat => cat.organization_id === detail.organization_id && cat.enabled);
  }, [detail, options]);

  const contentIssues = useMemo(
    () => (form ? validateAnnouncementMarkdown(form.title, form.markdown) : []),
    [form],
  );

  const dirty = Boolean(
    form && baseline && (!snapshotsEqual(form, baseline) || pendingImages.length > 0),
  );

  if (!id) {
    return (
      <section className="management-page">
        <Notice title="公告编号无效">无法识别要编辑的公告地址。</Notice>
      </section>
    );
  }

  const effectiveStatus = detail ? getEffectiveAnnouncementStatus(detail) : null;
  const editable = detail ? isAnnouncementEditable(detail) : false;
  const canKeepAllUsers = Boolean(options?.all_organizations);
  const isOriginalAllUsers = Boolean(detail?.audiences?.some(rule => rule.type === 'all'));

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();
    if (!detail || !form) return;
    setValidationError('');
    setSubmitError(null);
    setConflictAlert(false);

    if (form.audienceType === 'all' && !canKeepAllUsers) {
      setValidationError('当前账号无全体用户发布范围，请将受众切换为本组织全部成员或本组织指定角色。');
      return;
    }

    const targets: DynamicAudienceTargetInput[] = [];
    if (form.audienceType === 'organization') {
      targets.push({ organization_id: detail.organization_id, type: 'organization' });
    } else if (form.audienceType === 'role') {
      if (form.roleIds.length === 0) {
        setValidationError('按角色发送时，请至少选择一个角色。');
        return;
      }
      for (const roleId of form.roleIds) {
        targets.push({ organization_id: detail.organization_id, type: 'role', role_id: roleId });
      }
    }

    const blockingIssues = contentIssues.filter(issue => issue.severity === 'error');
    if (blockingIssues.length > 0) {
      setValidationError(blockingIssues[0].message);
      return;
    }

    const nowMs = Date.now();
    const publishAtIso = fromLocalDateTimeInput(form.publishAtLocal);
    const expiresAtIso = fromLocalDateTimeInput(form.expiresAtLocal);

    if (detail.status === 'scheduled') {
      if (!publishAtIso) {
        setValidationError('定时待发公告必须保留有效的未来计划发布时间。');
        return;
      }
      if (Date.parse(publishAtIso) <= nowMs) {
        setValidationError('计划发布时间必须晚于当前时间。');
        return;
      }
    }

    if (expiresAtIso) {
      const expMs = Date.parse(expiresAtIso);
      if (expMs <= nowMs) {
        setValidationError('过期时间必须晚于当前时间。');
        return;
      }
      const effectivePubMs = detail.status === 'published'
        ? (detail.publish_at ? Date.parse(detail.publish_at) : NaN)
        : (publishAtIso ? Date.parse(publishAtIso) : NaN);
      if (Number.isFinite(effectivePubMs) && expMs <= effectivePubMs) {
        setValidationError('过期时间必须晚于发布时间。');
        return;
      }
    }

    const expiredPending = pendingImages.find(item => formatRemainingTtl(item.expiresAt, nowMs).expired);
    if (expiredPending) {
      setValidationError(`临时图片「${expiredPending.name}」已超过 15 分钟未绑定有效期，请先移除并重新上传。`);
      return;
    }

    setSubmitting(true);
    try {
      const categoryChanged = Boolean(form.categoryCode && form.categoryCode !== (detail.category_code ?? ''));
      await api.adminAnnouncements.update(detail.id, {
        category_code: categoryChanged ? form.categoryCode : undefined,
        title: form.title.trim(),
        markdown: form.markdown,
        targets: form.audienceType === 'all' ? [] : targets,
        all_users: form.audienceType === 'all' || undefined,
        publish_at: detail.status === 'published' ? undefined : (publishAtIso ?? null),
        expires_at: expiresAtIso ?? null,
        image_ids: pendingImages.length > 0 ? pendingImages.map(item => item.id) : undefined,
      });

      savedNav.finish(
        `/announcements/${detail.id}`,
        detail.status === 'published'
          ? '公告修订已保存，在线收件人将收到实时修订通知。'
          : '公告修改已保存。',
      );
    } catch (reason) {
      if (reason instanceof ApiError && reason.errorCode === 'MSG_STATE_CONFLICT') {
        setConflictAlert(true);
      } else {
        setSubmitError(reason);
      }
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <section className="management-page">
      <UnsavedGuard dirty={!savedNav.saved && dirty} busy={submitting} />

      <PageHeading
        eyebrow={`消息中心 · 编辑公告 #${id}`}
        title={detail ? `编辑：${detail.title}` : `编辑公告 #${id}`}
        intro="编辑操作仅作用于当前组织副本，不会改动同批次的其他组织副本；正文已由服务端清洗 HTML 还原为可编辑 Markdown。"
        actions={
          <Button asChild variant="outline">
            <Link to={`/announcements/${id}`}>
              <ArrowLeft size={15} aria-hidden="true" />
              返回详情
            </Link>
          </Button>
        }
      />

      {conflictAlert && (
        <div className="mg-warning ann-conflict-banner" role="alert">
          <p>该公告副本的状态或版本已被其他操作更新（409 冲突），为避免覆盖他人修改，请重新加载最新数据。</p>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => setReloadTick(v => v + 1)}
          >
            重新加载最新副本
          </Button>
        </div>
      )}

      <ResourceState
        loading={(detailResource.loading || optionsResource.loading) && !detail}
        error={detailResource.error ?? optionsResource.error}
        reload={() => { detailResource.reload(); optionsResource.reload(); }}
      />

      {!(detailResource.error ?? optionsResource.error) && !((detailResource.loading || optionsResource.loading) && !detail) && (
        !detail || !effectiveStatus ? (
          <Notice title="找不到该公告副本">
            公告可能已被删除或不在当前管辖组织范围内。
          </Notice>
        ) : !editable ? (
          <Notice title="当前公告不可编辑">
            <p>该公告副本处于「{STATUS_META[effectiveStatus].label}」只读终态，无法修改内容或受众。</p>
            <div className="mg-inline-actions">
              <Button asChild variant="outline">
                <Link to={`/announcements/${detail.id}`}>返回公告详情</Link>
              </Button>
            </div>
          </Notice>
        ) : options && form && (
          <form className="ann-editor-form" onSubmit={event => void handleSubmit(event)}>
            {/* 1. 本组织受众 */}
            <Card className="mg-card ann-section-card">
              <div className="ann-section-head">
                <span className="ann-step-num">1</span>
                <div>
                  <h2>本组织受众目标（{detail.organization_name || `组织 #${detail.organization_id}`}）</h2>
                  <p>编辑受众严格限定在当前副本所属组织内，不可迁移至其他组织。</p>
                </div>
              </div>

              <div className="ann-mode-row" role="radiogroup" aria-label="本组织受众模式">
                {(canKeepAllUsers && (isOriginalAllUsers || form.audienceType === 'all')) && (
                  <label className={`ann-radio-card ${form.audienceType === 'all' ? 'is-selected' : ''}`}>
                    <input
                      type="radio"
                      name="edit-audience"
                      value="all"
                      checked={form.audienceType === 'all'}
                      disabled={submitting}
                      onChange={() => setForm(current => (current ? { ...current, audienceType: 'all', roleIds: [] } : current))}
                    />
                    <div>
                      <strong>保留全体用户受众</strong>
                      <small>仅更新当前组织副本的全员受众规则，不影响其他组织副本</small>
                    </div>
                  </label>
                )}

                <label className={`ann-radio-card ${form.audienceType === 'organization' ? 'is-selected' : ''}`}>
                  <input
                    type="radio"
                    name="edit-audience"
                    value="organization"
                    checked={form.audienceType === 'organization'}
                    disabled={submitting}
                    onChange={() => setForm(current => (current ? { ...current, audienceType: 'organization', roleIds: [] } : current))}
                  />
                  <div>
                    <strong>本组织全部成员</strong>
                    <small>向「{detail.organization_name || `组织 #${detail.organization_id}`}」全部成员展示</small>
                  </div>
                </label>

                <label className={`ann-radio-card ${form.audienceType === 'role' ? 'is-selected' : ''}`}>
                  <input
                    type="radio"
                    name="edit-audience"
                    value="role"
                    checked={form.audienceType === 'role'}
                    disabled={submitting}
                    onChange={() => setForm(current => (current ? { ...current, audienceType: 'role' } : current))}
                  />
                  <div>
                    <strong>本组织指定角色</strong>
                    <small>仅向本组织中拥有所选角色的成员展示</small>
                  </div>
                </label>
              </div>

              {!canKeepAllUsers && isOriginalAllUsers && form.audienceType === 'all' && (
                <div className="mg-warning" role="alert">
                  <p>
                    该副本原为全员公告，当前账号不具备全体组织权限，保存前请切换为「本组织全部成员」或「本组织指定角色」。
                  </p>
                </div>
              )}

              {form.audienceType === 'role' && (
                <div className="ann-role-grid" aria-label="选择目标角色">
                  {options.roles.map(role => {
                    const checked = form.roleIds.includes(role.id);
                    return (
                      <label key={role.id} className="ann-role-chip">
                        <Checkbox
                          checked={checked}
                          disabled={submitting}
                          onCheckedChange={value => {
                            setForm(current => {
                              if (!current) return current;
                              const nextRoleIds = value === true
                                ? Array.from(new Set([...current.roleIds, role.id])).sort((a, b) => a - b)
                                : current.roleIds.filter(rid => rid !== role.id);
                              return { ...current, roleIds: nextRoleIds };
                            });
                          }}
                        />
                        <span>{role.name}</span>
                      </label>
                    );
                  })}
                </div>
              )}
            </Card>

            {/* 2. 公告分类 */}
            <Card className="mg-card ann-section-card">
              <div className="ann-section-head">
                <span className="ann-step-num">2</span>
                <div>
                  <h2>公告分类</h2>
                  <p>仅展示「{detail.organization_name || `组织 #${detail.organization_id}`}」下的已启用分类。</p>
                </div>
              </div>

              <label className="ann-form-field ann-category-select-wrap">
                <span>所属分类</span>
                <select
                  aria-label="所属分类"
                  disabled={submitting}
                  value={form.categoryCode}
                  onChange={event => setForm(current => (current ? { ...current, categoryCode: event.target.value } : current))}
                >
                  {detail.category_code && !orgCategories.some(cat => cat.code === detail.category_code) && (
                    <option value={detail.category_code}>
                      保持原分类：{detail.category_name || detail.category_code}（当前已停用）
                    </option>
                  )}
                  {orgCategories.map(cat => (
                    <option key={cat.id} value={cat.code}>
                      {cat.name}（{cat.code}）
                    </option>
                  ))}
                </select>
              </label>
            </Card>

            {/* 3. 标题与正文 */}
            <Card className="mg-card ann-section-card">
              <div className="ann-section-head">
                <span className="ann-step-num">3</span>
                <div>
                  <h2>标题与正文</h2>
                  <p>已将清洗后的 HTML 正文还原为 Markdown，右侧可对照实时渲染效果。</p>
                </div>
              </div>

              <label className="ann-form-field">
                <div className="ann-label-row">
                  <span>公告标题</span>
                  <span className={`ann-md-counter ${countRunes(form.title) > MAX_ANNOUNCEMENT_TITLE_RUNES ? 'is-over' : ''}`}>
                    {countRunes(form.title)} / {MAX_ANNOUNCEMENT_TITLE_RUNES}
                  </span>
                </div>
                <Input
                  value={form.title}
                  required
                  disabled={submitting}
                  onChange={event => setForm(current => (current ? { ...current, title: event.target.value } : current))}
                />
              </label>

              <div className="ann-form-field">
                <label htmlFor="ann-edit-markdown">公告正文（Markdown）</label>
                <AnnouncementMarkdownEditor
                  id="ann-edit-markdown"
                  value={form.markdown}
                  onChange={value => setForm(current => (current ? { ...current, markdown: value } : current))}
                  disabled={submitting}
                  issues={contentIssues}
                />
              </div>
            </Card>

            {/* 4. 时间设置 */}
            <Card className="mg-card ann-section-card">
              <div className="ann-section-head">
                <span className="ann-step-num">4</span>
                <div>
                  <h2>发布时间与有效期</h2>
                  <p>
                    {detail.status === 'published'
                      ? '已发布公告的发布时间不可修改；你可以延长或清空过期时间。'
                      : detail.status === 'scheduled'
                        ? '定时待发公告必须保持有效的未来发布时间；若需取消定时，请在详情页点击「退回草稿」。'
                        : '草稿状态可自由调整或清空计划发布时间与过期时间。'}
                  </p>
                </div>
              </div>

              {detail.status === 'scheduled' && (
                <div className="ann-schedule-note" role="status">
                  <CalendarClock size={16} aria-hidden="true" />
                  <span>
                    定时发布随后台维护任务（约每小时）自动生效，非精确到分钟发布。
                  </span>
                </div>
              )}

              <div className="ann-form-row-two">
                {detail.status === 'published' ? (
                  <label className="ann-form-field">
                    <span>发布时间（只读）</span>
                    <Input value={formatAbsoluteMessageTime(detail.publish_at)} readOnly disabled />
                  </label>
                ) : (
                  <label className="ann-form-field">
                    <span>
                      计划发布时间{detail.status === 'scheduled' ? '（必填，须晚于当前时间）' : '（可选，清空即取消定时）'}
                    </span>
                    <Input
                      type="datetime-local"
                      value={form.publishAtLocal}
                      required={detail.status === 'scheduled'}
                      disabled={submitting}
                      onChange={event => setForm(current => (current ? { ...current, publishAtLocal: event.target.value } : current))}
                    />
                  </label>
                )}

                <label className="ann-form-field">
                  <span>过期时间（可选，留空表示长期有效）</span>
                  <Input
                    type="datetime-local"
                    value={form.expiresAtLocal}
                    disabled={submitting}
                    onChange={event => setForm(current => (current ? { ...current, expiresAtLocal: event.target.value } : current))}
                  />
                </label>
              </div>
            </Card>

            {/* 5. 附件图片（只追加） */}
            <Card className="mg-card ann-section-card">
              <div className="ann-section-head">
                <span className="ann-step-num">5</span>
                <div>
                  <h2>附件图片（历史保留 · 支持追加）</h2>
                  <p>已绑定的历史附件图片只读保留；新上传的临时图片将在保存后追加绑定到本条公告。</p>
                </div>
              </div>

              <AnnouncementImageUploader
                boundMessageId={detail.id}
                boundImageIds={detail.image_ids}
                pendingImages={pendingImages}
                onPendingChange={setPendingImages}
                disabled={submitting}
              />
            </Card>

            {validationError && (
              <div className="mg-error" role="alert">
                <p>{validationError}</p>
              </div>
            )}
            <ErrorNotice error={submitError} />

            <div className="mg-edit-footer ann-submit-footer">
              <Button asChild variant="outline">
                <Link to={`/announcements/${detail.id}`}>取消</Link>
              </Button>
              <Button type="submit" disabled={submitting}>
                {submitting ? '正在保存…' : detail.status === 'published' ? '保存修订并同步收件人' : '保存修改'}
              </Button>
            </div>
          </form>
        )
      )}
    </section>
  );
}
