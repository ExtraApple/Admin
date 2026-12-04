import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ChevronLeft, ChevronRight, ImageOff, RefreshCw, X } from 'lucide-react';
import { api, errorMessage } from '@/lib/api';

interface AttachmentItemState {
  status: 'loading' | 'loaded' | 'error';
  url?: string;
  error?: string;
}

const defaultMessageImageUrl = (targetMessageId: number, imageId: number) =>
  `/api/user/messages/${encodeURIComponent(String(targetMessageId))}/images/${encodeURIComponent(String(imageId))}`;

export function MessageAttachments({
  messageId,
  imageIds,
  imageUrlBuilder = defaultMessageImageUrl,
  title,
  subtitle = '受控鉴权读取 · 点击查看大图',
}: {
  messageId: number;
  imageIds: readonly number[];
  imageUrlBuilder?: (messageId: number, imageId: number) => string;
  title?: string;
  subtitle?: string;
}) {
  const stableKey = imageIds.join(',');
  const stableIds = useMemo(
    () => (stableKey ? stableKey.split(',').map(Number) : []),
    [stableKey],
  );

  const [states, setStates] = useState<Record<number, AttachmentItemState>>({});
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null);

  const objectUrlsRef = useRef<Map<number, string>>(new Map());
  const controllersRef = useRef<Map<number, AbortController>>(new Map());
  const mountedRef = useRef(true);
  const triggerRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const lastTriggerIndexRef = useRef<number | null>(null);
  const closeButtonRef = useRef<HTMLButtonElement>(null);

  const revokeAll = useCallback(() => {
    for (const controller of controllersRef.current.values()) {
      controller.abort();
    }
    controllersRef.current.clear();
    for (const url of objectUrlsRef.current.values()) {
      URL.revokeObjectURL(url);
    }
    objectUrlsRef.current.clear();
  }, []);

  const fetchSingleImage = useCallback((targetMessageId: number, imageId: number) => {
    controllersRef.current.get(imageId)?.abort();
    const prevUrl = objectUrlsRef.current.get(imageId);
    if (prevUrl) {
      URL.revokeObjectURL(prevUrl);
      objectUrlsRef.current.delete(imageId);
    }

    const controller = new AbortController();
    controllersRef.current.set(imageId, controller);
    setStates(current => ({ ...current, [imageId]: { status: 'loading' } }));

    void api
      .image(imageUrlBuilder(targetMessageId, imageId), {
        signal: controller.signal,
      })
      .then(blob => {
        if (!mountedRef.current || controller.signal.aborted) return;
        const url = URL.createObjectURL(blob);
        objectUrlsRef.current.set(imageId, url);
        setStates(current => ({ ...current, [imageId]: { status: 'loaded', url } }));
      })
      .catch(reason => {
        if (!mountedRef.current || controller.signal.aborted) return;
        setStates(current => ({
          ...current,
          [imageId]: { status: 'error', error: errorMessage(reason) },
        }));
      });
  }, [imageUrlBuilder]);

  useEffect(() => {
    mountedRef.current = true;
    revokeAll();
    setLightboxIndex(null);

    if (stableIds.length === 0) {
      setStates({});
      return () => {
        mountedRef.current = false;
        revokeAll();
      };
    }

    const initial: Record<number, AttachmentItemState> = {};
    for (const id of stableIds) {
      initial[id] = { status: 'loading' };
    }
    setStates(initial);

    for (const id of stableIds) {
      fetchSingleImage(messageId, id);
    }

    return () => {
      mountedRef.current = false;
      revokeAll();
    };
  }, [messageId, stableIds, fetchSingleImage, revokeAll]);

  const closeLightbox = useCallback(() => {
    const returnIndex = lastTriggerIndexRef.current;
    setLightboxIndex(null);
    if (returnIndex !== null) {
      requestAnimationFrame(() => {
        triggerRefs.current[returnIndex]?.focus();
      });
    }
  }, []);

  useEffect(() => {
    if (lightboxIndex === null) return;
    closeButtonRef.current?.focus();

    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        event.preventDefault();
        closeLightbox();
      } else if (event.key === 'ArrowLeft' && stableIds.length > 1) {
        event.preventDefault();
        setLightboxIndex(current => (current === null ? null : (current - 1 + stableIds.length) % stableIds.length));
      } else if (event.key === 'ArrowRight' && stableIds.length > 1) {
        event.preventDefault();
        setLightboxIndex(current => (current === null ? null : (current + 1) % stableIds.length));
      }
    }

    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [lightboxIndex, stableIds.length, closeLightbox]);

  if (stableIds.length === 0) return null;

  const activeImageId = lightboxIndex !== null ? stableIds[lightboxIndex] : null;
  const activeState = activeImageId !== null ? states[activeImageId] : undefined;

  return (
    <section className="msg-gallery-section" aria-label="公告附件图片">
      <div className="msg-gallery-head">
        <span>{title ?? `附件图片（${stableIds.length}）`}</span>
        <span>{subtitle}</span>
      </div>

      <div className="msg-gallery-grid">
        {stableIds.map((imageId, index) => {
          const item = states[imageId] ?? { status: 'loading' };
          if (item.status === 'error') {
            return (
              <div key={imageId} className="msg-gallery-card msg-gallery-error" role="group" aria-label={`附件图片 #${imageId} 加载失败`}>
                <div className="msg-gallery-error-stage">
                  <ImageOff size={20} aria-hidden="true" />
                  <span>{item.error || '图片加载失败'}</span>
                  <button
                    type="button"
                    className="msg-gallery-retry"
                    onClick={() => fetchSingleImage(messageId, imageId)}
                  >
                    <RefreshCw size={13} aria-hidden="true" />
                    重试
                  </button>
                </div>
                <div className="msg-gallery-cap">
                  <span>图片 #{imageId}</span>
                  <span>加载失败</span>
                </div>
              </div>
            );
          }

          return (
            <button
              key={imageId}
              ref={el => { triggerRefs.current[index] = el; }}
              type="button"
              className="msg-gallery-thumb"
              disabled={item.status !== 'loaded'}
              aria-label={`查看附件图片 #${imageId}（第 ${index + 1} 张，共 ${stableIds.length} 张）`}
              onClick={() => {
                lastTriggerIndexRef.current = index;
                setLightboxIndex(index);
              }}
            >
              {item.status === 'loaded' && item.url ? (
                <img
                  src={item.url}
                  alt={`公告附件图片 #${imageId}`}
                  className="msg-gallery-media"
                />
              ) : (
                <div className="msg-gallery-loading" aria-label={`正在加载附件图片 #${imageId}`}>
                  加载中…
                </div>
              )}
              <span className="msg-gallery-cap">
                <span>图片 #{imageId}</span>
                <span>{item.status === 'loaded' ? '查看大图' : '读取中'}</span>
              </span>
            </button>
          );
        })}
      </div>

      {lightboxIndex !== null && activeImageId !== null && (
        <div
          className="msg-lightbox-backdrop"
          role="presentation"
          onClick={event => {
            if (event.target === event.currentTarget) closeLightbox();
          }}
        >
          <div
            className="msg-lightbox-dialog"
            role="dialog"
            aria-modal="true"
            aria-label={`附件图片 #${activeImageId} 预览`}
          >
            <div className="msg-lightbox-head">
              <div className="msg-lightbox-title">
                <strong>附件图片 #{activeImageId}</strong>
                <span>{lightboxIndex + 1} / {stableIds.length}</span>
              </div>
              <div className="msg-lightbox-actions">
                {stableIds.length > 1 && (
                  <>
                    <button
                      type="button"
                      className="msg-btn-ghost-sm"
                      aria-label="上一张图片"
                      onClick={() => setLightboxIndex((lightboxIndex - 1 + stableIds.length) % stableIds.length)}
                    >
                      <ChevronLeft size={15} aria-hidden="true" />
                      上一张
                    </button>
                    <button
                      type="button"
                      className="msg-btn-ghost-sm"
                      aria-label="下一张图片"
                      onClick={() => setLightboxIndex((lightboxIndex + 1) % stableIds.length)}
                    >
                      下一张
                      <ChevronRight size={15} aria-hidden="true" />
                    </button>
                  </>
                )}
                <button
                  ref={closeButtonRef}
                  type="button"
                  className="msg-btn-ghost-sm"
                  aria-label="关闭大图预览"
                  onClick={closeLightbox}
                >
                  <X size={15} aria-hidden="true" />
                  关闭
                </button>
              </div>
            </div>

            <div className="msg-lightbox-stage">
              {activeState?.status === 'loaded' && activeState.url ? (
                <img src={activeState.url} alt={`公告附件图片 #${activeImageId}`} />
              ) : activeState?.status === 'error' ? (
                <div className="msg-lightbox-fallback">
                  <ImageOff size={24} aria-hidden="true" />
                  <p>{activeState.error || '图片加载失败'}</p>
                  <button
                    type="button"
                    className="msg-btn-ghost-sm"
                    onClick={() => fetchSingleImage(messageId, activeImageId)}
                  >
                    <RefreshCw size={14} aria-hidden="true" />
                    重新加载
                  </button>
                </div>
              ) : (
                <div className="msg-lightbox-fallback">图片加载中…</div>
              )}
            </div>

            <div className="msg-lightbox-foot">
              <span>{stableIds.length > 1 ? '方向键 ← / → 切换 · Esc 关闭' : '按 Esc 或点击外部关闭'}</span>
              <span>已通过受控鉴权流读取</span>
            </div>
          </div>
        </div>
      )}
    </section>
  );
}
