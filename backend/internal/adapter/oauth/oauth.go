package oauth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/AspirinMX/yuki/internal/core/account"
)

// ProviderConfig holds OAuth2 client credentials and optional endpoint overrides (for testing).
type ProviderConfig struct {
	ClientID     string
	ClientSecret string
	AuthorizeURL string
	TokenURL     string
	UserInfoURL  string
	EmailsURL    string // GitHub fallback for private emails
	Scopes       string
}

// Config configures all supported OAuth2 login providers (GitHub and LinuxDo Connect).
type Config struct {
	CallbackBaseURL string // e.g. https://yuki-api.pagefault.app
	GitHub          ProviderConfig
	LinuxDo         ProviderConfig
}

// Client implements account.OAuthProvider for GitHub and LinuxDo.
type Client struct {
	callbackBase string
	providers    map[string]ProviderConfig
	httpClient   *http.Client
}

func NewClient(cfg Config) *Client {
	providers := make(map[string]ProviderConfig)

	if strings.TrimSpace(cfg.GitHub.ClientID) != "" && strings.TrimSpace(cfg.GitHub.ClientSecret) != "" {
		gh := cfg.GitHub
		if gh.AuthorizeURL == "" {
			gh.AuthorizeURL = "https://github.com/login/oauth/authorize"
		}
		if gh.TokenURL == "" {
			gh.TokenURL = "https://github.com/login/oauth/access_token"
		}
		if gh.UserInfoURL == "" {
			gh.UserInfoURL = "https://api.github.com/user"
		}
		if gh.EmailsURL == "" {
			gh.EmailsURL = "https://api.github.com/user/emails"
		}
		if gh.Scopes == "" {
			gh.Scopes = "read:user user:email"
		}
		providers[account.OAuthProviderGitHub] = gh
	}

	if strings.TrimSpace(cfg.LinuxDo.ClientID) != "" && strings.TrimSpace(cfg.LinuxDo.ClientSecret) != "" {
		ld := cfg.LinuxDo
		if ld.AuthorizeURL == "" {
			ld.AuthorizeURL = "https://connect.linux.do/oauth2/authorize"
		}
		if ld.TokenURL == "" {
			ld.TokenURL = "https://connect.linux.do/oauth2/token"
		}
		if ld.UserInfoURL == "" {
			ld.UserInfoURL = "https://connect.linux.do/api/user"
		}
		if ld.Scopes == "" {
			ld.Scopes = "user"
		}
		providers[account.OAuthProviderLinuxDo] = ld
	}

	return &Client{
		callbackBase: strings.TrimRight(strings.TrimSpace(cfg.CallbackBaseURL), "/"),
		providers:    providers,
		httpClient:   &http.Client{Timeout: 12 * time.Second},
	}
}

func (c *Client) EnabledProviders() []string {
	out := make([]string, 0, len(c.providers))
	for _, p := range []string{account.OAuthProviderGitHub, account.OAuthProviderLinuxDo} {
		if _, ok := c.providers[p]; ok {
			out = append(out, p)
		}
	}
	return out
}

func (c *Client) callbackURL(provider string) string {
	return c.callbackBase + "/api/v1/auth/oauth/" + provider + "/callback"
}

func (c *Client) AuthorizeURL(provider, state string) (string, error) {
	cfg, ok := c.providers[provider]
	if !ok {
		return "", fmt.Errorf("oauth provider %q is not configured", provider)
	}
	u, err := url.Parse(cfg.AuthorizeURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", c.callbackURL(provider))
	q.Set("response_type", "code")
	q.Set("scope", cfg.Scopes)
	q.Set("state", state)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (c *Client) ExchangeCode(ctx context.Context, provider, code string) (account.OAuthUserInfo, error) {
	cfg, ok := c.providers[provider]
	if !ok {
		return account.OAuthUserInfo{}, fmt.Errorf("oauth provider %q is not configured", provider)
	}
	form := url.Values{}
	form.Set("client_id", cfg.ClientID)
	form.Set("client_secret", cfg.ClientSecret)
	form.Set("code", code)
	form.Set("redirect_uri", c.callbackURL(provider))
	form.Set("grant_type", "authorization_code")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return account.OAuthUserInfo{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return account.OAuthUserInfo{}, fmt.Errorf("oauth token exchange: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return account.OAuthUserInfo{}, fmt.Errorf("oauth token endpoint returned %d", resp.StatusCode)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.AccessToken == "" {
		return account.OAuthUserInfo{}, fmt.Errorf("oauth access_token missing (%s)", tok.Error)
	}

	switch provider {
	case account.OAuthProviderGitHub:
		return c.fetchGitHubUser(ctx, cfg, tok.AccessToken)
	case account.OAuthProviderLinuxDo:
		return c.fetchLinuxDoUser(ctx, cfg, tok.AccessToken)
	default:
		return account.OAuthUserInfo{}, fmt.Errorf("unsupported oauth provider %q", provider)
	}
}

func (c *Client) fetchGitHubUser(ctx context.Context, cfg ProviderConfig, accessToken string) (account.OAuthUserInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.UserInfoURL, nil)
	if err != nil {
		return account.OAuthUserInfo{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Yuki-OAuth")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return account.OAuthUserInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return account.OAuthUserInfo{}, fmt.Errorf("github user endpoint returned %d", resp.StatusCode)
	}
	var gh struct {
		ID        int64  `json:"id"`
		Login     string `json:"login"`
		Name      string `json:"name"`
		Email     string `json:"email"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&gh); err != nil {
		return account.OAuthUserInfo{}, err
	}
	email := strings.TrimSpace(gh.Email)
	if email == "" && cfg.EmailsURL != "" {
		email = c.fetchGitHubPrimaryEmail(ctx, cfg.EmailsURL, accessToken)
	}
	return account.OAuthUserInfo{
		Provider:       account.OAuthProviderGitHub,
		ProviderUserID: strconv.FormatInt(gh.ID, 10),
		Username:       strings.TrimSpace(gh.Login),
		DisplayName:    strings.TrimSpace(gh.Name),
		Email:          strings.ToLower(email),
		AvatarURL:      strings.TrimSpace(gh.AvatarURL),
	}, nil
}

func (c *Client) fetchGitHubPrimaryEmail(ctx context.Context, emailsURL, accessToken string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, emailsURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Yuki-OAuth")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&emails); err != nil {
		return ""
	}
	for _, e := range emails {
		if e.Primary && e.Verified && e.Email != "" {
			return e.Email
		}
	}
	for _, e := range emails {
		if e.Verified && e.Email != "" {
			return e.Email
		}
	}
	return ""
}

func (c *Client) fetchLinuxDoUser(ctx context.Context, cfg ProviderConfig, accessToken string) (account.OAuthUserInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.UserInfoURL, nil)
	if err != nil {
		return account.OAuthUserInfo{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Yuki-OAuth")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return account.OAuthUserInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return account.OAuthUserInfo{}, fmt.Errorf("linuxdo user endpoint returned %d", resp.StatusCode)
	}
	var ld struct {
		ID             json.RawMessage `json:"id"`
		Username       string          `json:"username"`
		Name           string          `json:"name"`
		Email          string          `json:"email"`
		AvatarTemplate string          `json:"avatar_template"`
		AvatarURL      string          `json:"avatar_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&ld); err != nil {
		return account.OAuthUserInfo{}, err
	}
	pid := strings.Trim(strings.TrimSpace(string(ld.ID)), `"`)
	avatar := strings.TrimSpace(ld.AvatarURL)
	if avatar == "" && ld.AvatarTemplate != "" {
		avatar = strings.ReplaceAll(ld.AvatarTemplate, "{size}", "240")
		if strings.HasPrefix(avatar, "/") {
			avatar = "https://linux.do" + avatar
		}
	}
	return account.OAuthUserInfo{
		Provider:       account.OAuthProviderLinuxDo,
		ProviderUserID: pid,
		Username:       strings.TrimSpace(ld.Username),
		DisplayName:    strings.TrimSpace(ld.Name),
		Email:          strings.ToLower(strings.TrimSpace(ld.Email)),
		AvatarURL:      avatar,
	}, nil
}
