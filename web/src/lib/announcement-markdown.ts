import { enhanceSanitizedMessageHtml } from './message-html';

export const MAX_ANNOUNCEMENT_TITLE_RUNES = 100;
export const MAX_ANNOUNCEMENT_BODY_RUNES = 20_000;
export const MAX_ANNOUNCEMENT_HTML_BYTES = 128 * 1024;

export type AnnouncementContentIssueCode =
  | 'title_empty'
  | 'title_too_long'
  | 'body_empty'
  | 'body_too_long'
  | 'unsafe_protocol'
  | 'unsafe_html'
  | 'non_https_link'
  | 'unsupported_html'
  | 'html_too_large';

export interface AnnouncementContentIssue {
  code: AnnouncementContentIssueCode;
  severity: 'error' | 'warning';
  message: string;
}

const UNSAFE_MARKDOWN_DESTINATION = /(?:!?\[[^\]]*\]\s*\(\s*|<\s*)(?:javascript|data|vbscript)\s*:/i;
const UNSAFE_HTML_TAG = /<\s*\/?\s*(?:script|iframe|object|embed|style|svg|math|link|meta|base|form|input|video|audio)\b/i;
const UNSAFE_HTML_EVENT_ATTR = /<[^>]*\bon[a-z0-9_-]+\s*=/i;
const UNSAFE_HTML_PROTOCOL = /<[^>]*\b(?:href|src)\s*=\s*["']?\s*(?:javascript|data|vbscript)\s*:/i;
const SAFE_HTTPS_URL = /^https:\/\/[^\s<>"]+$/i;

const ALLOWED_HTML_TAGS = new Set([
  'a', 'blockquote', 'br', 'code', 'del', 'em',
  'h1', 'h2', 'h3', 'h4', 'h5', 'h6',
  'hr', 'img', 'li', 'ol', 'p', 'pre', 'strong', 'ul',
]);

export function countRunes(value: string): number {
  return Array.from(value).length;
}

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function escapeAttr(text: string): string {
  return escapeHtml(text).replace(/'/g, '&#39;');
}

function stripCodeFromMarkdown(markdown: string): string {
  return markdown
    .replace(/(^|\n)[ \t]*(```|~~~)[^\n]*\n[\s\S]*?(?:\n[ \t]*\2[ \t]*(?=\n|$)|$)/g, '$1')
    .replace(/`[^`\n]+`/g, '');
}

export function validateAnnouncementMarkdown(
  title: string,
  markdown: string,
): AnnouncementContentIssue[] {
  const issues: AnnouncementContentIssue[] = [];
  const trimmedTitle = title.trim();
  const trimmedBody = markdown.trim();

  if (!trimmedTitle) {
    issues.push({ code: 'title_empty', severity: 'error', message: '公告标题不能为空。' });
  } else if (countRunes(title) > MAX_ANNOUNCEMENT_TITLE_RUNES) {
    issues.push({
      code: 'title_too_long',
      severity: 'error',
      message: `公告标题超过 ${MAX_ANNOUNCEMENT_TITLE_RUNES} 字符上限（当前 ${countRunes(title)}）。`,
    });
  }

  if (!trimmedBody) {
    issues.push({ code: 'body_empty', severity: 'error', message: '公告正文不能为空。' });
  } else if (countRunes(markdown) > MAX_ANNOUNCEMENT_BODY_RUNES) {
    issues.push({
      code: 'body_too_long',
      severity: 'error',
      message: `公告正文超过 ${MAX_ANNOUNCEMENT_BODY_RUNES} 字符上限（当前 ${countRunes(markdown)}）。`,
    });
  }

  if (UNSAFE_MARKDOWN_DESTINATION.test(markdown) || UNSAFE_HTML_PROTOCOL.test(markdown)) {
    issues.push({
      code: 'unsafe_protocol',
      severity: 'error',
      message: '正文包含不安全协议（javascript: / data: / vbscript:），服务端将拦截提交。',
    });
  }

  if (UNSAFE_HTML_TAG.test(markdown) || UNSAFE_HTML_EVENT_ATTR.test(markdown)) {
    issues.push({
      code: 'unsafe_html',
      severity: 'error',
      message: '正文包含不允许的 HTML 标签或内联事件属性，服务端将拦截提交。',
    });
  }

  const withoutCode = stripCodeFromMarkdown(markdown);
  const linkPattern = /!?\[[^\]]*\]\(\s*([^)\s]+)(?:\s+"[^"]*")?\s*\)/g;
  let hasNonHttps = false;
  let match: RegExpExecArray | null;
  while ((match = linkPattern.exec(withoutCode)) !== null) {
    const dest = match[1] ?? '';
    if (/^(?:javascript|data|vbscript):/i.test(dest)) continue;
    if (!SAFE_HTTPS_URL.test(dest)) {
      hasNonHttps = true;
      break;
    }
  }
  if (hasNonHttps) {
    issues.push({
      code: 'non_https_link',
      severity: 'warning',
      message: '检测到非 https:// 链接或图片地址；保存时仅保留 https:// 外链，其余链接将被服务端移除。',
    });
  }

  const rawTagPattern = /<\s*\/?\s*([a-z][a-z0-9-]*)\b[^>]*>/gi;
  let hasUnsupportedTag = false;
  while ((match = rawTagPattern.exec(withoutCode)) !== null) {
    const tag = (match[1] ?? '').toLowerCase();
    if (!ALLOWED_HTML_TAGS.has(tag) && !UNSAFE_HTML_TAG.test(match[0])) {
      hasUnsupportedTag = true;
      break;
    }
  }
  if (hasUnsupportedTag) {
    issues.push({
      code: 'unsupported_html',
      severity: 'warning',
      message: '检测到白名单外的 HTML 标签（如表格或容器标签）；服务端清洗后仅保留基础排版标签。',
    });
  }

  if (trimmedBody) {
    const previewHtml = renderAnnouncementMarkdownPreview(markdown);
    if (new TextEncoder().encode(previewHtml).length > MAX_ANNOUNCEMENT_HTML_BYTES) {
      issues.push({
        code: 'html_too_large',
        severity: 'error',
        message: '渲染后的 HTML 内容超过 128 KB 限制，请精简正文长度。',
      });
    }
  }

  return issues;
}

function renderInline(raw: string): string {
  const placeholders: string[] = [];
  const store = (html: string): string => {
    const index = placeholders.length;
    placeholders.push(html);
    return `\u0000P${index}\u0000`;
  };

  // Preserve inline code spans first
  let text = raw.replace(/(`+)([\s\S]*?)\1/g, (_full, _ticks: string, content: string) =>
    store(`<code>${escapeHtml(content.trim())}</code>`),
  );

  // Images: only https:// allowed by backend policy
  text = text.replace(/!\[([^\]]*)\]\(\s*([^)\s]+)(?:\s+"([^"]*)")?\s*\)/g, (_full, alt: string, url: string, title?: string) => {
    if (!SAFE_HTTPS_URL.test(url)) {
      return escapeHtml(alt);
    }
    const titleAttr = title ? ` title="${escapeAttr(title)}"` : '';
    return store(`<img src="${escapeAttr(url)}" alt="${escapeAttr(alt)}"${titleAttr} />`);
  });

  // Links: only https:// allowed by backend policy
  text = text.replace(/\[([^\]]+)\]\(\s*([^)\s]+)(?:\s+"([^"]*)")?\s*\)/g, (_full, label: string, url: string, title?: string) => {
    const renderedLabel = renderInlineFormatting(escapeHtml(label));
    if (!SAFE_HTTPS_URL.test(url)) {
      return store(renderedLabel);
    }
    const titleAttr = title ? ` title="${escapeAttr(title)}"` : '';
    return store(`<a href="${escapeAttr(url)}"${titleAttr}>${renderedLabel}</a>`);
  });

  // Bare autolinks <https://...>
  text = text.replace(/<(https:\/\/[^\s<>"]+)>/gi, (_full, url: string) =>
    store(`<a href="${escapeAttr(url)}">${escapeHtml(url)}</a>`),
  );

  text = escapeHtml(text);
  text = renderInlineFormatting(text);

  return text.replace(/\u0000P(\d+)\u0000/g, (_full, idx: string) => placeholders[Number(idx)] ?? '');
}

function renderInlineFormatting(escaped: string): string {
  let out = escaped;
  out = out.replace(/~~([^~\n]+?)~~/g, '<del>$1</del>');
  out = out.replace(/\*\*([^*\n]+?)\*\*/g, '<strong>$1</strong>');
  out = out.replace(/__([^_\n]+?)__/g, '<strong>$1</strong>');
  out = out.replace(/(^|[^*])\*([^*\n]+?)\*(?!\*)/g, '$1<em>$2</em>');
  out = out.replace(/(^|[^_\w])_([^_\n]+?)_(?![_\w])/g, '$1<em>$2</em>');
  return out;
}

function renderParagraphLines(lines: string[]): string {
  const parts: string[] = [];
  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i];
    const hardBreak = /(?: {2}|\\)$/.test(line);
    const cleaned = hardBreak ? line.replace(/(?: {2}|\\)$/, '') : line;
    parts.push(renderInline(cleaned));
    if (i < lines.length - 1) {
      parts.push(hardBreak ? '<br />' : '\n');
    }
  }
  return `<p>${parts.join('')}</p>`;
}

interface ListItemNode {
  indent: number;
  ordered: boolean;
  lines: string[];
}

function isListLine(line: string): { indent: number; ordered: boolean; content: string } | null {
  const unordered = /^([ \t]*)[-*+][ \t]+(.*)$/.exec(line);
  if (unordered) {
    return { indent: unordered[1].replace(/\t/g, '  ').length, ordered: false, content: unordered[2] };
  }
  const ordered = /^([ \t]*)\d+\.[ \t]+(.*)$/.exec(line);
  if (ordered) {
    return { indent: ordered[1].replace(/\t/g, '  ').length, ordered: true, content: ordered[2] };
  }
  return null;
}

const FENCE_START_RE = /^[ \t]*(```+|~~~+)(.*)$/;
const HORIZONTAL_RULE_RE = /^[ \t]*(?:-[ \t]*){3,}$|^[ \t]*(?:\*[ \t]*){3,}$|^[ \t]*(?:_[ \t]*){3,}$/;
const BLOCKQUOTE_START_RE = /^[ \t]*>/;

function matchHeadingLine(line: string): { level: number; text: string } | null {
  const match = /^[ \t]*(#{1,6})[ \t]+(.*)$/.exec(line);
  if (!match) return null;
  const text = match[2].replace(/(?:^|[ \t]+)#+[ \t]*$/, '').trim();
  return { level: match[1].length, text };
}

function isBlockStartLine(line: string): boolean {
  return (
    FENCE_START_RE.test(line)
    || matchHeadingLine(line) !== null
    || HORIZONTAL_RULE_RE.test(line)
    || BLOCKQUOTE_START_RE.test(line)
    || isListLine(line) !== null
  );
}

function renderListBlock(items: ListItemNode[], startIndex: number, minIndent: number): { html: string; nextIndex: number } {
  const first = items[startIndex];
  const tag = first.ordered ? 'ol' : 'ul';
  const chunks: string[] = [`<${tag}>`];
  let index = startIndex;

  while (index < items.length) {
    const current = items[index];
    if (current.indent < minIndent) break;
    if (current.indent === minIndent && current.ordered !== first.ordered) break;

    const textHtml = current.lines.map(line => renderInline(line)).join('<br />');
    index += 1;

    let nestedHtml = '';
    while (index < items.length && items[index].indent > current.indent) {
      const nested = renderListBlock(items, index, items[index].indent);
      nestedHtml += nested.html;
      index = nested.nextIndex;
    }

    chunks.push(`<li>${textHtml}${nestedHtml}</li>`);
  }

  chunks.push(`</${tag}>`);
  return { html: chunks.join(''), nextIndex: index };
}

function renderBlocks(markdown: string): string {
  const lines = markdown.replace(/\r\n?/g, '\n').split('\n');
  const htmlParts: string[] = [];
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];

    if (!line.trim()) {
      i += 1;
      continue;
    }

    // Fenced code block
    const fenceMatch = FENCE_START_RE.exec(line);
    if (fenceMatch) {
      const fence = fenceMatch[1];
      const fenceChar = fence[0];
      const codeLines: string[] = [];
      i += 1;
      while (i < lines.length) {
        const closeRe = new RegExp(`^[ \\t]*${fenceChar}{${fence.length},}[ \\t]*$`);
        if (closeRe.test(lines[i])) {
          i += 1;
          break;
        }
        codeLines.push(lines[i]);
        i += 1;
      }
      htmlParts.push(`<pre><code>${escapeHtml(codeLines.join('\n'))}</code></pre>`);
      continue;
    }

    // Heading
    const heading = matchHeadingLine(line);
    if (heading) {
      htmlParts.push(`<h${heading.level}>${renderInline(heading.text)}</h${heading.level}>`);
      i += 1;
      continue;
    }

    // Horizontal rule
    if (HORIZONTAL_RULE_RE.test(line)) {
      htmlParts.push('<hr />');
      i += 1;
      continue;
    }

    // Blockquote
    if (BLOCKQUOTE_START_RE.test(line)) {
      const quoteLines: string[] = [];
      while (i < lines.length && BLOCKQUOTE_START_RE.test(lines[i])) {
        quoteLines.push(lines[i].replace(/^[ \t]*>[ \t]?/, ''));
        i += 1;
      }
      htmlParts.push(`<blockquote>${renderBlocks(quoteLines.join('\n'))}</blockquote>`);
      continue;
    }

    // List
    const listStart = isListLine(line);
    if (listStart) {
      const items: ListItemNode[] = [];
      while (i < lines.length) {
        const cur = lines[i];
        if (!cur.trim()) {
          // Allow single blank line only if followed by another list item
          if (i + 1 < lines.length && isListLine(lines[i + 1])) {
            i += 1;
            continue;
          }
          break;
        }
        const parsed = isListLine(cur);
        if (parsed) {
          items.push({ indent: parsed.indent, ordered: parsed.ordered, lines: [parsed.content] });
          i += 1;
          continue;
        }
        if (/^[ \t]+/.test(cur) && items.length > 0) {
          items[items.length - 1].lines.push(cur.trim());
          i += 1;
          continue;
        }
        break;
      }
      let cursor = 0;
      while (cursor < items.length) {
        const rendered = renderListBlock(items, cursor, items[cursor].indent);
        htmlParts.push(rendered.html);
        cursor = rendered.nextIndex;
      }
      continue;
    }

    // Paragraph
    const paragraphLines: string[] = [];
    while (i < lines.length) {
      const cur = lines[i];
      if (!cur.trim() || isBlockStartLine(cur)) {
        break;
      }
      paragraphLines.push(cur);
      i += 1;
    }
    if (paragraphLines.length === 0) {
      paragraphLines.push(lines[i]);
      i += 1;
    }
    htmlParts.push(renderParagraphLines(paragraphLines));
  }

  return htmlParts.join('\n');
}

export function renderAnnouncementMarkdownPreview(markdown: string): string {
  if (!markdown.trim()) return '';
  return enhanceSanitizedMessageHtml(renderBlocks(markdown));
}

function wrapInlineCode(code: string): string {
  const maxRun = Math.max(0, ...(code.match(/`+/g) ?? []).map(token => token.length));
  const fence = '`'.repeat(maxRun + 1);
  const pad = code.startsWith('`') || code.endsWith('`') ? ' ' : '';
  return `${fence}${pad}${code}${pad}${fence}`;
}

function serializeInlineNode(node: Node): string {
  if (node.nodeType === 3) {
    return (node.textContent ?? '').replace(/\r\n?/g, '\n');
  }
  if (node.nodeType !== 1) return '';
  const el = node as Element;
  const tag = el.tagName.toLowerCase();

  if (tag === 'br') return '  \n';
  if (tag === 'code') {
    return wrapInlineCode(el.textContent ?? '');
  }
  if (tag === 'img') {
    const src = (el.getAttribute('src') ?? '').trim();
    const alt = (el.getAttribute('alt') ?? '').trim();
    if (!src) return alt;
    return `![${alt}](${src})`;
  }

  const inner = Array.from(el.childNodes).map(serializeInlineNode).join('');

  switch (tag) {
    case 'strong':
    case 'b':
      return inner.trim() ? `**${inner}**` : inner;
    case 'em':
    case 'i':
      return inner.trim() ? `*${inner}*` : inner;
    case 'del':
    case 's':
      return inner.trim() ? `~~${inner}~~` : inner;
    case 'a': {
      const href = (el.getAttribute('href') ?? '').trim();
      if (!href) return inner;
      const label = inner.trim() || href;
      return `[${label}](${href})`;
    }
    default:
      return inner;
  }
}

function serializeListElement(el: Element, ordered: boolean, depth: number): string {
  const indent = '  '.repeat(depth);
  const lines: string[] = [];
  let orderIndex = 1;

  for (const child of Array.from(el.children)) {
    if (child.tagName.toLowerCase() !== 'li') continue;
    const prefix = ordered ? `${orderIndex}. ` : '- ';
    orderIndex += 1;

    const inlineParts: string[] = [];
    const nestedBlocks: string[] = [];

    for (const itemChild of Array.from(child.childNodes)) {
      if (itemChild.nodeType === 1) {
        const childEl = itemChild as Element;
        const childTag = childEl.tagName.toLowerCase();
        if (childTag === 'ul') {
          nestedBlocks.push(serializeListElement(childEl, false, depth + 1));
          continue;
        }
        if (childTag === 'ol') {
          nestedBlocks.push(serializeListElement(childEl, true, depth + 1));
          continue;
        }
        if (childTag === 'p') {
          inlineParts.push(Array.from(childEl.childNodes).map(serializeInlineNode).join('').trim());
          continue;
        }
      }
      inlineParts.push(serializeInlineNode(itemChild));
    }

    const headText = inlineParts.join('').replace(/\n+/g, ' ').trim();
    lines.push(`${indent}${prefix}${headText}`);
    for (const nested of nestedBlocks) {
      if (nested) lines.push(nested);
    }
  }

  return lines.join('\n');
}

function serializeBlockChildren(parent: Element): string {
  const blocks: string[] = [];
  let inlineBuffer: string[] = [];

  const flushInline = () => {
    const joined = inlineBuffer.join('').trim();
    if (joined) blocks.push(joined);
    inlineBuffer = [];
  };

  for (const child of Array.from(parent.childNodes)) {
    if (child.nodeType === 3) {
      const text = child.textContent ?? '';
      if (text.trim()) inlineBuffer.push(text.trim());
      continue;
    }
    if (child.nodeType !== 1) continue;
    const el = child as Element;
    const tag = el.tagName.toLowerCase();

    if (/^h[1-6]$/.test(tag)) {
      flushInline();
      const level = Number(tag[1]);
      const content = Array.from(el.childNodes).map(serializeInlineNode).join('').trim();
      if (content) blocks.push(`${'#'.repeat(level)} ${content}`);
      continue;
    }
    if (tag === 'p') {
      flushInline();
      const content = Array.from(el.childNodes).map(serializeInlineNode).join('').trim();
      if (content) blocks.push(content);
      continue;
    }
    if (tag === 'hr') {
      flushInline();
      blocks.push('---');
      continue;
    }
    if (tag === 'pre') {
      flushInline();
      const rawCode = (el.textContent ?? '').replace(/\r\n?/g, '\n').replace(/\n$/, '');
      const fence = rawCode.includes('```') ? '~~~~' : '```';
      blocks.push(`${fence}\n${rawCode}\n${fence}`);
      continue;
    }
    if (tag === 'blockquote') {
      flushInline();
      const inner = serializeBlockChildren(el);
      if (inner) {
        blocks.push(inner.split('\n').map(line => (line ? `> ${line}` : '>')).join('\n'));
      }
      continue;
    }
    if (tag === 'ul') {
      flushInline();
      const listMd = serializeListElement(el, false, 0);
      if (listMd) blocks.push(listMd);
      continue;
    }
    if (tag === 'ol') {
      flushInline();
      const listMd = serializeListElement(el, true, 0);
      if (listMd) blocks.push(listMd);
      continue;
    }

    inlineBuffer.push(serializeInlineNode(el));
  }

  flushInline();
  return blocks.join('\n\n').replace(/\n{3,}/g, '\n\n').trim();
}

export function htmlToAnnouncementMarkdown(html: string): string {
  if (!html || !html.trim()) return '';
  if (typeof DOMParser === 'undefined') {
    return html.replace(/<br\s*\/?>/gi, '  \n').replace(/<\/p>\s*<p>/gi, '\n\n').replace(/<[^>]+>/g, '').trim();
  }
  const doc = new DOMParser().parseFromString(html, 'text/html');
  return serializeBlockChildren(doc.body);
}
