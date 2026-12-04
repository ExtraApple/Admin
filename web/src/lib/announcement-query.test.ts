import { describe, expect, it } from 'vitest';
import type { OrganizationOption, UserMessageCategory } from './models';
import {
  computeCategoryCodeIntersection,
  formatOrgOptionHierarchy,
  fromLocalDateTimeInput,
  parseAnnouncementListQuery,
  parseMessageCategoryListQuery,
  serializeAnnouncementListQuery,
  serializeMessageCategoryListQuery,
  toApiAnnouncementQuery,
  toApiMessageCategoryQuery,
  toLocalDateTimeInput,
} from './announcement-query';

describe('announcement-query URL parsing and serialization', () => {
  it('parses, sanitizes, and round-trips announcement list queries', () => {
    const parsed = parseAnnouncementListQuery(
      '?status=scheduled&organization_id=10&category_id=3&logical_id=batch-1&keyword=升级&page=2&size=50',
    );
    expect(parsed).toEqual({
      status: 'scheduled',
      organizationId: 10,
      categoryId: 3,
      logicalId: 'batch-1',
      keyword: '升级',
      page: 2,
      size: 50,
    });
    expect(serializeAnnouncementListQuery(parsed).toString()).toBe(
      'status=scheduled&organization_id=10&category_id=3&logical_id=batch-1&keyword=%E5%8D%87%E7%BA%A7&page=2&size=50',
    );
    expect(toApiAnnouncementQuery(parsed)).toEqual({
      page: 2,
      size: 50,
      status: 'scheduled',
      organization_id: 10,
      category_id: 3,
      logical_id: 'batch-1',
      keyword: '升级',
    });

    // Invalid params fall back to defaults cleanly
    const fallback = parseAnnouncementListQuery('?status=bogus&organization_id=-1&page=0&size=999');
    expect(fallback).toEqual({
      status: '',
      organizationId: 0,
      categoryId: 0,
      logicalId: '',
      keyword: '',
      page: 1,
      size: 20,
    });
    expect(serializeAnnouncementListQuery(fallback).toString()).toBe('');
  });

  it('parses and serializes message category list queries', () => {
    const parsed = parseMessageCategoryListQuery('?organization_id=12&enabled_only=true&page=3&size=10');
    expect(parsed).toEqual({
      organizationId: 12,
      enabledOnly: true,
      page: 3,
      size: 10,
    });
    expect(serializeMessageCategoryListQuery(parsed).toString()).toBe(
      'organization_id=12&enabled_only=true&page=3&size=10',
    );
    expect(toApiMessageCategoryQuery(parsed)).toEqual({
      page: 3,
      size: 10,
      organization_id: 12,
      enabled_only: true,
    });
  });
});

describe('computeCategoryCodeIntersection', () => {
  const categories: UserMessageCategory[] = [
    { id: 1, organization_id: 10, code: 'ops', name: '运维公告', sort: 1, enabled: true },
    { id: 2, organization_id: 10, code: 'security', name: '安全通告', sort: 2, enabled: true },
    { id: 3, organization_id: 20, code: 'ops', name: '运维通知', sort: 1, enabled: true },
    { id: 4, organization_id: 20, code: 'security', name: '安全通告', sort: 2, enabled: false },
    { id: 5, organization_id: 20, code: 'hr', name: '人事公告', sort: 3, enabled: true },
  ];

  it('computes shared enabled category codes across organizations and reports partial gaps and empty orgs', () => {
    const twoOrgs = computeCategoryCodeIntersection([10, 20], categories);
    expect(twoOrgs.shared.map(item => item.code)).toEqual(['ops']);
    expect(twoOrgs.emptyCategoryOrgIds).toEqual([]);
    expect(twoOrgs.partialGaps).toEqual([
      { code: 'hr', name: '人事公告', presentOrgIds: [20], missingOrgIds: [10] },
      { code: 'security', name: '安全通告', presentOrgIds: [10], missingOrgIds: [20] },
    ]);

    // Adding an organization with zero enabled categories clears the intersection and highlights the empty org
    const threeOrgs = computeCategoryCodeIntersection([10, 20, 30], categories);
    expect(threeOrgs.shared).toEqual([]);
    expect(threeOrgs.emptyCategoryOrgIds).toEqual([30]);
    expect(threeOrgs.partialGaps.find(g => g.code === 'ops')?.missingOrgIds).toEqual([30]);
  });

  it('formats organization hierarchy indentation and converts local datetime strings', () => {
    const orgs: OrganizationOption[] = [
      { id: 1, parent_id: 0, name: '总公司', code: 'hq', sort: 1, status: 1 },
      { id: 2, parent_id: 1, name: '华东分部', code: 'east', sort: 1, status: 1 },
      { id: 3, parent_id: 2, name: '研发部', code: 'rd', sort: 1, status: 1 },
    ];
    const formatted = formatOrgOptionHierarchy(orgs);
    expect(formatted.map(o => ({ id: o.id, depth: o.depth }))).toEqual([
      { id: 1, depth: 0 },
      { id: 2, depth: 1 },
      { id: 3, depth: 2 },
    ]);
    expect(formatted[0].displayLabel).toBe('总公司');
    expect(formatted[1].displayLabel).toContain('华东分部');
    expect(formatted[2].displayLabel).toContain('研发部');

    const iso = fromLocalDateTimeInput('2026-12-10T09:30');
    expect(iso).toBeDefined();
    expect(toLocalDateTimeInput(iso)).toBe('2026-12-10T09:30');
    expect(toLocalDateTimeInput('')).toBe('');
    expect(fromLocalDateTimeInput('')).toBeUndefined();
  });
});
