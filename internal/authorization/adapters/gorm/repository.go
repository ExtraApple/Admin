package gormadapter

import (
	"context"
	"errors"
	"sort"

	"admin/internal/authorization/application"
	"admin/internal/authorization/domain"
	platformdatabase "admin/internal/platform/database"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (repository *Repository) connection(ctx context.Context) *gorm.DB {
	return platformdatabase.FromContext(ctx, repository.db)
}

func (repository *Repository) ListRoles(ctx context.Context, offset, limit int) ([]domain.Role, int64, error) {
	db := repository.connection(ctx)
	var total int64
	if err := db.Model(&Role{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var records []Role
	if err := db.Order("sort asc, id asc").Limit(limit).Offset(offset).Find(&records).Error; err != nil {
		return nil, 0, err
	}
	result := make([]domain.Role, len(records))
	for index := range records {
		result[index] = roleToDomain(records[index])
	}
	return result, total, nil
}

func (repository *Repository) ListEnabledRoles(ctx context.Context) ([]domain.Role, error) {
	var records []Role
	if err := repository.connection(ctx).Where("status = ?", 1).Order("sort asc, id asc").Find(&records).Error; err != nil {
		return nil, err
	}
	result := make([]domain.Role, len(records))
	for index := range records {
		result[index] = roleToDomain(records[index])
	}
	return result, nil
}

func (repository *Repository) ListRolesByIDs(ctx context.Context, roleIDs []uint) ([]domain.Role, error) {
	ids := uniqueIDs(roleIDs)
	if len(ids) == 0 {
		return []domain.Role{}, nil
	}
	var records []Role
	if err := repository.connection(ctx).Unscoped().Where("id IN ?", ids).Order("sort asc, id asc").Find(&records).Error; err != nil {
		return nil, err
	}
	result := make([]domain.Role, len(records))
	for index := range records {
		result[index] = roleToDomain(records[index])
	}
	return result, nil
}

var _ application.RoleCatalogReader = (*Repository)(nil)

func (repository *Repository) FindRole(ctx context.Context, roleID uint) (domain.Role, error) {
	var record Role
	if err := repository.connection(ctx).First(&record, roleID).Error; err != nil {
		return domain.Role{}, mapNotFound(err)
	}
	return roleToDomain(record), nil
}

// LockRole is the shared target-row barrier for role references and lifecycle writes.
func (repository *Repository) LockRole(ctx context.Context, roleID uint) (domain.Role, error) {
	var record Role
	if err := repository.connection(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).First(&record, roleID).Error; err != nil {
		return domain.Role{}, mapNotFound(err)
	}
	return roleToDomain(record), nil
}

func (repository *Repository) LockRoles(ctx context.Context, roleIDs []uint) ([]domain.Role, error) {
	ids := uniqueIDs(roleIDs)
	if len(ids) == 0 {
		return []domain.Role{}, nil
	}
	var records []Role
	if err := repository.connection(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id IN ?", ids).Order("id asc").Find(&records).Error; err != nil {
		return nil, err
	}
	roles := make([]domain.Role, len(records))
	for index, record := range records {
		roles[index] = roleToDomain(record)
	}
	return roles, nil
}

func (repository *Repository) UserRoleRefs(ctx context.Context, userIDs []uint) ([]application.UserRoleReference, error) {
	ids := uniqueIDs(userIDs)
	if len(ids) == 0 {
		return []application.UserRoleReference{}, nil
	}
	references := []application.UserRoleReference{}
	err := repository.connection(ctx).Model(&UserRole{}).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("user_id, role_id").Where("user_id IN ?", ids).
		Order("user_id asc, role_id asc").Find(&references).Error
	return references, err
}

func (repository *Repository) OrgRefRoleIDs(ctx context.Context, organizationID uint) ([]uint, error) {
	var roleIDs []uint
	err := repository.connection(ctx).Model(&RoleDataScope{}).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("organization_id = ?", organizationID).
		Order("role_id asc").Pluck("role_id", &roleIDs).Error
	return nonNilIDs(roleIDs), err
}

func (repository *Repository) RoleNameExists(ctx context.Context, name string, exceptID uint) (bool, error) {
	return repository.roleFieldExists(ctx, "name", name, exceptID)
}

func (repository *Repository) RoleCodeExists(ctx context.Context, code string, exceptID uint) (bool, error) {
	return repository.roleFieldExists(ctx, "code", code, exceptID)
}

func (repository *Repository) roleFieldExists(ctx context.Context, field, value string, exceptID uint) (bool, error) {
	query := repository.connection(ctx).Model(&Role{}).Where(field+" = ?", value)
	if exceptID != 0 {
		query = query.Where("id != ?", exceptID)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (repository *Repository) CreateRole(ctx context.Context, role *domain.Role) error {
	record := roleFromDomain(*role)
	db := repository.connection(ctx)
	if err := db.Create(&record).Error; err != nil {
		return err
	}
	if role.Status == 0 && record.Status != 0 {
		if err := db.Model(&record).UpdateColumn("status", 0).Error; err != nil {
			return err
		}
		record.Status = 0
	}
	role.ID = record.ID
	return nil
}

func (repository *Repository) UpdateRole(ctx context.Context, role domain.Role) error {
	return repository.connection(ctx).Model(&Role{}).Where("id = ?", role.ID).Updates(map[string]any{
		"name": role.Name, "code": role.Code, "description": role.Description,
		"sort": role.Sort, "status": role.Status, "data_scope": string(role.DataScope),
	}).Error
}

func (repository *Repository) DeleteRole(ctx context.Context, roleID uint) error {
	db := repository.connection(ctx)
	if err := db.Where("role_id = ?", roleID).Delete(&UserRole{}).Error; err != nil {
		return err
	}
	if err := db.Where("role_id = ?", roleID).Delete(&RolePermission{}).Error; err != nil {
		return err
	}
	if err := db.Where("role_id = ?", roleID).Delete(&RoleDataScope{}).Error; err != nil {
		return err
	}
	return db.Unscoped().Delete(&Role{}, roleID).Error
}

func (repository *Repository) UserIDsByRole(ctx context.Context, roleID uint) ([]uint, error) {
	var ids []uint
	if err := repository.connection(ctx).Model(&UserRole{}).Clauses(clause.Locking{Strength: "UPDATE"}).Where("role_id = ?", roleID).Order("user_id asc").Pluck("user_id", &ids).Error; err != nil {
		return nil, err
	}
	return nonNilIDs(ids), nil
}

func (repository *Repository) RoleIDsByUser(ctx context.Context, userID uint) ([]uint, error) {
	var roleIDs []uint
	if err := repository.connection(ctx).Model(&UserRole{}).Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", userID).Order("role_id asc").Pluck("role_id", &roleIDs).Error; err != nil {
		return nil, err
	}
	return nonNilIDs(roleIDs), nil
}
func (repository *Repository) UserRoleSummaries(ctx context.Context, userIDs []uint) ([]application.UserRoleSummary, error) {
	ids := uniqueIDs(userIDs)
	if len(ids) == 0 {
		return []application.UserRoleSummary{}, nil
	}
	var summaries []application.UserRoleSummary
	err := repository.connection(ctx).Model(&Role{}).
		Select("user_roles.user_id AS user_id, roles.id AS role_id, roles.code AS code, roles.name AS name, roles.status AS status").
		Joins("JOIN user_roles ON user_roles.role_id = roles.id").
		Where("user_roles.user_id IN ?", ids).
		Order("user_roles.user_id asc, roles.sort asc, roles.id asc").
		Scan(&summaries).Error
	if err != nil {
		return nil, err
	}
	if summaries == nil {
		summaries = []application.UserRoleSummary{}
	}
	return summaries, nil
}
func (repository *Repository) RolePermissionFacts(ctx context.Context, roleIDs []uint) ([]application.RolePermissionFact, error) {
	ids := uniqueIDs(roleIDs)
	if len(ids) == 0 {
		return []application.RolePermissionFact{}, nil
	}
	var facts []application.RolePermissionFact
	err := repository.connection(ctx).Model(&RolePermission{}).
		Select("role_permissions.role_id AS role_id, permissions.code AS code").
		Joins("JOIN permissions ON permissions.id = role_permissions.permission_id").
		Where("role_permissions.role_id IN ?", ids).
		Order("role_permissions.role_id asc, permissions.sort asc, permissions.id asc").
		Scan(&facts).Error
	if err != nil {
		return nil, err
	}
	if facts == nil {
		facts = []application.RolePermissionFact{}
	}
	return facts, nil
}

func (repository *Repository) ApplyUserRoleChanges(ctx context.Context, userID uint, addedRoleIDs, removedRoleIDs []uint) error {
	db := repository.connection(ctx)
	if len(removedRoleIDs) > 0 {
		if err := db.Where("user_id = ? AND role_id IN ?", userID, removedRoleIDs).Delete(&UserRole{}).Error; err != nil {
			return err
		}
	}
	if len(addedRoleIDs) == 0 {
		return nil
	}
	relations := make([]UserRole, len(addedRoleIDs))
	for index, roleID := range addedRoleIDs {
		relations[index] = UserRole{UserID: userID, RoleID: roleID}
	}
	return db.Create(&relations).Error
}

func (repository *Repository) ApplyRoleUserChanges(ctx context.Context, roleID uint, addedUserIDs, removedUserIDs []uint) error {
	db := repository.connection(ctx)
	if len(removedUserIDs) > 0 {
		if err := db.Where("role_id = ? AND user_id IN ?", roleID, removedUserIDs).Delete(&UserRole{}).Error; err != nil {
			return err
		}
	}
	if len(addedUserIDs) == 0 {
		return nil
	}
	records := make([]UserRole, len(addedUserIDs))
	for index, userID := range addedUserIDs {
		records[index] = UserRole{UserID: userID, RoleID: roleID}
	}
	return db.Create(&records).Error
}

func (repository *Repository) DeleteUserRoles(ctx context.Context, userID uint) error {
	return repository.connection(ctx).Where("user_id = ?", userID).Delete(&UserRole{}).Error
}

func (repository *Repository) ReplaceRoleDataScope(ctx context.Context, roleID uint, scope domain.DataScope, organizationIDs []uint) error {
	db := repository.connection(ctx)
	if err := db.Model(&Role{}).Where("id = ?", roleID).Update("data_scope", string(scope)).Error; err != nil {
		return err
	}
	if err := db.Where("role_id = ?", roleID).Delete(&RoleDataScope{}).Error; err != nil {
		return err
	}
	ids := uniqueIDs(organizationIDs)
	if scope != domain.DataScopeCustom || len(ids) == 0 {
		return nil
	}
	records := make([]RoleDataScope, len(ids))
	for index, organizationID := range ids {
		records[index] = RoleDataScope{RoleID: roleID, OrganizationID: organizationID}
	}
	return db.Create(&records).Error
}

func (repository *Repository) RoleDataScope(ctx context.Context, roleID uint) (domain.RoleDataScope, error) {
	role, err := repository.FindRole(ctx, roleID)
	if err != nil {
		return domain.RoleDataScope{}, err
	}
	ids, err := repository.CustomOrganizationIDs(ctx, roleID)
	if err != nil {
		return domain.RoleDataScope{}, err
	}
	return domain.RoleDataScope{RoleID: roleID, DataScope: role.DataScope, OrganizationIDs: ids}, nil
}

func (repository *Repository) RolesForUser(ctx context.Context, userID uint) ([]domain.Role, error) {
	return repository.rolesForUser(ctx, userID, false)
}

func (repository *Repository) CurrentRolesForUser(ctx context.Context, userID uint) ([]domain.Role, error) {
	return repository.rolesForUser(ctx, userID, true)
}

func (repository *Repository) rolesForUser(ctx context.Context, userID uint, current bool) ([]domain.Role, error) {
	var records []Role
	query := repository.connection(ctx).Model(&Role{})
	if current {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"}).Order("roles.id asc")
	} else {
		query = query.Order("roles.sort asc, roles.id asc")
	}
	if err := query.
		Joins("JOIN user_roles ON user_roles.role_id = roles.id").
		Where("user_roles.user_id = ? AND roles.status = ?", userID, 1).
		Find(&records).Error; err != nil {
		return nil, err
	}
	result := make([]domain.Role, len(records))
	for index := range records {
		result[index] = roleToDomain(records[index])
	}
	return result, nil
}

func (repository *Repository) CustomOrganizationIDs(ctx context.Context, roleID uint) ([]uint, error) {
	return repository.customOrganizationIDs(ctx, roleID, false)
}

func (repository *Repository) CustomOrgIDs(ctx context.Context, roleID uint) ([]uint, error) {
	return repository.customOrganizationIDs(ctx, roleID, true)
}

func (repository *Repository) customOrganizationIDs(ctx context.Context, roleID uint, current bool) ([]uint, error) {
	var ids []uint
	query := repository.connection(ctx).Model(&RoleDataScope{})
	if current {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := query.Where("role_id = ?", roleID).Order("organization_id asc").Pluck("organization_id", &ids).Error; err != nil {
		return nil, err
	}
	return nonNilIDs(ids), nil
}
func (repository *Repository) UserIDsByRoleIDs(ctx context.Context, roleIDs []uint) ([]uint, error) {
	roleIDs = uniqueIDs(roleIDs)
	if len(roleIDs) == 0 {
		return []uint{}, nil
	}
	// Hold the same role barrier as membership writers before reading dependents.
	var roles []Role
	if err := repository.connection(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", roleIDs).Order("id asc").Find(&roles).Error; err != nil {
		return nil, err
	}
	var ids []uint
	err := repository.connection(ctx).Model(&UserRole{}).Clauses(clause.Locking{Strength: "UPDATE"}).Where("role_id IN ?", uniqueIDs(roleIDs)).Order("role_id asc, user_id asc").Pluck("user_id", &ids).Error
	return uniqueIDs(ids), err
}

func (repository *Repository) RoleIDsByPermissionCode(ctx context.Context, code string) ([]uint, error) {
	var ids []uint
	err := repository.connection(ctx).Model(&RolePermission{}).Clauses(clause.Locking{Strength: "UPDATE"}).
		Joins("JOIN permissions ON permissions.id = role_permissions.permission_id AND permissions.deleted_at IS NULL").
		Where("permissions.code = ?", code).Order("role_permissions.role_id asc").Pluck("role_permissions.role_id", &ids).Error
	return uniqueIDs(ids), err
}

func (repository *Repository) LockPermissionByCode(ctx context.Context, code string) (domain.Permission, bool, error) {
	var record Permission
	err := repository.connection(ctx).Unscoped().Clauses(clause.Locking{Strength: "UPDATE"}).Where("code = ?", code).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.Permission{}, false, nil
	}
	if err != nil {
		return domain.Permission{}, false, err
	}
	permission, err := permissionToDomain(record)
	return permission, true, err
}

// LockPermissionsByCodes acquires the complete known code set by target ID before
// Navigation ensures or merges individual permissions.
func (repository *Repository) LockPermissionsByCodes(ctx context.Context, codes []string) error {
	if len(codes) == 0 {
		return nil
	}
	var records []Permission
	return repository.connection(ctx).Unscoped().Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("code IN ?", codes).Order("id asc").Find(&records).Error
}

// ExistingPermissionCodes reads current owner facts under the batch's permission
// locks. Including deleted rows distinguishes restoration from a new resource.
func (repository *Repository) ExistingPermissionCodes(ctx context.Context, codes []string, includeDeleted bool) ([]string, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	query := repository.connection(ctx).Model(&Permission{}).Clauses(clause.Locking{Strength: "UPDATE"})
	if includeDeleted {
		query = query.Unscoped()
	}
	var existing []string
	err := query.Where("code IN ?", codes).Order("id asc").Pluck("code", &existing).Error
	return existing, err
}

func (repository *Repository) EnsurePermissionByCode(ctx context.Context, code, name, group string, sort int) (domain.Permission, bool, error) {
	permissionCode, err := domain.NewPermissionCode(code)
	if err != nil {
		return domain.Permission{}, false, err
	}
	permission, found, err := repository.LockPermissionByCode(ctx, permissionCode.String())
	if err != nil {
		return domain.Permission{}, false, err
	}
	if found {
		var record Permission
		if err := repository.connection(ctx).Unscoped().Clauses(clause.Locking{Strength: "UPDATE"}).Where("code = ?", permissionCode.String()).First(&record).Error; err != nil {
			return domain.Permission{}, false, err
		}
		if record.DeletedAt.Valid {
			if err := repository.connection(ctx).Unscoped().Model(&record).Updates(map[string]any{"deleted_at": nil}).Error; err != nil {
				return domain.Permission{}, false, err
			}
			permission, _ = permissionToDomain(record)
		}
		return permission, false, nil
	}
	permission = domain.Permission{Name: name, Code: permissionCode, Group: group, Sort: sort}
	if err := repository.CreatePermission(ctx, &permission); err != nil {
		return domain.Permission{}, false, err
	}
	return permission, true, nil
}

func (repository *Repository) MergePermissionRoles(ctx context.Context, fromPermissionID, toPermissionID uint) error {
	db := repository.connection(ctx)
	for _, permissionID := range uniqueIDs([]uint{fromPermissionID, toPermissionID}) {
		if _, err := repository.LockPermission(ctx, permissionID); err != nil {
			return err
		}
	}
	var roles []RolePermission
	if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("permission_id = ?", fromPermissionID).Order("role_id asc").Find(&roles).Error; err != nil {
		return err
	}
	for _, role := range roles {
		if _, err := repository.LockRole(ctx, role.RoleID); err != nil {
			return err
		}
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&RolePermission{RoleID: role.RoleID, PermissionID: toPermissionID}).Error; err != nil {
			return err
		}
	}
	return db.Where("permission_id = ?", fromPermissionID).Delete(&RolePermission{}).Error
}

type PermRoleRef struct {
	AnyRole      bool
	NonProtected bool
}

func (repository *Repository) PermRoleUsage(ctx context.Context, permissionID uint) (PermRoleRef, error) {
	var references []RolePermission
	if err := repository.connection(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("permission_id = ?", permissionID).Order("role_id asc").Find(&references).Error; err != nil {
		return PermRoleRef{}, err
	}
	if len(references) == 0 {
		return PermRoleRef{}, nil
	}
	roleIDs := make([]uint, 0, len(references))
	for _, ref := range references {
		roleIDs = append(roleIDs, ref.RoleID)
	}
	var roles []Role
	if err := repository.connection(ctx).Where("id IN ?", uniqueIDs(roleIDs)).Find(&roles).Error; err != nil {
		return PermRoleRef{}, err
	}
	usage := PermRoleRef{AnyRole: true}
	for _, role := range roles {
		if !domain.IsProtectedRole(role.Code) {
			usage.NonProtected = true
			break
		}
	}
	return usage, nil
}

func (repository *Repository) DeleteNavPermission(ctx context.Context, permissionID uint) error {
	db := repository.connection(ctx)
	if _, err := repository.LockPermission(ctx, permissionID); err != nil {
		return err
	}
	if err := db.Where("permission_id = ?", permissionID).Delete(&RolePermission{}).Error; err != nil {
		return err
	}
	return db.Unscoped().Delete(&Permission{}, permissionID).Error
}

func (repository *Repository) ListPermissions(ctx context.Context, offset, limit int) ([]domain.Permission, int64, error) {
	db := repository.connection(ctx)
	var total int64
	if err := db.Model(&Permission{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var records []Permission
	if err := db.Order("sort asc, id asc").Limit(limit).Offset(offset).Find(&records).Error; err != nil {
		return nil, 0, err
	}
	permissions, _, err := permissionsToDomain(records)
	return permissions, total, err
}

func (repository *Repository) FindPermission(ctx context.Context, permissionID uint) (domain.Permission, error) {
	var record Permission
	if err := repository.connection(ctx).First(&record, permissionID).Error; err != nil {
		return domain.Permission{}, mapNotFound(err)
	}
	return permissionToDomain(record)
}

func (repository *Repository) LockPermission(ctx context.Context, permissionID uint) (domain.Permission, error) {
	var record Permission
	if err := repository.connection(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).First(&record, permissionID).Error; err != nil {
		return domain.Permission{}, mapNotFound(err)
	}
	return permissionToDomain(record)
}

func (repository *Repository) PermissionCodeExists(ctx context.Context, code string) (bool, error) {
	var count int64
	if err := repository.connection(ctx).Model(&Permission{}).Where("code = ?", code).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (repository *Repository) CreatePermission(ctx context.Context, permission *domain.Permission) error {
	record := permissionFromDomain(*permission)
	if err := repository.connection(ctx).Create(&record).Error; err != nil {
		return err
	}
	permission.ID = record.ID
	return nil
}

func (repository *Repository) UpdatePermission(ctx context.Context, permission domain.Permission) error {
	return repository.connection(ctx).Model(&Permission{}).Where("id = ?", permission.ID).Updates(map[string]any{
		"name": permission.Name, "group": permission.Group, "sort": permission.Sort,
	}).Error
}

func (repository *Repository) DeletePermission(ctx context.Context, permissionID uint) error {
	db := repository.connection(ctx)
	if err := db.Where("permission_id = ?", permissionID).Delete(&RolePermission{}).Error; err != nil {
		return err
	}
	return db.Unscoped().Delete(&Permission{}, permissionID).Error
}

func (repository *Repository) RoleIDsByPermission(ctx context.Context, permissionID uint) ([]uint, error) {
	var ids []uint
	if err := repository.connection(ctx).Model(&RolePermission{}).Clauses(clause.Locking{Strength: "UPDATE"}).Where("permission_id = ?", permissionID).Order("role_id asc").Pluck("role_id", &ids).Error; err != nil {
		return nil, err
	}
	return nonNilIDs(ids), nil
}

func (repository *Repository) ReplaceRolePermissions(ctx context.Context, roleID uint, permissionIDs []uint) error {
	db := repository.connection(ctx)
	if err := db.Where("role_id = ?", roleID).Delete(&RolePermission{}).Error; err != nil {
		return err
	}
	ids := uniqueIDs(permissionIDs)
	if len(ids) == 0 {
		return nil
	}
	records := make([]RolePermission, len(ids))
	for index, permissionID := range ids {
		records[index] = RolePermission{RoleID: roleID, PermissionID: permissionID}
	}
	return db.Create(&records).Error
}

// CurrentRolePermissionIDs reads configured references, including any that are
// not visible through live permission queries, after the caller locks the role.
func (repository *Repository) CurrentRolePermissionIDs(ctx context.Context, roleID uint) ([]uint, error) {
	var ids []uint
	err := repository.connection(ctx).Model(&RolePermission{}).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("role_id = ?", roleID).Order("permission_id asc").Pluck("permission_id", &ids).Error
	return nonNilIDs(ids), err
}

func (repository *Repository) PermissionsByRole(ctx context.Context, roleID uint) ([]domain.Permission, error) {
	var records []Permission
	if err := repository.connection(ctx).Model(&Permission{}).
		Joins("JOIN role_permissions ON role_permissions.permission_id = permissions.id").
		Where("role_permissions.role_id = ?", roleID).
		Order("permissions.sort asc, permissions.id asc").Find(&records).Error; err != nil {
		return nil, err
	}
	permissions, _, err := permissionsToDomain(records)
	return permissions, err
}

func (repository *Repository) PermissionCodesForUser(ctx context.Context, userID uint) ([]string, error) {
	var codes []string
	if err := repository.connection(ctx).Model(&Permission{}).
		Distinct("permissions.code").
		Joins("JOIN role_permissions ON role_permissions.permission_id = permissions.id").
		Joins("JOIN roles ON roles.id = role_permissions.role_id AND roles.deleted_at IS NULL AND roles.status = 1").
		Joins("JOIN user_roles ON user_roles.role_id = roles.id").
		Where("user_roles.user_id = ?", userID).
		Order("permissions.code asc").Pluck("permissions.code", &codes).Error; err != nil {
		return nil, err
	}
	return nonNilStrings(codes), nil
}

func (repository *Repository) AllPermissionCodes(ctx context.Context) ([]string, error) {
	var codes []string
	if err := repository.connection(ctx).Model(&Permission{}).Order("`group` asc, sort asc, id asc").Pluck("code", &codes).Error; err != nil {
		return nil, err
	}
	return nonNilStrings(codes), nil
}

func (repository *Repository) ListPermissionGroups(ctx context.Context, offset, limit int) ([]domain.PermissionGroup, int64, error) {
	db := repository.connection(ctx)
	var total int64
	if err := db.Model(&PermissionGroup{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var records []PermissionGroup
	if err := db.Order("sort asc, id asc").Limit(limit).Offset(offset).Find(&records).Error; err != nil {
		return nil, 0, err
	}
	result := make([]domain.PermissionGroup, len(records))
	for index, record := range records {
		result[index] = domain.PermissionGroup{ID: record.ID, Name: record.Name, Sort: record.Sort}
	}
	return result, total, nil
}

func (repository *Repository) FindPermissionGroup(ctx context.Context, groupID uint) (domain.PermissionGroup, error) {
	var record PermissionGroup
	if err := repository.connection(ctx).First(&record, groupID).Error; err != nil {
		return domain.PermissionGroup{}, mapNotFound(err)
	}
	return domain.PermissionGroup{ID: record.ID, Name: record.Name, Sort: record.Sort}, nil
}

func (repository *Repository) GroupNameExists(ctx context.Context, name string, exceptID uint) (bool, error) {
	query := repository.connection(ctx).Model(&PermissionGroup{}).Where("name = ?", name)
	if exceptID != 0 {
		query = query.Where("id != ?", exceptID)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (repository *Repository) CreatePermissionGroup(ctx context.Context, group *domain.PermissionGroup) error {
	record := PermissionGroup{Name: group.Name, Sort: group.Sort}
	if err := repository.connection(ctx).Create(&record).Error; err != nil {
		return err
	}
	group.ID = record.ID
	return nil
}

func (repository *Repository) UpdatePermissionGroup(ctx context.Context, group domain.PermissionGroup) error {
	return repository.connection(ctx).Model(&PermissionGroup{}).Where("id = ?", group.ID).Updates(map[string]any{"name": group.Name, "sort": group.Sort}).Error
}

func (repository *Repository) DeletePermissionGroup(ctx context.Context, groupID uint) error {
	return repository.connection(ctx).Unscoped().Delete(&PermissionGroup{}, groupID).Error
}

func roleToDomain(record Role) domain.Role {
	scope, err := domain.ParseDataScope(record.DataScope)
	if err != nil {
		scope = domain.DataScopeAll
	}
	return domain.Role{ID: record.ID, Name: record.Name, Code: record.Code, Description: record.Description, Sort: record.Sort, Status: record.Status, DataScope: scope}
}

func roleFromDomain(role domain.Role) Role {
	return Role{Name: role.Name, Code: role.Code, Description: role.Description, Sort: role.Sort, Status: role.Status, DataScope: string(role.DataScope)}
}

func permissionToDomain(record Permission) (domain.Permission, error) {
	code, err := domain.NewPermissionCode(record.Code)
	if err != nil {
		return domain.Permission{}, err
	}
	return domain.Permission{ID: record.ID, Name: record.Name, Code: code, Group: record.Group, Sort: record.Sort}, nil
}

func permissionFromDomain(permission domain.Permission) Permission {
	return Permission{Name: permission.Name, Code: permission.Code.String(), Group: permission.Group, Sort: permission.Sort}
}

func permissionsToDomain(records []Permission) ([]domain.Permission, int64, error) {
	result := make([]domain.Permission, len(records))
	for index, record := range records {
		permission, err := permissionToDomain(record)
		if err != nil {
			return nil, 0, err
		}
		result[index] = permission
	}
	return result, int64(len(records)), nil
}

func mapNotFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return application.ErrNotFound
	}
	return err
}

func uniqueIDs(ids []uint) []uint {
	result := make([]uint, 0, len(ids))
	seen := make(map[uint]struct{}, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func nonNilIDs(ids []uint) []uint {
	if ids == nil {
		return []uint{}
	}
	return ids
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
