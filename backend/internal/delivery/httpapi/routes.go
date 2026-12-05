package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/internal/core/memory/archive"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/memory/working"
	"github.com/AspirinMX/yuki/internal/core/provider"
	"github.com/AspirinMX/yuki/internal/core/risk"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
)

// RoutesDeps holds all domain services and optional handlers mounted onto /api/v1.
type RoutesDeps struct {
	Accounts      *account.Service
	Chat          *chat.Service
	Agent         *agent.Engine
	WorkingMemory *working.Service
	Episodic      *episodic.Service
	Archive       *archive.Service
	Sandbox       *sandbox.Service
	Audit         *audit.Service
	Risk          *risk.Service
	Providers     *provider.Service
	Media         *media.Service
	MCP           *agent.MCPService
	Dispatcher    chat.LoopDispatcher
	WSHandler     gin.HandlerFunc
}

// RegisterV1Routes mounts all User and Admin /api/v1 endpoints onto the Gin engine.
func RegisterV1Routes(r *gin.Engine, deps RoutesDeps) {
	v1 := r.Group("/api/v1")

	ah := &accountHandler{svc: deps.Accounts, audit: deps.Audit}
	ch := &chatHandler{svc: deps.Chat}
	agh := &agentHandler{engine: deps.Agent, dispatcher: deps.Dispatcher}
	wmh := &workingMemoryHandler{svc: deps.WorkingMemory}
	memh := &memoryHandler{episodic: deps.Episodic, archive: deps.Archive}
	sbxh := &sandboxHandler{svc: deps.Sandbox}
	mh := &mediaHandler{svc: deps.Media}
	tmh := &toolsMCPHandler{engine: deps.Agent, mcp: deps.MCP}
	adm := &adminHandler{accounts: deps.Accounts, chat: deps.Chat, engine: deps.Agent, audit: deps.Audit}
	arh := &auditRiskHandler{audit: deps.Audit, risk: deps.Risk}
	prh := &providerHandler{svc: deps.Providers, audit: deps.Audit}

	// Public auth endpoints
	authGroup := v1.Group("/auth")
	{
		authGroup.POST("/register", ah.register)
		authGroup.POST("/login", ah.login)
		authGroup.POST("/refresh", ah.refresh)
	}

	// Client WebSocket (authenticated via one-time Redis ticket query param)
	if deps.WSHandler != nil {
		v1.GET("/ws", deps.WSHandler)
	}

	// Authenticated User routes
	authed := v1.Group("")
	authed.Use(RequireAuth(deps.Accounts))
	{
		authed.POST("/auth/logout", ah.logout)
		authed.POST("/auth/ws-ticket", ah.issueWSTicket)
		authed.GET("/me", ah.getMe)
		authed.PATCH("/me", ah.updateMe)
		authed.GET("/interests", ah.listInterests)
		authed.PUT("/devices/:device_id/push-token", ah.upsertPushToken)

		authed.GET("/sync/bootstrap", ch.syncBootstrap)
		authed.GET("/sync/delta", ch.syncDelta)
		authed.GET("/assistant-templates", ch.listTemplates)
		if deps.Providers != nil {
			authed.GET("/models", prh.listPublicModels)
		}

		authed.GET("/assistants", ch.listAssistants)
		authed.POST("/assistants", ch.createAssistant)
		activeAssistant := authed.Group("/assistants/:id", ch.requireActiveAssistant)
		activeAssistant.GET("", ch.getAssistant)
		activeAssistant.PATCH("", ch.updateAssistant)
		authed.DELETE("/assistants/:id", ch.deleteAssistant)
		activeAssistant.POST("/context/reset", ch.resetContext)
		activeAssistant.GET("/context", agh.getContextStatus)
		activeAssistant.POST("/context/compact", agh.compactContext)
		activeAssistant.GET("/messages", ch.listMessages)
		activeAssistant.POST("/messages", ch.sendMessage)
		activeAssistant.POST("/read", ch.markRead)
		activeAssistant.GET("/runs", agh.listRuns)

		if deps.WorkingMemory != nil {
			activeAssistant.GET("/working-memory", wmh.getTree)
			activeAssistant.POST("/working-memory/sections", wmh.createSection)
			activeAssistant.PATCH("/working-memory/sections/:section_id", wmh.updateSection)
			activeAssistant.DELETE("/working-memory/sections/:section_id", wmh.deleteSection)
			activeAssistant.POST("/working-memory/entries", wmh.addEntry)
			activeAssistant.PATCH("/working-memory/entries/:entry_id", wmh.updateEntry)
			activeAssistant.DELETE("/working-memory/entries/:entry_id", wmh.deleteEntry)
			activeAssistant.GET("/working-memory/changelog", wmh.listChangelog)
		}

		// Phase 2: L2 Episodic Memory & L3 Archive Knowledge Base
		if deps.Episodic != nil {
			activeAssistant.GET("/episodic-memories", memh.listEpisodic)
			activeAssistant.POST("/episodic-memories", memh.createEpisodic)
			activeAssistant.GET("/episodic-memories/tags", memh.listEpisodicTags)
			activeAssistant.POST("/episodic-memories/search", memh.searchEpisodic)
			activeAssistant.PATCH("/episodic-memories/:memory_id", memh.updateEpisodic)
			activeAssistant.DELETE("/episodic-memories/:memory_id", memh.deleteEpisodic)
		}
		if deps.Archive != nil {
			activeAssistant.GET("/archive/documents", memh.listArchiveDocs)
			activeAssistant.POST("/archive/documents", memh.ingestArchiveDoc)
			activeAssistant.DELETE("/archive/documents/:doc_id", memh.deleteArchiveDoc)
			activeAssistant.POST("/archive/search", memh.searchArchive)
		}

		// Phase 2: Per-Assistant Cloud Sandbox management
		if deps.Sandbox != nil {
			activeAssistant.GET("/sandbox", sbxh.getStatus)
			activeAssistant.POST("/sandbox/pause", sbxh.pause)
			activeAssistant.POST("/sandbox/reset", sbxh.reset)
		}

		authed.GET("/runs/:run_id", agh.getRun)
		authed.GET("/runs/:run_id/trace", agh.getRunTrace)
		authed.POST("/runs/:run_id/cancel", agh.cancelRun)

		// Proactive schedules
		authed.GET("/schedules", ch.listUserSchedules)
		activeAssistant.GET("/schedules", ch.listSchedules)
		activeAssistant.POST("/schedules", ch.createSchedule)
		authed.PATCH("/schedules/:schedule_id", ch.updateSchedule)
		authed.DELETE("/schedules/:schedule_id", ch.deleteSchedule)

		// RustFS Media upload / presign / download
		if deps.Media != nil {
			authed.POST("/media/uploads/init", mh.initUpload)
			authed.POST("/media/uploads/:id/parts/:number", mh.signUploadPart)
			authed.POST("/media/uploads/:id/complete", mh.completeUpload)
			authed.DELETE("/media/uploads/:id", mh.abortUpload)
			authed.GET("/media/:id/url", mh.getURL)
		}

		// Tool catalog & per-user MCP server management
		authed.GET("/tools", tmh.listTools)
		if deps.MCP != nil {
			authed.GET("/mcp-servers", tmh.listMCPServers)
			authed.POST("/mcp-servers", tmh.createMCPServer)
			authed.PATCH("/mcp-servers/:id", tmh.updateMCPServer)
			authed.DELETE("/mcp-servers/:id", tmh.deleteMCPServer)
		}
	}

	// Admin routes (RBAC role == admin, backing frontend/admin)
	adminGroup := authed.Group("/admin")
	adminGroup.Use(RequireAdmin())
	{
		adminGroup.GET("/overview", adm.overview)

		adminGroup.GET("/invite-codes", ah.adminListInvites)
		adminGroup.POST("/invite-codes", ah.adminCreateInvites)
		adminGroup.GET("/invite-codes/:id", ah.adminGetInvite)
		adminGroup.PATCH("/invite-codes/:id", ah.adminUpdateInvite)
		adminGroup.DELETE("/invite-codes/:id", ah.adminDeleteInvite)

		adminGroup.GET("/users", ah.adminListUsers)
		adminGroup.PATCH("/users/:id", ah.adminUpdateUser)

		adminGroup.GET("/assistant-templates", adm.listTemplates)
		adminGroup.POST("/assistant-templates", adm.createTemplate)
		adminGroup.PATCH("/assistant-templates/:id", adm.updateTemplate)
		adminGroup.DELETE("/assistant-templates/:id", adm.deleteTemplate)

		adminGroup.GET("/runs", adm.listRuns)
		adminGroup.GET("/runs/:id/trace", adm.getRunTrace)
		adminGroup.GET("/tool-calls", adm.listToolCalls)

		adminGroup.GET("/settings", adm.getSettings)
		adminGroup.PATCH("/settings", adm.updateSettings)

		// Phase 2 Round 2: Low-frequency control-plane audit query & Kafka risk policy dispatch
		if deps.Audit != nil {
			adminGroup.GET("/audit-logs", arh.listControlPlaneAuditLogs)
		}
		if deps.Risk != nil {
			adminGroup.GET("/risk-policies", arh.listRiskPolicies)
			adminGroup.POST("/risk-policies/dispatch", arh.dispatchRiskPolicy)
		}
		if deps.Providers != nil {
			adminGroup.GET("/providers", prh.adminListProviders)
			adminGroup.POST("/providers", prh.adminCreateProvider)
			adminGroup.PATCH("/providers/:id", prh.adminUpdateProvider)
			adminGroup.DELETE("/providers/:id", prh.adminDeleteProvider)
			adminGroup.POST("/providers/:id/test", prh.adminTestProvider)

			adminGroup.GET("/models", prh.adminListModels)
			adminGroup.POST("/models", prh.adminCreateModel)
			adminGroup.PATCH("/models/:id", prh.adminUpdateModel)
			adminGroup.DELETE("/models/:id", prh.adminDeleteModel)
		}
	}
}
