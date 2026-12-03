const FORBIDDEN_SELECTOR = 'script,iframe,object,embed,style,link,meta,base,form,input,button,textarea,select';
function classifyHref(rawHref: string): 'external' | 'safe-local' | 'unsafe' {
  const href = rawHref.trim();
  if (!href) return 'unsafe';
  if (href.startsWith('#') || href.startsWith('/')) return 'safe-local';
  try {
    const parsed = new URL(href);
    if (parsed.protocol === 'http:' || parsed.protocol === 'https:') return 'external';
    if (parsed.protocol === 'mailto:') return 'safe-local';
    return 'unsafe';
  } catch {
    return 'unsafe';
  }
}

/**
 * Enhances backend-sanitized (bluemonday) announcement HTML:
 * - Strips any unexpected dangerous elements or inline event handlers as client-side defense in depth.
 * - Enforces target="_blank", rel="noopener noreferrer", and external link attributes on http(s) anchors.
 */
export function enhanceSanitizedMessageHtml(rawHtml: string): string {
  if (!rawHtml) return '';
  if (typeof DOMParser === 'undefined') {
    return rawHtml
      .replace(/<\s*(script|iframe|object|embed|style)\b[^>]*>[\s\S]*?<\s*\/\s*\1\s*>/gi, '')
      .replace(/<\s*(script|iframe|object|embed|style|link|meta|base)\b[^>]*\/?>/gi, '');
  }

  const doc = new DOMParser().parseFromString(rawHtml, 'text/html');
  for (const node of Array.from(doc.body.querySelectorAll(FORBIDDEN_SELECTOR))) {
    node.remove();
  }

  for (const element of Array.from(doc.body.querySelectorAll('*'))) {
    for (const attr of Array.from(element.attributes)) {
      const name = attr.name.toLowerCase();
      if (name.startsWith('on')) {
        element.removeAttribute(attr.name);
        continue;
      }
      if (name === 'src' || name === 'action' || name === 'formaction' || name === 'xlink:href') {
        const value = attr.value.trim().toLowerCase();
        if (value.startsWith('javascript:') || value.startsWith('vbscript:') || value.startsWith('data:')) {
          element.removeAttribute(attr.name);
        }
      }
    }

    if (element.tagName === 'A') {
      const href = element.getAttribute('href') ?? '';
      const kind = classifyHref(href);
      if (kind === 'external') {
        element.setAttribute('target', '_blank');
        element.setAttribute('rel', 'noopener noreferrer');
        element.setAttribute('data-external-link', 'true');
        element.classList.add('msg-ext-link');
      } else if (kind === 'unsafe') {
        element.removeAttribute('href');
        element.removeAttribute('target');
        element.removeAttribute('rel');
      } else {
        element.removeAttribute('target');
      }
    }
  }

  return doc.body.innerHTML;
}
