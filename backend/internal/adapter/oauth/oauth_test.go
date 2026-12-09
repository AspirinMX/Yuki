package oauth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/oauth"
	"github.com/AspirinMX/yuki/internal/core/account"
)

func TestGitHubAndLinuxDoOAuthExchange(t *testing.T) {
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gh/token", "/ld/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"tok-123"}`))
		case "/gh/user":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":42,"login":"octocat","name":"The Octocat","email":"","avatar_url":"https://gh/avatar.png"}`))
		case "/gh/emails":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"email":"octo@example.com","primary":true,"verified":true}]`))
		case "/ld/user":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":999,"username":"lduser","name":"LinuxDo User","email":"ld@linux.do","avatar_template":"/user_avatar/{size}.png"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockSrv.Close()

	client := oauth.NewClient(oauth.Config{
		CallbackBaseURL: "https://api.example.test",
		GitHub: oauth.ProviderConfig{
			ClientID:     "gh-cid",
			ClientSecret: "gh-sec",
			AuthorizeURL: mockSrv.URL + "/gh/auth",
			TokenURL:     mockSrv.URL + "/gh/token",
			UserInfoURL:  mockSrv.URL + "/gh/user",
			EmailsURL:    mockSrv.URL + "/gh/emails",
		},
		LinuxDo: oauth.ProviderConfig{
			ClientID:     "ld-cid",
			ClientSecret: "ld-sec",
			AuthorizeURL: mockSrv.URL + "/ld/auth",
			TokenURL:     mockSrv.URL + "/ld/token",
			UserInfoURL:  mockSrv.URL + "/ld/user",
		},
	})

	require.Equal(t, []string{account.OAuthProviderGitHub, account.OAuthProviderLinuxDo}, client.EnabledProviders())

	ghURL, err := client.AuthorizeURL(account.OAuthProviderGitHub, "st-1")
	require.NoError(t, err)
	require.Contains(t, ghURL, "client_id=gh-cid")
	require.Contains(t, ghURL, "state=st-1")

	ghUser, err := client.ExchangeCode(context.Background(), account.OAuthProviderGitHub, "code-1")
	require.NoError(t, err)
	require.Equal(t, "42", ghUser.ProviderUserID)
	require.Equal(t, "octocat", ghUser.Username)
	require.Equal(t, "octo@example.com", ghUser.Email)

	ldUser, err := client.ExchangeCode(context.Background(), account.OAuthProviderLinuxDo, "code-2")
	require.NoError(t, err)
	require.Equal(t, "999", ldUser.ProviderUserID)
	require.Equal(t, "lduser", ldUser.Username)
	require.Equal(t, "ld@linux.do", ldUser.Email)
	require.Equal(t, "https://linux.do/user_avatar/240.png", ldUser.AvatarURL)
}
