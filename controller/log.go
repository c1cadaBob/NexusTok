package controller

import (
	"net/http"
	"strconv"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/model"

	"github.com/gin-gonic/gin"
)

func logFilterFromQuery(c *gin.Context) model.LogFilter {
	var f model.LogFilter
	f.Type, _ = strconv.Atoi(c.Query("type"))
	f.StartTimestamp, _ = strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	f.EndTimestamp, _ = strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	f.Channel, _ = strconv.Atoi(c.Query("channel"))
	f.Username = c.Query("username")
	f.ModelName = c.Query("model_name")
	f.TokenName = c.Query("token_name")
	f.Group = c.Query("group")
	f.RequestID = c.Query("request_id")
	f.UpstreamRequestID = c.Query("upstream_request_id")
	return f
}

func GetAllLogs(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	logs, total, err := logFilterFromQuery(c).GetAllLogs(pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if c.GetInt("role") == common.RoleRootUser {
		attachRootLogCosts(logs)
		model.FormatRootLogs(logs)
	} else {
		model.FormatAdminLogs(logs)
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(logs)
	common.ApiSuccess(c, pageInfo)
	return
}

func GetUserLogs(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	userId := c.GetInt("id")
	logType, _ := strconv.Atoi(c.Query("type"))
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	tokenName := c.Query("token_name")
	modelName := c.Query("model_name")
	group := c.Query("group")
	requestId := c.Query("request_id")
	upstreamRequestId := c.Query("upstream_request_id")
	logs, total, err := model.GetUserLogs(userId, logType, startTimestamp, endTimestamp, modelName, tokenName, pageInfo.GetStartIdx(), pageInfo.GetPageSize(), group, requestId, upstreamRequestId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if c.GetInt("role") == common.RoleRootUser && userId > 0 {
		// 个人日志已完成脱敏，只补充当前账号的成本和来源。
		attachRootLogCosts(logs)
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(logs)
	common.ApiSuccess(c, pageInfo)
	return
}

// Deprecated: SearchAllLogs 已废弃，前端未使用该接口。
func SearchAllLogs(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": false,
		"message": "该接口已废弃",
	})
}

// Deprecated: SearchUserLogs 已废弃，前端未使用该接口。
func SearchUserLogs(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": false,
		"message": "该接口已废弃",
	})
}

func GetLogByKey(c *gin.Context) {
	tokenId := c.GetInt("token_id")
	if tokenId == 0 {
		c.JSON(200, gin.H{
			"success": false,
			"message": "无效的令牌",
		})
		return
	}
	logs, err := model.GetLogByTokenId(tokenId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(200, gin.H{
		"success": true,
		"message": "",
		"data":    logs,
	})
}

func attachRootLogCosts(logs []*model.Log) {
	if err := model.AttachPlatformSiteUsageCosts(logs); err != nil {
		common.SysError("使用日志上游成本加载失败")
	}
}

func GetLogsStat(c *gin.Context) {
	writeLogStats(c, logFilterFromQuery(c))
}

func GetLogsSelfStat(c *gin.Context) {
	filter, err := logFilterFromQuery(c).ForUser(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	writeLogStats(c, filter)
}

func writeLogStats(c *gin.Context, filter model.LogFilter) {
	stat, err := filter.SumUsedQuota()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if c.GetInt("role") != common.RoleRootUser {
		common.ApiSuccess(c, stat)
		return
	}
	cost, err := filter.SumUpstreamCost()
	if err != nil {
		common.SysError("使用日志上游成本汇总失败：" + err.Error())
		cost = nil
	}
	common.ApiSuccess(c, gin.H{
		"quota": stat.Quota, "rpm": stat.Rpm, "tpm": stat.Tpm,
		"upstream_cost": cost,
	})
}
