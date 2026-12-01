package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSidebarModuleAuthClosesDisabledDashboardFeature(t *testing.T) {
	tests := []struct {
		name   string
		config string
		status int
	}{
		{name: "missing configuration keeps the feature", config: "", status: http.StatusOK},
		{name: "unreadable configuration keeps the feature", config: "{", status: http.StatusOK},
		{name: "enabled module", config: `{"generation":{"enabled":true,"image":true}}`, status: http.StatusOK},
		{name: "module switched off", config: `{"generation":{"enabled":true,"image":false}}`, status: http.StatusForbidden},
		{name: "section switched off", config: `{"generation":{"enabled":false,"image":true}}`, status: http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			common.OptionMapRWMutex.Lock()
			if common.OptionMap == nil {
				common.OptionMap = map[string]string{}
			}
			previous, hadPrevious := common.OptionMap["SidebarModulesAdmin"]
			common.OptionMap["SidebarModulesAdmin"] = tt.config
			common.OptionMapRWMutex.Unlock()
			t.Cleanup(func() {
				common.OptionMapRWMutex.Lock()
				defer common.OptionMapRWMutex.Unlock()
				if hadPrevious {
					common.OptionMap["SidebarModulesAdmin"] = previous
					return
				}
				delete(common.OptionMap, "SidebarModulesAdmin")
			})

			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.POST("/pg/images/generations", SidebarModuleAuth("generation", "image"), func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{"success": true})
			})
			recorder := httptest.NewRecorder()
			request, err := http.NewRequest(http.MethodPost, "/pg/images/generations", nil)
			require.NoError(t, err)
			router.ServeHTTP(recorder, request)

			assert.Equal(t, tt.status, recorder.Code)
		})
	}
}
