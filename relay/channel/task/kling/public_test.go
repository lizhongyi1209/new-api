package kling

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

// Clients that call Kling's own paths get Kling's official envelope; the
// /kling 3.0 Motion Control route keeps its earlier task_id contract.
func TestUsesKlingOfficialEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		path   string
		action string
		want   bool
	}{
		{"/motion-control/kling-3.0", constant.TaskActionMotionControl30, true},
		{"/kling/motion-control/kling-3.0", constant.TaskActionMotionControl30, false},
		{"/kling/v1/videos/motion-control", constant.TaskActionMotionControl, false},
		{"/omni-video/kling-4.0", constant.TaskActionKling40Omni, true},
		{"/kling/text-to-video/kling-4.0", constant.TaskActionKling40Text, true},
		{"/image-generation/kling-4.0", constant.TaskActionKlingImage40, true},
		{"/kling/omni-video/kling-3.0-omni", constant.TaskActionOmniVideo30, false},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", tc.path, nil)
		assert.Equal(t, tc.want, UsesKlingOfficialEnvelope(c, tc.action), tc.path)
	}
}
