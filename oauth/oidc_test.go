package oauth

import (
	"maps"
	"testing"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/setting/system_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestOIDCProvider_GetName(t *testing.T) {
	settings := system_setting.GetOIDCSettings()
	originalDisplayName := settings.DisplayName
	defer func() { settings.DisplayName = originalDisplayName }()

	p := &OIDCProvider{}

	settings.DisplayName = ""
	assert.Equal(t, "OIDC", p.GetName())

	settings.DisplayName = "  Acme SSO  "
	assert.Equal(t, "Acme SSO", p.GetName())
}

func TestAccessDeniedMessageUsesConfiguredFields(t *testing.T) {
	const body = `{"profile":{"role":"访客","note":"不应出现在提示中"}}`
	allowed, failure := evaluateAccessPolicy(body, &accessPolicy{Conditions: []accessCondition{
		{Field: "profile.role", Op: "eq", Value: "成员"},
	}})
	require.False(t, allowed)
	require.NotNil(t, failure)
	message := renderAccessDeniedMessage("{{provider}} 需要 {{required.profile.role}}，当前为 {{current.profile.role}}{{required.profile.note}}", "测试站", body, failure)
	assert.Equal(t, "测试站 需要 成员，当前为 访客", message)
}

func TestCustomProviderReloadConflictAndDatabaseFailure(t *testing.T) {
	mu.RLock()
	previousProviders := maps.Clone(providers)
	previousCustom := maps.Clone(customProviderSlugs)
	previousConflicts := maps.Clone(customProviderConflicts)
	mu.RUnlock()
	t.Cleanup(func() {
		mu.Lock()
		providers = previousProviders
		customProviderSlugs = previousCustom
		customProviderConflicts = previousConflicts
		mu.Unlock()
	})
	previousDB := model.DB
	db, err := gorm.Open(sqlite.Open("file:oauth_registry_"+common.GetUUID()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.CustomOAuthProvider{}))
	model.DB = db
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() {
		model.DB = previousDB
		_ = sqlDB.Close()
	})

	oldConfig := &model.CustomOAuthProvider{Name: "测试提供商", Slug: "stage10-old-provider", ClientId: "client", AuthorizationEndpoint: "https://old.test/auth", TokenEndpoint: "https://old.test/token", UserInfoEndpoint: "https://old.test/user"}
	require.NoError(t, db.Create(oldConfig).Error)
	require.NoError(t, LoadCustomProviders())
	require.NotNil(t, GetProvider(oldConfig.Slug))
	telegram := GetProvider("telegram")
	require.NotNil(t, telegram)

	conflict := &model.CustomOAuthProvider{Name: "冲突提供商", Slug: "telegram", ClientId: "client", AuthorizationEndpoint: "https://conflict.test/auth", TokenEndpoint: "https://conflict.test/token", UserInfoEndpoint: "https://conflict.test/user"}
	require.NoError(t, db.Create(conflict).Error)
	require.NoError(t, db.Delete(oldConfig).Error)
	valid := &model.CustomOAuthProvider{Name: "新提供商", Slug: "new-provider", ClientId: "client", AuthorizationEndpoint: "https://new.test/auth", TokenEndpoint: "https://new.test/token", UserInfoEndpoint: "https://new.test/user"}
	require.NoError(t, db.Create(valid).Error)
	require.Error(t, LoadCustomProviders())
	assert.True(t, HasCustomProviderConflict("telegram"))
	assert.ErrorIs(t, TelegramConfigurationError(), ErrTelegramOAuthConflict)
	assert.False(t, IsCustomProvider("telegram"))
	assert.Same(t, telegram, GetProvider("telegram"))
	assert.Nil(t, GetProvider(oldConfig.Slug))
	assert.True(t, IsCustomProvider(valid.Slug))

	require.NoError(t, db.Delete(conflict).Error)
	require.NoError(t, LoadCustomProviders())
	assert.False(t, HasCustomProviderConflict("telegram"))
	provider := GetProvider(valid.Slug)
	require.NotNil(t, provider)
	require.NoError(t, db.Migrator().DropTable(&model.CustomOAuthProvider{}))
	require.Error(t, LoadCustomProviders())
	assert.Same(t, provider, GetProvider(valid.Slug))
}
