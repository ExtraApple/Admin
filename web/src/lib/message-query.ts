import type { UserMessageCategory, UserMessageQuery } from './models';

export const MESSAGE_PAGE_SIZE = 20;
export const MESSAGE_RETENTION_LIMIT = 100;

export type MessageReadFilter = 'all' | 'unread' | 'read';

export interface MessageInboxQueryState {
  read: MessageReadFilter;
  categoryId: number;
  keyword: string;
  page: number;
}

export function parseMessageInboxQuery(search: string | URLSearchParams): MessageInboxQueryState {
  const params = typeof search === 'string'
    ? new URLSearchParams(search.startsWith('?') ? search.slice(1) : search)
    : new URLSearchParams(search);

  const rawRead = params.get('read');
  const read: MessageReadFilter = rawRead === 'false' ? 'unread' : rawRead === 'true' ? 'read' : 'all';

  const rawCategory = params.get('category_id') ?? '';
  const categoryId = /^[1-9]\d*$/.test(rawCategory) ? Number(rawCategory) : 0;

  const keyword = (params.get('keyword') ?? '').trim();

  const rawPage = params.get('page') ?? '';
  const parsedPage = /^[1-9]\d*$/.test(rawPage) ? Number(rawPage) : 1;
  const page = Number.isSafeInteger(parsedPage) && parsedPage > 0 ? parsedPage : 1;

  return { read, categoryId, keyword, page };
}

export function serializeMessageInboxQuery(state: Partial<MessageInboxQueryState>): URLSearchParams {
  const params = new URLSearchParams();
  if (state.read === 'unread') params.set('read', 'false');
  else if (state.read === 'read') params.set('read', 'true');

  if (state.categoryId && Number.isSafeInteger(state.categoryId) && state.categoryId > 0) {
    params.set('category_id', String(state.categoryId));
  }
  const keyword = state.keyword?.trim() ?? '';
  if (keyword) params.set('keyword', keyword);

  if (state.page && Number.isSafeInteger(state.page) && state.page > 1) {
    params.set('page', String(state.page));
  }
  return params;
}

export function toApiMessageQuery(state: MessageInboxQueryState, size = MESSAGE_PAGE_SIZE): UserMessageQuery {
  return {
    page: state.page,
    size,
    read: state.read === 'unread' ? false : state.read === 'read' ? true : undefined,
    category_id: state.categoryId > 0 ? state.categoryId : undefined,
    keyword: state.keyword || undefined,
  };
}

export function parseMessageRouteId(raw?: string): number | null {
  if (!raw || !/^[1-9]\d*$/.test(raw)) return null;
  const parsed = Number(raw);
  return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : null;
}

export function hasCrossOrganizationCategories(categories: readonly UserMessageCategory[]): boolean {
  const orgIds = new Set<number>();
  const names = new Set<string>();
  let duplicateName = false;
  for (const category of categories) {
    orgIds.add(category.organization_id);
    if (names.has(category.name)) duplicateName = true;
    names.add(category.name);
  }
  return orgIds.size > 1 || duplicateName;
}

export function formatCategoryOptionLabel(category: UserMessageCategory, includeOrganization: boolean): string {
  const base = includeOrganization && category.organization_name
    ? `${category.name} · ${category.organization_name}`
    : category.name;
  return category.enabled ? base : `${base}（已停用）`;
}

function pad2(value: number): string {
  return String(value).padStart(2, '0');
}

export function formatAbsoluteMessageTime(iso?: string): string {
  if (!iso) return '—';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '—';
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())} ${pad2(date.getHours())}:${pad2(date.getMinutes())}`;
}

export function formatRelativeMessageTime(iso?: string, nowMs: number = Date.now()): string {
  if (!iso) return '—';
  const date = new Date(iso);
  const ts = date.getTime();
  if (Number.isNaN(ts)) return '—';

  const diffMs = nowMs - ts;
  if (diffMs < 60_000 && diffMs >= -60_000) return '刚刚';
  if (diffMs >= 60_000 && diffMs < 3_600_000) return `${Math.floor(diffMs / 60_000)} 分钟前`;
  if (diffMs >= 3_600_000 && diffMs < 86_400_000) return `${Math.floor(diffMs / 3_600_000)} 小时前`;

  const now = new Date(nowMs);
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1);
  if (
    date.getFullYear() === yesterday.getFullYear()
    && date.getMonth() === yesterday.getMonth()
    && date.getDate() === yesterday.getDate()
  ) {
    return `昨天 ${pad2(date.getHours())}:${pad2(date.getMinutes())}`;
  }
  if (date.getFullYear() === now.getFullYear()) {
    return `${pad2(date.getMonth() + 1)}-${pad2(date.getDate())} ${pad2(date.getHours())}:${pad2(date.getMinutes())}`;
  }
  return formatAbsoluteMessageTime(iso);
}
