package oauth

import (
	"testing"

	"github.com/c1cadaBob/NexusTok/setting/system_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
