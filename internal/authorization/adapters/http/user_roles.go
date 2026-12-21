package httpadapter

import (
	"errors"
	"strings"

	"admin/internal/authorization/application"
	"admin/internal/platform/httpresponse"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

type roleBindingInput struct {
	RoleID         uint   `json:"role_id" binding:"required,gt=0"`
	ScopeType      string `json:"scope_type" binding:"required,oneof=global self org org_tree"`
	OrganizationID uint   `json:"organization_id"`
}

type setUserBindingsRequest struct {
	Bindings              []roleBindingInput `json:"bindings" binding:"required,dive"`
	ExpectedAccessVersion int                `json:"expected_access_version" binding:"required,gt=0"`
}

type accessVersionData struct {
	AccessVersion int `json:"access_version"`
}

type accessVersionResponse struct {
	Data accessVersionData `json:"data"`
}

func (handler *Handler) setUserRoleBindings(c *gin.Context) {
	targetID, ok := pathID(c)
	if !ok {
		return
	}
	var request setUserBindingsRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		var failures validator.ValidationErrors
		if !errors.As(err, &failures) {
			httpresponse.WriteError(c, httpresponse.RequestInvalidDefinition(), err, nil)
			return
		}
		bindingsInvalid, versionInvalid := false, false
		for _, failure := range failures {
			if strings.Contains(failure.StructNamespace(), ".Bindings") {
				bindingsInvalid = true
			}
			if failure.StructField() == "ExpectedAccessVersion" {
				versionInvalid = true
			}
		}
		definition := authzValidation()
		fields := make([]httpresponse.FieldError, 0, 2)
		for index, invalid := range []bool{bindingsInvalid, versionInvalid} {
			if invalid {
				field := definition.Fields[index]
				fields = append(fields, httpresponse.FieldError{Field: field.Field, ErrorCode: field.Code, Message: field.Message})
			}
		}
		httpresponse.WriteError(c, definition, err, httpresponse.ValidationErrorData{Fields: fields})
		return
	}
	inputs := make([]application.BindingInput, len(request.Bindings))
	for index, item := range request.Bindings {
		inputs[index] = application.BindingInput{
			RoleID:         item.RoleID,
			ScopeType:      item.ScopeType,
			OrganizationID: item.OrganizationID,
		}
	}
	version, err := handler.service.SetUserRoleBindings(
		c.Request.Context(),
		c.GetUint("userID"),
		targetID,
		application.SetBindingsRequest{
			Bindings:              inputs,
			ExpectedAccessVersion: request.ExpectedAccessVersion,
		},
	)
	if err != nil {
		badRequest(c, err)
		return
	}
	success(c, accessVersionData{AccessVersion: version})
}
