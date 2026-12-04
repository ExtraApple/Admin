import { useEffect, useId, useRef, useState } from 'react';
import { Clock, ImagePlus, Trash2 } from 'lucide-react';
import { api, errorMessage } from '@/lib/api';
import { Button } from '@/components/ui/button';
import { MessageAttachments } from './MessageAttachments';

export const MAX_ANNOUNCEMENT_IMAGE_BYTES = 5 * 1024 * 1024;
const ALLOWED_IMAGE_TYPES = new Set(['image/jpeg', 'image/png', 'image/webp']);

export interface PendingUploadedImage {
  id: number;
  name: string;
  expiresAt: string;
  previewUrl: string;
}

export function formatRemainingTtl(expiresAt: string, nowMs: number): { expired: boolean; label: string } {
  const target = Date.parse(expiresAt);
  if (!Number.isFinite(target)) return { expired: false, label: '有效期未知' };
  const diffSec = Math.floor((target - nowMs) / 1000);
  if (diffSec <= 0) return { expired: true, label: '已过期，请移除后重传' };
  const mins = Math.floor(diffSec / 60);
  const secs = diffSec % 60;
  return { expired: false, label: `未绑定剩余 ${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}` };
}

export function AnnouncementImageUploader({
  pendingImages,
  onPendingChange,
  boundMessageId,
  boundImageIds,
  disabled = false,
}: {
  pendingImages: readonly PendingUploadedImage[];
  onPendingChange: (next: PendingUploadedImage[]) => void;
  boundMessageId?: number;
  boundImageIds?: readonly number[];
  disabled?: boolean;
}) {
  const inputId = useId();
  const inputRef = useRef<HTMLInputElement>(null);
  const [uploading, setUploading] = useState(false);
  const [uploadError, setUploadError] = useState('');
  const [nowMs, setNowMs] = useState(() => Date.now());

  useEffect(() => {
    if (pendingImages.length === 0) return;
    setNowMs(Date.now());
    const timer = window.setInterval(() => {
      setNowMs(Date.now());
    }, 1000);
    return () => window.clearInterval(timer);
  }, [pendingImages.length]);

  async function handleFileSelect(files: FileList | null) {
    if (!files || files.length === 0) return;
    const file = files[0];
    if (inputRef.current) inputRef.current.value = '';
    setUploadError('');

    if (!ALLOWED_IMAGE_TYPES.has(file.type)) {
      setUploadError('仅支持上传 JPEG、PNG 或 WebP 格式的图片。');
      return;
    }
    if (file.size <= 0) {
      setUploadError('所选图片文件为空，请重新选择。');
      return;
    }
    if (file.size > MAX_ANNOUNCEMENT_IMAGE_BYTES) {
      setUploadError('单张图片不能超过 5 MB，请压缩后再上传。');
      return;
    }

    setUploading(true);
    try {
      const uploaded = await api.adminAnnouncements.uploadImage(file);
      const previewUrl = URL.createObjectURL(file);
      onPendingChange([
        ...pendingImages,
        {
          id: uploaded.id,
          name: file.name,
          expiresAt: uploaded.expires_at,
          previewUrl,
        },
      ]);
    } catch (reason) {
      setUploadError(errorMessage(reason));
    } finally {
      setUploading(false);
    }
  }

  function handleRemovePending(id: number) {
    const target = pendingImages.find(item => item.id === id);
    if (target) {
      URL.revokeObjectURL(target.previewUrl);
    }
    onPendingChange(pendingImages.filter(item => item.id !== id));
  }

  const hasBoundImages = Boolean(boundMessageId && boundImageIds && boundImageIds.length > 0);

  return (
    <div className="ann-uploader">
      {hasBoundImages && boundMessageId && boundImageIds && (
        <div className="ann-bound-gallery">
          <MessageAttachments
            messageId={boundMessageId}
            imageIds={boundImageIds}
            imageUrlBuilder={api.adminAnnouncements.imageUrl}
            title={`已绑定历史图片（${boundImageIds.length}）`}
            subtitle="历史附件只读保留 · 新上传图片将追加绑定"
          />
          <p className="ann-uploader-hint">
            已绑定的历史附件不支持解绑或删除；保存本次编辑后，下方新上传的图片会追加绑定至本条公告。
          </p>
        </div>
      )}

      <div className="ann-uploader-bar">
        <input
          ref={inputRef}
          id={inputId}
          type="file"
          accept="image/jpeg,image/png,image/webp"
          className="sr-only"
          disabled={disabled || uploading}
          onChange={event => void handleFileSelect(event.target.files)}
        />
        <Button
          type="button"
          variant="outline"
          disabled={disabled || uploading}
          onClick={() => inputRef.current?.click()}
        >
          <ImagePlus size={15} aria-hidden="true" />
          {uploading ? '正在上传图片…' : hasBoundImages ? '追加上传附件图片' : '上传附件图片'}
        </Button>
        <span className="ann-uploader-rule">
          支持 JPEG / PNG / WebP，单张 ≤ 5 MB（≤ 4096px）；临时图片未提交绑定将在 15 分钟后自动失效。
        </span>
      </div>

      {uploadError && (
        <div className="mg-error" role="alert">
          <p>{uploadError}</p>
        </div>
      )}

      {pendingImages.length > 0 && (
        <div className="ann-pending-grid" aria-label="待绑定临时图片">
          {pendingImages.map(item => {
            const ttl = formatRemainingTtl(item.expiresAt, nowMs);
            return (
              <div key={item.id} className={`ann-pending-card ${ttl.expired ? 'is-expired' : ''}`}>
                <div className="ann-pending-thumb">
                  <img src={item.previewUrl} alt={`待绑定图片 ${item.name}`} />
                </div>
                <div className="ann-pending-meta">
                  <div className="ann-pending-name" title={item.name}>
                    #{item.id} · {item.name}
                  </div>
                  <div className={`ann-pending-ttl ${ttl.expired ? 'is-expired' : ''}`}>
                    <Clock size={12} aria-hidden="true" />
                    <span>{ttl.label}</span>
                  </div>
                </div>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={disabled}
                  aria-label={`移除待绑定图片 ${item.name}`}
                  onClick={() => handleRemovePending(item.id)}
                >
                  <Trash2 size={14} aria-hidden="true" />
                  移除
                </Button>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
