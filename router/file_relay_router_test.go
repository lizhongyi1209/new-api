package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFileDownloadRelayRoutes(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}))
	previousMemoryCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = previousMemoryCache })

	var lastRequest *http.Request
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r.Clone(r.Context())
		switch {
		case r.URL.Path == "/v1/files/file_route_1/content" && r.Header.Get("x-api-key") == "sk-ant-channel":
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Disposition", `attachment; filename="chart.png"`)
			_, _ = io.WriteString(w, "PNGDATA")
		case r.URL.Path == "/v1/files/file_route_1" && r.Header.Get("x-api-key") == "sk-ant-channel":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"file_route_1","type":"file","filename":"chart.png","mime_type":"image/png","size_bytes":7,"downloadable":true}`)
		case r.URL.Path == "/v1/containers/cntr_route/files/cfile_route/content" && r.Header.Get("Authorization") == "Bearer sk-openai-channel":
			w.Header().Set("Content-Type", "text/csv")
			_, _ = io.WriteString(w, "x,y\n")
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"upstream says no"}`)
		}
	}))
	defer upstream.Close()

	user := model.User{Username: "files-user", Status: common.UserStatusEnabled, Group: "default", Quota: 100}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: user.Id, Key: "filestestkey", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: user.Id, Key: "filesdisabledkey", Status: common.TokenStatusDisabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)

	baseURL := upstream.URL
	priority := int64(0)
	for _, channel := range []*model.Channel{
		{Id: 101, Type: constant.ChannelTypeAnthropic, Key: "sk-ant-channel", Status: common.ChannelStatusEnabled, Name: "claude", BaseURL: &baseURL, Group: "default", Models: "claude-x", Priority: &priority},
		{Id: 102, Type: constant.ChannelTypeOpenAI, Key: "sk-openai-channel", Status: common.ChannelStatusEnabled, Name: "openai", BaseURL: &baseURL, Group: "default", Models: "gpt-x", Priority: &priority},
	} {
		require.NoError(t, model.DB.Create(channel).Error)
	}
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "claude-x", ChannelId: 101, Enabled: true, Priority: &priority}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "gpt-x", ChannelId: 102, Enabled: true, Priority: &priority}).Error)

	engine := gin.New()
	SetRelayRouter(engine)

	serve := func(path string, headers map[string]string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		for name, value := range headers {
			request.Header.Set(name, value)
		}
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		return recorder
	}

	t.Run("Anthropic file content with x-api-key", func(t *testing.T) {
		recorder := serve("/v1/files/file_route_1/content", map[string]string{"x-api-key": "sk-filestestkey", "x-o1key-model": "claude-x"})
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		assert.Equal(t, "PNGDATA", recorder.Body.String())
		assert.Equal(t, "image/png", recorder.Header().Get("Content-Type"))
		assert.Equal(t, `attachment; filename="chart.png"`, recorder.Header().Get("Content-Disposition"))
		assert.Empty(t, lastRequest.Header.Get("x-o1key-model"), "the model hint never goes upstream")
		assert.Equal(t, "2023-06-01", lastRequest.Header.Get("anthropic-version"))
	})

	t.Run("Anthropic file metadata with Bearer", func(t *testing.T) {
		recorder := serve("/v1/files/file_route_1", map[string]string{"Authorization": "Bearer sk-filestestkey"})
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		assert.JSONEq(t, `{"id":"file_route_1","type":"file","filename":"chart.png","mime_type":"image/png","size_bytes":7,"downloadable":true}`, recorder.Body.String())
	})

	t.Run("OpenAI container file content", func(t *testing.T) {
		recorder := serve("/v1/containers/cntr_route/files/cfile_route/content", map[string]string{"Authorization": "Bearer sk-filestestkey"})
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		assert.Equal(t, "x,y\n", recorder.Body.String())
		assert.Equal(t, "text/csv", recorder.Header().Get("Content-Type"))
	})

	t.Run("unknown file is a 404 in OpenAI error shape", func(t *testing.T) {
		recorder := serve("/v1/files/file_missing/content", map[string]string{"x-api-key": "sk-filestestkey"})
		require.Equal(t, http.StatusNotFound, recorder.Code)
		var payload struct {
			Error struct {
				Message string `json:"message"`
				Type    string `json:"type"`
				Code    string `json:"code"`
			} `json:"error"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
		assert.Equal(t, "file_not_found", payload.Error.Code)
		assert.NotContains(t, recorder.Body.String(), upstream.URL)
		assert.NotContains(t, recorder.Body.String(), "sk-ant-channel")
	})

	t.Run("model hint narrows the probe", func(t *testing.T) {
		recorder := serve("/v1/files/file_route_2/content", map[string]string{"x-api-key": "sk-filestestkey", "x-o1key-model": "gpt-x"})
		assert.Equal(t, http.StatusNotFound, recorder.Code)
	})

	t.Run("disabled and missing tokens are rejected", func(t *testing.T) {
		assert.Equal(t, http.StatusUnauthorized, serve("/v1/files/file_route_1/content", map[string]string{"x-api-key": "sk-filesdisabledkey"}).Code)
		assert.Equal(t, http.StatusUnauthorized, serve("/v1/files/file_route_1/content", nil).Code)
	})

	t.Run("a file recorded for another user is hidden", func(t *testing.T) {
		service.RecordFileRelayAffinity(service.FileRelayKindOpenAIContainer, "cntr_route", 102, 0, user.Id+1)
		recorder := serve("/v1/containers/cntr_route/files/cfile_route/content", map[string]string{"Authorization": "Bearer sk-filestestkey"})
		assert.Equal(t, http.StatusNotFound, recorder.Code)
	})
}
