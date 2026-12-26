package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/relay/helper"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"
	"github.com/c1cadaBob/NexusTok/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestProcessChannelErrorUsesSnapshotWithoutLeakingChannelMetadata(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousRedisEnabled := common.RedisEnabled
	previousMainDatabaseType := common.MainDatabaseType()
	previousLogDatabaseType := common.LogDatabaseType()
	previousErrorLogEnabled := constant.ErrorLogEnabled

	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, database.AutoMigrate(&model.User{}, &model.Log{}))
	model.DB, model.LOG_DB = database, database
	common.RedisEnabled = false
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	constant.ErrorLogEnabled = true
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.RedisEnabled = previousRedisEnabled
		common.SetDatabaseTypes(previousMainDatabaseType, previousLogDatabaseType)
		constant.ErrorLogEnabled = previousErrorLogEnabled
		require.NoError(t, sqlDB.Close())
	})

	require.NoError(t, database.Create(&model.User{Id: 7, Username: "log-owner", Group: "default"}).Error)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Set("id", 7)
	ctx.Set("username", "log-owner")
	ctx.Set("token_name", "test-token")
	ctx.Set("token_id", 11)
	ctx.Set("original_model", "gpt-test")
	ctx.Set("group", "default")
	ctx.Set("channel_id", 202)
	ctx.Set("channel_name", "mutable-context-channel")
	ctx.Set("channel_type", 9)
	ctx.Set("use_channel", []string{"101"})
	common.SetContextKey(ctx, constant.ContextKeyRequestStartTime, time.Now().Add(-time.Second))

	channelSnapshot := types.ChannelError{
		ChannelId:   101,
		ChannelType: 1,
		ChannelName: "snapshot-channel",
		AutoBan:     false,
	}
	apiErr := types.NewOpenAIError(errors.New("upstream failed"), types.ErrorCodeBadResponseStatusCode, http.StatusBadGateway)

	processChannelError(ctx, channelSnapshot, apiErr, nil)

	var stored model.Log
	require.NoError(t, database.First(&stored).Error)
	assert.Equal(t, channelSnapshot.ChannelId, stored.ChannelId)
	storedOther, err := common.StrToMap(stored.Other)
	require.NoError(t, err)
	assert.Equal(t, float64(http.StatusBadGateway), storedOther["status_code"])
	for _, key := range []string{"channel_id", "channel_name", "channel_type"} {
		assert.NotContains(t, storedOther, key)
	}
	adminInfo, ok := storedOther["admin_info"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []any{"101"}, adminInfo["use_channel"])

	logs, total, err := model.GetUserLogs(7, model.LogTypeError, 0, 0, "", "", 0, 10, "", "", "")
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, logs, 1)
	assert.Equal(t, channelSnapshot.ChannelId, logs[0].ChannelId)
	assert.Empty(t, logs[0].ChannelName)
	userOther, err := common.StrToMap(logs[0].Other)
	require.NoError(t, err)
	assert.NotContains(t, userOther, "admin_info")
	for _, key := range []string{"channel_id", "channel_name", "channel_type"} {
		assert.NotContains(t, userOther, key)
	}
}

func TestChannelErrorHealthDatabaseMatrix(t *testing.T) {
	previous := constant.ErrorLogEnabled
	constant.ErrorLogEnabled = false
	t.Cleanup(func() { constant.ErrorLogEnabled = previous })
	for _, dialect := range []struct{ kind, env string }{{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"}} {
		t.Run(dialect.kind, func(t *testing.T) {
			if dialect.env != "" && os.Getenv(dialect.env) == "" {
				t.Skip("未配置 " + dialect.env)
			}
			db := modelManagementDB(t, dialect.kind, os.Getenv(dialect.env))
			require.NoError(t, db.AutoMigrate(&model.RoutingKeyHealth{}))
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			common.SetContextKey(ctx, constant.ContextKeyRoutingKeyId, 17)
			common.SetContextKey(ctx, constant.ContextKeyChannelId, 101)
			channel := types.ChannelError{ChannelId: 101}

			processChannelError(ctx, channel, types.NewError(errors.New("请求转换失败"), types.ErrorCodeConvertRequestFailed), nil)
			var rows int64
			require.NoError(t, db.Model(&model.RoutingKeyHealth{}).Count(&rows).Error)
			assert.Zero(t, rows)

			cancelled, _ := gin.CreateTestContext(httptest.NewRecorder())
			cancelled.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
			closed, cancel := context.WithCancel(cancelled.Request.Context())
			cancelled.Request = cancelled.Request.WithContext(closed)
			common.SetContextKey(cancelled, constant.ContextKeyRoutingKeyId, 17)
			cancel()
			disconnected := types.NewErrorWithStatusCode(errors.New("下游断开"), types.ErrorCodeBadResponse, 499)
			assert.False(t, shouldRetry(cancelled, disconnected, 1))
			processChannelError(cancelled, channel, disconnected, nil)
			require.NoError(t, db.Model(&model.RoutingKeyHealth{}).Count(&rows).Error)
			assert.Zero(t, rows)
			processChannelError(ctx, channel, types.NewOpenAIError(errors.New("上游故障"), types.ErrorCodeBadResponseStatusCode, http.StatusBadGateway), nil)
			var health model.RoutingKeyHealth
			require.NoError(t, db.First(&health, 17).Error)
			assert.Equal(t, 1, health.SampleCount)
			assert.Zero(t, health.SuccessCount)
			t.Run("中断计费和退款", func(t *testing.T) { testInterruptedRelay(t, db) })
		})
	}
}

func TestStreamRetryStopsAfterWrite(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	failure := types.NewErrorWithStatusCode(errors.New("上游断流"), types.ErrorCodeBadResponse, 502)
	assert.True(t, shouldRetry(ctx, failure, 1))
	require.NoError(t, helper.StringData(ctx, "{}"))
	assert.False(t, shouldRetry(ctx, failure, 1))
}

func testInterruptedRelay(t *testing.T, db *gorm.DB) {
	require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.PlatformSiteAccount{}))
	previousTimeout, previousRetry, previousPre, previousLogging := constant.StreamingTimeout, common.RetryTimes, common.PreConsumedQuota, constant.ErrorLogEnabled
	constant.StreamingTimeout, common.RetryTimes, common.PreConsumedQuota, constant.ErrorLogEnabled = 30, 1, 100, true
	t.Cleanup(func() {
		constant.StreamingTimeout, common.RetryTimes, common.PreConsumedQuota, constant.ErrorLogEnabled = previousTimeout, previousRetry, previousPre, previousLogging
	})
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"stream-test":1}`))
	require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(`{"stream-test":1}`))
	service.InitTokenEncoders()
	const initial = 1000
	user := model.User{Username: "stream_user", Quota: initial}
	require.NoError(t, db.Create(&user).Error)
	token := model.Token{UserId: user.Id, Key: "stream-matrix", RemainQuota: initial}
	require.NoError(t, db.Create(&token).Error)
	channel := model.Channel{Name: "stream", Type: constant.ChannelTypeOpenAI}
	require.NoError(t, db.Create(&channel).Error)
	for _, tc := range []struct {
		name, chunk            string
		charge, logType, keyID int
	}{
		{"仅起始事件退预扣", `{"choices":[{"delta":{"role":"assistant"}}]}`, 0, model.LogTypeError, 18},
		{"按已报告用量扣费", `{"choices":[{"delta":{"content":"已送达"}}],"usage":{"prompt_tokens":5,"prompt_tokens_details":{"audio_tokens":1},"completion_tokens":3,"total_tokens":8}}`, 8, model.LogTypeConsume, 19},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte("data: " + tc.chunk + "\n\ndata: " + `{"error":{"type":"server_error","message":"private-upstream-detail"}}` + "\n\n"))
			}))
			t.Cleanup(upstream.Close)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"stream-test","stream":true,"messages":[{"role":"user","content":"测试"}]}`))
			c.Request.Header.Set("Content-Type", "application/json")
			defer common.CleanupBodyStorage(c)
			common.SetContextKey(c, constant.ContextKeyUserId, user.Id)
			common.SetContextKey(c, constant.ContextKeyTokenId, token.Id)
			common.SetContextKey(c, constant.ContextKeyTokenKey, token.Key)
			common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
			common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
			common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
			common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
			common.SetContextKey(c, constant.ContextKeyChannelType, channel.Type)
			common.SetContextKey(c, constant.ContextKeyRoutingKeyId, tc.keyID)
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "stream-test")
			Relay(c, types.RelayFormatOpenAI)
			require.EqualValues(t, 1, calls.Load(), recorder.Body.String())
			assert.Equal(t, 1, strings.Count(recorder.Body.String(), "upstream_stream_error"))
			assert.NotContains(t, recorder.Body.String(), "[DONE]")
			assert.NotContains(t, recorder.Body.String(), "private-upstream-detail")
			var account model.User
			var key model.Token
			require.NoError(t, db.First(&account, user.Id).Error)
			require.NoError(t, db.First(&key, token.Id).Error)
			assert.Equal(t, initial-tc.charge, account.Quota)
			assert.Equal(t, initial-tc.charge, key.RemainQuota)
			assert.Equal(t, tc.charge, key.UsedQuota)
			var health model.RoutingKeyHealth
			require.NoError(t, db.First(&health, tc.keyID).Error)
			assert.Equal(t, 1, health.SampleCount)
			assert.Zero(t, health.SuccessCount)
			var logs []model.Log
			require.NoError(t, db.Where("user_id = ?", user.Id).Find(&logs).Error)
			require.Len(t, logs, 1)
			assert.Equal(t, tc.logType, logs[0].Type)
			assert.Equal(t, tc.charge, logs[0].Quota)
			if tc.charge > 0 {
				assert.Contains(t, recorder.Body.String(), "已送达")
				assert.Contains(t, logs[0].Other, `"partial_output":true`)
				assert.Contains(t, logs[0].Other, `"stream_interrupted":true`)
				assert.Contains(t, logs[0].Other, `"usage_billing_path":"upstream"`)
				assert.NotContains(t, logs[0].Other, `"local_count_tokens":true`)
				assert.Equal(t, 5, logs[0].PromptTokens)
				assert.Equal(t, 3, logs[0].CompletionTokens)
			}
			require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.Log{}).Error)
		})
	}
}
