// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { enhanceSanitizedMessageHtml } from './message-html';
import {
  formatCategoryOptionLabel,
  formatRelativeMessageTime,
  hasCrossOrganizationCategories,
  parseMessageInboxQuery,
  parseMessageRouteId,
  serializeMessageInboxQuery,
  toApiMessageQuery,
} from './message-query';
import type { UserMessageCategory } from './models';

describe('message-query helpers', () => {
  it('parses and serializes inbox URL query state cleanly', () => {
    expect(parseMessageInboxQuery('')).toEqual({ read: 'all', categoryId: 0, keyword: '', page: 1 });
    expect(parseMessageInboxQuery('?read=false&category_id=5&keyword=%20%E7%BB%B4%E6%8A%A4%20&page=3')).toEqual({
      read: 'unread',
      categoryId: 5,
      keyword: '维护',
      page: 3,
    });
    expect(parseMessageInboxQuery('?read=invalid&category_id=0&page=-2')).toEqual({
      read: 'all',
      categoryId: 0,
      keyword: '',
      page: 1,
    });

    const params = serializeMessageInboxQuery({ read: 'unread', categoryId: 5, keyword: '  维护  ', page: 2 });
    expect(params.toString()).toBe('read=false&category_id=5&keyword=%E7%BB%B4%E6%8A%A4&page=2');
    expect(serializeMessageInboxQuery({ read: 'all', categoryId: 0, keyword: '', page: 1 }).toString()).toBe('');

    expect(toApiMessageQuery({ read: 'unread', categoryId: 5, keyword: '维护', page: 2 })).toEqual({
      page: 2,
      size: 20,
      read: false,
      category_id: 5,
      keyword: '维护',
    });
  });

  it('validates positive integer route IDs and cross-organization category labels', () => {
    expect(parseMessageRouteId('42')).toBe(42);
    expect(parseMessageRouteId('0')).toBeNull();
    expect(parseMessageRouteId('abc')).toBeNull();
    expect(parseMessageRouteId(undefined)).toBeNull();

    const singleOrg: UserMessageCategory[] = [
      { id: 1, organization_id: 10, organization_name: '总部', code: 'ops', name: '运维公告', sort: 1, enabled: true },
      { id: 2, organization_id: 10, organization_name: '总部', code: 'old', name: '旧通告', sort: 2, enabled: false },
    ];
    expect(hasCrossOrganizationCategories(singleOrg)).toBe(false);
    expect(formatCategoryOptionLabel(singleOrg[0], false)).toBe('运维公告');
    expect(formatCategoryOptionLabel(singleOrg[1], false)).toBe('旧通告（已停用）');

    const multiOrg: UserMessageCategory[] = [
      singleOrg[0],
      { id: 3, organization_id: 20, organization_name: '华东分部', code: 'ops', name: '运维公告', sort: 1, enabled: true },
    ];
    expect(hasCrossOrganizationCategories(multiOrg)).toBe(true);
    expect(formatCategoryOptionLabel(multiOrg[1], true)).toBe('运维公告 · 华东分部');
  });

  it('formats relative timestamps across recent and older ranges', () => {
    const now = new Date(2026, 10, 20, 15, 30, 0).getTime();
    expect(formatRelativeMessageTime(new Date(now - 20_000).toISOString(), now)).toBe('刚刚');
    expect(formatRelativeMessageTime(new Date(now - 5 * 60_000).toISOString(), now)).toBe('5 分钟前');
    expect(formatRelativeMessageTime(new Date(now - 3 * 3_600_000).toISOString(), now)).toBe('3 小时前');
    expect(formatRelativeMessageTime(new Date(2026, 10, 19, 9, 5, 0).toISOString(), now)).toBe('昨天 09:05');
    expect(formatRelativeMessageTime(new Date(2026, 8, 12, 8, 0, 0).toISOString(), now)).toBe('09-12 08:00');
  });
});

describe('enhanceSanitizedMessageHtml', () => {
  it('hardens external links and strips unexpected dangerous tags and handlers', () => {
    const html = '<p onclick="alert(1)">查看 <a href="https://example.com/guide">文档</a> 与 <a href="javascript:alert(2)">危险</a></p><script>evil()</script><iframe src="https://evil.test"></iframe>';
    const enhanced = enhanceSanitizedMessageHtml(html);

    const container = document.createElement('div');
    container.innerHTML = enhanced;
    expect(container.querySelector('script')).toBeNull();
    expect(container.querySelector('iframe')).toBeNull();
    expect(container.querySelector('p')?.getAttribute('onclick')).toBeNull();

    const links = Array.from(container.querySelectorAll('a'));
    expect(links[0].getAttribute('href')).toBe('https://example.com/guide');
    expect(links[0].getAttribute('target')).toBe('_blank');
    expect(links[0].getAttribute('rel')).toBe('noopener noreferrer');
    expect(links[0].getAttribute('data-external-link')).toBe('true');
    expect(links[0].classList.contains('msg-ext-link')).toBe(true);

    expect(links[1].getAttribute('href')).toBeNull();
    expect(links[1].getAttribute('target')).toBeNull();
  });
});
