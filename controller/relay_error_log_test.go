package controller

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	taskdto "github.com/c1cadaBob/NexusTok/dto"
	"github.com/c1cadaBob/NexusTok/i18n"
	"github.com/c1cadaBob/NexusTok/middleware"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/relay/channel/claude"
	"github.com/c1cadaBob/NexusTok/relay/channel/gemini"
	"github.com/c1cadaBob/NexusTok/relay/channel/openai"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	relayconstant "github.com/c1cadaBob/NexusTok/relay/constant"
	"github.com/c1cadaBob/NexusTok/relay/helper"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/relaykit/types"
	"github.com/c1cadaBob/NexusTok/service"
	"github.com/c1cadaBob/NexusTok/setting"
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

func seedModelAvailabilityRoutes(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.AutoMigrate(&model.RoutingKeyHealth{}, &model.PlatformSiteAccount{}, &model.UpstreamKey{}, &model.UpstreamKeyAbility{}))
	site := &model.Channel{
		Group: "private,vip", Models: "site-real,site-empty",
		Type: constant.ChannelTypeNewAPI, UpstreamKind: model.UpstreamKindPlatformSite,
		ModelMapping: common.GetPointer(`{"alias":"middle","middle":"site-real","no-quota":"site-empty","bad-alias":"absent"}`),
	}
	unhealthy := &model.Channel{Group: "default", Models: "unhealthy"}
	channels := []*model.Channel{
		{Group: "default", Models: "live"},
		{Group: "default", Models: "paused,gpt-4-gizmo-*", Status: common.ChannelStatusAutoDisabled},
		{Group: "vip", Models: "offline", Status: common.ChannelStatusManuallyDisabled},
		{Group: "private", Models: "hidden"},
		{Group: "default", Models: "filtered", Type: constant.ChannelTypeAdvancedCustom},
		{Group: "default", Models: "no-snapshot", Type: constant.ChannelTypeSub2API, UpstreamKind: model.UpstreamKindPlatformSite},
		{Group: "vip", Models: "site-disabled", Status: common.ChannelStatusManuallyDisabled, Type: constant.ChannelTypeNewAPI, UpstreamKind: model.UpstreamKindPlatformSite},
		site, unhealthy,
	}
	for _, channel := range channels {
		if channel.Type == 0 {
			channel.Type = constant.ChannelTypeOpenAI
		}
		if channel.UpstreamKind != model.UpstreamKindPlatformSite {
			channel.Key = common.GetUUID()
		}
		require.NoError(t, db.Create(channel).Error)
		require.NoError(t, channel.AddAbilities(db))
		require.NoError(t, model.SyncChannelKeysFromLegacyField(db, channel))
	}
	t.Cleanup(func() {
		require.NoError(t, db.Delete(&channels).Error)
		common.MemoryCacheEnabled = true
		model.InitChannelCache()
	})
	var key model.ChannelKey
	require.NoError(t, db.Where("channel_id = ?", unhealthy.Id).First(&key).Error)
	require.NoError(t, db.Create(&model.RoutingKeyHealth{
		RoutingKeyID: key.RoutingKeyID, ChannelID: unhealthy.Id, Source: model.RoutingKeySourceKeyChannel,
		SamplesJSON: "[]", SampleCount: 5, SuccessCount: 0, LastSampleAt: time.Now().Unix(),
	}).Error)
	require.NoError(t, db.Create(&model.PlatformSiteAccount{
		ChannelID: site.Id, Platform: model.PlatformNewAPI, SyncStatus: model.UpstreamSiteSyncSuccess,
	}).Error)
	for _, item := range []struct {
		name  string
		quota int64
	}{{"site-real", 100}, {"site-empty", 0}} {
		ciphertext, err := model.EncryptPlatformSiteCredential(model.PlatformSiteCredential{AccessToken: common.GetUUID()})
		require.NoError(t, err)
		require.NoError(t, db.Create(&model.UpstreamKey{
			ChannelID: site.Id, ExternalID: item.name, Models: item.name,
			SecretCiphertext: ciphertext, Status: model.UpstreamKeyStatusEnabled, ModelsSynced: true, RemainQuota: &item.quota,
		}).Error)
	}
}

func TestDistributeModelAvailability(t *testing.T) {
	require.NoError(t, i18n.Init())
	autoGroups, usableGroups := setting.AutoGroups2JsonString(), setting.UserUsableGroups2JSONString()
	groupRatios, maxGroups := ratio_setting.GroupRatio2JSONString(), setting.GetMaxTokenAutoGroups()
	secret := common.CryptoSecret
	t.Cleanup(func() {
		common.CryptoSecret = secret
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(autoGroups))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(usableGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(groupRatios))
		require.NoError(t, setting.UpdateMaxTokenAutoGroups(strconv.Itoa(maxGroups)))
	})
	common.CryptoSecret = common.GetUUID()
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["default","vip"]`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"默认","vip":"会员"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"vip":1,"private":1}`))
	require.NoError(t, setting.UpdateMaxTokenAutoGroups("2"))

	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			dsn := os.Getenv("TEST_" + strings.ToUpper(dialect) + "_DSN")
			if dialect != "sqlite" && dsn == "" {
				t.Skip("未配置测试数据库")
			}
			db := modelManagementDB(t, dialect, dsn)
			seedModelAvailabilityRoutes(t, db)
			for _, cache := range []bool{false, true} {
				common.MemoryCacheEnabled = cache
				model.InitChannelCache()
				for _, tc := range []struct {
					name, group, modelName           string
					status                           int
					tokenGroups                      []string
					path, failTable, playgroundGroup string
					denyModel                        bool
				}{
					{name: "未配置", group: "default", modelName: "missing", status: 404},
					{name: "Gemini路径指定模型", group: "default", modelName: "paused", path: "/v1beta/models/paused:generateContent", status: 503},
					{name: "游乐场选择组生效", group: "default", modelName: "offline", path: "/pg/chat/completions", playgroundGroup: "vip", status: 503},
					{name: "其他组独有", group: "default", modelName: "hidden", path: "/v1/messages", status: 404},
					{name: "自动组排除无权分组", group: "auto", tokenGroups: []string{"default", "private"}, modelName: "hidden", status: 404},
					{name: "令牌限定组不回退全局", group: "auto", tokenGroups: []string{"default"}, modelName: "offline", status: 404},
					{name: "显式空组", group: "auto", tokenGroups: []string{}, modelName: "missing", status: 503},
					{name: "手动禁用", group: "vip", modelName: "offline", path: "/v1/messages", status: 503},
					{name: "自动禁用", group: "default", modelName: "paused", status: 503},
					{name: "首组配置仍生效", group: "auto", modelName: "paused", status: 503},
					{name: "后续组标准名", group: "auto", modelName: "offline@effort:max", status: 503},
					{name: "通配模型", group: "default", modelName: "gpt-4-gizmo-abc", status: 503},
					{name: "模型大小写", group: "default", modelName: "PAUSED", status: 404},
					{name: "路径不匹配", group: "default", modelName: "filtered", status: 503},
					{name: "健康窗口不可用", group: "default", modelName: "unhealthy", status: 503},
					{name: "平台父渠道禁用", group: "vip", modelName: "site-disabled", status: 503},
					{name: "平台无可用快照", group: "default", modelName: "no-snapshot", status: 503},
					{name: "平台跨组不可见", group: "default", modelName: "alias", status: 404},
					{name: "映射目标不存在", group: "vip", modelName: "bad-alias", status: 404},
					{name: "映射目标额度耗尽", group: "auto", modelName: "no-quota@thinking:on", status: 503},
					{name: "平台多级映射可用", group: "vip", modelName: "alias", status: 204},
					{name: "令牌限制先于选渠", group: "default", modelName: "missing", denyModel: true, status: 403},
					{name: "缺少模型", group: "default", status: 400},
					{name: "平台配置读取失败", group: "default", modelName: "missing", failTable: "channels", status: 503},
					{name: "自动组查询失败", group: "auto", modelName: "missing", failTable: "abilities", status: 503},
					{name: "前组失败后仍能命中", group: "auto", tokenGroups: []string{"vip", "default"}, modelName: "live", failTable: "abilities", status: 204},
				} {
					t.Run("缓存="+strconv.FormatBool(cache)+"/"+tc.name, func(t *testing.T) {
						if tc.failTable != "" {
							failed := false
							queries := db.Callback().Query()
							const callback = "test:route_lookup_error"
							require.NoError(t, queries.Before("gorm:query").Register(callback, func(tx *gorm.DB) {
								if !failed && tx.Statement.Table == tc.failTable {
									failed = true
									tx.AddError(errors.New("路由数据库内部详情"))
								}
							}))
							t.Cleanup(func() {
								require.NoError(t, queries.Remove(callback))
								assert.Equal(t, !cache || tc.status != 204, failed)
							})
						}
						path := common.GetStringIfEmpty(tc.path, "/v1/chat/completions")
						router := gin.New()
						router.POST(path, func(c *gin.Context) {
							defer common.CleanupBodyStorage(c)
							c.Set(common.RequestIdKey, "route-test")
							common.SetContextKey(c, constant.ContextKeyUsingGroup, tc.group)
							common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
							if tc.tokenGroups != nil {
								common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, tc.tokenGroups)
							}
							common.SetContextKey(c, constant.ContextKeyTokenModelLimitEnabled, tc.denyModel)
							c.Next()
						}, middleware.Distribute(), func(c *gin.Context) {
							assert.Positive(t, common.GetContextKeyInt(c, constant.ContextKeyRoutingKeyId))
							c.Status(http.StatusNoContent)
						})
						payload := map[string]string{"model": tc.modelName}
						if tc.playgroundGroup != "" {
							payload["group"] = tc.playgroundGroup
						}
						if strings.HasPrefix(path, "/v1beta/models/") {
							delete(payload, "model")
						}
						body, err := common.Marshal(payload)
						require.NoError(t, err)
						req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
						req.Header.Set("Content-Type", "application/json")
						req.Header.Set("Accept-Language", "zh-CN")
						w := httptest.NewRecorder()
						router.ServeHTTP(w, req)
						require.Equal(t, tc.status, w.Code, w.Body.String())
						if tc.status == 404 || tc.status == 503 {
							assert.Contains(t, w.Body.String(), `"code":"model_not_found"`)
							assert.Contains(t, w.Body.String(), "route-test")
							assert.NotContains(t, w.Body.String(), "路由数据库内部详情")
							assert.NotContains(t, w.Body.String(), "private")
							assert.Equal(t, tc.status == 404, strings.Contains(w.Body.String(), "当前请求可用的分组中未配置模型 "+tc.modelName))
						}
					})
				}
			}
		})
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
	const inputOnly = `{"choices":[{"delta":{"role":"assistant"}}],"usage":{"prompt_tokens":5,"total_tokens":5}}`
	const unfinished = `{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":null}],"usage":{"prompt_tokens":5,"total_tokens":5}}`
	constant.ErrorLogEnabled = false
	spent := 0
	for i, tc := range []struct {
		name, chunk            string
		charge                 int
		enabled, empty, normal bool
		json, noUsage, partial bool
	}{
		{name: "仅起始事件退预扣", chunk: `{"choices":[{"delta":{"role":"assistant"}}]}`, enabled: true, empty: true, noUsage: true},
		{name: "按已报告用量扣费", chunk: `{"choices":[{"delta":{"content":"已送达"}}],"usage":{"prompt_tokens":5,"prompt_tokens_details":{"audio_tokens":1},"completion_tokens":3,"total_tokens":8}}`, charge: 8, enabled: true, partial: true},
		{name: "默认收取失败输入", chunk: inputOnly, charge: 5, empty: true},
		{name: "开启后退还失败输入", chunk: inputOnly, enabled: true, empty: true},
		{name: "空文本占位不计输出", chunk: `{"choices":[{"delta":{"content":[{"type":"text","text":""}]}}],"usage":{"prompt_tokens":5}}`, enabled: true, empty: true},
		{name: "正常结束仍计输入", chunk: `{"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"total_tokens":5}}`, charge: 5, enabled: true, normal: true},
		{name: "审核拦截仍计输入", chunk: `{"choices":[{"delta":{},"finish_reason":"content_filter"}],"usage":{"prompt_tokens":5,"total_tokens":5}}`, charge: 5, enabled: true, normal: true},
		{name: "仅推理细分不免收", chunk: `{"choices":[{"delta":{"role":"assistant"}}],"usage":{"prompt_tokens":5,"completion_tokens_details":{"reasoning_tokens":1}}}`, charge: 5, enabled: true},
		{name: "非流式未完成默认计费", chunk: unfinished, charge: 5, json: true, empty: true},
		{name: "非流式未完成开启免扣", chunk: unfinished, enabled: true, json: true, empty: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keyID := 18 + i
			spent += tc.charge
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if tc.json {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(tc.chunk))
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				end := `{"error":{"type":"server_error","message":"private-upstream-detail"}}`
				if tc.normal {
					end = "[DONE]"
				}
				_, _ = w.Write([]byte("data: " + tc.chunk + "\n\ndata: " + end + "\n\n"))
			}))
			t.Cleanup(upstream.Close)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"stream-test","stream":`+strconv.FormatBool(!tc.json)+`,"messages":[{"role":"user","content":"测试"}]}`))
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
			common.SetContextKey(c, constant.ContextKeyRoutingKeyId, keyID)
			common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{NoChargeEmptyFailure: tc.enabled})
			common.SetContextKey(c, constant.ContextKeyOriginalModel, "stream-test")
			Relay(c, types.RelayFormatOpenAI)
			require.EqualValues(t, 1, calls.Load(), recorder.Body.String())
			if tc.json {
				assert.Equal(t, http.StatusOK, recorder.Code)
				assert.JSONEq(t, tc.chunk, recorder.Body.String())
			} else if tc.normal {
				assert.Contains(t, recorder.Body.String(), "[DONE]")
			} else {
				assert.Equal(t, 1, strings.Count(recorder.Body.String(), "upstream_stream_error"))
				assert.NotContains(t, recorder.Body.String(), "[DONE]")
			}
			assert.NotContains(t, recorder.Body.String(), "private-upstream-detail")
			var account model.User
			var key model.Token
			require.NoError(t, db.First(&account, user.Id).Error)
			require.NoError(t, db.First(&key, token.Id).Error)
			assert.Equal(t, initial-spent, account.Quota)
			assert.Equal(t, initial-spent, key.RemainQuota)
			assert.Equal(t, spent, key.UsedQuota)
			var health model.RoutingKeyHealth
			require.NoError(t, db.First(&health, keyID).Error)
			assert.Equal(t, 1, health.SampleCount)
			assert.Equal(t, tc.normal, health.SuccessCount == 1)
			var logs []model.Log
			require.NoError(t, db.Where("user_id = ?", user.Id).Find(&logs).Error)
			require.Len(t, logs, 1)
			if tc.noUsage {
				assert.Equal(t, model.LogTypeError, logs[0].Type)
			} else {
				assert.Equal(t, model.LogTypeConsume, logs[0].Type)
			}
			assert.Equal(t, tc.empty, strings.Contains(logs[0].Other, `"empty_failure":true`))
			waived := tc.enabled && tc.empty && !tc.noUsage
			assert.Equal(t, waived, strings.Contains(logs[0].Other, `"empty_failure_waived":true`))
			if waived {
				assert.Contains(t, logs[0].Other, `"quota_before_waiver":5`)
			}
			if tc.empty {
				assert.NotContains(t, logs[0].Other, `"partial_output":true`)
			}
			assert.Equal(t, tc.charge, logs[0].Quota)
			if tc.partial {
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

func TestGenerationFailureOutcomes(t *testing.T) {
	previous := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previous })
	const (
		failed    = `{"type":"response.failed","response":{"status":"failed","usage":{"input_tokens":5,"output_tokens":0}}}`
		start     = `{"type":"message_start","message":{"id":"m","role":"assistant","usage":{"input_tokens":5}}}`
		responses = types.RelayFormatOpenAIResponses
		messages  = types.RelayFormatClaude
		generate  = types.RelayFormatGemini
	)
	for _, tc := range []struct {
		name                  string
		format                types.RelayFormat
		body                  string
		stream, failed, empty bool
	}{
		{"后台排队", responses, `{"status":"queued","usage":{"input_tokens":5}}`, false, false, false},
		{"未完成且无输出", responses, `{"status":"incomplete","usage":{"input_tokens":5}}`, false, false, true},
		{"内容过滤", responses, `{"status":"incomplete","incomplete_details":{"reason":"content_filter"},"usage":{"input_tokens":5}}`, false, false, false},
		{"失败前有隐藏推理", responses, `{"type":"response.output_item.done","item":{"type":"reasoning","encrypted_content":"opaque"}}` + "\n" + failed, true, true, false},
		{"搜索占位后失败", responses, `{"type":"response.output_item.added","item":{"type":"web_search_call","status":"in_progress"}}` + "\n" + failed, true, true, true},
		{"显式搜索已执行", responses, `{"type":"response.failed","response":{"status":"failed","tool_usage":{"web_search":{"num_requests":1}},"usage":{"input_tokens":5}}}`, true, true, false},
		{"输出明细有音频", responses, `{"status":"failed","usage":{"input_tokens":5,"output_tokens_details":{"audio_tokens":2}}}`, false, true, false},
		{"原生快照有推理明细", responses, `{"status":"failed","usage":{"input_tokens":5,"billing_usage":{"source":"oai_responses","openai_usage":{"input_tokens":5,"output_tokens_details":{"reasoning_tokens":2}}}}}`, false, true, false},
		{"仅起始帧中断", messages, start, true, true, true},
		{"仅思考细分后中断", messages, start + "\n" + `{"type":"message_delta","usage":{"output_tokens_details":{"thinking_tokens":1}}}`, true, true, false},
		{"正常空消息", messages, start + "\n" + `{"type":"message_stop"}`, true, false, false},
		{"隐藏思考后中断", messages, start + "\n" + `{"type":"content_block_start","index":0,"content_block":{"type":"redacted_thinking","data":"opaque"}}`, true, true, false},
		{"生成无终态", generate, `{"usageMetadata":{"promptTokenCount":5,"totalTokenCount":5}}`, true, false, true},
		{"安全拦截", generate, `{"promptFeedback":{"blockReason":"SAFETY"},"usageMetadata":{"promptTokenCount":5}}`, false, false, false},
		{"无图片", generate, `{"candidates":[{"finishReason":"NO_IMAGE"}],"usageMetadata":{"promptTokenCount":5}}`, false, false, true},
		{"有执行代码输出", generate, `{"candidates":[{"content":{"parts":[{"executableCode":{"code":"print(1)"}}]}}],"usageMetadata":{"promptTokenCount":5}}`, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest("POST", "/", nil)
			info := &relaycommon.RelayInfo{RelayFormat: tc.format, IsStream: tc.stream, StartTime: time.Now(), ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI}}
			data := tc.body
			if tc.stream {
				data = "data: " + strings.ReplaceAll(data, "\n", "\n\ndata: ") + "\n\n"
			}
			resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data)), Header: http.Header{}}
			var u *dto.Usage
			var err *types.NewAPIError
			switch tc.format {
			case responses:
				if tc.stream {
					u, err = openai.OaiResponsesStreamHandler(ctx, info, resp)
				} else {
					u, err = openai.OaiResponsesHandler(ctx, info, resp)
				}
			case messages:
				u, err = claude.ClaudeStreamHandler(ctx, resp, info)
			case generate:
				info.RelayMode = relayconstant.RelayModeGemini
				info.Request = &dto.GeminiChatRequest{}
				if tc.stream {
					u, err = gemini.GeminiTextGenerationStreamHandler(ctx, info, resp)
				} else {
					u, err = gemini.GeminiTextGenerationHandler(ctx, info, resp)
				}
			}
			require.Equal(t, tc.failed, err != nil)
			usage := service.GenerationUsage(info, u)
			require.NotNil(t, usage)
			assert.Equal(t, 5, usage.PromptTokens)
			assert.Equal(t, tc.empty, service.IsEmptyGenerationFailure(ctx, info, usage))
			if tc.failed && tc.empty {
				assert.True(t, service.HasFailedGenerationUsage(ctx, info))
			}
		})
	}
}

func TestGenerationRetryAndEmbedding(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatOpenAI, RelayMode: relayconstant.RelayModeChatCompletions, ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI}}
	for _, data := range []string{
		`{"usage":{"prompt_tokens":9,"prompt_tokens_details":{"cached_tokens":4}}}`,
		`{"usage":{"prompt_tokens_details":{"cached_tokens":0}}}`,
		`{"usage":{"completion_tokens":3}}`,
	} {
		_, err := openai.ObserveChat(info, data, true)
		require.NoError(t, err)
	}
	usage := service.GenerationUsage(info, &dto.Usage{PromptTokens: 100, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 4}})
	assert.Equal(t, 9, usage.PromptTokens)
	assert.Equal(t, 3, usage.CompletionTokens)
	assert.Zero(t, usage.PromptTokensDetails.CachedTokens)
	_, err := openai.ObserveChat(info, `{"usage":{"billing_usage":{"source":"oai_chat","openai_usage":{"completion_tokens":3,"prompt_tokens_details":{"cached_tokens":4},"input_tokens_details":{"cached_tokens":0}}}}}`, true)
	require.NoError(t, err)
	billed, ok := service.GenerationUsage(info, nil).BillingUsage.CanonicalUsage()
	require.True(t, ok)
	assert.Equal(t, 9, billed.PromptTokens)
	assert.Equal(t, 4, billed.PromptTokensDetails.CachedTokens)
	info.CountBillableToolCall(dto.BuildInCallFileSearchCall, "")
	info.Generation.HasOutput = true
	info.RetryIndex = 1
	info.InitChannelMeta(ctx)
	info.Generation.Unfinished = true
	assert.True(t, service.IsEmptyGenerationFailure(ctx, info, nil))
	assert.False(t, service.HasFailedGenerationUsage(ctx, info))
	info.RelayFormat = types.RelayFormatGemini
	info.RelayMode = relayconstant.RelayModeGemini
	info.UpstreamModelName = "vector-v2"
	for _, request := range []dto.Request{&dto.GeminiEmbeddingRequest{}, &dto.GeminiBatchEmbeddingRequest{}} {
		info.Request = request
		_, info.IsGeminiBatchEmbedding = request.(*dto.GeminiBatchEmbeddingRequest)
		u, err := (&gemini.Adaptor{}).GetRequestURL(info)
		require.NoError(t, err)
		if info.IsGeminiBatchEmbedding {
			assert.Contains(t, u, ":batchEmbedContents")
		} else {
			assert.Contains(t, u, ":embedContent")
		}
		resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"usageMetadata":{"promptTokenCount":12}}`)), Header: http.Header{}}
		result, apiErr := gemini.NativeGeminiEmbeddingHandler(ctx, resp, info)
		require.Nil(t, apiErr)
		assert.Equal(t, 12, result.PromptTokens)
		assert.False(t, service.IsEmptyGenerationFailure(ctx, info, result))
	}
}

func TestPublicConnectionErrors(t *testing.T) {
	const public = "Network connection failed or server not responding"
	for _, detail := range []string{
		"read tcp backend.test:8080: i/o timeout", "dial tcp [fd00::7]:16379: i/o timeout",
		"lookup db.test on dns.test:53: no such host", "MOVED 81 cache.test:6380",
		"getaddrinfo ENOTFOUND api.test", "x509: certificate is valid for api.test",
		"Authorization: Bearer example-value", "POST \"https://backend.test/private?key=test\": EOF",
	} {
		err := errors.New(detail)
		relayErr := types.NewError(err, types.ErrorCodeBadResponse)
		assert.Equal(t, public, relayErr.ToOpenAIError().Message)
		assert.Equal(t, public, relayErr.ToClaudeError().Message)
		assert.Equal(t, public, relayErr.MaskSensitiveError())
		assert.ErrorIs(t, relayErr, err)
		assert.Equal(t, detail, relayErr.Error())
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	transport := &url.Error{Op: "请求", URL: "https://backend.test/private", Err: errors.New("EOF")}
	relayErr := types.NewOpenAIError(transport, types.ErrorCodeDoRequestFailed, http.StatusBadGateway)
	assert.ErrorIs(t, relayErr, transport)
	assert.Equal(t, public, relayErr.ToOpenAIError().Message)
	common.ApiError(c, transport)
	assert.JSONEq(t, `{"message":"Network connection failed or server not responding","success":false}`, rec.Body.String())

	provider := types.WithOpenAIError(types.OpenAIError{Message: "Service unavailable", Code: "unavailable", Metadata: []byte(`{"cause":{"host":"redis.internal","port":6379}}`)}, http.StatusBadGateway)
	apiError := provider.ToOpenAIError()
	assert.Equal(t, public, apiError.Message)
	assert.Empty(t, apiError.Metadata)
	assert.Equal(t, public, provider.ToClaudeError().Message)
	domainErr := errors.New("model not found")
	assert.Same(t, domainErr, common.PublicError(domainErr))
	assert.Equal(t, "model not found", types.NewError(domainErr, types.ErrorCodeBadResponse).ToOpenAIError().Message)
	assert.Equal(t, "请求失败 (request id: trace)", common.MessageWithRequestId("请求失败", "trace"))

	encoded := ` {"balance_detail":{"keys":{"0":{"error":"dial tcp \u0031\u0030.0.0.1:6379: i/o timeout"}}},"base_url":"http://10.0.0.1:6379","id":9007199254740993}`
	expected := ` {"balance_detail":{"keys":{"0":{"error":"Network connection failed or server not responding"}}},"base_url":"http://10.0.0.1:6379","id":9007199254740993}`
	assert.Equal(t, expected, common.PublicErrorFieldsJSON(encoded))
	assert.JSONEq(t, `{"error":{"message":"Network connection failed or server not responding","address":null,"port":null},"status":502}`,
		common.PublicErrorFieldsJSON(`{"error":{"message":"getaddrinfo ENOTFOUND redis.internal","address":"redis.internal","port":6379},"status":502}`))
}

func TestDiagnosticLogVisibility(t *testing.T) {
	db := setupManageUserTestDB(t)
	setupOptionalClickHouseLogs(t)
	require.NoError(t, db.Create(&model.User{Id: 17, Username: "owner"}).Error)
	const detail = "read tcp backend.test:8080: i/o timeout"
	const public = "Network connection failed or server not responding"
	other := model.NewLogOther()
	other.SetPublic("status_code", 502)
	other.SetPublic("stream_status", gin.H{"end_error": detail, "errors": []string{detail, "Overloaded"}})
	other.SetAdmin("reject_reason", detail)
	other.SetRoot("error", detail)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Set(common.RequestIdKey, "current")
	model.RecordErrorLog(ctx, 17, 0, "test-model", "", detail, 42, 1, true, "default", other)
	var stored model.Log
	require.NoError(t, model.LOG_DB.Where("request_id = ?", "current").Take(&stored).Error)
	assert.Equal(t, public, stored.Content)
	assert.NotContains(t, stored.Other, "backend.test")
	assert.Contains(t, stored.Other, "root_info")

	legacy := model.Log{RequestId: "legacy", TokenId: 42, UserId: 17, CreatedAt: time.Now().Unix(), Type: model.LogTypeRefund, Content: detail, Other: other.JSONString()}
	require.NoError(t, model.LOG_DB.Create(&legacy).Error)
	personal, total, err := model.GetUserLogs(17, 0, 0, 0, "", "", 0, 10, "", "", "")
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	token, err := model.GetLogByTokenId(42)
	require.NoError(t, err)
	admin := []*model.Log{{Type: legacy.Type, Content: legacy.Content, Other: legacy.Other}}
	model.FormatAdminLogs(admin)
	root := []*model.Log{&legacy}
	model.FormatRootLogs(root)
	for _, entries := range [][]*model.Log{personal, token, admin, root} {
		require.NotEmpty(t, entries)
		for _, entry := range entries {
			assert.Equal(t, public, entry.Content)
			assert.NotContains(t, entry.Other, "backend.test")
			assert.Contains(t, entry.Other, "Overloaded")
			assert.Contains(t, entry.Other, "502")
		}
	}
	for _, entries := range [][]*model.Log{personal, token} {
		require.Len(t, entries, 2)
		for _, entry := range entries {
			assert.NotContains(t, entry.Other, "admin_info")
			assert.NotContains(t, entry.Other, "root_info")
		}
	}
	assert.Contains(t, admin[0].Other, "admin_info")
	assert.NotContains(t, admin[0].Other, "root_info")
	assert.Contains(t, root[0].Other, "root_info")
}

func TestFailedTaskDiagnostics(t *testing.T) {
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Task{}))
	task := &model.Task{TaskID: "failed", UserId: 7, Status: model.TaskStatusInProgress}
	require.NoError(t, db.Create(task).Error)
	task.Status = model.TaskStatusFailure
	task.FailReason = "dial tcp backend.test:8010: i/o timeout"
	task.PrivateData.ResultURL = "https://backend.test/invalid"
	task.Data = []byte(`{"error":{"host":"backend.test","message":"getaddrinfo ENOTFOUND backend.test"},"code":"unavailable"}`)
	won, err := task.UpdateWithStatus(model.TaskStatusInProgress)
	require.NoError(t, err)
	require.True(t, won)
	assert.Contains(t, task.FailReason, "backend.test")
	assert.Empty(t, task.GetResultURL())
	var stored model.Task
	require.NoError(t, db.First(&stored, task.ID).Error)
	assert.Equal(t, "Network connection failed or server not responding", stored.FailReason)
	assert.Empty(t, stored.PrivateData.ResultURL)
	assert.NotContains(t, string(stored.Data), "backend.test")
	assert.Contains(t, string(stored.Data), "unavailable")

	// 旧库保留的原始失败也不能由详情、列表或任务插件输出。
	require.NoError(t, db.Save(task).Error)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Set("id", task.UserId)
	c.Params = gin.Params{{Key: "key", Value: task.TaskID}}
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/tasks/failed", nil)
	GetTask(c)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), stored.FailReason)
	view, err := service.BuildTaskPluginView(task)
	require.NoError(t, err)
	data, err := common.Marshal([]any{view, tasksToDto([]*model.Task{task}, false, common.RoleCommonUser)})
	require.NoError(t, err)
	assert.NotContains(t, string(data), "backend.test")
	assert.Contains(t, string(data), "unavailable")
}

func TestDiagnosticFailureResponses(t *testing.T) {
	const detail = "dial tcp backend.test:8443: i/o timeout"
	for _, status := range []int{http.StatusBadGateway, http.StatusTooManyRequests} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		raw := service.TaskErrorWrapper(errors.New(detail), "upstream_error", status)
		raw.Message = detail
		raw.Data = gin.H{"host": "backend.test", "errors": []string{detail, "Overloaded"}}
		respondTaskError(c, raw)
		assert.Equal(t, status, rec.Code)
		assert.Equal(t, detail, raw.Message)
		assert.EqualError(t, raw.Error, detail)
		assert.NotContains(t, rec.Body.String(), "backend.test")
		assert.Contains(t, rec.Body.String(), "Overloaded")
		var body taskdto.TaskError
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &body))
		if status == http.StatusTooManyRequests {
			assert.Equal(t, "当前分组上游负载已饱和，请稍后再试", body.Message)
		} else {
			assert.Equal(t, "Network connection failed or server not responding", body.Message)
		}
	}

	router := gin.New()
	router.Use(middleware.RelayPanicRecover())
	router.GET("/panic", func(c *gin.Context) { panic(detail) })
	router.GET("/stream", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/event-stream", []byte("data: first\n\n"))
		panic(detail)
	})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panic", nil))
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.JSONEq(t, `{"error":{"message":"Internal server error","type":"new_api_panic"}}`, rec.Body.String())
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stream", nil))
	assert.Equal(t, "data: first\n\n", rec.Body.String())
}

func TestDiscoveryAndWeChatFailureMessages(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream-error-body"}`))
	}))
	t.Cleanup(upstream.Close)
	oldAddress, oldEnabled, oldToken := common.WeChatServerAddress, common.WeChatAuthEnabled, common.WeChatServerToken
	common.WeChatServerAddress, common.WeChatAuthEnabled, common.WeChatServerToken = upstream.URL, true, ""
	t.Cleanup(func() {
		common.WeChatServerAddress, common.WeChatAuthEnabled, common.WeChatServerToken = oldAddress, oldEnabled, oldToken
	})
	for _, closed := range []bool{false, true} {
		if closed {
			upstream.Close()
		}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/custom-oauth-provider/discovery", strings.NewReader(`{"well_known_url":"`+upstream.URL+`/internal-discovery"}`))
		FetchCustomOAuthDiscovery(c)
		assert.NotContains(t, rec.Body.String(), "upstream-error-body")
		assert.NotContains(t, rec.Body.String(), upstream.URL)
		if closed {
			assert.Contains(t, rec.Body.String(), "无法连接到 OIDC 服务")
		} else {
			assert.Contains(t, rec.Body.String(), "HTTP 502")
		}
		rec = httptest.NewRecorder()
		c, _ = gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/oauth/wechat?code=example-verification", nil)
		WeChatAuth(c)
		assert.Contains(t, rec.Body.String(), `"success":false`)
		assert.NotContains(t, rec.Body.String(), "upstream-error-body")
		assert.NotContains(t, rec.Body.String(), upstream.URL)
		assert.NotContains(t, rec.Body.String(), "example-verification")
	}
}

func TestUpstreamAliasRelayAndRetry(t *testing.T) {
	require.NoError(t, i18n.Init())
	previousTimeout, retry, pre, secret, logging, logErrors := constant.StreamingTimeout, common.RetryTimes, common.PreConsumedQuota, common.CryptoSecret, common.LogConsumeEnabled, constant.ErrorLogEnabled
	constant.StreamingTimeout, common.RetryTimes, common.PreConsumedQuota, common.CryptoSecret, common.LogConsumeEnabled, constant.ErrorLogEnabled = 30, 1, 100, common.GetUUID(), true, false
	t.Cleanup(func() {
		constant.StreamingTimeout, common.RetryTimes, common.PreConsumedQuota, common.CryptoSecret, common.LogConsumeEnabled, constant.ErrorLogEnabled = previousTimeout, retry, pre, secret, logging, logErrors
	})
	db := modelManagementDB(t, "sqlite", "")
	require.NoError(t, db.AutoMigrate(&model.Token{}, &model.Log{}, &model.PlatformSiteAccount{}, &model.UpstreamKey{}, &model.UpstreamKeyAbility{}, &model.RoutingKeyHealth{}, &model.UpstreamModelAlias{}, &model.PlatformSiteUsageCost{}))
	t.Cleanup(func() {
		common.MemoryCacheEnabled = false
		require.NoError(t, db.Where("channel_id = ?", 12).Delete(&model.UpstreamModelAlias{}).Error)
		require.NoError(t, model.ReloadChannelCache())
	})
	const standard, raw = "deepseek-v4-flash", "dicksuck-v4-flash"
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"deepseek-v4-flash":1,"deepseek-v4-pro":1}`))
	require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(`{"deepseek-v4-flash":1,"deepseek-v4-pro":1}`))
	service.InitTokenEncoders()
	user := model.User{Username: "alias_fixture", Quota: 10000, Group: "default", Status: common.UserStatusEnabled}
	require.NoError(t, db.Create(&user).Error)
	token := model.Token{UserId: user.Id, Key: "alias-test", RemainQuota: 10000}
	require.NoError(t, db.Create(&token).Error)
	requests := make(chan string, 32)
	var retryAlias atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model  string
			Stream bool
		}
		if err := common.DecodeJson(r.Body, &body); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		requests <- r.URL.Path + " " + body.Model
		if retryAlias.Load() && body.Model == raw {
			w.WriteHeader(502)
			_, _ = io.WriteString(w, `{"error":{"message":"dicksuck-v4-flash temporarily unavailable","type":"server_error","metadata":{"model":"dicksuck-v4-flash"}}}`)
			return
		}
		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"model":"`+body.Model+`","choices":[{"delta":{"content":"dicksuck-v4-flash"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":3,"total_tokens":8}}`+"\n\ndata: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"`+body.Model+`","choices":[{"message":{"role":"assistant","content":"dicksuck-v4-flash"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":3,"total_tokens":8}}`)
	}))
	t.Cleanup(upstream.Close)
	ch := model.Channel{Id: 12, Type: constant.ChannelTypeNewAPI, UpstreamKind: model.UpstreamKindPlatformSite, Name: "站点", BaseURL: &upstream.URL, Models: raw + ",dicksuck-v4-pro", Group: "default", Status: common.ChannelStatusEnabled}
	require.NoError(t, db.Create(&ch).Error)
	require.NoError(t, db.Create(&model.PlatformSiteAccount{ChannelID: 12, Platform: model.PlatformNewAPI, SyncStatus: model.UpstreamSiteSyncSuccess, BaseURL: upstream.URL}).Error)
	credential, err := model.EncryptPlatformSiteCredential(model.PlatformSiteCredential{AccessToken: "local-example"})
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.UpstreamKey{ID: 89, ChannelID: 12, RoutingKeyID: 108, ModelsSynced: true, Status: model.UpstreamKeyStatusEnabled, SecretCiphertext: credential, Models: ch.Models, KeyPriority: 2, ConversionRatio: 1}).Error)
	require.NoError(t, db.Create(&model.RoutingKey{ID: 108, SourceRefID: 89, ChannelID: 12, Source: model.RoutingKeySourcePlatformSite}).Error)
	for i, kind := range []string{"flash", "pro"} {
		name := "deepseek-v4-" + kind
		record := model.Model{ModelName: name}
		require.NoError(t, record.Insert())
		require.NoError(t, db.Create(&model.UpstreamModelAlias{ScopeKey: kind, Standard: name, ModelID: record.Id, Upstream: "dicksuck-v4-" + kind, ChannelID: 12, Position: i}).Error)
	}
	require.NoError(t, model.ReloadChannelCache())
	for _, kind := range []string{"flash", "pro"} {
		for _, stream := range []bool{false, true} {
			result := testChannel(context.Background(), &ch, user.Id, "deepseek-v4-"+kind, "", stream, 108, 0)
			require.NoError(t, result.localErr)
			require.Nil(t, result.newAPIError)
			require.Len(t, requests, 1)
			assert.Equal(t, "/v1/chat/completions dicksuck-v4-"+kind, <-requests)
		}
	}
	require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.Log{}).Error)
	direct := model.Channel{Id: 13, Type: constant.ChannelTypeOpenAI, Name: "直连", BaseURL: &upstream.URL, Models: standard, Group: "default", Status: common.ChannelStatusEnabled, Key: "direct-local"}
	require.NoError(t, db.Create(&direct).Error)
	require.NoError(t, direct.AddAbilities(nil))
	require.NoError(t, model.SyncChannelKeysFromLegacyField(db, &direct))
	router := gin.New()
	var pinnedGroups []string
	var limited bool
	router.POST("/v1/chat/completions", func(c *gin.Context) {
		defer common.CleanupBodyStorage(c)
		c.Set(common.RequestIdKey, common.NewRequestId())
		common.SetContextKey(c, constant.ContextKeyUserId, user.Id)
		common.SetContextKey(c, constant.ContextKeyTokenId, token.Id)
		common.SetContextKey(c, constant.ContextKeyTokenKey, token.Key)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
		if pinnedGroups != nil {
			common.SetContextKey(c, constant.ContextKeyUsingGroup, "auto")
			common.SetContextKey(c, constant.ContextKeyTokenGroup, "auto")
			common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, pinnedGroups)
			common.SetContextKey(c, constant.ContextKeyTokenModelLimitEnabled, limited)
			common.SetContextKey(c, constant.ContextKeyTokenModelLimit, map[string]bool{standard: true})
			service.GetChannelConstraints(c).AddPin(taskdto.ChannelPin{ChannelId: 12, Source: taskdto.PinSourceToken, Rank: taskdto.PinRankToken, RetryMode: taskdto.PinRetrySingleAttempt})
		}
		c.Next()
	}, middleware.Distribute(), func(c *gin.Context) { Relay(c, types.RelayFormatOpenAI) })
	for i, tc := range []struct {
		channelType  int
		stream, fail bool
	}{{constant.ChannelTypeNewAPI, false, false}, {constant.ChannelTypeNewAPI, true, false}, {constant.ChannelTypeSub2API, false, false}, {constant.ChannelTypeSub2API, true, false}, {constant.ChannelTypeNewAPI, false, true}} {
		retryAlias.Store(tc.fail)
		common.MemoryCacheEnabled = tc.stream
		require.NoError(t, db.Model(&ch).Update("type", tc.channelType).Error)
		require.NoError(t, model.ReloadChannelCache())
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"deepseek-v4-flash","messages":[{"role":"user","content":"你好"}],"stream":`+strconv.FormatBool(tc.stream)+`}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		require.NotEmpty(t, requests)
		assert.Equal(t, "/v1/chat/completions "+raw, <-requests)
		if tc.fail {
			require.Len(t, requests, 1)
			assert.Equal(t, "/v1/chat/completions "+standard, <-requests)
		}
		assert.Empty(t, requests)
		assert.Contains(t, rec.Body.String(), `"model":"deepseek-v4-flash"`)
		assert.Contains(t, rec.Body.String(), `"content":"dicksuck-v4-flash"`)
		if tc.stream {
			assert.Contains(t, rec.Body.String(), "data: [DONE]")
		}
		var logs []model.Log
		require.NoError(t, db.Where("user_id = ? AND type = ?", user.Id, model.LogTypeConsume).Order("id").Find(&logs).Error)
		require.Len(t, logs, i+1)
		entry := logs[i]
		assert.Equal(t, standard, entry.ModelName)
		assert.Equal(t, 8, entry.Quota)
		if tc.fail {
			assert.NotContains(t, entry.Other, raw)
			assert.Equal(t, 13, entry.ChannelId)
		} else {
			assert.Equal(t, 12, entry.ChannelId)
			assert.Contains(t, entry.Other, `"model_alias_source":"channel"`)
			assert.Contains(t, entry.Other, `"key_id":108`)
		}
	}
	var account model.User
	require.NoError(t, db.First(&account, user.Id).Error)
	assert.Equal(t, 10000-5*8, account.Quota)
	personal, _, err := model.GetUserLogs(user.Id, 0, 0, 0, "", "", 0, 10, "", "", "")
	require.NoError(t, err)
	require.Len(t, personal, 5)
	for _, entry := range personal {
		assert.NotContains(t, entry.Other, raw)
	}

	retryAlias.Store(false)
	send := func(name string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"`+name+`","messages":[{"role":"user","content":"你好"}]}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		return rec
	}
	rec := send("deepseek-v4-pro")
	require.Equal(t, 200, rec.Code, rec.Body.String())
	require.Len(t, requests, 1)
	assert.Equal(t, "/v1/chat/completions dicksuck-v4-pro", <-requests)
	assert.Contains(t, rec.Body.String(), `"model":"deepseek-v4-pro"`)
	rec = send(raw)
	assert.Equal(t, 404, rec.Code, rec.Body.String())
	assert.Empty(t, requests)
	common.RetryTimes = 0
	retryAlias.Store(true)
	rec = send(standard)
	require.Equal(t, 502, rec.Code, rec.Body.String())
	require.Len(t, requests, 1)
	assert.Equal(t, "/v1/chat/completions "+raw, <-requests)
	assert.NotContains(t, rec.Body.String(), raw)
	require.NoError(t, db.First(&account, user.Id).Error)
	assert.Equal(t, 10000-6*8, account.Quota)

	// 自动分组命中亲和渠道时，实际组已确定，但还没有为该渠道选择密钥。
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	common.SetContextKey(ctx, constant.ContextKeyUsingGroup, "auto")
	common.SetContextKey(ctx, constant.ContextKeyAutoGroup, "default")
	require.Nil(t, middleware.SetupContextForSelectedChannel(ctx, &ch, standard))
	assert.Equal(t, raw, common.GetContextKeyString(ctx, constant.ContextKeyModelAlias))
	assert.Equal(t, 108, common.GetContextKeyInt(ctx, constant.ContextKeyRoutingKeyId))

	// 指定渠道也要按令牌允许的分组和模型选钥，准备失败时禁止调用或扣费。
	retryAlias.Store(false)
	pinnedGroups = []string{"default"}
	assert.Equal(t, 404, send(raw).Code)
	limited = true
	assert.Equal(t, 403, send("deepseek-v4-pro").Code)
	pinnedGroups = []string{}
	assert.Equal(t, 503, send(standard).Code)
	assert.Empty(t, requests)
	pinnedGroups = []string{"default"}
	rec = send(standard)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	require.Len(t, requests, 1)
	assert.Equal(t, "/v1/chat/completions "+raw, <-requests)
	require.NoError(t, db.First(&account, user.Id).Error)
	assert.Equal(t, 10000-7*8, account.Quota)
}
