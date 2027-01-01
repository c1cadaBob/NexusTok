package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/service/authz"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestAuthenticationRoutesUseIndependentRateLimitScopes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	redisServer := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	require.NoError(t, redisClient.Ping(context.Background()).Err())
	defer redisClient.Close()

	previousRedisEnabled := common.RedisEnabled
	previousRedisClient := common.RDB
	previousCriticalEnabled := common.CriticalRateLimitEnable
	previousCriticalNum := common.CriticalRateLimitNum
	previousCriticalDuration := common.CriticalRateLimitDuration
	previousRefreshNum := common.AuthRefreshRateLimitNum
	previousRefreshDuration := common.AuthRefreshRateLimitDuration
	previousGlobalAPIEnabled := common.GlobalApiRateLimitEnable
	previousGlobalAPINum := common.GlobalApiRateLimitNum
	previousGlobalAPIDuration := common.GlobalApiRateLimitDuration
	t.Cleanup(func() {
		common.RedisEnabled = previousRedisEnabled
		common.RDB = previousRedisClient
		common.CriticalRateLimitEnable = previousCriticalEnabled
		common.CriticalRateLimitNum = previousCriticalNum
		common.CriticalRateLimitDuration = previousCriticalDuration
		common.AuthRefreshRateLimitNum = previousRefreshNum
		common.AuthRefreshRateLimitDuration = previousRefreshDuration
		common.GlobalApiRateLimitEnable = previousGlobalAPIEnabled
		common.GlobalApiRateLimitNum = previousGlobalAPINum
		common.GlobalApiRateLimitDuration = previousGlobalAPIDuration
	})
	common.RedisEnabled = true
	common.RDB = redisClient
	common.CriticalRateLimitEnable = true
	common.CriticalRateLimitNum = 1
	common.CriticalRateLimitDuration = 60
	common.AuthRefreshRateLimitNum = 1
	common.AuthRefreshRateLimitDuration = 60
	common.GlobalApiRateLimitEnable = true
	common.GlobalApiRateLimitNum = 1
	common.GlobalApiRateLimitDuration = 60

	engine := gin.New()
	require.NoError(t, engine.SetTrustedProxies(nil))
	require.NotPanics(t, func() {
		SetApiRouter(engine)
	})

	request := func(path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{"))
		req.RemoteAddr = "192.0.2.80:12345"
		engine.ServeHTTP(recorder, req)
		return recorder
	}

	loginFirst := request("/api/user/login")
	assert.NotEqual(t, http.StatusTooManyRequests, loginFirst.Code)
	assert.Equal(t, http.StatusTooManyRequests, request("/api/user/login").Code)
	loginCount, err := redisServer.Get("rateLimit:v2:ip:CT:auth-login:192.0.2.80")
	require.NoError(t, err)
	assert.Equal(t, "2", loginCount)
	assert.False(t, redisServer.Exists("rateLimit:v2:ip:GA:192.0.2.80"))

	registerFirst := request("/api/user/register")
	assert.NotEqual(t, http.StatusTooManyRequests, registerFirst.Code)
	assert.Equal(t, http.StatusTooManyRequests, request("/api/user/register").Code)

	refreshFirst := request("/api/user/auth/refresh")
	assert.Equal(t, http.StatusUnauthorized, refreshFirst.Code)
	refreshLimited := request("/api/user/auth/refresh")
	assert.Equal(t, http.StatusTooManyRequests, refreshLimited.Code)
	assert.Equal(t, "60", refreshLimited.Header().Get("Retry-After"))
	refreshCount, err := redisServer.Get("rateLimit:v2:ip:CT:auth-refresh:192.0.2.80")
	require.NoError(t, err)
	assert.Equal(t, "2", refreshCount)
	assert.True(t, redisServer.Exists("rateLimit:v2:ip:GA:192.0.2.80"))

	assert.True(t, redisServer.Exists("rateLimit:v2:ip:CT:auth-login:192.0.2.80"))
	assert.True(t, redisServer.Exists("rateLimit:v2:ip:CT:auth-register:192.0.2.80"))
	assert.True(t, redisServer.Exists("rateLimit:v2:ip:CT:auth-refresh:192.0.2.80"))
	assert.False(t, redisServer.Exists("rateLimit:v2:ip:CT:192.0.2.80"))
}

func TestDashboardPerfMetricsRejectsAnonymousRequests(t *testing.T) {
	engine := gin.New()
	SetApiRouter(engine)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/data/perf-metrics/summary", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Header().Get("Cache-Control"), "no-store")
}

func TestAliasManagementRejectsAnonymousRequests(t *testing.T) {
	engine := gin.New()
	SetApiRouter(engine)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(method, "/api/models/aliases", nil))
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	}
}

func TestNodeSyncRejectsAnonymousRequests(t *testing.T) {
	engine := gin.New()
	SetApiRouter(engine)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/system-info/sync", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestAliasManagementChannelPermissions(t *testing.T) {
	previousDB, previousLogs := model.DB, model.LOG_DB
	previousMaster, previousRedis := common.IsMasterNode, common.RedisEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	model.DB, model.LOG_DB = db, db
	common.IsMasterNode, common.RedisEnabled = true, false
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogs
		common.IsMasterNode, common.RedisEnabled = previousMaster, previousRedis
		require.NoError(t, conn.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.CasbinRule{}, &model.AuthzRole{}, &model.User{}, &model.AuditLog{}, &model.UpstreamModelAlias{}, &model.Model{}, &model.Channel{}, &model.UpstreamKey{}, &model.PlatformSiteAccount{}))
	require.NoError(t, authz.Init(db))
	engine := gin.New()
	SetApiRouter(engine)
	for _, tc := range []struct {
		name                  string
		role                  int
		read, write           bool
		getStatus, postStatus int
	}{
		{"普通用户", common.RoleCommonUser, false, false, 403, 403},
		{"禁止读取", common.RoleAdminUser, false, true, 403, 403},
		{"只读管理员", common.RoleAdminUser, true, false, 200, 403},
		{"渠道管理员", common.RoleAdminUser, true, true, 200, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token := common.GetUUID()
			user := model.User{Username: tc.name, Role: tc.role, Group: "default", Status: common.UserStatusEnabled, AccessToken: &token, AffCode: common.GetUUID()[:5], AuthVersion: 1}
			require.NoError(t, db.Create(&user).Error)
			if tc.role == common.RoleAdminUser {
				require.NoError(t, authz.SetUserPermissions(user.Id, authz.PermissionsMap{authz.ResourceChannel: {authz.ActionRead: tc.read, authz.ActionWrite: tc.write}}))
			}
			for method, want := range map[string]int{http.MethodGet: tc.getStatus, http.MethodPost: tc.postStatus} {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(method, "/api/models/aliases", strings.NewReader(`{"preview":true,"changes":[]}`))
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set("Content-Type", "application/json")
				engine.ServeHTTP(rec, req)
				assert.Equal(t, want, rec.Code, rec.Body.String())
				if want == 200 && method == http.MethodGet {
					assert.Contains(t, rec.Body.String(), `"catalog"`)
				} else {
					assert.NotContains(t, rec.Body.String(), `"catalog"`)
				}
				if want == 200 && method == http.MethodPost {
					assert.Contains(t, rec.Body.String(), "请选择")
				}
			}
		})
	}
}
