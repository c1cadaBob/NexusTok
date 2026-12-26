package controller

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/c1cadaBob/NexusTok/middleware"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/service/authz"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelHasSensitiveChanges(t *testing.T) {
	baseURL := "https://api.example.com"
	headerOverride := `{"Authorization":"Bearer {api_key}"}`
	origin := &model.Channel{
		Type:           1,
		Key:            "old-key",
		BaseURL:        &baseURL,
		HeaderOverride: &headerOverride,
		Models:         "gpt-4o",
		Group:          "default",
	}

	t.Run("non-sensitive routing fields", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		updated.Models = "gpt-4o,gpt-4o-mini"
		updated.Group = "vip"

		assert.False(t, channelHasSensitiveChanges(&updated, origin, map[string]any{
			"models": updated.Models,
			"group":  updated.Group,
		}))
	})

	t.Run("key change", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		updated.Key = "new-key"

		assert.True(t, channelHasSensitiveChanges(&updated, origin, map[string]any{"key": updated.Key}))
	})

	t.Run("platform site credentials are sensitive", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		updated.PlatformSite = &PlatformSiteInput{
			Platform: "newapi",
			BaseURL:  "https://upstream.example.com",
		}

		assert.True(t, channelHasSensitiveChanges(&updated, origin, map[string]any{
			"platform_site": updated.PlatformSite,
		}))
	})

	t.Run("upstream kind change is sensitive", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		updated.UpstreamKind = model.UpstreamKindPlatformSite

		assert.True(t, channelHasSensitiveChanges(&updated, origin, map[string]any{
			"upstream_kind": updated.UpstreamKind,
		}))
	})

	t.Run("base url change", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		newBaseURL := "https://leak.example.com"
		updated.BaseURL = &newBaseURL

		assert.True(t, channelHasSensitiveChanges(&updated, origin, map[string]any{"base_url": newBaseURL}))
	})

	t.Run("header override change", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		newHeaderOverride := `{"X-Key":"{api_key}"}`
		updated.HeaderOverride = &newHeaderOverride

		assert.True(t, channelHasSensitiveChanges(&updated, origin, map[string]any{"header_override": newHeaderOverride}))
	})

	t.Run("omitted sensitive fields do not use zero values", func(t *testing.T) {
		updated := PatchChannel{}
		updated.Id = origin.Id
		updated.Priority = origin.Priority

		assert.False(t, channelHasSensitiveChanges(&updated, origin, map[string]any{"priority": 10}))
	})

	t.Run("unknown field fails closed", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}

		assert.True(t, channelHasSensitiveChanges(&updated, origin, map[string]any{"future_secret_field": "x"}))
	})

	t.Run("status is operational", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		updated.Status = common.ChannelStatusManuallyDisabled

		assert.False(t, channelHasSensitiveChanges(&updated, origin, map[string]any{"status": updated.Status}))
	})

	t.Run("read-only fields are ignored by sensitivity check", func(t *testing.T) {
		updated := PatchChannel{Channel: *origin}
		updated.Balance = 99
		updated.UsedQuota = 100
		updated.ResponseTime = 200

		assert.False(t, channelHasSensitiveChanges(&updated, origin, map[string]any{
			"balance":       updated.Balance,
			"used_quota":    updated.UsedQuota,
			"response_time": updated.ResponseTime,
		}))
	})
}

func TestClearChannelReadOnlyFields(t *testing.T) {
	channel := PatchChannel{Channel: model.Channel{
		CreatedTime:        11,
		TestTime:           22,
		ResponseTime:       33,
		Balance:            44.5,
		BalanceUpdatedTime: 55,
		UsedQuota:          66,
		Models:             "gpt-4o",
		Group:              "default",
	}}

	clearChannelReadOnlyFields(&channel, map[string]any{
		"created_time":         channel.CreatedTime,
		"test_time":            channel.TestTime,
		"response_time":        channel.ResponseTime,
		"balance":              channel.Balance,
		"balance_updated_time": channel.BalanceUpdatedTime,
		"used_quota":           channel.UsedQuota,
		"models":               channel.Models,
		"group":                channel.Group,
	})

	assert.Zero(t, channel.CreatedTime)
	assert.Zero(t, channel.TestTime)
	assert.Zero(t, channel.ResponseTime)
	assert.Zero(t, channel.Balance)
	assert.Zero(t, channel.BalanceUpdatedTime)
	assert.Zero(t, channel.UsedQuota)
	assert.Equal(t, "gpt-4o", channel.Models)
	assert.Equal(t, "default", channel.Group)
}

func TestUpdateChannelRejectsStatusField(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodPut,
		"/api/channel/",
		bytes.NewBufferString(`{"id":1,"status":2}`),
	)
	ctx.Request.Header.Set("Content-Type", "application/json")

	UpdateChannel(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.False(t, response.Success)
}

func TestChannelStatusValidation(t *testing.T) {
	assert.True(t, isManageableChannelStatus(common.ChannelStatusEnabled))
	assert.True(t, isManageableChannelStatus(common.ChannelStatusManuallyDisabled))
	assert.False(t, isManageableChannelStatus(common.ChannelStatusAutoDisabled))
	assert.False(t, isManageableChannelStatus(0))
}

// TestChannelFieldsAreClassified guards the fail-closed sensitivity check: every
// JSON field of PatchChannel (including the embedded model.Channel) must be listed
// in channelSensitiveFields, channelNonSensitiveFields, or
// channelOperationalFields. A newly added field that is left unclassified will
// fail this test, forcing a conscious permission decision instead of silently
// defaulting either way.
func TestChannelFieldsAreClassified(t *testing.T) {
	classified := func(name string) bool {
		if _, ok := channelSensitiveFields[name]; ok {
			return true
		}
		if _, ok := channelNonSensitiveFields[name]; ok {
			return true
		}
		if _, ok := channelOperationalFields[name]; ok {
			return true
		}
		_, ok := channelReadOnlyFields[name]
		return ok
	}

	var collect func(rt reflect.Type) []string
	collect = func(rt reflect.Type) []string {
		var names []string
		for i := 0; i < rt.NumField(); i++ {
			field := rt.Field(i)
			if field.Anonymous && field.Type.Kind() == reflect.Struct {
				names = append(names, collect(field.Type)...)
				continue
			}
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name == "" || name == "-" {
				continue
			}
			names = append(names, name)
		}
		return names
	}

	for _, name := range collect(reflect.TypeFor[PatchChannel]()) {
		assert.Truef(t, classified(name),
			"channel field %q is not classified; add it to channelSensitiveFields, channelNonSensitiveFields, channelOperationalFields, or channelReadOnlyFields in channel_authz.go", name)
	}
}

func TestChannelReaderResponses(t *testing.T) {
	dialect := os.Getenv("TEST_MANAGE_USER_DIALECT")
	if dialect == "" {
		dialect = "sqlite"
	}
	dsn := os.Getenv("TEST_" + strings.ToUpper(dialect) + "_DSN")
	db := modelManagementDB(t, dialect, dsn)
	common.IsMasterNode = true
	if os.Getenv("TEST_MANAGE_USER_SEPARATE_LOG_DB") == "1" {
		model.LOG_DB, _ = newAuditTestDatabase(t, dialect, dsn)
		if dialect == "sqlite" {
			conn, err := model.LOG_DB.DB()
			require.NoError(t, err)
			t.Cleanup(func() { _ = conn.Close() })
		}
		require.NoError(t, model.LOG_DB.AutoMigrate(&model.AuditLog{}, &model.Log{}))
	}
	setupOptionalClickHouseLogs(t)
	require.NoError(t, db.AutoMigrate(&model.CasbinRule{}, &model.AuthzRole{}))
	require.NoError(t, authz.Init(db))
	require.NoError(t, authz.SetUserPermissions(43, authz.PermissionsMap{
		authz.ResourceChannel: {authz.ActionRead: true, authz.ActionSensitiveWrite: true},
	}))
	require.NoError(t, authz.SetUserPermissions(44, authz.PermissionsMap{
		authz.ResourceChannel: {authz.ActionRead: true, authz.ActionWrite: false, authz.ActionOperate: false},
	}))
	row := model.Channel{
		Name: "routing-only", Type: 1, Models: "example", Group: "default", Tag: new("tag"), UpstreamKind: model.UpstreamKindKeyChannel,
		Key: "short-key\nlong-private-credential", ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2, MultiKeyStatusList: map[int]int{1: common.ChannelStatusAutoDisabled}, MultiKeyDisabledReason: map[int]string{1: "hidden-key-error"}},
		BaseURL:            new("https://hidden-user:hidden-password@example.org/hidden-path?key=hidden-query"),
		OpenAIOrganization: new("hidden-org"),
		Setting:            new(`{"proxy":"http://hidden-proxy","task_plugin_key":"image","pass_through_body_enabled":true,"system_prompt":"hidden-prompt"}`),
		OtherSettings:      `{"custom":{"secret":"hidden-config"},"azure_responses_version":"hidden-version","upstream_model_update_last_detected_models":["pending-model"],"upstream_model_update_last_removed_models":["example"]}`,
		Other:              "hidden-other", OtherInfo: `{"status_time":123,"status_reason":"hidden-error"}`,
		ParamOverride: new(`{"k":"hidden-param"}`), HeaderOverride: new(`{"X-Key":"hidden-header"}`),
	}
	require.NoError(t, db.Create(&row).Error)
	id := strconv.Itoa(row.Id)
	userID, role := 2, common.RoleAdminUser
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("id", userID); c.Set("role", role); c.Set("username", "operator") })
	router.GET("/api/channel/", middleware.RequirePermission(authz.ChannelRead), GetAllChannels)
	router.GET("/api/channel/search", middleware.RequirePermission(authz.ChannelRead), SearchChannels)
	router.GET("/api/channel/:id", middleware.RequirePermission(authz.ChannelRead), GetChannel)
	router.PUT("/api/channel/", middleware.RequirePermission(authz.ChannelWrite), UpdateChannel)
	router.POST("/api/channel/upstream_updates/apply", middleware.RequirePermission(authz.ChannelWrite), ApplyChannelUpstreamModelUpdates)
	router.POST("/api/channel/multi_key/manage", middleware.RequirePermission(authz.ChannelOperate), ManageMultiKeys)
	request := func(method, path, body string, status int, success bool) string {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/api/channel/"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, r)
		require.Equal(t, status, w.Code)
		reply := w.Body.String()
		require.Contains(t, reply, fmt.Sprintf(`"success":%t`, success))
		assert.NotContains(t, reply, "short-key")
		assert.NotContains(t, reply, "long-private-credential")
		assert.NotContains(t, reply, "hidden-key-error")
		return reply
	}
	for _, path := range []string{"", "search?keyword=routing-only", "search?keyword=routing-only&tag_mode=true&sort_by=model_ratio", id} {
		reply := request("GET", path, "", 200, true)
		assert.NotContains(t, reply, "hidden-")
		assert.Contains(t, reply, "pending-model")
		assert.Contains(t, reply, "https://example.org")
		assert.Contains(t, reply, "task_plugin_key")
		assert.Contains(t, reply, "pass_through_body_enabled")
		assert.Contains(t, reply, `"has_param_override":true`)
		assert.Contains(t, reply, "status_time")
	}
	keys := fmt.Sprintf(`{"channel_id":%d,"action":"get_key_status"}`, row.Id)
	reply := request("POST", "multi_key/manage", keys, 200, true)
	assert.Contains(t, reply, `"key_preview":"****"`)
	assert.Regexp(t, `"key_preview":"[a-f0-9]{10}\.\.\."`, reply)
	edit := fmt.Sprintf(`{"id":%d,"name":"renamed"}`, row.Id)
	request("POST", "multi_key/manage", strings.Replace(keys, "get_key_status", "delete_key", 1), 200, false)
	for _, identity := range [][2]int{{0, common.RoleGuestUser}, {5, common.RoleCommonUser}} {
		userID, role = identity[0], identity[1]
		request("GET", id, "", 403, false)
	}
	userID, role = 44, common.RoleAdminUser
	assert.NotContains(t, request("GET", id, "", 200, true), "hidden-")
	request("PUT", "", edit, 403, false)
	request("POST", "multi_key/manage", keys, 403, false)
	userID = 2
	for _, field := range []string{`"key":"replace"`, `"param_override":"{}"`, `"settings":"{}"`, `"platform_site":{}`, `"status":2`, `"unknown":1`} {
		request("PUT", "", fmt.Sprintf(`{"id":%d,%s}`, row.Id, field), 200, false)
	}
	reply = request("PUT", "", fmt.Sprintf(`{"id":%d,"name":"renamed","key":""}`, row.Id), 200, true)
	assert.NotContains(t, reply, "hidden-")
	assert.Contains(t, reply, `"has_param_override":true`)
	var saved model.Channel
	require.NoError(t, db.First(&saved, row.Id).Error)
	assert.Equal(t, "renamed", saved.Name)
	// 首次查看多密钥状态会把旧版明文迁入密钥表，路由保存不能破坏迁移结果。
	assert.Empty(t, saved.Key)
	storedKeys, err := model.LoadChannelKeys(db, row.Id, true)
	require.NoError(t, err)
	require.Len(t, storedKeys, 2)
	assert.Equal(t, row.Key, storedKeys[0].Secret+"\n"+storedKeys[1].Secret)
	assert.Equal(t, row.BaseURL, saved.BaseURL)
	assert.Equal(t, row.OpenAIOrganization, saved.OpenAIOrganization)
	assert.Equal(t, row.Setting, saved.Setting)
	assert.Equal(t, row.HeaderOverride, saved.HeaderOverride)
	assert.Equal(t, row.ParamOverride, saved.ParamOverride)
	assert.Equal(t, row.OtherSettings, saved.OtherSettings)
	reply = request("POST", "upstream_updates/apply", fmt.Sprintf(`{"id":%d,"add_models":["pending-model","unlisted"],"remove_models":["example"]}`, row.Id), 200, true)
	assert.NotContains(t, reply, "hidden-")
	assert.Contains(t, reply, `"models":"pending-model"`)
	var abilities []model.Ability
	require.NoError(t, db.Where("channel_id = ?", row.Id).Find(&abilities).Error)
	require.Len(t, abilities, 1)
	assert.Equal(t, "pending-model", abilities[0].Model)
	entries, _, err := model.GetAuditLogs(model.AuditLogFilter{Category: model.AuditCategoryOperation}, 0, 10, common.RoleRootUser)
	require.NoError(t, err)
	audit, err := common.Marshal(entries)
	require.NoError(t, err)
	assert.Contains(t, string(audit), "channel.update")
	assert.Contains(t, string(audit), "channel.upstream_apply")
	assert.NotContains(t, string(audit), "hidden-")
	assert.NotContains(t, string(audit), "short-key")
	assert.NotContains(t, string(audit), "long-private-credential")
	for _, identity := range [][2]int{{1, common.RoleRootUser}, {43, common.RoleAdminUser}} {
		userID, role = identity[0], identity[1]
		reply = request("GET", id, "", 200, true)
		assert.Contains(t, reply, "hidden-header")
		assert.Contains(t, reply, "hidden-config")
		assert.Contains(t, reply, "hidden-proxy")
	}
	userID, role = 2, common.RoleAdminUser
	assert.ErrorContains(t, saved.SaveModelUpdates(saved.GetOtherSettings(), saved.Models), "渠道配置已变更")
	require.NoError(t, db.First(&saved, row.Id).Error)
	assert.Equal(t, "pending-model", saved.Models)
	assert.Contains(t, saved.OtherSettings, "hidden-config")
	require.NoError(t, db.Model(&row).Update("settings", `{"new":"hidden-updated"}`).Error)
	assert.ErrorContains(t, saved.SaveModelUpdates(saved.GetOtherSettings(), saved.Models), "渠道配置已变更")
	require.NoError(t, db.First(&saved, row.Id).Error)
	assert.JSONEq(t, `{"new":"hidden-updated"}`, saved.OtherSettings)
	require.NoError(t, db.Model(&row).Updates(map[string]any{"setting": "hidden-bad", "settings": "hidden-data"}).Error)
	assert.NotContains(t, request("GET", id, "", 200, true), "hidden-")
	request("POST", "upstream_updates/apply", fmt.Sprintf(`{"id":%d}`, row.Id), 200, false)
	assert.NotContains(t, request("PUT", "", edit, 200, true), "hidden-")
	require.NoError(t, db.First(&saved, row.Id).Error)
	assert.Equal(t, "hidden-data", saved.OtherSettings)
	assert.Equal(t, new("hidden-bad"), saved.Setting)
	require.NoError(t, db.Model(&row).Update("type", constant.ChannelTypeTaskPlugin).Error)
	assert.Contains(t, request("PUT", "", edit, 200, false), "task_plugin.bind")
}

func TestChannelKeyPreview(t *testing.T) {
	for _, tc := range []struct{ secret, preview string }{
		{"short", "****"}, {"123456789012345", "****"}, {"long-credential-example", "long****"}, {"密钥密钥密钥密钥", "****"},
	} {
		assert.Equal(t, tc.preview, channelKeyPreview(&model.ChannelKey{Secret: tc.secret}))
		assert.Equal(t, tc.preview, upstreamKeyPreview(&model.UpstreamKey{Secret: tc.secret}))
	}
}
