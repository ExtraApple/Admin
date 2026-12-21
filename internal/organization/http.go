package organization

import (
	"net/http"
	"reflect"
	"strconv"

	"admin/internal/platform/httpresponse"
	"admin/internal/routecatalog"

	"github.com/gin-gonic/gin"
)

type httpHandler struct {
	service *Service
}

type unitResponse struct {
	Code int      `json:"code"`
	Msg  string   `json:"msg"`
	Data UnitInfo `json:"data"`
}

type listEnvelope struct {
	Code int          `json:"code"`
	Data ListResponse `json:"data"`
}

type treeEnvelope struct {
	Code int        `json:"code"`
	Data []TreeNode `json:"data"`
}

type membersEnvelope struct {
	Code int          `json:"code"`
	Data []MemberInfo `json:"data"`
}

func Routes(service *Service) []routecatalog.Descriptor {
	handler := &httpHandler{service: service}
	members := organizationRoute(http.MethodPost, "/api/admin/organizations/:id/users", "Assign Organization Members", "admin.organizations.id.users.post", handler.assignUsers, AssignUsersRequest{}, nil)
	members.OpenAPI.Description = "完整替换组织成员目标，全部原始目标与实际移除对象仍须满足范围、存在和保护前提。只增删差量并使实际新增／移除用户失效，保留成员的joined_at及版本；合法等价集合不提升版本，不额外失效其他范围数据读取者。已有本人／受保护关系仅可原样保留。"
	update := organizationRoute(http.MethodPut, "/api/admin/organizations/:id", "Update Organization Unit", "admin.organizations.id.put", handler.updateUnit, UpdateUnitRequest{}, unitResponse{})
	update.OpenAPI.Description = "真正变更parent_id时，按锁定父图比较新旧祖先链，只使持有启用非admin角色且 org_tree 绑定根边界变化的用户失效（与 user_organizations 归属无关）；共同祖先、移动子树自身范围根不计入，其他全局绑定或最终合并范围相同不抵消该依赖。依赖读取、父边更新和去重用户版本同事务提交；仅显示字段或相同父级不触发此层级失效。"
	return []routecatalog.Descriptor{
		organizationRoute(http.MethodGet, "/api/admin/organizations", "List Organization Units", "admin.organizations.get", handler.listUnits, nil, listEnvelope{}),
		organizationRoute(http.MethodGet, "/api/admin/organizations/tree", "Get Organization Tree", "admin.organizations.tree.get", handler.tree, nil, treeEnvelope{}),
		organizationRoute(http.MethodPost, "/api/admin/organizations", "Create Organization Unit", "admin.organizations.post", handler.createUnit, CreateUnitRequest{}, unitResponse{}),
		update,
		organizationRoute(http.MethodDelete, "/api/admin/organizations/:id", "Delete Organization Unit", "admin.organizations.id.delete", handler.deleteUnit, nil, nil),
		members,
		organizationRoute(http.MethodGet, "/api/admin/organizations/:id/users", "List Organization Members", "admin.organizations.id.users.get", handler.users, nil, membersEnvelope{}),
	}
}

func organizationRoute(method, path, name, permissionCode string, handler gin.HandlerFunc, requestSchema, responseSchema any) routecatalog.Descriptor {
	request := routecatalog.RequestBody{Kind: routecatalog.NoBody}
	if requestSchema != nil {
		request = routecatalog.RequestBody{Kind: routecatalog.JSONBody, Schema: reflect.TypeOf(requestSchema), Required: true}
	}
	return routecatalog.Descriptor{
		Method: method, Path: path, Access: routecatalog.PermissionControlled, Handler: handler,
		Name: name, Group: "organization", DefaultPermissionCode: permissionCode, DefaultAuditCategory: "organization",
		OpenAPI: routecatalog.Operation{Summary: name, Request: request, Responses: map[int]routecatalog.Response{
			http.StatusOK:                  routecatalog.JSONResponse("success", routecatalog.DataSchemaOf(responseSchema)),
			http.StatusBadRequest:          routecatalog.ErrorResponse("request is invalid", httpresponse.RequestInvalidDefinition()),
			http.StatusNotFound:            routecatalog.ErrorResponse("organization resource was not found", orgNotFound()),
			http.StatusConflict:            routecatalog.ErrorResponse("organization resource conflicts with an existing resource", orgConflict()),
			http.StatusUnprocessableEntity: routecatalog.ErrorResponse("organization validation failed", orgValidation()),
			http.StatusInternalServerError: routecatalog.ErrorResponse("organization operation failed", orgInternal()),
		}},
	}
}

func (handler *httpHandler) listUnits(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "10"))
	units, total, err := handler.service.ListUnits(c.Request.Context(), c.GetUint("userID"), page, size, c.Query("keyword"), parseOptionalInt(c.Query("status")))
	if err != nil {
		badRequest(c, err)
		return
	}
	organizationSuccess(c, ListResponse{List: units, Total: total, Page: page, Size: size})
}

func (handler *httpHandler) tree(c *gin.Context) {
	tree, err := handler.service.Tree(c.Request.Context(), c.GetUint("userID"))
	if err != nil {
		badRequest(c, err)
		return
	}
	organizationSuccess(c, tree)
}

func (handler *httpHandler) createUnit(c *gin.Context) {
	var request CreateUnitRequest
	if !bindJSON(c, &request) {
		return
	}
	unit, err := handler.service.CreateUnit(c.Request.Context(), c.GetUint("userID"), request)
	if err != nil {
		badRequest(c, err)
		return
	}
	organizationSuccess(c, unit)
}

func (handler *httpHandler) updateUnit(c *gin.Context) {
	unitID, ok := pathID(c)
	if !ok {
		return
	}
	var request UpdateUnitRequest
	if !bindJSON(c, &request) {
		return
	}
	unit, err := handler.service.UpdateUnit(c.Request.Context(), c.GetUint("userID"), unitID, request)
	if err != nil {
		badRequest(c, err)
		return
	}
	organizationSuccess(c, unit)
}

func (handler *httpHandler) deleteUnit(c *gin.Context) {
	unitID, ok := pathID(c)
	if !ok {
		return
	}
	if err := handler.service.DeleteUnit(c.Request.Context(), c.GetUint("userID"), unitID); err != nil {
		badRequest(c, err)
		return
	}
	organizationSuccess(c, nil)
}

func (handler *httpHandler) assignUsers(c *gin.Context) {
	unitID, ok := pathID(c)
	if !ok {
		return
	}
	var request AssignUsersRequest
	if !bindJSON(c, &request) {
		return
	}
	if err := handler.service.SetUsers(c.Request.Context(), c.GetUint("userID"), unitID, request.UserIDs); err != nil {
		badRequest(c, err)
		return
	}
	organizationSuccess(c, nil)
}

func (handler *httpHandler) users(c *gin.Context) {
	unitID, ok := pathID(c)
	if !ok {
		return
	}
	users, err := handler.service.Users(c.Request.Context(), c.GetUint("userID"), unitID)
	if err != nil {
		badRequest(c, err)
		return
	}
	response := make([]MemberInfo, len(users))
	for index, user := range users {
		response[index] = MemberInfo{ID: user.ID, Username: user.Username, Nickname: user.Nickname, Avatar: user.Avatar, Email: user.Email, Role: user.Role, Status: user.Status}
	}
	organizationSuccess(c, response)
}

func parseOptionalInt(value string) *int {
	if value == "" {
		return nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return nil
	}
	return &parsed
}

func pathID(c *gin.Context) (uint, bool) {
	parsed, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || parsed == 0 {
		httpresponse.WriteError(c, httpresponse.RequestInvalidDefinition(), err, nil)
		return 0, false
	}
	return uint(parsed), true
}

func bindJSON(c *gin.Context, request any) bool {
	if err := c.ShouldBindJSON(request); err != nil {
		httpresponse.WriteError(c, httpresponse.RequestInvalidDefinition(), err, nil)
		return false
	}
	return true
}

func badRequest(c *gin.Context, err error) {
	organizationError(c, err)
}
