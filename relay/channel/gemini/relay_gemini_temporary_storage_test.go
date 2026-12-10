package gemini

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplaceInlineDataWithLocalTemporaryStorageURL(t *testing.T) {
	t.Setenv("TEMP_STORAGE_DIR", t.TempDir())
	t.Setenv("TEMP_STORAGE_PUBLIC_BASE_URL", "https://api.o1key.cn")
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "https://api.o1key.cn/v1beta/models/test:generateContent", nil)
	response := dto.GeminiChatResponse{
		Candidates: []dto.GeminiChatCandidate{{
			Content: dto.GeminiChatContent{
				Parts: []dto.GeminiPart{{
					InlineData: &dto.GeminiInlineData{
						MimeType: "image/png",
						Data:     temporaryStorageTestPNGForGemini,
					},
				}},
			},
		}},
	}

	err := replaceInlineDataWithStorageURLs(c, &response, dto.ImageOutputStrategyLocalTempESA)
	require.NoError(t, err)
	part := response.Candidates[0].Content.Parts[0]
	assert.Nil(t, part.InlineData)
	require.NotNil(t, part.FileData)
	assert.True(t, strings.HasPrefix(part.FileData.FileUri, "https://api.o1key.cn/tmp/output/"))
}

const temporaryStorageTestPNGForGemini = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

// An upstream that returns its image as an expiring fileData link, followed
// by a text part repeating the link, is stored the same way as inline data.
func TestReplaceUpstreamFileDataLinkWithStorageURL(t *testing.T) {
	t.Setenv("TEMP_STORAGE_DIR", t.TempDir())
	t.Setenv("TEMP_STORAGE_PUBLIC_BASE_URL", "https://api.o1key.cn")
	fetchSetting := system_setting.GetFetchSetting()
	originalFetchSetting := *fetchSetting
	originalWorkerURL := system_setting.WorkerUrl
	originalMaxDownload := constant.MaxFileDownloadMB
	t.Cleanup(func() {
		*fetchSetting = originalFetchSetting
		system_setting.WorkerUrl = originalWorkerURL
		constant.MaxFileDownloadMB = originalMaxDownload
	})
	constant.MaxFileDownloadMB = 64
	fetchSetting.EnableSSRFProtection = false
	system_setting.WorkerUrl = ""
	service.InitHttpClient()
	png, err := base64.StdEncoding.DecodeString(temporaryStorageTestPNGForGemini)
	require.NoError(t, err)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	}))
	defer upstream.Close()
	link := upstream.URL + "/media/layer.png"

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "https://api.o1key.cn/v1beta/models/test:generateContent", nil)
	response := dto.GeminiChatResponse{
		Candidates: []dto.GeminiChatCandidate{{
			Content: dto.GeminiChatContent{Parts: []dto.GeminiPart{
				{FileData: &dto.GeminiFileData{MimeType: "image/png", FileUri: link}},
				{Text: link},
				{Text: "Here are the layers."},
			}},
		}},
	}

	require.NoError(t, replaceInlineDataWithStorageURLs(c, &response, dto.ImageOutputStrategyLocalTempESA))
	parts := response.Candidates[0].Content.Parts
	require.Len(t, parts, 2, "the text part that repeats the link is dropped")
	require.NotNil(t, parts[0].FileData)
	assert.True(t, strings.HasPrefix(parts[0].FileData.FileUri, "https://api.o1key.cn/tmp/output/"))
	assert.Equal(t, "Here are the layers.", parts[1].Text)
}
