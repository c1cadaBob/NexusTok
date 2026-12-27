package controller

import (
	"encoding/json"
	"net/http"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/pkg/jsplugin"
	"github.com/gin-gonic/gin"
)

func GetRequestPluginInstances(c *gin.Context) {
	if c.GetInt("role") >= common.RoleRootUser {
		common.ApiSuccess(c, jsplugin.Instances())
		return
	}
	// 绑定渠道只需要标识和显示名称。
	options := []gin.H{}
	for _, i := range jsplugin.Instances() {
		if i.PluginScope == nil {
			options = append(options, gin.H{"id": i.ID, "name": i.Name, "enabled": i.Enabled})
		}
	}
	common.ApiSuccess(c, options)
}

func UpdateRequestPluginInstances(c *gin.Context) {
	var req struct {
		Instances json.RawMessage `json:"instances"`
	}
	if common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20), &req) != nil || len(req.Instances) == 0 {
		common.ApiErrorMsg(c, "请提供请求插件实例列表")
		return
	}
	if err := model.UpdateOption(jsplugin.InstancesOption, string(req.Instances)); err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "request_plugin.update", map[string]any{"count": len(jsplugin.Instances())})
	common.ApiSuccess(c, jsplugin.Instances())
}
