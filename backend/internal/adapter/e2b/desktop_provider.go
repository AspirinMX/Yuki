package e2b

import (
	"context"
	"io"
	"time"

	"github.com/AspirinMX/yuki/internal/core/desktop"
)

// DesktopProvider adapts Client to desktop.Provider.
type DesktopProvider struct {
	client *Client
}

// NewDesktopProvider wraps a Client for the desktop core.
func NewDesktopProvider(client *Client) *DesktopProvider {
	return &DesktopProvider{client: client}
}

func (p *DesktopProvider) Create(ctx context.Context, spec desktop.CreateSpec) (desktop.ProviderSandbox, error) {
	allowPublic := spec.AllowPublic
	exposeLocal := spec.ExposeLocalhost
	network := NetworkConfig{
		AllowPublicTraffic:   &allowPublic,
		ExposeLocalhostPorts: &exposeLocal,
	}
	if spec.EgressProxy != nil {
		proxy := &EgressProxy{Address: spec.EgressProxy.Address, Username: spec.EgressProxy.Username, Password: spec.EgressProxy.Password}
		if spec.EgressProxy.TLS {
			proxy.TLS = &ProxyTLS{Enabled: true, ServerName: spec.EgressProxy.ServerName}
		}
		network.EgressProxy = proxy
	}
	sbx, err := p.client.Create(ctx, CreateRequest{
		TemplateID: spec.TemplateID, Timeout: spec.Timeout,
		CPUCount: spec.CPUCount, MemoryMB: spec.MemoryMB,
		Metadata: spec.Metadata, Network: network,
		AutoPause: true, PausedRetention: spec.PausedRetention,
	})
	if err != nil {
		return desktop.ProviderSandbox{}, err
	}
	return toProviderSandbox(sbx), nil
}

func (p *DesktopProvider) Get(ctx context.Context, externalID string) (desktop.ProviderSandbox, error) {
	sbx, err := p.client.Get(ctx, externalID)
	if err != nil {
		return desktop.ProviderSandbox{}, err
	}
	return toProviderSandbox(sbx), nil
}

func (p *DesktopProvider) Connect(ctx context.Context, externalID string, timeout time.Duration) (desktop.ProviderSandbox, error) {
	sbx, err := p.client.Connect(ctx, externalID, timeout)
	if err != nil {
		return desktop.ProviderSandbox{}, err
	}
	return toProviderSandbox(sbx), nil
}

func (p *DesktopProvider) Pause(ctx context.Context, externalID string) error {
	return p.client.Pause(ctx, externalID)
}

func (p *DesktopProvider) Kill(ctx context.Context, externalID string) error {
	return p.client.Kill(ctx, externalID)
}

func (p *DesktopProvider) SetTimeout(ctx context.Context, externalID string, timeout time.Duration) error {
	return p.client.SetTimeout(ctx, externalID, timeout)
}

func (p *DesktopProvider) Run(ctx context.Context, externalID, envdToken, command, cwd string, env map[string]string) (desktop.CommandResult, error) {
	res, err := p.client.Run(ctx, externalID, envdToken, command, cwd, env)
	if err != nil {
		return desktop.CommandResult{}, err
	}
	return desktop.CommandResult{PID: res.PID, Stdout: res.Stdout, Stderr: res.Stderr, ExitCode: res.ExitCode, Status: res.Status}, nil
}

func (p *DesktopProvider) OpenFile(ctx context.Context, externalID, envdToken, path string) (io.ReadCloser, error) {
	return p.client.OpenFile(ctx, externalID, envdToken, path)
}

func (p *DesktopProvider) WriteFile(ctx context.Context, externalID, envdToken, path string, r io.Reader) error {
	return p.client.WriteFileReader(ctx, externalID, envdToken, path, r)
}

func (p *DesktopProvider) GetHost(externalID string, port int) string {
	return p.client.GetHost(externalID, port)
}

func toProviderSandbox(sbx Sandbox) desktop.ProviderSandbox {
	return desktop.ProviderSandbox{
		ID: sbx.ID, State: sbx.State, EnvdToken: sbx.EnvdAccessToken,
		TrafficToken: sbx.TrafficAccessToken, EndAt: sbx.EndAt,
	}
}
