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
		authed.GET("/assistants/:id", ch.getAssistant)
		authed.PATCH("/assistants/:id", ch.updateAssistant)
		authed.DELETE("/assistants/:id", ch.deleteAssistant)
		authed.POST("/assistants/:id/context/reset", ch.resetContext)
		authed.GET("/assistants/:id/context", agh.getContextStatus)
		authed.POST("/assistants/:id/context/compact", agh.compactContext)
		authed.GET("/assistants/:id/messages", ch.listMessages)
		authed.POST("/assistants/:id/messages", ch.sendMessage)
		authed.POST("/assistants/:id/read", ch.markRead)
		authed.GET("/assistants/:id/runs", agh.listRuns)

		if deps.WorkingMemory != nil {
			authed.GET("/assistants/:id/working-memory", wmh.getTree)
			authed.POST("/assistants/:id/working-memory/sections", wmh.createSection)
			authed.PATCH("/assistants/:id/working-memory/sections/:section_id", wmh.updateSection)
			authed.DELETE("/assistants/:id/working-memory/sections/:section_id", wmh.deleteSection)
			authed.POST("/assistants/:id/working-memory/entries", wmh.addEntry)
			authed.PATCH("/assistants/:id/working-memory/entries/:entry_id", wmh.updateEntry)
			authed.DELETE("/assistants/:id/working-memory/entries/:entry_id", wmh.deleteEntry)
			authed.GET("/assistants/:id/working-memory/changelog", wmh.listChangelog)
		}

		// Phase 2: L2 Episodic Memory & L3 Archive Knowledge Base
		if deps.Episodic != nil {
			authed.GET("/assistants/:id/episodic-memories", memh.listEpisodic)
			authed.POST("/assistants/:id/episodic-memories", memh.createEpisodic)
			authed.GET("/assistants/:id/episodic-memories/tags", memh.listEpisodicTags)
			authed.POST("/assistants/:id/episodic-memories/search", memh.searchEpisodic)
			authed.PATCH("/assistants/:id/episodic-memories/:memory_id", memh.updateEpisodic)
			authed.DELETE("/assistants/:id/episodic-memories/:memory_id", memh.deleteEpisodic)
		}
		if deps.Archive != nil {
			authed.GET("/assistants/:id/archive/documents", memh.listArchiveDocs)
			authed.POST("/assistants/:id/archive/documents", memh.ingestArchiveDoc)
			authed.DELETE("/assistants/:id/archive/documents/:doc_id", memh.deleteArchiveDoc)
			authed.POST("/assistants/:id/archive/search", memh.searchArchive)
		}

		// Phase 2: Per-Assistant Cloud Sandbox management
		if deps.Sandbox != nil {
			authed.GET("/assistants/:id/sandbox", sbxh.getStatus)
			authed.POST("/assistants/:id/sandbox/pause", sbxh.pause)
			authed.POST("/assistants/:id/sandbox/reset", sbxh.reset)
		}

		authed.GET("/runs/:run_id", agh.getRun)
		authed.GET("/runs/:run_id/trace", agh.getRunTrace)
		authed.POST("/runs/:run_id/cancel", agh.cancelRun)

		// Proactive schedules
		authed.GET("/schedules", ch.listUserSchedules)
		authed.GET("/assistants/:id/schedules", ch.listSchedules)
		authed.POST("/assistants/:id/schedules", ch.createSchedule)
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
