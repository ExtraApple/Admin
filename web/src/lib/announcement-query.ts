import type {
  AdminAnnouncementQuery,
  AdminMessageCategoryQuery,
  MessageStatus,
  OrganizationOption,
  UserMessageCategory,
} from './models';

export const ADMIN_ANNOUNCEMENT_PAGE_SIZE = 20;
export const ADMIN_CATEGORY_PAGE_SIZE = 20;

const VALID_STATUSES: ReadonlySet<MessageStatus> = new Set([
  'draft',
  'scheduled',
  'published',
  'expired',
  'revoked',
]);

export interface AnnouncementListQueryState {
  status: MessageStatus | '';
  organizationId: number;
  categoryId: number;
  logicalId: string;
  keyword: string;
  page: number;
  size: number;
}

export interface MessageCategoryListQueryState {
  organizationId: number;
  enabledOnly: boolean;
  page: number;
  size: number;
}

function parsePositiveInt(raw: string | null, fallback: number): number {
  if (!raw || !/^[1-9]\d*$/.test(raw)) return fallback;
  const parsed = Number(raw);
  return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : fallback;
}

export function parseAnnouncementListQuery(search: string | URLSearchParams): AnnouncementListQueryState {
  const params = typeof search === 'string'
    ? new URLSearchParams(search.startsWith('?') ? search.slice(1) : search)
    : new URLSearchParams(search);

  const rawStatus = (params.get('status') ?? '').trim() as MessageStatus;
  const status: MessageStatus | '' = VALID_STATUSES.has(rawStatus) ? rawStatus : '';
  const organizationId = parsePositiveInt(params.get('organization_id'), 0);
  const categoryId = parsePositiveInt(params.get('category_id'), 0);
  const logicalId = (params.get('logical_id') ?? '').trim();
  const keyword = (params.get('keyword') ?? '').trim();
  const page = parsePositiveInt(params.get('page'), 1);
  const rawSize = parsePositiveInt(params.get('size'), ADMIN_ANNOUNCEMENT_PAGE_SIZE);
  const size = [10, 20, 50].includes(rawSize) ? rawSize : ADMIN_ANNOUNCEMENT_PAGE_SIZE;

  return { status, organizationId, categoryId, logicalId, keyword, page, size };
}

export function serializeAnnouncementListQuery(state: Partial<AnnouncementListQueryState>): URLSearchParams {
  const params = new URLSearchParams();
  if (state.status && VALID_STATUSES.has(state.status)) params.set('status', state.status);
  if (state.organizationId && state.organizationId > 0) params.set('organization_id', String(state.organizationId));
  if (state.categoryId && state.categoryId > 0) params.set('category_id', String(state.categoryId));
  const logicalId = state.logicalId?.trim() ?? '';
  if (logicalId) params.set('logical_id', logicalId);
  const keyword = state.keyword?.trim() ?? '';
  if (keyword) params.set('keyword', keyword);
  if (state.page && state.page > 1) params.set('page', String(state.page));
  if (state.size && state.size !== ADMIN_ANNOUNCEMENT_PAGE_SIZE && [10, 20, 50].includes(state.size)) {
    params.set('size', String(state.size));
  }
  return params;
}

export function toApiAnnouncementQuery(state: AnnouncementListQueryState): AdminAnnouncementQuery {
  return {
    page: state.page,
    size: state.size,
    status: state.status || undefined,
    organization_id: state.organizationId > 0 ? state.organizationId : undefined,
    category_id: state.categoryId > 0 ? state.categoryId : undefined,
    logical_id: state.logicalId || undefined,
    keyword: state.keyword || undefined,
  };
}

export function parseMessageCategoryListQuery(search: string | URLSearchParams): MessageCategoryListQueryState {
  const params = typeof search === 'string'
    ? new URLSearchParams(search.startsWith('?') ? search.slice(1) : search)
    : new URLSearchParams(search);

  const organizationId = parsePositiveInt(params.get('organization_id'), 0);
  const enabledOnly = params.get('enabled_only') === 'true';
  const page = parsePositiveInt(params.get('page'), 1);
  const rawSize = parsePositiveInt(params.get('size'), ADMIN_CATEGORY_PAGE_SIZE);
  const size = [10, 20, 50].includes(rawSize) ? rawSize : ADMIN_CATEGORY_PAGE_SIZE;

  return { organizationId, enabledOnly, page, size };
}

export function serializeMessageCategoryListQuery(state: Partial<MessageCategoryListQueryState>): URLSearchParams {
  const params = new URLSearchParams();
  if (state.organizationId && state.organizationId > 0) params.set('organization_id', String(state.organizationId));
  if (state.enabledOnly) params.set('enabled_only', 'true');
  if (state.page && state.page > 1) params.set('page', String(state.page));
  if (state.size && state.size !== ADMIN_CATEGORY_PAGE_SIZE && [10, 20, 50].includes(state.size)) {
    params.set('size', String(state.size));
  }
  return params;
}

export function toApiMessageCategoryQuery(state: MessageCategoryListQueryState): AdminMessageCategoryQuery {
  return {
    page: state.page,
    size: state.size,
    organization_id: state.organizationId > 0 ? state.organizationId : undefined,
    enabled_only: state.enabledOnly || undefined,
  };
}

export interface SharedCategoryOption {
  code: string;
  name: string;
  sort: number;
}

export interface PartialCategoryGap {
  code: string;
  name: string;
  presentOrgIds: number[];
  missingOrgIds: number[];
}

export interface CategoryIntersectionResult {
  targetOrgIds: number[];
  shared: SharedCategoryOption[];
  partialGaps: PartialCategoryGap[];
  emptyCategoryOrgIds: number[];
}

/**
 * Computes enabled category codes shared by ALL selected target organizations,
 * plus partial coverage gaps so administrators can see which organizations still
 * need a matching category code created.
 */
export function computeCategoryCodeIntersection(
  targetOrgIds: readonly number[],
  categories: readonly UserMessageCategory[],
): CategoryIntersectionResult {
  const uniqueTargets = Array.from(new Set(targetOrgIds.filter(id => id > 0)));
  if (uniqueTargets.length === 0) {
    return { targetOrgIds: [], shared: [], partialGaps: [], emptyCategoryOrgIds: [] };
  }
  const targetSet = new Set(uniqueTargets);
  const codesByOrg = new Map<number, Map<string, UserMessageCategory>>();
  for (const orgId of uniqueTargets) {
    codesByOrg.set(orgId, new Map());
  }

  const allCodeMeta = new Map<string, { name: string; sort: number }>();
  for (const category of categories) {
    if (!category.enabled || !targetSet.has(category.organization_id)) continue;
    codesByOrg.get(category.organization_id)!.set(category.code, category);
    const existing = allCodeMeta.get(category.code);
    if (!existing || category.sort < existing.sort) {
      allCodeMeta.set(category.code, { name: category.name, sort: category.sort });
    }
  }

  const emptyCategoryOrgIds = uniqueTargets.filter(orgId => (codesByOrg.get(orgId)?.size ?? 0) === 0);
  const shared: SharedCategoryOption[] = [];
  const partialGaps: PartialCategoryGap[] = [];

  for (const [code, meta] of allCodeMeta.entries()) {
    const presentOrgIds: number[] = [];
    const missingOrgIds: number[] = [];
    for (const orgId of uniqueTargets) {
      if (codesByOrg.get(orgId)?.has(code)) presentOrgIds.push(orgId);
      else missingOrgIds.push(orgId);
    }
    if (missingOrgIds.length === 0) {
      shared.push({ code, name: meta.name, sort: meta.sort });
    } else {
      partialGaps.push({ code, name: meta.name, presentOrgIds, missingOrgIds });
    }
  }

  shared.sort((a, b) => a.sort - b.sort || a.code.localeCompare(b.code));
  partialGaps.sort((a, b) => a.missingOrgIds.length - b.missingOrgIds.length || a.code.localeCompare(b.code));

  return { targetOrgIds: uniqueTargets, shared, partialGaps, emptyCategoryOrgIds };
}

export function formatOrgOptionHierarchy(organizations: readonly OrganizationOption[]): Array<OrganizationOption & { depth: number; displayLabel: string }> {
  const byId = new Map(organizations.map(org => [org.id, org]));
  const depthOf = (org: OrganizationOption): number => {
    let depth = 0;
    let cursor = org.parent_id;
    const seen = new Set<number>([org.id]);
    while (cursor && byId.has(cursor) && !seen.has(cursor)) {
      seen.add(cursor);
      depth += 1;
      cursor = byId.get(cursor)!.parent_id;
    }
    return depth;
  };
  return organizations.map(org => {
    const depth = depthOf(org);
    return {
      ...org,
      depth,
      displayLabel: `${depth > 0 ? `${'└ '.padStart(depth * 2 + 2, '　')}` : ''}${org.name}`,
    };
  });
}

function pad2(value: number): string {
  return String(value).padStart(2, '0');
}

export function toLocalDateTimeInput(iso?: string | null): string {
  if (!iso) return '';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '';
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}T${pad2(date.getHours())}:${pad2(date.getMinutes())}`;
}

export function fromLocalDateTimeInput(value: string): string | undefined {
  const trimmed = value.trim();
  if (!trimmed) return undefined;
  const date = new Date(trimmed);
  if (Number.isNaN(date.getTime())) return undefined;
  return date.toISOString();
}
