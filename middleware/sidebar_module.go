package middleware

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

// sidebarModuleEnabled mirrors the dashboard's SidebarModulesAdmin rule: a
// module is off when its section or the module itself is explicitly disabled.
// A missing or unreadable configuration keeps the module available.
func sidebarModuleEnabled(section string, module string) bool {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap["SidebarModulesAdmin"]
	common.OptionMapRWMutex.RUnlock()

	if strings.TrimSpace(raw) == "" {
		return true
	}

	var parsed map[string]map[string]any
	if err := common.Unmarshal([]byte(raw), &parsed); err != nil {
		return true
	}

	sectionConfig, ok := parsed[section]
	if !ok {
		return true
	}
	if !parseHeaderNavBool(sectionConfig["enabled"], true) {
		return false
	}
	return parseHeaderNavBool(sectionConfig[module], true)
}

// SidebarModuleAuth rejects requests to a dashboard feature that the
// administrator switched off in the sidebar module settings, so hiding the
// page also closes its API.
func SidebarModuleAuth(section string, module string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if sidebarModuleEnabled(section, module) {
			c.Next()
			return
		}
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": fmt.Sprintf("%s is disabled", module),
		})
		c.Abort()
	}
}
