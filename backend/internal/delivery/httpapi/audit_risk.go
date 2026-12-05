package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/risk"
)

type auditRiskHandler struct {
	audit *audit.Service
	risk  *risk.Service
}

// listControlPlaneAuditLogs serves GET /api/v1/admin/audit-logs directly from PostgreSQL audit_events.
// By design, the Admin Console queries ONLY low-frequency control-plane security audit events here;
// high-volume telemetry (LLM raw requests, external Xray egress, sandbox calls, SELinux/Tool AVC) flows to
// ClickHouse + RustFS via Outbox -> Kafka.
func (h *auditRiskHandler) listControlPlaneAuditLogs(c *gin.Context) {
	if h.audit == nil {
		writeError(c, domain.ValidationError("audit service is not configured"))
		return
	}
	filter := audit.ListFilter{
		ActorID:  strings.TrimSpace(c.Query("actor_id")),
		Action:   strings.TrimSpace(c.Query("action")),
		Severity: strings.TrimSpace(c.Query("severity")),
		Outcome:  strings.TrimSpace(c.Query("outcome")),
		Limit:    queryInt(c, "limit", 50),
		Offset:   queryInt(c, "offset", 0),
	}
	if fromRaw := strings.TrimSpace(c.Query("from")); fromRaw != "" {
		t, err := time.Parse(time.RFC3339, fromRaw)
		if err != nil {
			writeError(c, domain.ValidationError("invalid 'from' timestamp (expected RFC3339): %v", err))
			return
		}
		filter.From = &t
	}
	if toRaw := strings.TrimSpace(c.Query("to")); toRaw != "" {
		t, err := time.Parse(time.RFC3339, toRaw)
		if err != nil {
			writeError(c, domain.ValidationError("invalid 'to' timestamp (expected RFC3339): %v", err))
			return
		}
		filter.To = &t
	}

	items, err := h.audit.ListControlPlane(c.Request.Context(), filter)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// listRiskPolicies serves GET /api/v1/admin/risk-policies returning the active snapshot and version history.
func (h *auditRiskHandler) listRiskPolicies(c *gin.Context) {
	if h.risk == nil {
		writeError(c, domain.ValidationError("risk control service is not configured"))
		return
	}
	versions, err := h.risk.ListPolicies(c.Request.Context(), queryInt(c, "limit", 20))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"active":   h.risk.CurrentPolicy(),
		"versions": versions,
	})
}

// dispatchRiskPolicy serves POST /api/v1/admin/risk-policies/dispatch:
// validates the PolicySpec, atomically persists a new monotonic version in PG risk_policies +
// hash-chained PG audit_events + dual Debezium outbox events (yuki.risk.policy.v1 & yuki.audit.events.v1)
// so api, worker, and the external Xray RoutingService converge in real time.
func (h *auditRiskHandler) dispatchRiskPolicy(c *gin.Context) {
	if h.risk == nil {
		writeError(c, domain.ValidationError("risk control service is not configured"))
		return
	}
	claims := mustClaims(c)
	var req struct {
		Note string          `json:"note"`
		Spec risk.PolicySpec `json:"spec"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	pol, err := h.risk.DispatchPolicy(c.Request.Context(), risk.DispatchRequest{
		ActorID:   claims.UserID,
		RequestID: c.GetHeader("X-Request-Id"),
		TraceID:   c.GetHeader("X-Trace-Id"),
		IP:        c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
		Note:      strings.TrimSpace(req.Note),
		Spec:      req.Spec,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"policy":         pol,
		"dispatched_via": "outbox->kafka:" + audit.DefaultRiskPolicyTopic,
	})
}
