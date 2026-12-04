// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import {
  countRunes,
  htmlToAnnouncementMarkdown,
  MAX_ANNOUNCEMENT_BODY_RUNES,
  MAX_ANNOUNCEMENT_TITLE_RUNES,
  renderAnnouncementMarkdownPreview,
  validateAnnouncementMarkdown,
} from './announcement-markdown';

describe('announcement-markdown utilities', () => {
  it('counts Unicode runes accurately including CJK and surrogate pairs', () => {
    expect(countRunes('系统升级公告')).toBe(6);
    expect(countRunes('维护通知🚀')).toBe(5);
    expect(countRunes('')).toBe(0);
  });

  it('renders allowed Markdown constructs and hardens https links while neutralizing unsafe protocols and raw HTML', () => {
    const md = [
      '## 升级窗口',
      '',
      '包含 **加粗**、*斜体*、~~删除线~~ 与 `inline_code`。',
      '',
      '- [状态页](https://status.example.test/ops)',
      '- [旧链接](http://insecure.example.test)',
      '- [脚本](javascript:alert(1))',
      '',
      '> 请提前保存未提交工作',
      '',
      '```',
      'kubectl rollout status deploy/admin',
      '```',
      '',
      '<script>alert("xss")</script>',
    ].join('\n');

    const html = renderAnnouncementMarkdownPreview(md);
    expect(html).toContain('<h2>升级窗口</h2>');
    expect(html).toContain('<strong>加粗</strong>');
    expect(html).toContain('<em>斜体</em>');
    expect(html).toContain('<del>删除线</del>');
    expect(html).toContain('<code>inline_code</code>');
    expect(html).toContain('href="https://status.example.test/ops"');
    expect(html).toContain('rel="noopener noreferrer"');
    expect(html).toContain('target="_blank"');
    // Non-https links must not render as clickable anchor elements
    expect(html).not.toContain('http://insecure.example.test');
    expect(html).not.toContain('javascript:alert');
    expect(html).not.toContain('<script>');
    expect(html).toContain('<blockquote>');
    expect(html).toContain('<pre><code>');
  });

  it('handles empty ATX headings with trailing space/tab without infinite loops and trims closing hashes', () => {
    for (const [md, expected] of [
      ['# ', '<h1></h1>'],
      ['## ', '<h2></h2>'],
      ['### ', '<h3></h3>'],
      ['#### ', '<h4></h4>'],
      ['##### ', '<h5></h5>'],
      ['###### ', '<h6></h6>'],
      ['#\t', '<h1></h1>'],
      ['  ### ', '<h3></h3>'],
      ['#  ', '<h1></h1>'],
      ['## ### ', '<h2></h2>'],
      ['## 标题 ##', '<h2>标题</h2>'],
      ['## C#', '<h2>C#</h2>'],
      ['a\n# ', '<p>a</p>\n<h1></h1>'],
      ['> # ', '<blockquote><h1></h1></blockquote>'],
      ['#', '<p>#</p>'],
      ['####### ', '<p>####### </p>'],
    ] as const) {
      expect(renderAnnouncementMarkdownPreview(md)).toBe(expected);
      expect(validateAnnouncementMarkdown('标题', md)).toEqual([]);
    }
  });

  it('validates title/body emptiness, rune limits, unsafe HTML/protocols, non-https links, and unsupported tags', () => {
    expect(validateAnnouncementMarkdown('', '').map(i => i.code)).toEqual(['title_empty', 'body_empty']);

    const longTitle = '标'.repeat(MAX_ANNOUNCEMENT_TITLE_RUNES + 1);
    const longBody = '正'.repeat(MAX_ANNOUNCEMENT_BODY_RUNES + 1);
    const limitIssues = validateAnnouncementMarkdown(longTitle, longBody);
    expect(limitIssues.some(i => i.code === 'title_too_long' && i.severity === 'error')).toBe(true);
    expect(limitIssues.some(i => i.code === 'body_too_long' && i.severity === 'error')).toBe(true);

    const unsafeIssues = validateAnnouncementMarkdown(
      '安全检查',
      '点击 [危险](javascript:alert(1)) 或 <script>evil()</script>',
    );
    expect(unsafeIssues.some(i => i.code === 'unsafe_protocol' && i.severity === 'error')).toBe(true);
    expect(unsafeIssues.some(i => i.code === 'unsafe_html' && i.severity === 'error')).toBe(true);

    const warningIssues = validateAnnouncementMarkdown(
      '常规公告',
      '查看 [内网](http://intra.example.test) 与 <table><tr><td>单元格</td></tr></table>',
    );
    expect(warningIssues.some(i => i.code === 'non_https_link' && i.severity === 'warning')).toBe(true);
    expect(warningIssues.some(i => i.code === 'unsupported_html' && i.severity === 'warning')).toBe(true);
    expect(warningIssues.every(i => i.severity === 'warning')).toBe(true);
    // Code blocks do not trigger false warning positives for http:// links or unsupported tags,
    // while raw <script> is still blocked to match backend containsUnsafeMarkdown parity.
    const codeWarningIssues = validateAnnouncementMarkdown(
      '开发说明',
      '```\n<table><tr><td>[demo](http://localhost)</td></tr></table>\n```',
    );
    expect(codeWarningIssues).toEqual([]);
  });

  it('converts sanitized HTML back to clean Markdown for edit mode round-trip', () => {
    const html = [
      '<h2>发布说明</h2>',
      '<p>请查看 <strong>重要事项</strong>、<em>时间窗口</em>、<s>旧方案</s> 与 <code>v2.1</code>，详情见 <a href="https://docs.example.test">文档</a>。</p>',
      '<ul><li>第一项</li><li>第二项</li></ul>',
      '<ol><li>备份数据</li><li>执行升级</li></ol>',
      '<blockquote><p>如遇异常请联系值班人员</p></blockquote>',
      '<pre><code>make deploy</code></pre>',
      '<hr>',
    ].join('');

    const md = htmlToAnnouncementMarkdown(html);
    expect(md).toContain('## 发布说明');
    expect(md).toContain('**重要事项**');
    expect(md).toContain('*时间窗口*');
    expect(md).toContain('~~旧方案~~');
    expect(md).toContain('`v2.1`');
    expect(md).toContain('[文档](https://docs.example.test)');
    expect(md).toContain('- 第一项');
    expect(md).toContain('- 第二项');
    expect(md).toContain('1. 备份数据');
    expect(md).toContain('2. 执行升级');
    expect(md).toContain('> 如遇异常请联系值班人员');
    expect(md).toContain('```\nmake deploy\n```');
    expect(md).toContain('---');

    // Re-rendering the restored Markdown preserves core semantics cleanly
    const rerendered = renderAnnouncementMarkdownPreview(md);
    expect(rerendered).toContain('<h2>发布说明</h2>');
    expect(rerendered).toContain('<strong>重要事项</strong>');
    expect(rerendered).toContain('href="https://docs.example.test"');
  });
});
