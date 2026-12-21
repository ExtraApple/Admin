package httpadapter

import (
	"admin/internal/authorization/application"
	"admin/internal/authorization/domain"

	"github.com/gin-gonic/gin"
)

type createRoleRequest struct {
	Name        string `json:"name" binding:"required,min=1,max=50"`
	Code        string `json:"code" binding:"required,min=1,max=50"`
	Description string `json:"description" binding:"max=255"`
	Sort        int    `json:"sort"`
	Status      *int   `json:"status" binding:"omitempty,oneof=0 1"`
	ScopeLevel  string `json:"scope_level"`
}

type updateRoleRequest struct {
	Name        *string `json:"name" binding:"omitempty,min=1,max=50"`
	Code        *string `json:"code" binding:"omitempty,min=1,max=50"`
	Description *string `json:"description" binding:"omitempty,max=255"`
	Sort        *int    `json:"sort"`
	Status      *int    `json:"status"`
	ScopeLevel  *string `json:"scope_level"`
}

type roleBindingsResponse struct {
	Data application.RoleBindingsView `json:"data"`
}

type roleResponse struct {
	Code int      `json:"code"`
	Msg  string   `json:"msg"`
	Data roleInfo `json:"data"`
}

type roleListResponse struct {
	Code int      `json:"code"`
	Data roleList `json:"data"`
}

type roleList struct {
	List  []roleInfo `json:"list"`
	Total int64      `json:"total"`
	Page  int        `json:"page"`
	Size  int        `json:"size"`
}

type roleInfo struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	Code        string `json:"code"`
	Description string `json:"description"`
	Sort        int    `json:"sort"`
	Status      int    `json:"status"`
	ScopeLevel  string `json:"scope_level"`
}

func (handler *Handler) listRoles(c *gin.Context) {
	page, size := queryPage(c)
	result, err := handler.service.ListRoles(c.Request.Context(), page, size)
	if err != nil {
		badRequest(c, err)
		return
	}
	list := make([]roleInfo, len(result.List))
	for i := range result.List {
		list[i] = roleInfoOf(result.List[i])
	}
	success(c, roleList{List: list, Total: result.Total, Page: result.Page, Size: result.Size})
}

func (handler *Handler) getRole(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	role, err := handler.service.GetRole(c.Request.Context(), id)
	if err != nil {
		badRequest(c, err)
		return
	}
	success(c, roleInfoOf(role))
}

func (handler *Handler) createRole(c *gin.Context) {
	var req createRoleRequest
	if !bindJSON(c, &req) {
		return
	}
	status := 1
	if req.Status != nil {
		status = *req.Status
	}
	role, err := handler.service.CreateRole(c.Request.Context(), application.CreateRoleRequest{Name: req.Name, Code: req.Code, Description: req.Description, Sort: req.Sort, Status: status, ScopeLevel: req.ScopeLevel})
	if err != nil {
		badRequest(c, err)
		return
	}
	success(c, roleInfoOf(role))
}

func (handler *Handler) updateRole(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req updateRoleRequest
	if !bindJSON(c, &req) {
		return
	}
	role, err := handler.service.UpdateRole(c.Request.Context(), id, application.UpdateRoleRequest{Name: req.Name, Code: req.Code, Description: req.Description, Sort: req.Sort, Status: req.Status, ScopeLevel: req.ScopeLevel})
	if err != nil {
		badRequest(c, err)
		return
	}
	success(c, roleInfoOf(role))
}

func (handler *Handler) deleteRole(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := handler.service.DeleteRole(c.Request.Context(), id); err != nil {
		badRequest(c, err)
		return
	}
	success(c, nil)
}

func (handler *Handler) listRoleBindings(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	view, err := handler.service.ListRoleBindings(c.Request.Context(), c.GetUint("userID"), id)
	if err != nil {
		badRequest(c, err)
		return
	}
	success(c, view)
}

func roleInfoOf(role domain.Role) roleInfo {
	return roleInfo{ID: role.ID, Name: role.Name, Code: role.Code, Description: role.Description, Sort: role.Sort, Status: role.Status, ScopeLevel: string(role.ScopeLevel)}
}
