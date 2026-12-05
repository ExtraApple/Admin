package app

import (
	"net/http"
	"reflect"

	messagingapplication "admin/internal/messaging/application"
	"admin/internal/platform/httpresponse"
	"admin/internal/routecatalog"
	"github.com/gin-gonic/gin"
)

func readyDescriptor(readiness *messagingapplication.ReadinessService) routecatalog.Descriptor {
	return routecatalog.Descriptor{Method: http.MethodGet, Path: "/api/ready", Access: routecatalog.Public, Handler: func(c *gin.Context) {
		httpresponse.WriteSuccess(c, http.StatusOK, readyResponseFromSnapshot(readiness.Snapshot(c.Request.Context())))
	}, Name: "Readiness", Group: "system", DefaultAuditCategory: "readiness", OpenAPI: routecatalog.Operation{
		Summary: "Check readiness", Description: "Reports safe application and RabbitMQ readiness state.", Request: routecatalog.RequestBody{Kind: routecatalog.NoBody}, Responses: map[int]routecatalog.Response{http.StatusOK: routecatalog.JSONResponse("ready", reflect.TypeOf(ReadyResponse{}))},
	}}
}

type ReadyResponse struct {
	Status     string                  `json:"status"`
	Components ReadyResponseComponents `json:"components"`
}

type ReadyResponseComponents struct {
	RabbitMQ ReadyRabbitMQComponent `json:"rabbitmq"`
}

type ReadyRabbitMQComponent struct {
	Status        string `json:"status"`
	OutboxPending int64  `json:"outbox_pending"`
	LastErrorCode string `json:"last_error_code"`
}

func readyResponseFromSnapshot(snapshot messagingapplication.ReadinessSnapshot) ReadyResponse {
	return ReadyResponse{
		Status: snapshot.Status,
		Components: ReadyResponseComponents{
			RabbitMQ: ReadyRabbitMQComponent{
				Status:        snapshot.RabbitMQStatus,
				OutboxPending: snapshot.OutboxPending,
				LastErrorCode: snapshot.LastErrorCode,
			},
		},
	}
}
