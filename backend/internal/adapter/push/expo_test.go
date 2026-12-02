package push_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/push"
)

func TestExpoPushSendBatch(t *testing.T) {
	var received []map[string]any
	var authHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&received))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":[{"status":"ok"}]}`))
	}))
	defer srv.Close()

	client := push.NewExpoClient(push.ExpoConfig{
		Endpoint:    srv.URL,
		AccessToken: "expo-secret",
		Enabled:     true,
	})

	err := client.SendMessagePush(context.Background(), []string{"ExponentPushToken[abc]"}, "Coder", "Build succeeded!", map[string]any{"seq": 42})
	require.NoError(t, err)
	require.Equal(t, "Bearer expo-secret", authHeader)
	require.Len(t, received, 1)
	require.Equal(t, "ExponentPushToken[abc]", received[0]["to"])
	require.Equal(t, "Coder", received[0]["title"])
	require.Equal(t, "Build succeeded!", received[0]["body"])
}
