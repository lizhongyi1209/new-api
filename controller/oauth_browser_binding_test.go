package controller

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// createBoundOAuthLoginFlow stores an OAuth login flow bound to a browser the
// way GenerateOAuthCode does and returns the cookie that browser holds.
func createBoundOAuthLoginFlow(t *testing.T, provider string, payload oauthFlowPayload) (string, *http.Cookie) {
	t.Helper()
	nonce := make([]byte, 32)
	_, err := rand.Read(nonce)
	require.NoError(t, err)
	binding := sha256.Sum256(nonce)
	payload.BrowserBinding = hex.EncodeToString(binding[:])
	encoded, err := common.Marshal(payload)
	require.NoError(t, err)
	token, _, err := model.CreateAuthFlow(model.AuthFlowCreate{
		Purpose: model.AuthFlowPurposeOAuth, Provider: provider, Intent: model.AuthFlowIntentLogin,
		Payload: string(encoded), ExpiresAt: time.Now().Add(time.Minute),
	})
	require.NoError(t, err)
	return token, &http.Cookie{Name: oauthBrowserCookieKey(), Value: base64.RawURLEncoding.EncodeToString(nonce)}
}

func TestOAuthLoginRejectsCallbackFromAnotherBrowser(t *testing.T) {
	provider := setupAuthFlowControllerTest(t)
	token, cookie := createBoundOAuthLoginFlow(t, "auth-flow-test", oauthFlowPayload{})
	router := gin.New()
	router.GET("/api/oauth/:provider", HandleOAuth)

	for name, requestCookie := range map[string]*http.Cookie{
		"no cookie":    nil,
		"other cookie": {Name: cookie.Name, Value: base64.RawURLEncoding.EncodeToString(make([]byte, 32))},
	} {
		t.Run(name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/oauth/auth-flow-test?state="+token+"&code=test", nil)
			if requestCookie != nil {
				request.AddCookie(requestCookie)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			assert.Equal(t, http.StatusForbidden, response.Code)
			assert.Zero(t, provider.exchangeCalls, "a foreign browser never reaches the provider")
			flow, err := model.GetAuthFlow(token, model.AuthFlowMatch{Purpose: model.AuthFlowPurposeOAuth})
			require.NoError(t, err)
			assert.Nil(t, flow.ConsumedAt, "the owner can still finish the login")
		})
	}
}
