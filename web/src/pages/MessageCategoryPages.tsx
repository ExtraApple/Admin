import { useCallback, useEffect, useMemo, useState, type FormEvent, type ReactNode } from 'react';
import { useSearchParams } from 'react-router-dom';
import { Plus, Pencil, Trash2 } from 'lucide-react';
import { api, ApiError } from '@/lib/api';
import {
  formatOrgOptionHierarchy,
  parseMessageCategoryListQuery,
  serializeMessageCategoryListQuery,
  toApiMessageCategoryQuery,
  type MessageCategoryListQueryState,
} from '@/lib/announcement-query';
import type { MessageCategoryOptions, UserMessageCategory } from '@/lib/models';
import { canAccessMessageCategories } from '@/lib/navigation';
import { useSession } from '@/lib/session';
import { Confirm, ErrorNotice, Notice, PageHeading, ResourceState, Status, useResource } from '@/components/management/shared';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';

export function MessageCategoryGuard({ children }: { children: ReactNode }) {
  const { context } = useSession();
  if (!canAccessMessageCategories(context)) {
    return (
      <div className="management">
        <Notice title="没有访问权限">
          当前账号没有消息分类管理权限（admin.messages.category.manage）。请联系管理员核对授权。
        </Notice>
      </div>
    );
  }
  return <div className="management">{children}</div>;
}

interface CategoryFormState {
  organization_id: number;
  code: string;
  name: string;
  sort: number;
  enabled: boolean;
}

interface CodeTemplate {
  code: string;
  name: string;
}

export function MessageCategoriesPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const query = useMemo(() => parseMessageCategoryListQuery(searchParams), [searchParams]);

  const [listRevision, setListRevision] = useState(0);
  const [flash, setFlash] = useState('');

  const optionsResource = useResource<MessageCategoryOptions>(
    'admin-message-category-options',
    () => api.adminMessageCategories.options(),
  );

  const listKey = useMemo(
    () => `admin-message-categories:${serializeMessageCategoryListQuery(query).toString()}:r=${listRevision}`,
    [query, listRevision],
  );
  const listResource = useResource(listKey, () => api.adminMessageCategories.list(toApiMessageCategoryQuery(query)));

  const templatesResource = useResource(
    `admin-message-category-templates:r=${listRevision}`,
    () => api.adminMessageCategories.list({ page: 1, size: 100 }),
  );

  const orgOptions = useMemo(
    () => formatOrgOptionHierarchy(optionsResource.data?.organizations ?? []),
    [optionsResource.data],
  );

  const codeTemplates = useMemo<CodeTemplate[]>(() => {
    const seen = new Map<string, CodeTemplate>();
    for (const item of templatesResource.data?.items ?? []) {
      if (!seen.has(item.code)) {
        seen.set(item.code, { code: item.code, name: item.name });
      }
    }
    return Array.from(seen.values()).sort((a, b) => a.code.localeCompare(b.code));
  }, [templatesResource.data]);

  const updateQuery = useCallback(
    (patch: Partial<MessageCategoryListQueryState>) => {
      const next: MessageCategoryListQueryState = { ...query, ...patch };
      setSearchParams(serializeMessageCategoryListQuery(next));
    },
    [query, setSearchParams],
  );

  // Create / Edit Dialog state
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editing, setEditing] = useState<UserMessageCategory | null>(null);
  const [form, setForm] = useState<CategoryFormState>({
    organization_id: 0,
    code: '',
    name: '',
    sort: 0,
    enabled: true,
  });
  const [reuseCode, setReuseCode] = useState('');
  const [formBusy, setFormBusy] = useState(false);
  const [formError, setFormError] = useState<unknown>(null);
  const [formValidation, setFormValidation] = useState('');

  // Delete AlertDialog state
  const [deleting, setDeleting] = useState<UserMessageCategory | null>(null);
  const [deleteBusy, setDeleteBusy] = useState(false);
  const [deleteInUseCategory, setDeleteInUseCategory] = useState<UserMessageCategory | null>(null);
  const [deleteError, setDeleteError] = useState<unknown>(null);

  useEffect(() => {
    if (!dialogOpen) {
      setFormError(null);
      setFormValidation('');
      setReuseCode('');
    }
  }, [dialogOpen]);

  function openCreateDialog() {
    const defaultOrgId = query.organizationId || orgOptions[0]?.id || 0;
    setEditing(null);
    setForm({
      organization_id: defaultOrgId,
      code: '',
      name: '',
      sort: 0,
      enabled: true,
    });
    setReuseCode('');
    setFormError(null);
    setFormValidation('');
    setDialogOpen(true);
  }

  function openEditDialog(category: UserMessageCategory) {
    setEditing(category);
    setForm({
      organization_id: category.organization_id,
      code: category.code,
      name: category.name,
      sort: category.sort,
      enabled: category.enabled,
    });
    setFormError(null);
    setFormValidation('');
    setDialogOpen(true);
  }

  function handleReuseTemplate(code: string) {
    setReuseCode(code);
    if (!code) return;
    const found = codeTemplates.find(item => item.code === code);
    if (found) {
      setForm(current => ({
        ...current,
        code: found.code,
        name: found.name,
      }));
    }
  }

  async function handleSubmitForm(event: FormEvent) {
    event.preventDefault();
    setFormValidation('');
    setFormError(null);

    const trimmedCode = form.code.trim();
    const trimmedName = form.name.trim();
    if (!editing && form.organization_id <= 0) {
      setFormValidation('请选择所属组织。');
      return;
    }
    if (!editing && !trimmedCode) {
      setFormValidation('请输入分类编码。');
      return;
    }
    if (!trimmedName) {
      setFormValidation('请输入分类名称。');
      return;
    }

    setFormBusy(true);
    try {
      if (editing) {
        await api.adminMessageCategories.update(editing.id, {
          name: trimmedName,
          sort: form.sort,
          enabled: form.enabled,
        });
        setFlash(`已更新消息分类「${trimmedName}」。`);
      } else {
        await api.adminMessageCategories.create({
          organization_id: form.organization_id,
          code: trimmedCode,
          name: trimmedName,
          sort: form.sort,
          enabled: form.enabled,
        });
        setFlash(`已创建消息分类「${trimmedName}（${trimmedCode}）」。`);
      }
      setDialogOpen(false);
      setDeleteInUseCategory(null);
      setListRevision(v => v + 1);
    } catch (reason) {
      setFormError(reason);
    } finally {
      setFormBusy(false);
    }
  }

  async function handleConfirmDelete() {
    if (!deleting) return;
    setDeleteBusy(true);
    setDeleteError(null);
    setDeleteInUseCategory(null);
    const target = deleting;
    try {
      await api.adminMessageCategories.delete(target.id);
      setDeleting(null);
      setFlash(`已删除消息分类「${target.name}（${target.code}）」。`);
      setListRevision(v => v + 1);
    } catch (reason) {
      setDeleting(null);
      if (reason instanceof ApiError && reason.errorCode === 'MSG_CATEGORY_IN_USE') {
        setDeleteInUseCategory(target);
      } else {
        setDeleteError(reason);
      }
    } finally {
      setDeleteBusy(false);
    }
  }

  const items = listResource.data?.items ?? [];
  const total = listResource.data?.total ?? 0;
  const totalPages = Math.max(1, Math.ceil(total / query.size));
  const duplicateConflict = formError instanceof ApiError && formError.errorCode === 'MSG_STATE_CONFLICT';

  return (
    <section className="management-page">
      <PageHeading
        eyebrow="消息中心"
        title="消息分类"
        intro="按管辖组织维护公告分类编码。跨组织发布公告时，各目标组织需配置相同的已启用分类编码。"
        actions={
          <Button type="button" disabled={orgOptions.length === 0} onClick={openCreateDialog}>
            <Plus size={15} aria-hidden="true" />
            新建分类
          </Button>
        }
      />

      {flash && <p className="mg-success" role="status">{flash}</p>}

      {deleteInUseCategory && (
        <div className="mg-warning ann-inline-alert" role="alert">
          <p>
            分类「{deleteInUseCategory.name}（{deleteInUseCategory.code}）」已被现有公告引用，无法删除。如需停止在后续公告中使用，请改为编辑并停用该分类。
          </p>
          <div className="ann-inline-alert-actions">
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                const target = deleteInUseCategory;
                setDeleteInUseCategory(null);
                openEditDialog({ ...target, enabled: false });
              }}
            >
              前往编辑并停用
            </Button>
            <Button type="button" size="sm" variant="ghost" onClick={() => setDeleteInUseCategory(null)}>
              知道了
            </Button>
          </div>
        </div>
      )}

      {deleteError ? <ErrorNotice error={deleteError} /> : null}

      <Card className="ann-filter-card">
        <div className="ann-filter-bar">
        <label className="ann-filter-field">
          <span>所属组织</span>
          <select
            aria-label="按组织筛选分类"
            value={query.organizationId || ''}
            onChange={event => updateQuery({ organizationId: Number(event.target.value) || 0, page: 1 })}
          >
            <option value="">全部管辖组织</option>
            {orgOptions.map(org => (
              <option key={org.id} value={org.id}>{org.displayLabel}</option>
            ))}
          </select>
        </label>

        <label className="ann-filter-field">
          <span>启停状态</span>
          <select
            aria-label="按启停状态筛选分类"
            value={query.enabledOnly ? 'enabled' : 'all'}
            onChange={event => updateQuery({ enabledOnly: event.target.value === 'enabled', page: 1 })}
          >
            <option value="all">全部状态</option>
            <option value="enabled">仅已启用</option>
          </select>
        </label>

        {(query.organizationId > 0 || query.enabledOnly) && (
          <div className="ann-filter-actions">
            <Button
              type="button"
              variant="outline"
              onClick={() => updateQuery({ organizationId: 0, enabledOnly: false, page: 1 })}
            >
              重置筛选
            </Button>
          </div>
        )}
        </div>
      </Card>

      <ResourceState
        loading={optionsResource.loading || listResource.loading}
        error={optionsResource.error || listResource.error}
        reload={() => {
          optionsResource.reload();
          listResource.reload();
        }}
      />

      {!optionsResource.loading && !listResource.loading && !optionsResource.error && !listResource.error && (
        items.length === 0 ? (
          <Notice title="暂无消息分类">
            当前筛选范围内尚无消息分类。可点击右上角「新建分类」为管辖组织配置公告分类。
          </Notice>
        ) : (
          <Card className="mg-list ann-list-card">
            <div className="mg-table-desktop">
              <Table>
                <caption className="sr-only">消息分类列表</caption>
                <TableHeader>
                  <TableRow>
                    <TableHead scope="col">所属组织</TableHead>
                    <TableHead scope="col">分类编码</TableHead>
                    <TableHead scope="col">分类名称</TableHead>
                    <TableHead scope="col">排序</TableHead>
                    <TableHead scope="col">状态</TableHead>
                    <TableHead scope="col">操作</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {items.map(category => (
                    <TableRow key={category.id}>
                      <TableCell>{category.organization_name || `组织 #${category.organization_id}`}</TableCell>
                      <TableCell><code className="ann-code-pill">{category.code}</code></TableCell>
                      <TableCell className="ann-cell-strong">{category.name}</TableCell>
                      <TableCell className="mg-num">{category.sort}</TableCell>
                      <TableCell><Status value={category.enabled ? 1 : 0} /></TableCell>
                      <TableCell>
                        <div className="ann-row-actions">
                          <Button type="button" size="sm" variant="outline" onClick={() => openEditDialog(category)}>
                            <Pencil size={13} aria-hidden="true" />
                            编辑
                          </Button>
                          <Button type="button" size="sm" variant="ghost" onClick={() => setDeleting(category)}>
                            <Trash2 size={13} aria-hidden="true" />
                            删除
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>

            <div className="mg-mobile-cards" aria-label="消息分类卡片列表">
              {items.map(category => (
                <Card key={category.id} className="mg-mobile-card ann-mobile-card">
                  <div className="ann-mobile-card-head">
                    <div>
                      <strong>{category.name}</strong>
                      <code className="ann-code-pill">{category.code}</code>
                    </div>
                    <Status value={category.enabled ? 1 : 0} />
                  </div>
                  <dl className="mg-summary ann-mobile-dl">
                    <div><dt>所属组织</dt><dd>{category.organization_name || `组织 #${category.organization_id}`}</dd></div>
                    <div><dt>排序</dt><dd className="mg-num">{category.sort}</dd></div>
                  </dl>
                  <div className="ann-row-actions">
                    <Button type="button" size="sm" variant="outline" onClick={() => openEditDialog(category)}>
                      <Pencil size={13} aria-hidden="true" />
                      编辑
                    </Button>
                    <Button type="button" size="sm" variant="ghost" onClick={() => setDeleting(category)}>
                      <Trash2 size={13} aria-hidden="true" />
                      删除
                    </Button>
                  </div>
                </Card>
              ))}
            </div>

            <nav className="mg-pagination" aria-label="分类列表分页">
              <span className="mg-num">范围内共 {total} 项 · 第 {query.page} / {totalPages} 页</span>
              <div>
                <label>
                  每页{' '}
                  <select
                    value={query.size}
                    onChange={event => updateQuery({ size: Number(event.target.value), page: 1 })}
                  >
                    {[10, 20, 50].map(size => <option key={size} value={size}>{size}</option>)}
                  </select>
                </label>
                <Button
                  type="button"
                  variant="outline"
                  disabled={listResource.loading || query.page <= 1}
                  onClick={() => updateQuery({ page: query.page - 1 })}
                >
                  上一页
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  disabled={listResource.loading || query.page >= totalPages}
                  onClick={() => updateQuery({ page: query.page + 1 })}
                >
                  下一页
                </Button>
              </div>
            </nav>
          </Card>
        )
      )}

      <Dialog open={dialogOpen} onOpenChange={open => { if (!formBusy) setDialogOpen(open); }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{editing ? '编辑消息分类' : '新建消息分类'}</DialogTitle>
            <DialogDescription>
              {editing
                ? '所属组织与分类编码创建后保持只读；可修改显示名称、排序或启停状态。'
                : '为单个管辖组织创建公告分类。如需跨组织统一发公告，可复用已有分类编码并切换目标组织。'}
            </DialogDescription>
          </DialogHeader>

          <form className="ann-modal-form" onSubmit={event => void handleSubmitForm(event)}>
            <fieldset disabled={formBusy} className="mg-fieldset">
              {!editing && codeTemplates.length > 0 && (
                <label className="ann-form-field">
                  <span>复用已有编码（可选）</span>
                  <select
                    aria-label="复用已有编码"
                    value={reuseCode}
                    onChange={event => handleReuseTemplate(event.target.value)}
                  >
                    <option value="">不复用，手动填写新编码</option>
                    {codeTemplates.map(tpl => (
                      <option key={tpl.code} value={tpl.code}>
                        {tpl.code} · {tpl.name}
                      </option>
                    ))}
                  </select>
                </label>
              )}

              <label className="ann-form-field">
                <span>所属组织</span>
                {editing ? (
                  <Input
                    value={editing.organization_name || `组织 #${editing.organization_id}`}
                    readOnly
                    disabled
                  />
                ) : (
                  <select
                    aria-label="所属组织"
                    required
                    value={form.organization_id || ''}
                    onChange={event => setForm(current => ({ ...current, organization_id: Number(event.target.value) || 0 }))}
                  >
                    <option value="">请选择所属组织</option>
                    {orgOptions.map(org => (
                      <option key={org.id} value={org.id}>{org.displayLabel}</option>
                    ))}
                  </select>
                )}
              </label>

              <label className="ann-form-field">
                <span>分类编码</span>
                <Input
                  value={form.code}
                  required
                  maxLength={64}
                  readOnly={Boolean(editing)}
                  disabled={Boolean(editing)}
                  placeholder="例如：notice、security、maintenance"
                  onChange={event => setForm(current => ({ ...current, code: event.target.value }))}
                />
              </label>

              <label className="ann-form-field">
                <span>分类名称</span>
                <Input
                  value={form.name}
                  required
                  maxLength={100}
                  placeholder="例如：系统通知、安全公告"
                  onChange={event => setForm(current => ({ ...current, name: event.target.value }))}
                />
              </label>

              <div className="ann-form-row-two">
                <label className="ann-form-field">
                  <span>排序</span>
                  <Input
                    type="number"
                    value={form.sort}
                    onChange={event => setForm(current => ({ ...current, sort: Number(event.target.value) || 0 }))}
                  />
                </label>

                <label className="ann-form-checkbox">
                  <Checkbox
                    checked={form.enabled}
                    onCheckedChange={checked => setForm(current => ({ ...current, enabled: checked === true }))}
                  />
                  <span>启用该分类</span>
                </label>
              </div>
            </fieldset>

            {formValidation && (
              <div className="mg-error" role="alert"><p>{formValidation}</p></div>
            )}
            {duplicateConflict ? (
              <div className="mg-error" role="alert">
                <p>该组织下已存在相同的分类编码「{form.code.trim()}」。请切换其他目标组织或修改分类编码后重试。</p>
              </div>
            ) : formError ? (
              <ErrorNotice error={formError} />
            ) : null}

            <DialogFooter>
              <Button type="button" variant="outline" disabled={formBusy} onClick={() => setDialogOpen(false)}>
                取消
              </Button>
              <Button type="submit" disabled={formBusy}>
                {formBusy ? '正在保存…' : editing ? '保存修改' : '创建分类'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <Confirm
        open={Boolean(deleting)}
        onOpenChange={open => { if (!open && !deleteBusy) setDeleting(null); }}
        title="确认删除消息分类？"
        label="确认删除"
        busy={deleteBusy}
        onConfirm={() => void handleConfirmDelete()}
      >
        {deleting && (
          <p>
            即将删除分类「{deleting.name}（<code>{deleting.code}</code>）」。若该分类已被公告引用，系统将拒绝删除并提示改为停用。
          </p>
        )}
      </Confirm>
    </section>
  );
}
