import { useMemo, useRef, useState } from 'react';
import {
  Bold,
  Code2,
  Columns2,
  Eye,
  Heading2,
  Italic,
  Link2,
  List,
  ListOrdered,
  Minus,
  PencilLine,
  Quote,
  Strikethrough,
} from 'lucide-react';
import {
  countRunes,
  MAX_ANNOUNCEMENT_BODY_RUNES,
  renderAnnouncementMarkdownPreview,
  type AnnouncementContentIssue,
} from '@/lib/announcement-markdown';

type EditorViewMode = 'split' | 'edit' | 'preview';

interface FormatAction {
  key: string;
  label: string;
  icon: typeof Bold;
  apply: (value: string, start: number, end: number) => { next: string; selStart: number; selEnd: number };
}

function wrapSelection(
  value: string,
  start: number,
  end: number,
  before: string,
  after: string,
  placeholder: string,
) {
  const selected = value.slice(start, end) || placeholder;
  const next = value.slice(0, start) + before + selected + after + value.slice(end);
  const selStart = start + before.length;
  return { next, selStart, selEnd: selStart + selected.length };
}

function prefixLines(value: string, start: number, end: number, prefix: string, placeholder: string) {
  const selected = value.slice(start, end) || placeholder;
  const prefixed = selected
    .split('\n')
    .map(line => `${prefix}${line}`)
    .join('\n');
  const needsLeadingNewline = start > 0 && value[start - 1] !== '\n';
  const lead = needsLeadingNewline ? '\n' : '';
  const next = value.slice(0, start) + lead + prefixed + value.slice(end);
  const selStart = start + lead.length;
  return { next, selStart, selEnd: selStart + prefixed.length };
}

const FORMAT_ACTIONS: FormatAction[] = [
  {
    key: 'heading',
    label: '标题',
    icon: Heading2,
    apply: (v, s, e) => prefixLines(v, s, e, '## ', '小节标题'),
  },
  {
    key: 'bold',
    label: '加粗',
    icon: Bold,
    apply: (v, s, e) => wrapSelection(v, s, e, '**', '**', '加粗文本'),
  },
  {
    key: 'italic',
    label: '斜体',
    icon: Italic,
    apply: (v, s, e) => wrapSelection(v, s, e, '*', '*', '斜体文本'),
  },
  {
    key: 'strike',
    label: '删除线',
    icon: Strikethrough,
    apply: (v, s, e) => wrapSelection(v, s, e, '~~', '~~', '删除线文本'),
  },
  {
    key: 'ul',
    label: '无序列表',
    icon: List,
    apply: (v, s, e) => prefixLines(v, s, e, '- ', '列表项'),
  },
  {
    key: 'ol',
    label: '有序列表',
    icon: ListOrdered,
    apply: (v, s, e) => prefixLines(v, s, e, '1. ', '步骤说明'),
  },
  {
    key: 'quote',
    label: '引用',
    icon: Quote,
    apply: (v, s, e) => prefixLines(v, s, e, '> ', '引用说明'),
  },
  {
    key: 'code',
    label: '代码块',
    icon: Code2,
    apply: (v, s, e) => wrapSelection(v, s, e, '```\n', '\n```', '示例内容'),
  },
  {
    key: 'link',
    label: 'HTTPS 外链',
    icon: Link2,
    apply: (v, s, e) => wrapSelection(v, s, e, '[', '](https://example.com)', '链接说明'),
  },
  {
    key: 'hr',
    label: '分割线',
    icon: Minus,
    apply: (v, s, e) => {
      const insert = `${s > 0 && v[s - 1] !== '\n' ? '\n' : ''}\n---\n\n`;
      const next = v.slice(0, s) + insert + v.slice(e);
      const pos = s + insert.length;
      return { next, selStart: pos, selEnd: pos };
    },
  },
];

export function AnnouncementMarkdownEditor({
  id,
  value,
  onChange,
  disabled = false,
  issues = [],
}: {
  id: string;
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
  issues?: readonly AnnouncementContentIssue[];
}) {
  const [mode, setMode] = useState<EditorViewMode>('split');
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const runeCount = useMemo(() => countRunes(value), [value]);
  const previewHtml = useMemo(() => renderAnnouncementMarkdownPreview(value), [value]);

  const blockingIssues = issues.filter(item => item.severity === 'error' && item.code !== 'title_empty' && item.code !== 'title_too_long');
  const warningIssues = issues.filter(item => item.severity === 'warning');

  function applyFormat(action: FormatAction) {
    if (disabled) return;
    const el = textareaRef.current;
    const start = el ? el.selectionStart : value.length;
    const end = el ? el.selectionEnd : value.length;
    const { next, selStart, selEnd } = action.apply(value, start, end);
    onChange(next);
    if (mode === 'preview') setMode('split');
    requestAnimationFrame(() => {
      const target = textareaRef.current;
      if (!target) return;
      target.focus();
      target.setSelectionRange(selStart, selEnd);
    });
  }

  return (
    <div className="ann-md-editor">
      <div className="ann-md-toolbar" role="toolbar" aria-label="Markdown 格式工具栏">
        <div className="ann-md-toolbar-group">
          {FORMAT_ACTIONS.map(action => {
            const Icon = action.icon;
            return (
              <button
                key={action.key}
                type="button"
                className="ann-md-tool-btn"
                title={action.label}
                aria-label={action.label}
                disabled={disabled}
                onClick={() => applyFormat(action)}
              >
                <Icon size={15} aria-hidden="true" />
              </button>
            );
          })}
        </div>

        <div className="ann-md-toolbar-right">
          <span className={`ann-md-counter ${runeCount > MAX_ANNOUNCEMENT_BODY_RUNES ? 'is-over' : ''}`}>
            {runeCount.toLocaleString()} / {MAX_ANNOUNCEMENT_BODY_RUNES.toLocaleString()}
          </span>
          <div className="ann-md-mode-switch" role="group" aria-label="编辑与预览视图">
            <button
              type="button"
              className={`ann-md-mode-btn ${mode === 'edit' ? 'is-active' : ''}`}
              aria-pressed={mode === 'edit'}
              onClick={() => setMode('edit')}
            >
              <PencilLine size={13} aria-hidden="true" />
              <span>编辑</span>
            </button>
            <button
              type="button"
              className={`ann-md-mode-btn ann-md-mode-split ${mode === 'split' ? 'is-active' : ''}`}
              aria-pressed={mode === 'split'}
              onClick={() => setMode('split')}
            >
              <Columns2 size={13} aria-hidden="true" />
              <span>分栏</span>
            </button>
            <button
              type="button"
              className={`ann-md-mode-btn ${mode === 'preview' ? 'is-active' : ''}`}
              aria-pressed={mode === 'preview'}
              onClick={() => setMode('preview')}
            >
              <Eye size={13} aria-hidden="true" />
              <span>预览</span>
            </button>
          </div>
        </div>
      </div>

      <div className={`ann-md-panes is-${mode}`}>
        {mode !== 'preview' && (
          <div className="ann-md-input-wrap">
            <textarea
              ref={textareaRef}
              id={id}
              className="ann-md-textarea"
              value={value}
              disabled={disabled}
              rows={12}
              placeholder="使用 Markdown 编写公告正文，支持标题、列表、引用、代码块与 https:// 外链…"
              onChange={event => onChange(event.target.value)}
            />
          </div>
        )}

        {mode !== 'edit' && (
          <div className="ann-md-preview-wrap" aria-label="公告正文实时预览">
            <div className="ann-md-preview-caption">实时预览（与收件人阅读清洗策略一致）</div>
            {previewHtml ? (
              <div
                className="msg-prose ann-md-preview-body"
                dangerouslySetInnerHTML={{ __html: previewHtml }}
              />
            ) : (
              <p className="ann-md-preview-empty">输入 Markdown 正文后，此处将实时展示清洗后的阅读效果。</p>
            )}
          </div>
        )}
      </div>

      <p className="ann-md-policy-note">
        支持基础排版（标题、段落、粗体/斜体/删除线、列表、引用、代码块、分割线）；外链仅保留 <code>https://</code>，不支持脚本、内联事件或 HTML 表格。
      </p>

      {blockingIssues.length > 0 && (
        <div className="mg-error" role="alert">
          <ul>
            {blockingIssues.map(issue => <li key={issue.code}>{issue.message}</li>)}
          </ul>
        </div>
      )}

      {warningIssues.length > 0 && (
        <div className="mg-warning" role="status">
          <ul>
            {warningIssues.map(issue => <li key={issue.code}>{issue.message}</li>)}
          </ul>
        </div>
      )}
    </div>
  );
}
