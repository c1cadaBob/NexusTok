package controller

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/pkg/jsplugin"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"
	"github.com/c1cadaBob/NexusTok/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newAdvancedCustomModelListChannel(baseURL string, key string, upstreamPath string, auth *dto.AdvancedCustomRouteAuth) *model.Channel {
	config := &dto.AdvancedCustomConfig{
		Routes: []dto.AdvancedCustomRoute{
			{
				IncomingPath: dto.AdvancedCustomModelListPath,
				UpstreamPath: upstreamPath,
				Converter:    "none",
				Auth:         auth,
			},
		},
	}
	channel := &model.Channel{
		Type:    constant.ChannelTypeAdvancedCustom,
		Key:     key,
		BaseURL: &baseURL,
	}
	channel.SetOtherSettings(dto.ChannelOtherSettings{AdvancedCustom: config})
	return channel
}

func TestExternalRequestBaseURLRejectsUntrustedForwardedHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	require.NoError(t, router.SetTrustedProxies([]string{"127.0.0.1/32"}))
	router.GET("/", func(c *gin.Context) {
		c.String(http.StatusOK, externalRequestBaseURL(c))
	})

	t.Run("untrusted peer cannot replace request host", func(t *testing.T) {
		request := httptest.NewRequest(http.MethodGet, "http://internal.example/", nil)
		request.RemoteAddr = "198.51.100.20:12345"
		request.Header.Set("X-Forwarded-Proto", "https")
		request.Header.Set("X-Forwarded-Host", "attacker.example")
		recorder := httptest.NewRecorder()

		router.ServeHTTP(recorder, request)

		require.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, "http://internal.example", recorder.Body.String())
	})

	t.Run("trusted proxy may provide a valid external origin", func(t *testing.T) {
		request := httptest.NewRequest(http.MethodGet, "http://internal.example/", nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("X-Forwarded-For", "203.0.113.10")
		request.Header.Set("X-Forwarded-Proto", "https")
		request.Header.Set("X-Forwarded-Host", "nexus.example:8443")
		recorder := httptest.NewRecorder()

		router.ServeHTTP(recorder, request)

		require.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, "https://nexus.example:8443", recorder.Body.String())
	})

	t.Run("invalid forwarded values fall back to request origin", func(t *testing.T) {
		request := httptest.NewRequest(http.MethodGet, "http://internal.example/", nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("X-Forwarded-For", "203.0.113.10")
		request.Header.Set("X-Forwarded-Proto", "javascript")
		request.Header.Set("X-Forwarded-Host", "user@attacker.example")
		recorder := httptest.NewRecorder()

		router.ServeHTTP(recorder, request)

		require.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, "http://internal.example", recorder.Body.String())
	})
}

func TestParseOpenAIModelIDsStrictResponseContract(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		want      []string
		wantError string
	}{
		{name: "malformed JSON", body: `{"data":`, wantError: "invalid OpenAI Models response"},
		{name: "missing data", body: `{"object":"list"}`, wantError: "data is required"},
		{name: "null data", body: `{"data":null}`, wantError: "data is required"},
		{name: "empty data", body: `{"data":[]}`, wantError: "no valid model IDs"},
		{name: "all IDs empty", body: `{"data":[{"id":""},{"id":"   "}]}`, wantError: "no valid model IDs"},
		{
			name: "filters empty IDs and normalizes valid IDs",
			body: `{"data":[{"id":" gpt-4.1 "},{"id":""},{"id":"gpt-4.1"},{"id":"o3"}]}`,
			want: []string{"gpt-4.1", "o3"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			models, err := parseOpenAIModelIDs([]byte(test.body))
			if test.wantError != "" {
				require.ErrorContains(t, err, test.wantError)
				require.Nil(t, models)
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.want, models)
		})
	}
}

func TestFetchAdvancedCustomModelsAppliesHeaderOverrideAfterRouteAuth(t *testing.T) {
	type receivedRequest struct {
		Headers http.Header
		Host    string
	}
	received := make(chan receivedRequest, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- receivedRequest{Headers: r.Header.Clone(), Host: r.Host}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-4.1"}]}`))
	}))
	defer server.Close()

	channel := newAdvancedCustomModelListChannel(server.URL, "secret-key", "/provider/models", &dto.AdvancedCustomRouteAuth{
		Type:  dto.AdvancedCustomAuthTypeHeader,
		Name:  "X-Route-Key",
		Value: "route-{api_key}",
	})
	headerOverride := `{
		"X-Route-Key":"global-{api_key}",
		"X-Static":"static-value",
		"X-Client":"{client_header:X-Client}",
		"Host":"models.example.test",
		"*":""
	}`
	channel.HeaderOverride = &headerOverride

	models, err := fetchChannelUpstreamModelIDs(channel)
	require.NoError(t, err)
	require.Equal(t, []string{"gpt-4.1"}, models)

	request := <-received
	require.Equal(t, "global-secret-key", request.Headers.Get("X-Route-Key"))
	require.Equal(t, "static-value", request.Headers.Get("X-Static"))
	require.Empty(t, request.Headers.Get("X-Client"))
	require.Equal(t, "models.example.test", request.Host)
}

func TestFetchAdvancedCustomModelsUsesEnabledSavedMultiKey(t *testing.T) {
	authorization := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization <- r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-4.1-mini"}]}`))
	}))
	defer server.Close()

	channel := newAdvancedCustomModelListChannel(server.URL, "disabled-key\nenabled-key", "/v1/models", nil)
	channel.ChannelInfo = model.ChannelInfo{
		IsMultiKey: true,
		MultiKeyStatusList: map[int]int{
			0: common.ChannelStatusManuallyDisabled,
			1: common.ChannelStatusEnabled,
		},
	}

	models, err := fetchChannelUpstreamModelIDs(channel)
	require.NoError(t, err)
	require.Equal(t, []string{"gpt-4.1-mini"}, models)
	require.Equal(t, "Bearer enabled-key", <-authorization)
}

func TestFetchAdvancedCustomModelsRejectsNonOKResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"data":[{"id":"must-not-be-used"}]}`))
	}))
	defer server.Close()

	channel := newAdvancedCustomModelListChannel(server.URL, "secret-key", "/v1/models", nil)
	models, err := fetchChannelUpstreamModelIDs(channel)
	require.ErrorContains(t, err, "status code: 502")
	require.Nil(t, models)
}

func TestFetchAdvancedCustomModelsRedactsQueryKeyFromTransportErrors(t *testing.T) {
	const secret = "secret key/+"
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	baseURL := server.URL
	server.Close()

	channel := newAdvancedCustomModelListChannel(baseURL, secret, "/v1/models", &dto.AdvancedCustomRouteAuth{
		Type:  dto.AdvancedCustomAuthTypeQuery,
		Name:  "custom-token",
		Value: "prefix-{api_key}",
	})

	_, err := fetchChannelUpstreamModelIDs(channel)
	require.Error(t, err)
	require.NotContains(t, err.Error(), secret)
	require.NotContains(t, err.Error(), "custom-token")
	require.NotContains(t, err.Error(), "prefix-")

	direct := sanitizeFetchModelsError(&url.Error{
		Op:  http.MethodGet,
		URL: baseURL + "/v1/models?custom-token=prefix-" + url.QueryEscape(secret),
		Err: errors.New("connection refused"),
	}, secret)
	require.EqualError(t, direct, "connection refused")

	queryValue := "prefix-" + secret
	queryError := sanitizeAdvancedCustomRequestError(
		errors.New("dial "+queryValue+": connection refused"),
		queryValue,
		baseURL+"/v1/models?custom-token="+url.QueryEscape(queryValue),
	)
	require.NotContains(t, queryError.Error(), queryValue)
	require.EqualError(t, queryError, "dial [REDACTED]: connection refused")
}

func TestFetchOrdinaryOpenAIModelsKeepsExistingEmptyDataBehavior(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"object":"list"}`))
	}))
	defer server.Close()

	baseURL := server.URL
	channel := &model.Channel{
		Type:    constant.ChannelTypeOpenAI,
		Key:     "ordinary-key",
		BaseURL: &baseURL,
	}
	models, err := fetchChannelUpstreamModelIDs(channel)
	require.NoError(t, err)
	require.Empty(t, models)
}

func TestFetchModelsAdvancedCustomCreatePreview(t *testing.T) {
	receivedAuthorization := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedAuthorization <- r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[{"id":"preview-model"}]}`))
	}))
	defer server.Close()

	config := dto.AdvancedCustomConfig{Routes: []dto.AdvancedCustomRoute{{
		IncomingPath: dto.AdvancedCustomModelListPath,
		UpstreamPath: "/preview/models",
		Converter:    "none",
	}}}
	configBytes, err := common.Marshal(config)
	require.NoError(t, err)
	rawConfig := string(configBytes)
	baseURL := server.URL
	emptyProxy := ""
	req := fetchModelsRequest{
		BaseURL:        &baseURL,
		Type:           constant.ChannelTypeAdvancedCustom,
		Key:            "create-preview-key",
		AdvancedCustom: &rawConfig,
		Proxy:          &emptyProxy,
	}
	body, err := common.Marshal(req)
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/fetch_models", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	FetchModels(ctx)

	var response struct {
		Success bool     `json:"success"`
		Message string   `json:"message"`
		Data    []string `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success, response.Message)
	require.Equal(t, []string{"preview-model"}, response.Data)
	require.Equal(t, "Bearer create-preview-key", <-receivedAuthorization)
}

func TestFetchModelsAdvancedCustomEditPreviewUsesSavedKeyAndExplicitClears(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	receivedHeaders := make(chan http.Header, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedHeaders <- r.Header.Clone()
		_, _ = w.Write([]byte(`{"data":[{"id":"edited-preview-model"}]}`))
	}))
	defer server.Close()

	savedChannel := newAdvancedCustomModelListChannel("http://127.0.0.1:1", "disabled-saved-key\nenabled-saved-key", "/saved/models", nil)
	savedChannel.Name = "saved advanced channel"
	savedChannel.Models = "old-model"
	savedChannel.ChannelInfo = model.ChannelInfo{
		IsMultiKey: true,
		MultiKeyStatusList: map[int]int{
			0: common.ChannelStatusManuallyDisabled,
			1: common.ChannelStatusEnabled,
		},
	}
	savedHeaderOverride := `{"X-Saved":"must-not-be-sent"}`
	savedChannel.HeaderOverride = &savedHeaderOverride
	savedChannel.SetSetting(dto.ChannelSettings{Proxy: "http://127.0.0.1:1"})
	require.NoError(t, db.Create(savedChannel).Error)

	preserved, err := buildAdvancedCustomModelPreviewChannel(fetchModelsRequest{ChannelID: savedChannel.Id})
	require.NoError(t, err)
	require.Equal(t, "http://127.0.0.1:1", preserved.GetBaseURL())
	require.Equal(t, savedHeaderOverride, *preserved.HeaderOverride)
	require.Equal(t, "http://127.0.0.1:1", preserved.GetSetting().Proxy)

	previewConfig := dto.AdvancedCustomConfig{Routes: []dto.AdvancedCustomRoute{{
		IncomingPath: dto.AdvancedCustomModelListPath,
		UpstreamPath: "/edited/models",
		Converter:    "none",
	}}}
	configBytes, err := common.Marshal(previewConfig)
	require.NoError(t, err)
	rawConfig := string(configBytes)
	baseURL := server.URL
	explicitEmpty := ""
	req := fetchModelsRequest{
		ChannelID:      savedChannel.Id,
		BaseURL:        &baseURL,
		Type:           constant.ChannelTypeAdvancedCustom,
		Key:            "request-key-must-be-ignored",
		AdvancedCustom: &rawConfig,
		HeaderOverride: &explicitEmpty,
		Proxy:          &explicitEmpty,
	}
	cleared, err := buildAdvancedCustomModelPreviewChannel(fetchModelsRequest{
		ChannelID:      savedChannel.Id,
		BaseURL:        &explicitEmpty,
		AdvancedCustom: &rawConfig,
		HeaderOverride: &explicitEmpty,
		Proxy:          &explicitEmpty,
	})
	require.NoError(t, err)
	require.NotNil(t, cleared.BaseURL)
	require.Empty(t, *cleared.BaseURL)
	require.NotNil(t, cleared.HeaderOverride)
	require.Empty(t, *cleared.HeaderOverride)
	require.Empty(t, cleared.GetSetting().Proxy)

	body, err := common.Marshal(req)
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/fetch_models", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	FetchModels(ctx)

	var response struct {
		Success bool     `json:"success"`
		Message string   `json:"message"`
		Data    []string `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success, response.Message)
	require.Equal(t, []string{"edited-preview-model"}, response.Data)
	require.NotContains(t, recorder.Body.String(), "enabled-saved-key")
	require.NotContains(t, recorder.Body.String(), "request-key-must-be-ignored")

	headers := <-receivedHeaders
	require.Equal(t, "Bearer enabled-saved-key", headers.Get("Authorization"))
	require.Empty(t, headers.Get("X-Saved"))
}

func TestFailedAdvancedCustomDetectionDoesNotStageFullRemoval(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()

	channel := newAdvancedCustomModelListChannel(server.URL, "secret-key", "/v1/models", nil)
	channel.Name = "empty discovery response"
	channel.Models = "gpt-4.1,o3"
	settings := channel.GetOtherSettings()
	settings.UpstreamModelUpdateCheckEnabled = true
	settings.UpstreamModelUpdateAutoSyncEnabled = true
	channel.SetOtherSettings(settings)
	require.NoError(t, db.Create(channel).Error)

	modelsChanged, autoAdded, err := checkAndPersistChannelUpstreamModelUpdates(channel, &settings, true, true)
	require.ErrorContains(t, err, "no valid model IDs")
	require.False(t, modelsChanged)
	require.Zero(t, autoAdded)
	require.Empty(t, settings.UpstreamModelUpdateLastDetectedModels)
	require.Empty(t, settings.UpstreamModelUpdateLastRemovedModels)

	reloaded, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	persistedSettings := reloaded.GetOtherSettings()
	require.Empty(t, persistedSettings.UpstreamModelUpdateLastDetectedModels)
	require.Empty(t, persistedSettings.UpstreamModelUpdateLastRemovedModels)
	require.Equal(t, "gpt-4.1,o3", reloaded.Models)
}

func TestFetchModelsUsesSharedChannelFetchBehavior(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "first-key" {
			t.Errorf("unexpected x-api-key header: %s", r.Header.Get("x-api-key"))
		}
		if r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected Authorization header: %s", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":" claude-sonnet "},{"id":"claude-sonnet"}]}`))
	}))
	t.Cleanup(server.Close)

	body, err := common.Marshal(map[string]any{
		"base_url": server.URL,
		"type":     constant.ChannelTypeAnthropic,
		"key":      "first-key\nsecond-key",
	})
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/fetch_models", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	FetchModels(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"success":true,"message":"","data":["claude-sonnet"]}`, recorder.Body.String())
}

func TestFetchNewAPIModelsUsesOpenAIContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/models", r.URL.Path)
		assert.Equal(t, "Bearer nexustok-key", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, err := w.Write([]byte(`{"data":[{"id":"gpt-5"},{"id":" gpt-5-mini "}]}`))
		assert.NoError(t, err)
	}))
	t.Cleanup(server.Close)

	baseURL := server.URL
	channel := &model.Channel{
		Type:    constant.ChannelTypeNewAPI,
		Key:     "nexustok-key",
		BaseURL: &baseURL,
	}

	models, err := fetchChannelUpstreamModelIDs(channel)

	require.NoError(t, err)
	require.Equal(t, []string{"gpt-5", "gpt-5-mini"}, models)
}

func TestPatchUpstreamKeyClearsWeightWhenRestoredRatioIsFree(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(
		&model.PlatformSiteAccount{},
		&model.UpstreamKey{},
		&model.AuditLog{},
	))

	channel := &model.Channel{
		Name:         "free platform site",
		Type:         constant.ChannelTypeNewAPI,
		UpstreamKind: model.UpstreamKindPlatformSite,
		Status:       common.ChannelStatusEnabled,
	}
	require.NoError(t, db.Create(channel).Error)
	require.NoError(t, db.Create(&model.PlatformSiteAccount{
		ChannelID:       channel.Id,
		Platform:        model.PlatformNewAPI,
		BaseURL:         "https://upstream.example",
		AuthType:        model.UpstreamAuthAccessToken,
		ConversionRatio: 0,
	}).Error)

	ratioOverride := 0.5
	weightOverride := 100
	key := &model.UpstreamKey{
		ChannelID:               channel.Id,
		ExternalID:              "free-key",
		ConversionRatio:         ratioOverride,
		ConversionRatioOverride: &ratioOverride,
		Weight:                  1500,
		WeightOverride:          &weightOverride,
		Status:                  model.UpstreamKeyStatusEnabled,
	}
	require.NoError(t, db.Create(key).Error)

	body, err := common.Marshal(map[string]any{
		"clear_conversion_ratio": true,
		"clear_weight":           true,
	})
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Set("id", 1)
	ctx.Set("role", common.RoleRootUser)
	ctx.Params = gin.Params{
		{Key: "id", Value: strconv.Itoa(channel.Id)},
		{Key: "keyId", Value: strconv.Itoa(int(key.ID))},
	}
	ctx.Request = httptest.NewRequest(http.MethodPatch, "/api/channel/upstream-keys", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	PatchUpstreamKey(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{
		"success": true,
		"message": "",
		"data": {
				"id": 1,
				"key_id": 1,
				"channel_id": 1,
			"external_id": "free-key",
			"name": "",
			"key_preview": "",
			"models": [],
			"models_synced": false,
			"key_priority": 0,
			"source_conversion_ratio": 1,
			"used_quota": 0,
			"conversion_ratio": 0,
			"conversion_ratio_override": null,
			"weight": 2000,
			"auto_weight": 2000,
			"weight_override": null,
			"status": 1,
			"disabled_reason": "",
			"last_sync_at": 0,
			"last_used_at": 0,
			"routable": false
		}
	}`, recorder.Body.String())

	var saved model.UpstreamKey
	require.NoError(t, db.First(&saved, key.ID).Error)
	assert.Zero(t, saved.ConversionRatio)
	assert.Nil(t, saved.ConversionRatioOverride)
	assert.Equal(t, model.MaxUpstreamKeyWeight, saved.Weight)
	assert.Nil(t, saved.WeightOverride)
}

func TestSavePlatformSiteAccountAllowsCredentialReplacementWhenStoredCiphertextIsInvalid(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.PlatformSiteAccount{}))

	previousSecret := common.CryptoSecret
	common.CryptoSecret = "old-platform-site-secret"
	oldCiphertext, err := model.EncryptPlatformSiteCredential(model.PlatformSiteCredential{
		Username: "old-user",
		Password: "old-password",
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		common.CryptoSecret = previousSecret
	})
	common.CryptoSecret = "new-platform-site-secret"

	channel := &model.Channel{
		Name:         "NewAPI platform site",
		Type:         constant.ChannelTypeNewAPI,
		UpstreamKind: model.UpstreamKindPlatformSite,
		Status:       common.ChannelStatusEnabled,
	}
	require.NoError(t, db.Create(channel).Error)
	account := &model.PlatformSiteAccount{
		ChannelID:            channel.Id,
		Platform:             model.PlatformNewAPI,
		BaseURL:              "https://example.com",
		AuthType:             model.UpstreamAuthPassword,
		CredentialCiphertext: oldCiphertext,
		CredentialKeyVersion: "v1",
		RechargeAmount:       1,
		CreditedAmount:       10,
		ConversionRatio:      0.1,
		SyncStatus:           model.UpstreamSiteSyncFailed,
		LastSyncError:        "上游平台同步失败（凭据解密）",
		DisabledAt:           1,
		DisabledReason:       "上游平台同步失败（凭据解密）",
	}
	require.NoError(t, db.Create(account).Error)

	rechargeAmount := 1.0
	creditedAmount := 10.0
	err = savePlatformSiteAccount(channel.Id, &PlatformSiteInput{
		Platform:       model.PlatformNewAPI,
		BaseURL:        "https://example.com",
		AuthType:       model.UpstreamAuthPassword,
		Username:       "new-user",
		Password:       "new-password",
		RechargeAmount: &rechargeAmount,
		CreditedAmount: &creditedAmount,
	}, account)
	require.NoError(t, err)

	var saved model.PlatformSiteAccount
	require.NoError(t, db.Where("channel_id = ?", channel.Id).First(&saved).Error)
	assert.Equal(t, model.UpstreamSiteSyncIdle, saved.SyncStatus)
	assert.Empty(t, saved.LastSyncError)
	assert.Zero(t, saved.DisabledAt)
	assert.Empty(t, saved.DisabledReason)
	credential, err := model.DecryptPlatformSiteCredential(saved.CredentialCiphertext)
	require.NoError(t, err)
	assert.Equal(t, "new-user", credential.Username)
	assert.Equal(t, "new-password", credential.Password)
	assert.Equal(t, model.UpstreamAuthPassword, credential.AuthType)

	err = savePlatformSiteAccount(channel.Id, &PlatformSiteInput{
		Platform: model.PlatformNewAPI,
		BaseURL:  "https://example.com",
		AuthType: model.UpstreamAuthPassword,
		Username: "",
		Password: "",
	}, &saved)
	require.NoError(t, err)

	require.NoError(t, db.Where("channel_id = ?", channel.Id).First(&saved).Error)
	credential, err = model.DecryptPlatformSiteCredential(saved.CredentialCiphertext)
	require.NoError(t, err)
	assert.Equal(t, "new-user", credential.Username)
	assert.Equal(t, "new-password", credential.Password)
	assert.Equal(t, model.UpstreamAuthPassword, credential.AuthType)

	err = savePlatformSiteAccount(channel.Id, &PlatformSiteInput{
		Platform:    model.PlatformNewAPI,
		BaseURL:     "https://example.com",
		AuthType:    model.UpstreamAuthAccessToken,
		AccessToken: "new-access-token",
	}, &saved)
	require.NoError(t, err)

	require.NoError(t, db.Where("channel_id = ?", channel.Id).First(&saved).Error)
	credential, err = model.DecryptPlatformSiteCredential(saved.CredentialCiphertext)
	require.NoError(t, err)
	assert.Equal(t, model.UpstreamAuthAccessToken, credential.AuthType)
	assert.Equal(t, "new-access-token", credential.AccessToken)
	assert.Empty(t, credential.Username)
	assert.Empty(t, credential.Password)
}

func TestSavePlatformSiteAccountKeepsExistingCredentialForAutomaticEdit(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.PlatformSiteAccount{}))

	encrypted, err := model.EncryptPlatformSiteCredential(model.PlatformSiteCredential{
		AuthType:         model.UpstreamAuthAdminKey,
		AdminKey:         "existing-admin-key",
		LastAuthAt:       123,
		RefreshStatus:    "uncertain_rotation",
		ReauthRequired:   true,
		RefreshUncertain: true,
	})
	require.NoError(t, err)

	channel := &model.Channel{
		Name:         "Sub2API platform site",
		Type:         constant.ChannelTypeSub2API,
		UpstreamKind: model.UpstreamKindPlatformSite,
		Status:       common.ChannelStatusEnabled,
	}
	require.NoError(t, db.Create(channel).Error)
	account := &model.PlatformSiteAccount{
		ChannelID:            channel.Id,
		Platform:             model.PlatformSub2API,
		BaseURL:              "http://127.0.0.1:8089",
		AuthType:             model.UpstreamAuthAdminKey,
		CredentialCiphertext: encrypted,
		CredentialKeyVersion: "v1",
		RechargeAmount:       1,
		CreditedAmount:       1,
		ConversionRatio:      1,
	}
	require.NoError(t, db.Create(account).Error)

	err = savePlatformSiteAccount(channel.Id, &PlatformSiteInput{
		Platform: model.PlatformSub2API,
		BaseURL:  "http://127.0.0.1:8089",
		AuthType: service.PlatformSiteCaptureAuthAuto,
	}, account)
	require.NoError(t, err)

	var saved model.PlatformSiteAccount
	require.NoError(t, db.Where("channel_id = ?", channel.Id).First(&saved).Error)
	assert.Equal(t, model.UpstreamAuthAdminKey, saved.AuthType)
	credential, err := model.DecryptPlatformSiteCredential(saved.CredentialCiphertext)
	require.NoError(t, err)
	assert.Equal(t, model.UpstreamAuthAdminKey, credential.AuthType)
	assert.Equal(t, "existing-admin-key", credential.AdminKey)
	assert.Equal(t, int64(123), credential.LastAuthAt)
	assert.Equal(t, "uncertain_rotation", credential.RefreshStatus)
	assert.True(t, credential.ReauthRequired)
	assert.True(t, credential.RefreshUncertain)
}

func TestSavePlatformSiteAccountRejectsPasswordToAutomaticEditWithoutCapture(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.PlatformSiteAccount{}))

	encrypted, err := model.EncryptPlatformSiteCredential(model.PlatformSiteCredential{
		AuthType: model.UpstreamAuthPassword,
		Username: "existing-user",
		Password: "existing-password",
	})
	require.NoError(t, err)

	channel := &model.Channel{
		Name:         "NewAPI password site",
		Type:         constant.ChannelTypeNewAPI,
		UpstreamKind: model.UpstreamKindPlatformSite,
		Status:       common.ChannelStatusEnabled,
	}
	require.NoError(t, db.Create(channel).Error)
	account := &model.PlatformSiteAccount{
		ChannelID:            channel.Id,
		Platform:             model.PlatformNewAPI,
		BaseURL:              "http://127.0.0.1:8090",
		AuthType:             model.UpstreamAuthPassword,
		CredentialCiphertext: encrypted,
		CredentialKeyVersion: "v1",
		ConversionRatio:      1,
	}
	require.NoError(t, db.Create(account).Error)

	err = savePlatformSiteAccount(channel.Id, &PlatformSiteInput{
		Platform: model.PlatformNewAPI,
		BaseURL:  account.BaseURL,
		AuthType: service.PlatformSiteCaptureAuthAuto,
	}, account)
	require.ErrorContains(t, err, "必须完成上游登录态采集")
}

func TestPlatformSiteInputDerivesPlatformAndPreservesLegacyAutomaticCredentials(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.PlatformSiteAccount{}))

	channel := &model.Channel{
		Name:         "NewAPI automatic compatibility",
		Type:         constant.ChannelTypeNewAPI,
		UpstreamKind: model.UpstreamKindPlatformSite,
		Status:       common.ChannelStatusEnabled,
	}
	require.NoError(t, db.Create(channel).Error)

	input := &PlatformSiteInput{}
	require.NoError(t, ensurePlatformSiteChannel(channel, input))
	assert.Equal(t, model.PlatformNewAPI, input.Platform)

	mismatch := &PlatformSiteInput{Platform: model.PlatformSub2API}
	require.ErrorContains(t, ensurePlatformSiteChannel(channel, mismatch), "NewAPI")

	err := savePlatformSiteAccount(channel.Id, &PlatformSiteInput{
		BaseURL:  "https://newapi.example.com",
		AuthType: service.PlatformSiteCaptureAuthAuto,
	}, nil)
	require.ErrorContains(t, err, "自动配置需要先完成上游登录态采集")

	tests := []struct {
		name       string
		authType   string
		credential model.PlatformSiteCredential
		assert     func(*testing.T, model.PlatformSiteCredential)
	}{
		{
			name:     "access token",
			authType: model.UpstreamAuthAccessToken,
			credential: model.PlatformSiteCredential{
				AuthType:    model.UpstreamAuthAccessToken,
				AccessToken: "legacy-access-token",
			},
			assert: func(t *testing.T, credential model.PlatformSiteCredential) {
				assert.Equal(t, "legacy-access-token", credential.AccessToken)
			},
		},
		{
			name:     "cookie",
			authType: model.UpstreamAuthCookie,
			credential: model.PlatformSiteCredential{
				AuthType: model.UpstreamAuthCookie,
				Cookie:   "session=legacy-cookie",
			},
			assert: func(t *testing.T, credential model.PlatformSiteCredential) {
				assert.Equal(t, "session=legacy-cookie", credential.Cookie)
			},
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			legacyChannel := &model.Channel{
				Name:         "Sub2API " + testCase.name,
				Type:         constant.ChannelTypeSub2API,
				UpstreamKind: model.UpstreamKindPlatformSite,
				Status:       common.ChannelStatusEnabled,
			}
			require.NoError(t, db.Create(legacyChannel).Error)
			ciphertext, encryptErr := model.EncryptPlatformSiteCredential(testCase.credential)
			require.NoError(t, encryptErr)
			account := &model.PlatformSiteAccount{
				ChannelID:            legacyChannel.Id,
				Platform:             model.PlatformSub2API,
				BaseURL:              "http://127.0.0.1:8089",
				AuthType:             testCase.authType,
				CredentialCiphertext: ciphertext,
				CredentialKeyVersion: "v1",
				ConversionRatio:      1,
			}
			require.NoError(t, db.Create(account).Error)

			require.NoError(t, savePlatformSiteAccount(legacyChannel.Id, &PlatformSiteInput{
				BaseURL:  account.BaseURL,
				AuthType: service.PlatformSiteCaptureAuthAuto,
			}, account))

			var saved model.PlatformSiteAccount
			require.NoError(t, db.First(&saved, account.ID).Error)
			assert.Equal(t, testCase.authType, saved.AuthType)
			savedCredential, decryptErr := model.DecryptPlatformSiteCredential(
				saved.CredentialCiphertext,
			)
			require.NoError(t, decryptErr)
			testCase.assert(t, savedCredential)
		})
	}
}

func TestApplyPlatformSiteAuthFlowAllowsLegacyUsernameOnly(t *testing.T) {
	legacyUsernameInput := &PlatformSiteInput{
		Platform:   model.PlatformNewAPI,
		BaseURL:    "http://127.0.0.1:8089",
		AuthType:   model.UpstreamAuthPassword,
		AuthFlowID: "missing-flow",
		Username:   "legacy-user",
	}
	_, err := applyPlatformSiteAuthFlow(1, 0, legacyUsernameInput)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "认证流程不能与其他平台凭据或采集会话同时提交")

	conflictingInputs := []struct {
		name  string
		input func(*PlatformSiteInput)
	}{
		{
			name: "password",
			input: func(input *PlatformSiteInput) {
				input.Password = "synthetic-password"
			},
		},
		{
			name: "user id",
			input: func(input *PlatformSiteInput) {
				input.UserID = "17"
			},
		},
		{
			name: "access token",
			input: func(input *PlatformSiteInput) {
				input.AccessToken = "synthetic-access-token"
			},
		},
		{
			name: "refresh token",
			input: func(input *PlatformSiteInput) {
				input.RefreshToken = "synthetic-refresh-token"
			},
		},
		{
			name: "session id",
			input: func(input *PlatformSiteInput) {
				input.SessionID = "synthetic-session"
			},
		},
		{
			name: "admin key",
			input: func(input *PlatformSiteInput) {
				input.AdminKey = "synthetic-admin-key"
			},
		},
		{
			name: "cookie",
			input: func(input *PlatformSiteInput) {
				input.Cookie = "session=synthetic-cookie"
			},
		},
	}
	for _, testCase := range conflictingInputs {
		t.Run(testCase.name, func(t *testing.T) {
			input := &PlatformSiteInput{
				Platform:   model.PlatformNewAPI,
				BaseURL:    "http://127.0.0.1:8089",
				AuthType:   model.UpstreamAuthPassword,
				AuthFlowID: "missing-flow",
				Username:   "legacy-user",
			}
			testCase.input(input)

			_, err := applyPlatformSiteAuthFlow(1, 0, input)
			require.EqualError(
				t,
				err,
				"认证流程不能与其他平台凭据或采集会话同时提交",
			)
		})
	}
}

func TestValidatePlatformSiteInputKeepsExplicitCookieWithAccessToken(t *testing.T) {
	credential, _, err := validatePlatformSiteInput(&PlatformSiteInput{
		Platform:    model.PlatformNewAPI,
		BaseURL:     "http://127.0.0.1:8089",
		AuthType:    model.UpstreamAuthAccessToken,
		AccessToken: "access-token",
		Cookie:      "new_api_refresh=refresh-cookie",
		TokenType:   "Bearer",
		SessionID:   "session-id",
	}, nil)
	require.NoError(t, err)
	assert.Equal(t, "access-token", credential.AccessToken)
	assert.Equal(t, "new_api_refresh=refresh-cookie", credential.Cookie)
	assert.Equal(t, "Bearer", credential.TokenType)
	assert.Equal(t, "session-id", credential.SessionID)
}

func TestGetUpstreamSiteStatusReturnsBalanceRefreshAndKeyCounts(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(
		&model.PlatformSiteAccount{},
		&model.UpstreamKey{},
	))

	channel := &model.Channel{
		Name:               "NewAPI platform site",
		Type:               constant.ChannelTypeNewAPI,
		UpstreamKind:       model.UpstreamKindPlatformSite,
		Status:             common.ChannelStatusEnabled,
		BalanceUpdatedTime: 1_800_000_000,
	}
	require.NoError(t, db.Create(channel).Error)
	require.NoError(t, db.Create(&model.PlatformSiteAccount{
		ChannelID:       channel.Id,
		Platform:        model.PlatformNewAPI,
		BaseURL:         "https://upstream.example",
		AuthType:        model.UpstreamAuthPassword,
		RechargeAmount:  1,
		CreditedAmount:  10,
		ConversionRatio: 0.1,
		Balance:         8,
		UsedQuota:       20,
		SyncStatus:      model.UpstreamSiteSyncSuccess,
		LastSyncAt:      1_800_000_000,
	}).Error)
	secretCiphertext, err := model.EncryptPlatformSiteCredential(
		model.PlatformSiteCredential{AccessToken: "synthetic-routable-key"},
	)
	require.NoError(t, err)
	require.NoError(t, db.Create(&[]model.UpstreamKey{
		{
			ChannelID:        channel.Id,
			ExternalID:       "routable-key",
			SecretCiphertext: secretCiphertext,
			Models:           "gpt-4o",
			ModelsSynced:     true,
			Status:           model.UpstreamKeyStatusEnabled,
		},
		{
			ChannelID:    channel.Id,
			ExternalID:   "unknown-models",
			ModelsSynced: false,
			Status:       model.UpstreamKeyStatusEnabled,
		},
		{
			ChannelID:    channel.Id,
			ExternalID:   "disabled-key",
			ModelsSynced: true,
			Status:       model.UpstreamKeyStatusManualDisabled,
		},
	}).Error)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(channel.Id)}}
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/channel/upstream-sync", nil)

	GetUpstreamSiteStatus(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool                       `json:"success"`
		Message string                     `json:"message"`
		Data    UpstreamSiteStatusResponse `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success, response.Message)
	assert.Equal(t, int64(1_800_000_000), response.Data.BalanceUpdatedTime)
	assert.Equal(t, float64(8), response.Data.Balance)
	assert.Equal(t, int64(20), response.Data.UsedQuota)
	assert.Equal(t, "https://upstream.example/dashboard", response.Data.ManagementURL)
	assert.Equal(t, 3, response.Data.KeyCount)
	assert.Equal(t, 1, response.Data.RoutableKeyCount)
}

func TestNormalizeModelNames(t *testing.T) {
	result := normalizeModelNames([]string{
		" gpt-4o ",
		"",
		"gpt-4o",
		"gpt-4.1",
		"   ",
	})

	require.Equal(t, []string{"gpt-4o", "gpt-4.1"}, result)
}

func TestMergeModelNames(t *testing.T) {
	result := mergeModelNames(
		[]string{"gpt-4o", "gpt-4.1"},
		[]string{"gpt-4.1", " gpt-4.1-mini ", "gpt-4o"},
	)

	require.Equal(t, []string{"gpt-4o", "gpt-4.1", "gpt-4.1-mini"}, result)
}

func TestSubtractModelNames(t *testing.T) {
	result := subtractModelNames(
		[]string{"gpt-4o", "gpt-4.1", "gpt-4.1-mini"},
		[]string{"gpt-4.1", "not-exists"},
	)

	require.Equal(t, []string{"gpt-4o", "gpt-4.1-mini"}, result)
}

func TestIntersectModelNames(t *testing.T) {
	result := intersectModelNames(
		[]string{"gpt-4o", "gpt-4.1", "gpt-4.1", "not-exists"},
		[]string{"gpt-4.1", "gpt-4o-mini", "gpt-4o"},
	)

	require.Equal(t, []string{"gpt-4o", "gpt-4.1"}, result)
}

func TestApplySelectedModelChanges(t *testing.T) {
	t.Run("add and remove together", func(t *testing.T) {
		result := applySelectedModelChanges(
			[]string{"gpt-4o", "gpt-4.1", "claude-3"},
			[]string{"gpt-4.1-mini"},
			[]string{"claude-3"},
		)

		require.Equal(t, []string{"gpt-4o", "gpt-4.1", "gpt-4.1-mini"}, result)
	})

	t.Run("add wins when conflict with remove", func(t *testing.T) {
		result := applySelectedModelChanges(
			[]string{"gpt-4o"},
			[]string{"gpt-4.1"},
			[]string{"gpt-4.1"},
		)

		require.Equal(t, []string{"gpt-4o", "gpt-4.1"}, result)
	})
}

func TestCollectPendingApplyUpstreamModelChanges(t *testing.T) {
	settings := dto.ChannelOtherSettings{
		UpstreamModelUpdateLastDetectedModels: []string{" gpt-4o ", "gpt-4o", "gpt-4.1"},
		UpstreamModelUpdateLastRemovedModels:  []string{" old-model ", "", "old-model"},
	}

	pendingAddModels, pendingRemoveModels := collectPendingApplyUpstreamModelChanges(settings)

	require.Equal(t, []string{"gpt-4o", "gpt-4.1"}, pendingAddModels)
	require.Equal(t, []string{"old-model"}, pendingRemoveModels)
}

func TestNormalizeChannelModelMapping(t *testing.T) {
	modelMapping := `{
		" alias-model ": " upstream-model ",
		"": "invalid",
		"invalid-target": ""
	}`
	channel := &model.Channel{
		ModelMapping: &modelMapping,
	}

	result := normalizeChannelModelMapping(channel)
	require.Equal(t, map[string]string{
		"alias-model": "upstream-model",
	}, result)
}

func TestCollectPendingUpstreamModelChangesFromModels_WithModelMapping(t *testing.T) {
	pendingAddModels, pendingRemoveModels := collectPendingUpstreamModelChangesFromModels(
		[]string{"alias-model", "gpt-4o", "stale-model"},
		[]string{"gpt-4o", "gpt-4.1", "mapped-target"},
		[]string{"gpt-4.1"},
		map[string]string{
			"alias-model": "mapped-target",
		},
	)

	require.Equal(t, []string{}, pendingAddModels)
	require.Equal(t, []string{"stale-model"}, pendingRemoveModels)
}

func TestCollectPendingUpstreamModelChangesFromModels_WithIgnoredRegexPatterns(t *testing.T) {
	pendingAddModels, pendingRemoveModels := collectPendingUpstreamModelChangesFromModels(
		[]string{"gpt-4o"},
		[]string{"gpt-4o", "claude-3-5-sonnet", "sora-video", "gpt-4.1"},
		[]string{"regex:^sora-.*$", "gpt-4.1"},
		nil,
	)

	require.Equal(t, []string{"claude-3-5-sonnet"}, pendingAddModels)
	require.Equal(t, []string{}, pendingRemoveModels)
}

func TestBuildUpstreamModelUpdateTaskNotificationContent_OmitOverflowDetails(t *testing.T) {
	channelSummaries := make([]upstreamModelUpdateChannelSummary, 0, 12)
	for i := range 12 {
		channelSummaries = append(channelSummaries, upstreamModelUpdateChannelSummary{
			ChannelName: "channel-" + string(rune('A'+i)),
			AddCount:    i + 1,
			RemoveCount: i,
		})
	}

	content := buildUpstreamModelUpdateTaskNotificationContent(
		24,
		12,
		56,
		21,
		9,
		[]int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12},
		channelSummaries,
		[]string{
			"gpt-4.1", "gpt-4.1-mini", "o3", "o4-mini", "gemini-2.5-pro", "claude-3.7-sonnet",
			"qwen-max", "deepseek-r1", "llama-3.3-70b", "mistral-large", "command-r-plus", "doubao-pro-32k",
			"hunyuan-large",
		},
		[]string{
			"gpt-3.5-turbo", "claude-2.1", "gemini-1.5-pro", "mixtral-8x7b", "qwen-plus", "glm-4",
			"yi-large", "moonshot-v1", "doubao-lite",
		},
	)

	require.Contains(t, content, "其余 4 个渠道已省略")
	require.Contains(t, content, "其余 1 个已省略")
	require.Contains(t, content, "失败渠道 ID（展示 10/12）")
	require.Contains(t, content, "其余 2 个已省略")
}

func TestShouldSendUpstreamModelUpdateNotification(t *testing.T) {
	channelUpstreamModelUpdateNotifyState.Lock()
	channelUpstreamModelUpdateNotifyState.lastNotifiedAt = 0
	channelUpstreamModelUpdateNotifyState.lastChangedChannels = 0
	channelUpstreamModelUpdateNotifyState.lastFailedChannels = 0
	channelUpstreamModelUpdateNotifyState.Unlock()

	baseTime := int64(2000000)

	require.True(t, shouldSendUpstreamModelUpdateNotification(baseTime, 6, 0))
	require.False(t, shouldSendUpstreamModelUpdateNotification(baseTime+3600, 6, 0))
	require.True(t, shouldSendUpstreamModelUpdateNotification(baseTime+3600, 7, 0))
	require.False(t, shouldSendUpstreamModelUpdateNotification(baseTime+7200, 7, 0))
	require.True(t, shouldSendUpstreamModelUpdateNotification(baseTime+8000, 0, 3))
	require.False(t, shouldSendUpstreamModelUpdateNotification(baseTime+9000, 0, 3))
	require.True(t, shouldSendUpstreamModelUpdateNotification(baseTime+10000, 0, 4))
	require.True(t, shouldSendUpstreamModelUpdateNotification(baseTime+90000, 7, 0))
	require.True(t, shouldSendUpstreamModelUpdateNotification(baseTime+90001, 0, 0))
}

func TestDetectAllChannelUpstreamModelUpdatesRejectsExistingActiveTask(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.SystemTask{}, &model.SystemTaskLock{}))

	existing, err := model.CreateSystemTask(model.SystemTaskTypeModelUpdate, nil, nil)
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/upstream-models/detect-all", nil)

	DetectAllChannelUpstreamModelUpdates(ctx)

	require.Equal(t, http.StatusConflict, recorder.Code)
	require.Contains(t, recorder.Body.String(), existing.TaskID)
	require.Contains(t, recorder.Body.String(), "已有模型更新任务正在运行或等待中")
}

func TestVolcEngineFetchModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v3/models", r.URL.Path)
		assert.Equal(t, http.MethodGet, r.Method)
		w.Header().Set("Content-Type", "application/json")
		_, err := w.Write([]byte(`{"data":[{"id":" doubao-test "},{"id":"doubao-test"}]}`))
		assert.NoError(t, err)
	}))
	t.Cleanup(server.Close)
	base := server.URL
	channel := &model.Channel{Type: constant.ChannelTypeVolcEngine, BaseURL: &base, Key: "fixture"}
	ids, err := fetchChannelUpstreamModelIDs(channel)
	require.NoError(t, err)
	assert.Equal(t, []string{"doubao-test"}, ids)
	body, err := common.Marshal(map[string]any{"type": channel.Type, "base_url": base, "key": channel.Key})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/channel/fetch_models", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	FetchModels(c)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"success":true,"message":"","data":["doubao-test"]}`, w.Body.String())
}

func TestProviderPluginModelDiscovery(t *testing.T) {
	p, err := jsplugin.DefaultRegistry.Register(`export const meta={apiVersion:1,key:"preview-models",version:"1.0.0",name:"模型发现",author:{name:"测试"},models:["fallback"],relay:[{incoming_path:"/v1/models",upstream_path:"/catalog",default_enabled:false,auth:{type:"header",name:"X-Route-Key",value:"{api_key}"}}]}`, jsplugin.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, jsplugin.DefaultRegistry.Unregister(p.Meta.Key)) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/catalog", r.URL.Path)
		assert.Equal(t, "test-only", r.Header.Get("X-Route-Key"))
		assert.Empty(t, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"data":[{"id":"live"}]}`))
	}))
	defer server.Close()
	ch := &model.Channel{Type: constant.ChannelTypeTaskPlugin, BaseURL: &server.URL, Key: "test-only"}
	settings := dto.ChannelSettings{TaskPluginKey: p.Meta.Key}
	ch.SetSetting(settings)
	models, err := fetchChannelUpstreamModelIDs(ch)
	require.NoError(t, err)
	assert.Equal(t, []string{"fallback"}, models)
	settings.PluginRoutes = map[string]bool{"/v1/models": true}
	ch.SetSetting(settings)
	models, err = fetchChannelUpstreamModelIDs(ch)
	require.NoError(t, err)
	assert.Equal(t, []string{"live"}, models)
}

func TestProviderPluginModelConversion(t *testing.T) {
	p, err := jsplugin.DefaultRegistry.Register(`export const meta={apiVersion:1,key:"vendor-models",version:"1.0.0",name:"列表转换",author:{name:"测试"},models:["fallback"],relay:[{incoming_path:"/v1/models",upstream_path:"/list",converter:"plugin"}]};
	export function convertResponse(ctx,resp) {
		if(ctx.path!=="/v1/models" || ctx.state!==null || ctx.apiKey || resp.headers["Set-Cookie"]) throw Error("上下文错误")
		return {body:{data:JSON.parse(resp.body).names.map(id=>({id}))}}
	}`, jsplugin.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, jsplugin.DefaultRegistry.Unregister(p.Meta.Key)) })
	for _, tc := range []struct {
		status int
		body   string
		want   []string
	}{
		{200, `{"names":["vendor-a","vendor-a","vendor-b"]}`, []string{"vendor-a", "vendor-b"}},
		{200, `{"names":[]}`, nil},
		{403, `{"names":["invalid"]}`, nil},
		{200, `{"message":"private"}`, nil},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/list", r.URL.Path)
			assert.Equal(t, "Bearer test-only", r.Header.Get("Authorization"))
			w.Header().Set("Set-Cookie", "private")
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		ch := &model.Channel{Type: constant.ChannelTypeTaskPlugin, BaseURL: &server.URL, Key: "test-only"}
		ch.SetSetting(dto.ChannelSettings{TaskPluginKey: p.Meta.Key})
		models, err := fetchChannelUpstreamModelIDs(ch)
		server.Close()
		if tc.want == nil {
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "private")
		} else {
			require.NoError(t, err)
		}
		assert.Equal(t, tc.want, models)
	}
}

func TestProviderPluginModelPreview(t *testing.T) {
	plugin, err := jsplugin.DefaultRegistry.Register(`export const meta={apiVersion:1,key:"preview-models",version:"1.0.0",name:"列表预览",author:{name:"测试"},
		channelConfig:{type:"object",properties:{region:{title:"区域",type:"string"}},required:["region"]},
		relay:[{incoming_path:"/v1/models",upstream_path:"/list",converter:"plugin"}]};
		export function convertResponse(ctx,resp) {
			return {body:{data:[{id:ctx.config.region+"-"+JSON.parse(resp.body).name}]}}
		}`, jsplugin.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, jsplugin.DefaultRegistry.Unregister(plugin.Meta.Key)) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"name":"model"}`))
	}))
	defer server.Close()
	body, err := common.Marshal(gin.H{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": plugin.Meta.Key, "base_url": server.URL,
		"key": "test-only", "plugin_config": gin.H{"region": "zone"},
	})
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/fetch_models", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set("role", common.RoleRootUser)
	ctx.Set("id", 1)
	FetchModels(ctx)
	var response struct {
		Success bool     `json:"success"`
		Message string   `json:"message"`
		Data    []string `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success, response.Message)
	assert.Equal(t, []string{"zone-model"}, response.Data)
}
