package httpapi

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/credit"
	"github.com/AspirinMX/yuki/internal/core/desktop"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/internal/core/memory/core"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/provider"
	"github.com/AspirinMX/yuki/internal/core/risk"
	"github.com/AspirinMX/yuki/internal/core/webhook"
)

// RoutesDeps holds all domain services and optional handlers mounted onto /api/v1.
type RoutesDeps struct {
	Accounts       *account.Service
	Chat           *chat.Service
	Credit         *credit.Service
	Agent          *agent.Engine
	CoreMemory     *core.Service
	Episodic       *episodic.Service
	Desktop        *desktop.Service
	Audit          *audit.Service
	Risk           *risk.Service
	Providers      *provider.Service
	Media          *media.Service
	MCP            *agent.MCPService
	Webhooks       *webhook.Service
	Dispatcher     chat.LoopDispatcher
	RateLimiter    RateLimitStore
	WSHandler      gin.HandlerFunc
	DesktopGateway gin.HandlerFunc
}

// RegisterV1Routes mounts all User and Admin /api/v1 endpoints onto the Gin engine.
func RegisterV1Routes(r *gin.Engine, deps RoutesDeps) {
	rl := NewRateLimiter(deps.RateLimiter)

	v1 := r.Group("/api/v1")
	v1.Use(rl.LimitByIP("api_global", 300, time.Minute))

	ah := &accountHandler{svc: deps.Accounts, audit: deps.Audit}
	ch := &chatHandler{svc: deps.Chat}
	crh := &creditHandler{svc: deps.Credit, audit: deps.Audit}
	agh := &agentHandler{engine: deps.Agent, dispatcher: deps.Dispatcher}
	cmh := &coreMemoryHandler{svc: deps.CoreMemory}
	memh := &memoryHandler{episodic: deps.Episodic}
	dh := &desktopHandler{svc: deps.Desktop}
	dadh := &desktopAdminHandler{svc: deps.Desktop}
	mh := &mediaHandler{svc: deps.Media}
	tmh := &toolsMCPHandler{engine: deps.Agent, mcp: deps.MCP}
	adm := &adminHandler{accounts: deps.Accounts, chat: deps.Chat, engine: deps.Agent, audit: deps.Audit}
	arh := &auditRiskHandler{audit: deps.Audit, risk: deps.Risk}
	prh := &providerHandler{svc: deps.Providers, audit: deps.Audit}
	whh := &webhookHandler{svc: deps.Webhooks, audit: deps.Audit, rl: rl}

	// Public end-user auth endpoints
	authGroup := v1.Group("/auth")
	{
		authGroup.POST("/register", rl.LimitByIP("auth_register", 5, 10*time.Minute), ah.register)
		authGroup.POST("/login", rl.LimitByIP("auth_login", 15, time.Minute), rl.LoginFailureGuard("user_login", 10, 15*time.Minute), ah.login)
		authGroup.POST("/mfa/verify", rl.LimitByIP("auth_mfa", 15, time.Minute), rl.LoginFailureGuard("user_mfa", 8, 15*time.Minute), ah.verifyMFA)
		authGroup.POST("/refresh", rl.LimitByIP("auth_refresh", 30, time.Minute), ah.refresh)
		authGroup.POST("/password/forgot", rl.LimitByIP("auth_pwd_forgot", 5, 10*time.Minute), ah.forgotPassword)
		authGroup.POST("/password/reset", rl.LimitByIP("auth_pwd_reset", 10, 10*time.Minute), ah.resetPassword)
		authGroup.GET("/oauth/providers", ah.listOAuthProviders)
		authGroup.GET("/oauth/:provider/start", rl.LimitByIP("auth_oauth_start", 20, time.Minute), ah.startOAuth)
		authGroup.GET("/oauth/:provider/callback", rl.LimitByIP("auth_oauth_cb", 20, time.Minute), ah.oauthCallback)
		authGroup.POST("/oauth/exchange", rl.LimitByIP("auth_oauth_exch", 20, time.Minute), ah.exchangeOAuth)
	}

	// Public isolated administrator auth endpoints
	adminAuthGroup := v1.Group("/admin/auth")
	{
		adminAuthGroup.POST("/login", rl.LimitByIP("admin_login", 10, time.Minute), rl.LoginFailureGuard("admin_login", 8, 15*time.Minute), ah.adminLogin)
		adminAuthGroup.POST("/mfa/verify", rl.LimitByIP("admin_mfa", 10, time.Minute), rl.LoginFailureGuard("admin_mfa", 8, 15*time.Minute), ah.adminVerifyMFA)
		adminAuthGroup.POST("/refresh", rl.LimitByIP("admin_refresh", 30, time.Minute), ah.adminRefresh)
	}

	// Client WebSocket (authenticated via one-time Redis ticket query param)
	if deps.WSHandler != nil {
		v1.GET("/ws", deps.WSHandler)
	}

	// Public ticket-authenticated noVNC gateway. The ticket is short-lived and
	// scoped to one running desktop; the E2B traffic token never reaches the browser.
	if deps.DesktopGateway != nil {
		v1.GET("/desktop/:ticket", deps.DesktopGateway)
		v1.GET("/desktop/:ticket/*path", deps.DesktopGateway)
	}

	// Public inbound webhook endpoint (schema-less, token-addressed, IP + per-token rate limited).
	if deps.Webhooks != nil {
		whIn := v1.Group("/webhooks/in")
		whIn.Use(rl.LimitByIP("webhook_in_ip", 120, time.Minute))
		{
			whIn.POST("/:token", whh.inbound)
			whIn.PUT("/:token", whh.inbound)
			whIn.PATCH("/:token", whh.inbound)
			whIn.GET("/:token", whh.inbound)
		}
	}

	// Authenticated User routes
	authed := v1.Group("")
	authed.Use(RequireAuth(deps.Accounts))
	{
		authed.POST("/auth/logout", ah.logout)
		authed.POST("/auth/ws-ticket", ah.issueWSTicket)
		authed.GET("/auth/local-key", ah.getLocalDBKey)
		authed.POST("/auth/email/resend", rl.LimitByUser("email_resend", 3, 5*time.Minute), ah.resendVerificationEmail)
		authed.POST("/auth/email/verify", rl.LimitByUser("email_verify", 10, 10*time.Minute), ah.verifyEmail)
		authed.GET("/me", ah.getMe)
		authed.PATCH("/me", ah.updateMe)
		authed.DELETE("/me", ah.deleteMe)
		authed.POST("/me/password", ah.changePassword)
		authed.POST("/me/totp/setup", ah.setupTOTP)
		authed.POST("/me/totp/enable", ah.enableTOTP)
		authed.POST("/me/totp/disable", ah.disableTOTP)
		authed.GET("/me/sessions", ah.listSessions)
		authed.DELETE("/me/sessions/:session_id", ah.revokeSession)
		authed.POST("/me/sessions/revoke-others", ah.revokeOtherSessions)
		authed.GET("/me/identities", ah.listOAuthIdentities)
		authed.GET("/me/identities/:provider/start", ah.startBindOAuth)
		authed.DELETE("/me/identities/:provider", ah.unlinkOAuthIdentity)
		authed.GET("/interests", ah.listInterests)
		authed.PUT("/devices/:device_id/push-token", ah.upsertPushToken)

		if deps.Credit != nil {
			authed.GET("/credits/account", crh.getAccount)
			authed.GET("/credits/summary", crh.getSummary)
			authed.GET("/credits/usage", crh.listUsage)
			authed.GET("/credits/ledger", crh.listLedger)
			authed.GET("/credits/price-books", crh.listPriceBooks)
			authed.GET("/credits/products", crh.listProducts)
		}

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
		activeAssistant.POST("/messages", rl.LimitByUser("chat_send", 30, time.Minute), ch.sendMessage)
		activeAssistant.POST("/read", ch.markRead)
		activeAssistant.GET("/runs", agh.listRuns)

		if deps.CoreMemory != nil {
			activeAssistant.GET("/core-memory", cmh.getTree)
			activeAssistant.POST("/core-memory/sections", cmh.createSection)
			activeAssistant.PATCH("/core-memory/sections/:section_id", cmh.updateSection)
			activeAssistant.DELETE("/core-memory/sections/:section_id", cmh.deleteSection)
			activeAssistant.POST("/core-memory/entries", cmh.addEntry)
			activeAssistant.PATCH("/core-memory/entries/:entry_id", cmh.updateEntry)
			activeAssistant.DELETE("/core-memory/entries/:entry_id", cmh.deleteEntry)
			activeAssistant.GET("/core-memory/changelog", cmh.listChangelog)
		}

		// Episodic memory
		if deps.Episodic != nil {
			activeAssistant.GET("/episodic-memories", memh.listEpisodic)
			activeAssistant.POST("/episodic-memories", memh.createEpisodic)
			activeAssistant.GET("/episodic-memories/tags", memh.listEpisodicTags)
			activeAssistant.POST("/episodic-memories/search", memh.searchEpisodic)
			activeAssistant.PATCH("/episodic-memories/:memory_id", memh.updateEpisodic)
			activeAssistant.DELETE("/episodic-memories/:memory_id", memh.deleteEpisodic)
		}

		// Per-assistant desktop management
		if deps.Desktop != nil {
			activeAssistant.GET("/desktop", dh.getStatus)
			activeAssistant.POST("/desktop/start", rl.LimitByUser("desktop_start", 6, time.Minute), dh.start)
			activeAssistant.POST("/desktop/pause", dh.pause)
			activeAssistant.POST("/desktop/destroy", dh.destroy)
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

		// Per-assistant inbound webhooks
		if deps.Webhooks != nil {
			activeAssistant.GET("/webhooks", whh.listByAssistant)
			activeAssistant.POST("/webhooks", whh.create)
			authed.PATCH("/webhooks/:webhook_id", whh.update)
			authed.POST("/webhooks/:webhook_id/rotate", whh.rotate)
			authed.DELETE("/webhooks/:webhook_id", whh.delete)
		}

		// RustFS Media upload / presign / download
		if deps.Media != nil {
			authed.POST("/media/uploads/init", rl.LimitByUser("media_upload_init", 20, time.Minute), mh.initUpload)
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

	// Isolated Admin routes (authenticated strictly against `admins` / `admin_sessions`)
	adminGroup := v1.Group("/admin")
	adminGroup.Use(RequireAdmin(deps.Accounts))
	{
		adminGroup.POST("/auth/logout", ah.adminLogout)
		adminGroup.GET("/me", ah.adminGetMe)
		adminGroup.POST("/me/password", ah.adminChangePassword)
		adminGroup.POST("/me/totp/setup", ah.adminSetupTOTP)
		adminGroup.POST("/me/totp/enable", ah.adminEnableTOTP)
		adminGroup.POST("/me/totp/disable", ah.adminDisableTOTP)
		adminGroup.GET("/me/sessions", ah.adminListSessions)
		adminGroup.DELETE("/me/sessions/:session_id", ah.adminRevokeSession)
		adminGroup.GET("/admins", ah.adminListAdmins)
		adminGroup.POST("/admins", RequireSuperAdmin(), ah.adminCreateAdmin)
		adminGroup.PATCH("/admins/:id", RequireSuperAdmin(), ah.adminUpdateAdmin)

		adminGroup.GET("/overview", adm.overview)
		if deps.Desktop != nil {
			adminGroup.GET("/desktops", dadh.list)
		}
		if deps.Webhooks != nil {
			adminGroup.GET("/webhooks", whh.adminList)
			adminGroup.PATCH("/webhooks/:id", whh.adminUpdate)
			adminGroup.DELETE("/webhooks/:id", whh.adminDelete)
		}

		if deps.Credit != nil {
			adminGroup.GET("/credits/accounts", crh.adminListAccounts)
			adminGroup.GET("/credits/accounts/:user_id", crh.adminGetAccount)
			adminGroup.GET("/credits/accounts/:user_id/ledger", crh.adminListLedger)
			adminGroup.GET("/credits/accounts/:user_id/usage", crh.adminListUsage)
			adminGroup.POST("/credits/accounts/:user_id/entries", crh.adminAdjust)
			adminGroup.GET("/credits/price-books", crh.listPriceBooks)
			adminGroup.POST("/credits/price-books", crh.adminCreatePriceBook)
			adminGroup.GET("/credits/price-books/:id", crh.adminGetPriceBook)
			adminGroup.POST("/credits/price-books/:id/publish", crh.adminPublishPriceBook)
			adminGroup.GET("/credits/products", crh.listProducts)
		}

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

		// Audit queries and risk policy dispatch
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
