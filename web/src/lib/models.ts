export interface Page<T> { list: T[]; total: number; page: number; size: number }
export type AuditLogType = 'all' | 'login' | 'operation' | 'permission' | 'data_access';
export type AuditCategory = 'api' | 'login' | 'operation' | 'permission' | 'data_access' | 'message';
export interface AuditLog {
  id: number;
  user_id: number;
  username: string;
  method: string;
  path: string;
  query: string;
  body: string;
  metadata: unknown;
  status: number;
  duration: number;
  client_ip: string;
  user_agent: string;
  category: AuditCategory;
  created_at: string;
}
export interface AuditLogPage extends Page<AuditLog> {}
export interface AuditLogQueryState {
  type: AuditLogType;
  page: number;
  size: number;
  start: string;
  end: string;
  method: string;
  status: string;
  path: string;
  username: string;
  userId: string;
}
export type MenuType = 1 | 2 | 3;
export type RouteState = 'matched' | 'metadata_only' | 'catalog_only' | 'access_mismatch';
export type MenuImpactOperation = 'create' | 'update' | 'delete' | 'bind-apis' | 'clear-apis' | 'sync';
export type ApiImpactOperation = 'update' | 'delete' | 'sync' | 'sync-permissions' | 'align' | 'prune-metadata-only' | 'generate-menu-button';
export type ManagementConflictCode = 'NAV_CONFLICT' | 'API_META_CONFLICT';
export interface ImpactSummary {
  affected_menu_ids?: number[];
  affected_api_ids?: number[];
  affected_role_count: number;
  affected_user_count: number;
  access_version_change: boolean;
  requires_confirmation: boolean;
  created_count?: number;
  skipped_count?: number;
  conflict_count?: number;
}
export interface ImpactPreview<TTarget = unknown> {
  operation: string;
  normalized_target: TTarget;
  preview_fingerprint: string;
  summary: ImpactSummary;
}
export interface MenuSyncItem {
  name: string;
  path: string;
  component: string;
  icon: string;
  permission_code: string;
  parent_path: string;
  sort: number;
  type: number;
}
export interface ApiMetadata {
  id: number;
  name: string;
  method: string;
  path: string;
  group: string;
  permission_code: string;
  remark: string;
  sort: number;
  status: number;
  need_auth: number;
  need_audit: number;
  route_state?: RouteState;
  expected_need_auth?: number;
  expected_permission_code?: string;
}
export interface BoundMenu {
  id: number;
  name: string;
}
export interface BlockedApiItem {
  api_id: number;
  name?: string;
  method: string;
  path: string;
  menus: BoundMenu[];
}
export interface ClearApiItem {
  api_id: number;
  name?: string;
  method: string;
  path: string;
  permission_code: string;
}
export interface AlignApiItem {
  api_id: number;
  name?: string;
  method: string;
  path: string;
  current_need_auth: number;
  expected_need_auth: number;
  current_permission_code: string;
  expected_permission_code: string;
}
export interface PruneApiItem {
  api_id: number;
  name?: string;
  method: string;
  path: string;
  permission_code?: string;
}
export interface ApiImpactTargetDetails {
  align_items?: AlignApiItem[];
  prune_items?: PruneApiItem[];
  clear_items?: ClearApiItem[];
  blocked_items?: BlockedApiItem[];
}
export interface ApiMetadataPage extends Page<ApiMetadata> {}
export interface MenuApi {
  id: number;
  name: string;
  method: string;
  path: string;
  group: string;
  permission_code: string;
  remark: string;
  sort: number;
  status: number;
  need_auth: number;
  need_audit: number;
}
export interface ApiGroupOption { group: string; count: number }
export interface ApiMethodOption { label: string; value: string }
export interface MenuCreateInput {
  parent_id: number;
  name: string;
  path?: string;
  component?: string;
  icon?: string;
  permission_code?: string;
  sort?: number;
  type?: number;
  status?: number;
  expected_fingerprint: string;
}
export interface MenuUpdateInput {
  parent_id?: number;
  name?: string;
  path?: string;
  component?: string;
  icon?: string;
  permission_code?: string;
  sort?: number;
  type?: number;
  status?: number;
  expected_fingerprint: string;
}
export interface MenuSyncRequest {
  routes: MenuSyncItem[];
  expected_fingerprint: string;
}
export interface MenuBindingRequest {
  api_ids: number[];
  permission_code?: string;
  expected_fingerprint: string;
}
export interface MenuClearBindingRequest {
  clear: true;
  expected_fingerprint: string;
}
export interface ApiUpdateInput {
  name?: string;
  group?: string;
  permission_code?: string;
  remark?: string;
  sort?: number;
  status?: number;
  need_audit?: number;
  expected_fingerprint: string;
}
export interface ApiSyncRequest {
  expected_fingerprint: string;
}
export interface ApiPermissionSyncResult {
  created: string[];
  created_count: number;
  updated_api: number;
  cleared_api?: number;
  reclaimed_permissions?: string[];
  blocked?: BlockedApiItem[];
}
export interface ApiSyncResult {
  created: ApiMetadata[];
  count: number;
}
export interface ApiAlignRequest {
  api_ids?: number[];
  expected_fingerprint: string;
}
export interface ApiAlignResult {
  aligned: ApiMetadata[];
  count: number;
  reclaimed_permissions?: string[];
  blocked?: BlockedApiItem[];
}
export interface ApiPruneResult {
  deleted_ids: number[];
  deleted_count: number;
  reclaimed_permissions?: string[];
  blocked?: BlockedApiItem[];
}
export interface GenerateMenuButtonInput {
  parent_id: number;
  name: string;
  sort: number;
  expected_fingerprint: string;
}
export interface ImpactPreviewRequest<TCandidate = unknown> {
  operation: string;
  candidate: TCandidate;
}
export interface UserInfo { id: number; username: string; nickname: string; avatar: string; email: string; role: string; status: number; pending_email?: string; email_verified?: boolean }
export interface EmailVerificationPolicy { enabled: boolean }
export interface EmailVerificationInput { token: string }
export interface CancelEmailVerificationInput { pending_email: string }
export interface AvatarUploadPolicy { max_bytes: number }
export type RoleScopeLevel = 'global' | 'scoped';
export type BindingScopeType = 'global' | 'self' | 'org' | 'org_tree';
export type OverviewScopeMode = 'global' | 'scoped' | 'self';
export interface Role { id: number; name: string; code: string; description: string; sort: number; status: number; scope_level: RoleScopeLevel }
export interface UserRoleBinding {
  role_id: number;
  role_code: string;
  role_name: string;
  role_status: number;
  role_scope_level: RoleScopeLevel;
  scope_type: BindingScopeType;
  organization_id: number;
  organization_name: string;
  manageable: boolean;
}
export interface UserRoleBindingInput {
  role_id: number;
  scope_type: BindingScopeType;
  organization_id: number;
}
export interface RoleBindingItem {
  user_id: number;
  username: string;
  nickname: string;
  user_status: number;
  scope_type: BindingScopeType;
  organization_id: number;
  organization_name: string;
}
export interface RoleBindingsView {
  role_id: number;
  binding_count: number;
  user_count: number;
  has_unmanaged_bindings: boolean;
  bindings: RoleBindingItem[];
}
export interface OrganizationSummary { id: number; name: string }
export interface AdminUser {
  id: number;
  username: string;
  nickname: string;
  avatar: string;
  email: string;
  status: number;
  role_bindings: UserRoleBinding[];
  has_unmanaged_role_bindings: boolean;
  protected: boolean;
  organizations: OrganizationSummary[];
  has_unmanaged_organizations: boolean;
  access_version: number;
}
export interface DeletedAdminUser {
  id: number;
  username: string;
  nickname: string;
  avatar: string;
  email: string;
  status: number;
  deleted_at: string;
  protected: boolean;
  role_bindings: UserRoleBinding[];
  organizations: OrganizationSummary[];
  access_version: number;
}
export interface AdminUserAnonymizeInput {
  confirm_username: string;
}
export interface Permission { id: number; name: string; code: string; group: string; sort: number }
export interface Menu { id: number; parent_id: number; name: string; path: string; component: string; icon: string; permission_code: string; sort: number; type: number; status: number; children?: Menu[] }
export interface Organization { id: number; parent_id: number; name: string; code: string; remark: string; sort: number; status: number; manageable: boolean; children?: Organization[] }
export interface RoleCreateInput {
  name: string;
  code: string;
  description?: string;
  sort: number;
  status: number;
  scope_level: RoleScopeLevel;
}
export interface AdminUserCreateInput {
  username: string;
  password: string;
  email: string;
  nickname?: string;
  status: number;
}
export interface OrganizationCreateInput {
  parent_id: number;
  name: string;
  code: string;
  remark?: string;
  sort: number;
  status: number;
}
export interface UserContext { user: UserInfo; roles: string[]; permissions: string[]; menus: Menu[] }
export interface LoginInput { username: string; password: string; captcha_id: string; captcha_code: string }
export interface SessionGrant { access_token: string; session_id: string }
export interface Captcha { captcha_id: string; captcha_img: string }

export type AuthorizationRiskKind = 'disabled_assigned_menu' | 'missing_menu_permission' | 'used_role_without_permissions' | 'managed_user_without_role';
export type AuthorizationRiskResource = 'role' | 'user';
export interface AuthorizationSessionPolicy { revalidate_on_next_request: boolean }
export interface AuthorizationOverviewScope { scope_mode: OverviewScopeMode; organization_count: number }
export interface AuthorizationOverviewCount { total: number; enabled: number; used?: number; without_role?: number; manageable?: number }
export interface AuthorizationOverviewSummary { roles: AuthorizationOverviewCount; users: AuthorizationOverviewCount; organizations: AuthorizationOverviewCount }
export interface AuthorizationRisk {
  resource: AuthorizationRiskResource;
  resource_id: number;
  resource_name: string;
  issue_count: number;
  issue_kinds: AuthorizationRiskKind[];
  potentially_affected_users: number;
  potentially_affected_organizations: number;
  session_policy: AuthorizationSessionPolicy;
}
export interface AuthorizationRiskSummary { items: AuthorizationRisk[]; total: number; limit: number; has_more: boolean }
export interface AuthorizationOverview { scope: AuthorizationOverviewScope; summary: AuthorizationOverviewSummary; risks: AuthorizationRiskSummary }
export interface AuthorizationRiskPage { scope: AuthorizationOverviewScope; list: AuthorizationRisk[]; total: number; page: number; size: number }
export interface AuthorizationRiskQuery { page?: number; size?: number; kind?: AuthorizationRiskKind; resource?: AuthorizationRiskResource; keyword?: string }

export type MessageStatus = 'draft' | 'scheduled' | 'published' | 'expired' | 'revoked';
export interface UserMessage {
  id: number;
  logical_id: string;
  organization_id: number;
  organization_name: string;
  sender_id: number;
  category_id: number;
  category_name: string;
  kind: 'announcement';
  status: MessageStatus;
  title: string;
  body_html: string;
  image_ids?: number[];
  publish_at?: string;
  expires_at?: string;
  revoked_at?: string;
  read_at?: string;
  read: boolean;
  aggregate_version: number;
}
export interface UserMessageInboxPage {
  items: UserMessage[];
  total: number;
  offset: number;
  limit: number;
}
export interface UnreadMessageCount {
  announcement: number;
  total: number;
}
export interface UserMessageCategory {
  id: number;
  organization_id: number;
  organization_name?: string;
  code: string;
  name: string;
  sort: number;
  enabled: boolean;
}
export interface UserMessageCategoryList {
  items: UserMessageCategory[];
  total: number;
}
export interface MessageWebSocketTicket {
  ticket: string;
  expires_in: number;
}
export interface UserMessageQuery {
  page?: number;
  size?: number;
  read?: boolean;
  category_id?: number;
  keyword?: string;
}
export type AnnouncementPublishMode = 'draft' | 'immediate' | 'scheduled';
export type AnnouncementAudienceType = 'organization' | 'role' | 'all';

export interface AnnouncementAudienceRule {
  organization_id: number;
  type: AnnouncementAudienceType;
  role_id?: number;
  role_name?: string;
}

export interface AdminAnnouncement extends UserMessage {
  sender_name?: string;
  category_code?: string;
  audiences?: AnnouncementAudienceRule[];
}

export interface AdminAnnouncementPage {
  items: AdminAnnouncement[];
  total: number;
  offset: number;
  limit: number;
}

export interface OrganizationOption {
  id: number;
  parent_id: number;
  name: string;
  code: string;
  sort: number;
  status: number;
}

export interface RoleOption {
  id: number;
  code: string;
  name: string;
  sort: number;
}

export interface AnnouncementOptions {
  all_organizations: boolean;
  organizations: OrganizationOption[];
  roles: RoleOption[];
  categories: UserMessageCategory[];
}

export interface MessageCategoryOptions {
  all_organizations: boolean;
  organizations: OrganizationOption[];
}

export interface AdminAnnouncementQuery {
  page?: number;
  size?: number;
  status?: MessageStatus;
  organization_id?: number;
  category_id?: number;
  logical_id?: string;
  keyword?: string;
}

export interface DynamicAudienceTargetInput {
  organization_id: number;
  type: 'organization' | 'role';
  role_id?: number;
}

export interface CreateAnnouncementInput {
  category_code: string;
  title: string;
  markdown: string;
  targets: DynamicAudienceTargetInput[];
  all_users?: boolean;
  publish_mode?: AnnouncementPublishMode;
  publish_at?: string;
  expires_at?: string;
  image_ids?: number[];
}

export interface EditAnnouncementInput {
  category_code?: string;
  title: string;
  markdown: string;
  targets: DynamicAudienceTargetInput[];
  all_users?: boolean;
  publish_at?: string | null;
  expires_at?: string | null;
  image_ids?: number[];
}

export interface PublishAnnouncementInput {
  image_ids?: number[];
  immediate?: boolean;
}

export interface TemporaryMessageImage {
  id: number;
  expires_at: string;
}

export interface AdminMessageCategoryQuery {
  page?: number;
  size?: number;
  organization_id?: number;
  enabled_only?: boolean;
}

export interface CreateMessageCategoryInput {
  organization_id: number;
  code: string;
  name: string;
  sort: number;
  enabled: boolean;
}

export interface UpdateMessageCategoryInput {
  name?: string;
  sort?: number;
  enabled?: boolean;
}
