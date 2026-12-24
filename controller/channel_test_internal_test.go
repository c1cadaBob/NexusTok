package controller

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/pkg/billingexpr"
	relaycommon "github.com/c1cadaBob/NexusTok/relay/common"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/service"
	"github.com/c1cadaBob/NexusTok/setting/operation_setting"
	"github.com/c1cadaBob/NexusTok/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateChannelProxy(t *testing.T) {
	tests := []struct {
		name    string
		proxy   string
		wantErr bool
	}{
		{name: "empty"},
		{name: "http", proxy: "http://proxy.example:8080"},
		{name: "https", proxy: "https://proxy.example:8443"},
		{name: "socks5", proxy: "socks5://proxy.example"},
		{name: "socks5h", proxy: "socks5h://proxy.example:1080/"},
		{name: "unsupported", proxy: "ftp://proxy.example", wantErr: true},
		{name: "path", proxy: "socks5://proxy.example:1080/path", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setting, err := common.Marshal(dto.ChannelSettings{Proxy: test.proxy})
			require.NoError(t, err)
			channel := &model.Channel{
				Type:    constant.ChannelTypeOpenAI,
				Setting: common.GetPointer(string(setting)),
			}

			err = validateChannel(channel, false)

			if test.wantErr {
				require.ErrorContains(t, err, "invalid channel proxy")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestValidateChannelRequiresNewAPIBaseURL(t *testing.T) {
	tests := []struct {
		name    string
		baseURL *string
		wantErr bool
	}{
		{name: "missing", wantErr: true},
		{name: "blank", baseURL: common.GetPointer("  "), wantErr: true},
		{name: "configured", baseURL: common.GetPointer("https://nexustok.example")},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			channel := &model.Channel{
				Type:    constant.ChannelTypeNewAPI,
				BaseURL: test.baseURL,
			}

			err := validateChannel(channel, false)

			if test.wantErr {
				require.ErrorContains(t, err, "New API channel base URL cannot be empty")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestNewAPIChannelRegistration(t *testing.T) {
	apiType, ok := common.ChannelType2APIType(constant.ChannelTypeNewAPI)

	require.True(t, ok)
	assert.Equal(t, constant.APITypeNewAPI, apiType)
	assert.Equal(t, "New API", constant.GetChannelTypeName(constant.ChannelTypeNewAPI))
	require.Greater(t, len(constant.ChannelBaseURLs), constant.ChannelTypeNewAPI)
	assert.Empty(t, constant.ChannelBaseURLs[constant.ChannelTypeNewAPI])
}

func TestResponsesCompactChannelSupport(t *testing.T) {
	tests := []struct {
		name        string
		channelType int
		apiType     int
		want        bool
	}{
		{name: "OpenAI", channelType: constant.ChannelTypeOpenAI, apiType: constant.APITypeOpenAI, want: true},
		{name: "Azure", channelType: constant.ChannelTypeAzure, apiType: constant.APITypeOpenAI, want: true},
		{name: "Codex", channelType: constant.ChannelTypeCodex, apiType: constant.APITypeCodex, want: true},
		{name: "Advanced Custom", channelType: constant.ChannelTypeAdvancedCustom, apiType: constant.APITypeAdvancedCustom, want: true},
		{name: "Sub2API", channelType: constant.ChannelTypeSub2API, apiType: constant.APITypeSub2API, want: true},
		{name: "New API", channelType: constant.ChannelTypeNewAPI, apiType: constant.APITypeNewAPI, want: true},
		{name: "Anthropic", channelType: constant.ChannelTypeAnthropic, apiType: constant.APITypeAnthropic, want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, common.SupportsResponsesCompact(test.channelType, test.apiType))
		})
	}
}

func TestMultiprotocolGatewayEndpointTypes(t *testing.T) {
	want := []constant.EndpointType{
		constant.EndpointTypeOpenAI,
		constant.EndpointTypeOpenAIResponse,
		constant.EndpointTypeOpenAIResponseCompact,
		constant.EndpointTypeAnthropic,
		constant.EndpointTypeGemini,
		constant.EndpointTypeOpenAIAlphaSearch,
	}

	assert.Equal(t, want, common.GetEndpointTypesByChannelType(constant.ChannelTypeNewAPI, "gpt-5"))
	assert.Equal(t, want, common.GetEndpointTypesByChannelType(constant.ChannelTypeSub2API, "gpt-5"))
}

type channelListTestResponse struct {
	Success bool `json:"success"`
	Data    struct {
		Items []model.Channel `json:"items"`
		Total int64           `json:"total"`
	} `json:"data"`
}

func TestGetAllChannelsSortsModelRatioWithModelCondition(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.RoutingKeyHealth{}))
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "channel-list-model-ratio-secret"
	t.Cleanup(func() {
		common.CryptoSecret = previousSecret
	})

	channels := []*model.Channel{
		{
			Id:              7101,
			Name:            "ratio-target-slower",
			Type:            constant.ChannelTypeOpenAI,
			Status:          common.ChannelStatusEnabled,
			Models:          "gpt-special",
			Group:           "default",
			UpstreamKind:    model.UpstreamKindKeyChannel,
			ConversionRatio: 0.6,
		},
		{
			Id:              7102,
			Name:            "ratio-unsupported-cheaper",
			Type:            constant.ChannelTypeOpenAI,
			Status:          common.ChannelStatusEnabled,
			Models:          "gpt-other",
			Group:           "default",
			UpstreamKind:    model.UpstreamKindKeyChannel,
			ConversionRatio: 0.1,
		},
		{
			Id:              7103,
			Name:            "ratio-target-faster",
			Type:            constant.ChannelTypeOpenAI,
			Status:          common.ChannelStatusEnabled,
			Models:          "gpt-special",
			Group:           "default",
			UpstreamKind:    model.UpstreamKindKeyChannel,
			ConversionRatio: 0.2,
		},
	}
	require.NoError(t, db.Create(&channels).Error)
	for _, channel := range channels {
		require.NoError(t, model.ReplaceChannelKeysFromPlaintext(db, channel, []string{"sk-test"}))
	}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/channel?model=gpt-special&sort_by=model_ratio&sort_order=asc&p=1&page_size=20",
		nil,
	)

	GetAllChannels(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response channelListTestResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	require.Len(t, response.Data.Items, 3)
	assert.Equal(t, []int{7103, 7101, 7102}, []int{
		response.Data.Items[0].Id,
		response.Data.Items[1].Id,
		response.Data.Items[2].Id,
	})
	require.NotNil(t, response.Data.Items[0].ModelRatio)
	assert.InDelta(t, 0.2, *response.Data.Items[0].ModelRatio, 1e-12)
	require.NotNil(t, response.Data.Items[1].ModelRatio)
	assert.InDelta(t, 0.6, *response.Data.Items[1].ModelRatio, 1e-12)
	assert.Nil(t, response.Data.Items[2].ModelRatio)

	searchRecorder := httptest.NewRecorder()
	searchContext, _ := gin.CreateTestContext(searchRecorder)
	searchContext.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/channel/search?keyword=ratio&model=gpt-special&sort_by=model_ratio&sort_order=asc&p=1&page_size=20",
		nil,
	)

	SearchChannels(searchContext)

	require.Equal(t, http.StatusOK, searchRecorder.Code)
	var searchResponse channelListTestResponse
	require.NoError(t, common.Unmarshal(searchRecorder.Body.Bytes(), &searchResponse))
	require.True(t, searchResponse.Success)
	require.Len(t, searchResponse.Data.Items, 3)
	assert.Equal(t, []int{7103, 7101, 7102}, []int{
		searchResponse.Data.Items[0].Id,
		searchResponse.Data.Items[1].Id,
		searchResponse.Data.Items[2].Id,
	})
	require.NotNil(t, searchResponse.Data.Items[0].ModelRatio)
	assert.InDelta(t, 0.2, *searchResponse.Data.Items[0].ModelRatio, 1e-12)
	require.NotNil(t, searchResponse.Data.Items[1].ModelRatio)
	assert.InDelta(t, 0.6, *searchResponse.Data.Items[1].ModelRatio, 1e-12)
	assert.Nil(t, searchResponse.Data.Items[2].ModelRatio)
}

func TestCopyChannelRejectsInvalidLegacyProxySettings(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	settingBytes, err := common.Marshal(dto.ChannelSettings{
		Proxy: "socks5://proxy.example/legacy-path",
	})
	require.NoError(t, err)
	setting := string(settingBytes)
	origin := &model.Channel{
		Type:    constant.ChannelTypeOpenAI,
		Name:    "legacy proxy channel",
		Key:     "test-key",
		Models:  "gpt-test",
		Group:   "default",
		Setting: &setting,
	}
	require.NoError(t, db.Create(origin).Error)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprintf("%d", origin.Id)}}
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/copy", nil)

	CopyChannel(ctx)

	assert.Contains(t, recorder.Body.String(), "invalid channel settings")
	var channelCount int64
	require.NoError(t, db.Model(&model.Channel{}).Count(&channelCount).Error)
	assert.Equal(t, int64(1), channelCount)
}

func TestDeleteChannelResetsProxyCacheWhenPreReadFails(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Log{}, &model.AuditLog{}))
	service.ResetProxyClientCache()
	t.Cleanup(service.ResetProxyClientCache)

	proxyURL := "http://proxy.example:8080"
	beforeDelete, err := service.GetHttpClientWithProxy(proxyURL)
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Params = gin.Params{{Key: "id", Value: "999999"}}
	ctx.Request = httptest.NewRequest(http.MethodDelete, "/api/channel/999999", nil)

	DeleteChannel(ctx)

	assert.Contains(t, recorder.Body.String(), `"success":true`)
	afterDelete, err := service.GetHttpClientWithProxy(proxyURL)
	require.NoError(t, err)
	assert.NotSame(t, beforeDelete, afterDelete)
}

func TestDeleteChannelBatchReportsAndAuditsActualDeletedCount(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Log{}, &model.AuditLog{}))
	channel := &model.Channel{Name: "existing", Key: "test-key"}
	require.NoError(t, db.Create(channel).Error)

	requestBody, err := common.Marshal(ChannelBatch{Ids: []int{channel.Id, 999999}})
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodDelete, "/api/channel/batch", bytes.NewReader(requestBody))
	ctx.Request.Header.Set("Content-Type", "application/json")

	DeleteChannelBatch(ctx)

	var response struct {
		Success bool  `json:"success"`
		Data    int64 `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.True(t, response.Success)
	assert.Equal(t, int64(1), response.Data)

	var auditLog model.AuditLog
	require.NoError(t, db.Order("id desc").First(&auditLog).Error)
	var auditData struct {
		Operation struct {
			Params map[string]any `json:"params"`
		} `json:"op"`
	}
	encodedAudit, err := common.Marshal(auditLog.Other)
	require.NoError(t, err)
	require.NoError(t, common.Unmarshal(encodedAudit, &auditData))
	assert.Equal(t, float64(1), auditData.Operation.Params["count"])
}

func TestSettleTestQuotaUsesTieredBilling(t *testing.T) {
	info := &relaycommon.RelayInfo{
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:   "tiered_expr",
			ExprString:    `param("stream") == true ? tier("stream", p * 3) : tier("base", p * 2)`,
			ExprHash:      billingexpr.ExprHashString(`param("stream") == true ? tier("stream", p * 3) : tier("base", p * 2)`),
			GroupRatio:    1,
			EstimatedTier: "stream",
			QuotaPerUnit:  common.QuotaPerUnit,
			ExprVersion:   1,
		},
		BillingRequestInput: &billingexpr.RequestInput{
			Body: []byte(`{"stream":true}`),
		},
	}

	quota, result := settleTestQuota(info, types.PriceData{
		ModelRatio:      1,
		CompletionRatio: 2,
	}, &dto.Usage{
		PromptTokens: 1000,
	})

	require.Equal(t, 1500, quota)
	require.NotNil(t, result)
	require.Equal(t, "stream", result.MatchedTier)
}

func TestBuildTestLogOtherInjectsTieredInfo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())

	info := &relaycommon.RelayInfo{
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode: "tiered_expr",
			ExprString:  `tier("base", p * 2)`,
		},
		ChannelMeta: &relaycommon.ChannelMeta{},
	}
	priceData := types.PriceData{
		GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
	}
	usage := &dto.Usage{
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 12,
		},
	}

	requestRules := []billingexpr.RequestRuleTrace{{
		Cond:       `param("service_tier") == "fast"`,
		Multiplier: 2,
		Matched:    true,
	}}
	other := buildTestLogOther(ctx, info, priceData, usage, &billingexpr.TieredResult{
		MatchedTier:  "base",
		RequestRules: requestRules,
	})

	fields := other.Snapshot()
	require.Equal(t, "tiered_expr", fields["billing_mode"])
	require.Equal(t, "base", fields["matched_tier"])
	require.Equal(t, requestRules, fields["request_rules"])
	require.NotEmpty(t, fields["expr_b64"])
}

func TestResolveChannelTestUserIDUsesRequestUser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set("id", 2)

	userID, err := resolveChannelTestUserID(ctx)

	require.NoError(t, err)
	require.Equal(t, 2, userID)
}

func TestRoutingKeyRecoveryUsesSelectedKeyModels(t *testing.T) {
	withSelfUseModeDisabled(t)
	withTieredBillingConfig(t, map[string]string{"gpt-4o-mini": "tiered_expr"},
		map[string]string{"gpt-4o-mini": `tier("base", p + c)`})
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.RoutingKeyHealth{}, &model.UpstreamKey{}, &model.UpstreamKeyAbility{},
		&model.PlatformSiteAccount{}, &model.SystemTask{}, &model.SystemTaskLock{}, &model.Log{},
		&model.PlatformSiteUsageCost{}, &model.PlatformSiteUsageCostWindow{}))
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "recovery-test-fixture"
	t.Cleanup(func() { common.CryptoSecret = previousSecret })
	service.InitHttpClient()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var request struct {
			Model string `json:"model"`
		}
		assert.NoError(t, common.DecodeJson(r.Body, &request))
		assert.Equal(t, "gpt-4o-mini", request.Model)
		assert.Equal(t, "/v1/chat/completions", r.URL.Path)
		assert.Equal(t, "Bearer fixture-child", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"test","model":"gpt-4o-mini","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	t.Cleanup(server.Close)
	user := &model.User{Username: "root-test", Role: common.RoleRootUser, Group: "default"}
	require.NoError(t, db.Create(user).Error)
	channel := &model.Channel{
		Name: "拼车站", Type: constant.ChannelTypeNewAPI, BaseURL: &server.URL,
		UpstreamKind: model.UpstreamKindPlatformSite, Status: common.ChannelStatusEnabled,
		Models: "seedance2.0-930,gpt-4o-mini", Group: "default",
	}
	require.NoError(t, db.Create(channel).Error)
	now := time.Now()
	require.NoError(t, db.Create(&model.PlatformSiteAccount{
		ChannelID: channel.Id, Platform: model.PlatformNewAPI, BaseURL: server.URL,
		SyncStatus: model.UpstreamSiteSyncSuccess, LastSyncAt: now.Unix(),
	}).Error)
	secret, err := model.EncryptPlatformSiteCredential(model.PlatformSiteCredential{AccessToken: "fixture-child"})
	require.NoError(t, err)
	keys := []model.UpstreamKey{
		{ExternalID: "child", Models: "unpriced-test,gpt-4o-mini"},
		{ExternalID: "restricted", Models: "gpt-4o-mini", AllowedModelsJSON: common.GetPointer("[]")},
		{ExternalID: "unpriced", Models: "unpriced-test"},
	}
	for i := range keys {
		key := &keys[i]
		key.ChannelID, key.Status = channel.Id, model.UpstreamKeyStatusEnabled
		key.SecretCiphertext, key.ModelsSynced = secret, true
		require.NoError(t, db.Create(key).Error)
		require.NoError(t, model.EnsureRoutingKeyForUpstreamKey(db, key))
		for range 5 {
			require.NoError(t, model.RecordRoutingKeyHealthSample(key.RoutingKeyID, channel.Id, model.RoutingKeySourcePlatformSite, false, 0, now.Unix()))
		}
	}
	task, err := model.CreateSystemTask(model.SystemTaskTypeRoutingKeyRecovery, nil, nil)
	require.NoError(t, err)
	task, claimed, err := model.ClaimSystemTask(task.ID, task.Type, "test", now.Add(time.Minute).Unix())
	require.NoError(t, err)
	require.True(t, claimed)
	routingKeyRecoveryHandler{}.Run(t.Context(), task, "test")

	task, err = model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.Equal(t, model.SystemTaskStatusSucceeded, task.Status, task.Error)
	var result routingKeyRecoveryResult
	require.NoError(t, task.DecodeResult(&result))
	summary := model.GetRoutingKeyHealthSummary(keys[0].RoutingKeyID, common.ChannelStatusEnabled, model.UpstreamAvailabilityRoutable, now)
	require.Len(t, summary.HealthSamples, 5)
	assert.Equal(t, 1, summary.SuccessCount, summary.HealthSamples[4].ErrorSummary)
	assert.Equal(t, int32(1), calls.Load())
	assert.Equal(t, routingKeyRecoveryResult{Tested: 1, Succeeded: 1, Skipped: 2, NextDue: 1}, result)
	assert.Equal(t, model.RoutingKeyRecoveryPhaseConfirming, model.GetRoutingKeyRecoveryState(keys[0].RoutingKeyID).Phase)
	assert.Empty(t, model.GetRoutingKeyRecoveryState(keys[1].RoutingKeyID))
	assert.Empty(t, model.GetRoutingKeyRecoveryState(keys[2].RoutingKeyID))

	// 第一次成功来自自动探测。手动补齐五条成功后，确认计划应立即清除。
	for range 4 {
		manual := testChannel(t.Context(), channel, user.Id, "gpt-4o-mini", "", false, keys[0].RoutingKeyID, 0)
		require.NoError(t, manual.localErr)
		require.Nil(t, manual.newAPIError)
	}
	assert.Equal(t, int32(5), calls.Load())
	summary = model.GetRoutingKeyHealthSummary(keys[0].RoutingKeyID, common.ChannelStatusEnabled, model.UpstreamAvailabilityRoutable, time.Now())
	assert.Equal(t, model.RoutingKeyHealthNormal, summary.Status)
	state := model.GetRoutingKeyRecoveryState(keys[0].RoutingKeyID)
	assert.Empty(t, state.Phase)
	assert.Zero(t, state.NextTestAt)
	assert.NotZero(t, state.LastTestAt)
}

func TestSelectChannelsForAutomaticTestPassiveRecoveryOnlyUsesAutoDisabled(t *testing.T) {
	channels := []*model.Channel{
		{Id: 1, Status: common.ChannelStatusEnabled},
		{Id: 2, Status: common.ChannelStatusAutoDisabled},
		{Id: 3, Status: common.ChannelStatusManuallyDisabled},
	}

	selected := selectChannelsForAutomaticTest(channels, operation_setting.ChannelTestModePassiveRecovery)

	require.Len(t, selected, 1)
	require.Equal(t, 2, selected[0].Id)
}

func TestSelectChannelsForAutomaticTestScheduledSkipsManualDisabled(t *testing.T) {
	channels := []*model.Channel{
		{Id: 1, Status: common.ChannelStatusEnabled},
		{Id: 2, Status: common.ChannelStatusAutoDisabled},
		{Id: 3, Status: common.ChannelStatusManuallyDisabled},
	}

	selected := selectChannelsForAutomaticTest(channels, operation_setting.ChannelTestModeScheduledAll)

	require.Len(t, selected, 2)
	require.Equal(t, 1, selected[0].Id)
	require.Equal(t, 2, selected[1].Id)
}

func TestSelectChannelsForAutomaticTestAutoBanOnlyUsesEligibleChannels(t *testing.T) {
	autoBanEnabled := 1
	autoBanDisabled := 0
	channels := []*model.Channel{
		{Id: 1, Status: common.ChannelStatusEnabled, AutoBan: &autoBanEnabled},
		{Id: 2, Status: common.ChannelStatusEnabled, AutoBan: &autoBanDisabled},
		{Id: 3, Status: common.ChannelStatusAutoDisabled, AutoBan: &autoBanEnabled},
		{Id: 4, Status: common.ChannelStatusManuallyDisabled, AutoBan: &autoBanEnabled},
		{Id: 5, Status: common.ChannelStatusEnabled},
	}

	selected := selectChannelsForAutomaticTest(channels, operation_setting.ChannelTestModeAutoBanOnly)

	require.Len(t, selected, 2)
	require.Equal(t, 1, selected[0].Id)
	require.Equal(t, 3, selected[1].Id)
}

func TestRunChannelTestWorkersHonorsConfiguredConcurrency(t *testing.T) {
	originalInterval := common.RequestInterval
	common.RequestInterval = 0
	t.Cleanup(func() { common.RequestInterval = originalInterval })

	channels := []*model.Channel{
		{Id: 1, Status: common.ChannelStatusEnabled},
		{Id: 2, Status: common.ChannelStatusEnabled},
		{Id: 3, Status: common.ChannelStatusEnabled},
		{Id: 4, Status: common.ChannelStatusEnabled},
	}
	started := make(chan struct{}, len(channels))
	release := make(chan struct{})
	var active atomic.Int32
	var maxActive atomic.Int32
	progress := make([]int, 0, len(channels)+1)
	summaryResult := make(chan channelTestSummary, 1)

	go func() {
		summaryResult <- runChannelTestWorkers(
			context.Background(),
			channels,
			2,
			func(_ context.Context, _ *model.Channel) channelTestSummary {
				current := active.Add(1)
				defer active.Add(-1)
				for {
					observed := maxActive.Load()
					if current <= observed || maxActive.CompareAndSwap(observed, current) {
						break
					}
				}
				started <- struct{}{}
				<-release
				return channelTestSummary{Tested: 1, Succeeded: 1}
			},
			func(processed, _ int) {
				progress = append(progress, processed)
			},
		)
	}()

	<-started
	<-started
	select {
	case <-started:
		t.Fatal("started more channel tests than the configured concurrency")
	default:
	}
	close(release)

	summary := <-summaryResult

	assert.Equal(t, int32(2), maxActive.Load())
	assert.Equal(t, channelTestSummary{Tested: 4, Succeeded: 4}, summary)
	assert.Equal(t, []int{0, 1, 2, 3, 4}, progress)
}

func TestRunChannelTestWorkersStopsAfterCancellation(t *testing.T) {
	originalInterval := common.RequestInterval
	common.RequestInterval = 0
	t.Cleanup(func() { common.RequestInterval = originalInterval })

	ctx, cancel := context.WithCancel(context.Background())
	channels := []*model.Channel{
		{Id: 1, Status: common.ChannelStatusEnabled},
		{Id: 2, Status: common.ChannelStatusEnabled},
		{Id: 3, Status: common.ChannelStatusEnabled},
		{Id: 4, Status: common.ChannelStatusEnabled},
	}
	started := make(chan struct{}, len(channels))
	progress := make([]int, 0, 1)
	summaryResult := make(chan channelTestSummary, 1)

	go func() {
		summaryResult <- runChannelTestWorkers(
			ctx,
			channels,
			2,
			func(ctx context.Context, _ *model.Channel) channelTestSummary {
				started <- struct{}{}
				<-ctx.Done()
				return channelTestSummary{Tested: 1, Succeeded: 1}
			},
			func(processed, _ int) {
				progress = append(progress, processed)
			},
		)
	}()

	<-started
	<-started
	cancel()

	summary := <-summaryResult

	select {
	case <-started:
		t.Fatal("started another channel test after cancellation")
	default:
	}
	assert.Equal(t, channelTestSummary{Tested: 2, Succeeded: 2}, summary)
	assert.Equal(t, []int{0}, progress)
}

func TestTestAllChannelsRejectsExistingActiveTask(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.SystemTask{}, &model.SystemTaskLock{}))

	existing, err := model.CreateSystemTask(model.SystemTaskTypeChannelTest, nil, nil)
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/test", nil)

	TestAllChannels(ctx)

	require.Equal(t, http.StatusConflict, recorder.Code)
	require.Contains(t, recorder.Body.String(), existing.TaskID)
	require.Contains(t, recorder.Body.String(), "已有通道测试任务正在运行或等待中")
}
