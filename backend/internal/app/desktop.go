package app

import (
	"log/slog"
	"strings"
	"time"

	"github.com/AspirinMX/yuki/internal/adapter/e2b"
	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/adapter/restic"
	"github.com/AspirinMX/yuki/internal/core/credit"
	"github.com/AspirinMX/yuki/internal/core/desktop"
	"github.com/AspirinMX/yuki/internal/core/media"
)

// buildDesktopService wires the E2B desktop lifecycle when E2B_API_KEY is set.
// A missing key simply leaves the feature disabled; all routes and agent tools
// are guarded by nil checks.
func buildDesktopService(cfg Config, db *postgres.DB, creditSvc *credit.Service, mediaSvc *media.Service, logger *slog.Logger) *desktop.Service {
	if strings.TrimSpace(cfg.E2BAPIKey) == "" {
		return nil
	}
	e2bClient := e2b.New(e2b.Config{
		APIURL:     cfg.E2BAPIURL,
		SandboxURL: cfg.E2BSandboxURL,
		APIKey:     cfg.E2BAPIKey,
		Domain:     cfg.E2BDomain,
	})
	backupManager := restic.New(restic.Config{
		Binary:    cfg.ResticBinary,
		Endpoint:  cfg.RustFSEndpoint,
		Bucket:    cfg.RustFSBucket,
		AccessKey: cfg.RustFSAccessKey,
		SecretKey: cfg.RustFSSecretKey,
		Region:    cfg.RustFSRegion,
		Prefix:    cfg.DesktopBackupPrefix,
		CacheDir:  cfg.DesktopBackupCacheDir,
	})
	var egress *desktop.ProxySpec
	if strings.TrimSpace(cfg.E2BEgressProxyAddr) != "" {
		egress = &desktop.ProxySpec{
			Address: cfg.E2BEgressProxyAddr, Username: cfg.E2BEgressProxyUser, Password: cfg.E2BEgressProxyPass,
			TLS: cfg.E2BEgressProxyTLS, ServerName: cfg.E2BEgressProxyServerName,
		}
	}
	logger.Info("E2B desktop enabled", "template", cfg.DesktopTemplateID, "max_runtime", cfg.DesktopMaxRuntime)
	return desktop.NewService(postgres.NewDesktopRepository(db), e2b.NewDesktopProvider(e2bClient), backupManager, creditSvc, desktop.Config{
		TemplateID:      cfg.DesktopTemplateID,
		MaxRuntime:      cfg.DesktopMaxRuntime,
		CPUCount:        2,
		MemoryMB:        4096,
		PausedRetention: 30 * 24 * time.Hour,
		ViewerBaseURL:   cfg.DesktopPublicURL,
		SecretKey:       cfg.EncryptionKey,
		MasterKey:       cfg.YukiMasterKey,
		EgressProxy:     egress,
		Media:           mediaSvc,
	})
}
