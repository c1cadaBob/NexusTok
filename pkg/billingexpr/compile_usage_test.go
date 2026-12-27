package billingexpr_test

import (
	"testing"

	"github.com/c1cadaBob/NexusTok/pkg/billingexpr"
	"github.com/stretchr/testify/assert"
)

func TestUsedUsageKeysExtractsLiteralCallsAndSkipsDynamicArguments(t *testing.T) {
	expression := `tier("base", u(" seconds ") * 0.4 + (u("clips") > 0 ? u("clips") * 0.1 : 0)) + (u(header("usage-key")) == nil ? 0 : 0)`

	keys := billingexpr.UsedUsageKeys(expression)

	assert.Equal(t, map[string]bool{"seconds": true, "clips": true}, keys)
}

func TestUsedUsageKeysReturnsNilForEmptyOrInvalidExpressions(t *testing.T) {
	assert.Nil(t, billingexpr.UsedUsageKeys(""))
	assert.Nil(t, billingexpr.UsedUsageKeys(`tier("broken",`))
}

func TestBillingRequestDependencies(t *testing.T) {
	expr := `param("service_tier") == "fast" ? tier("fast", fixed(0.02)) * image_count : tier("base", fixed(0.01)) * image_count`
	for range 2 {
		vars := billingexpr.UsedVars(expr)
		assert.True(t, vars["param"])
		assert.True(t, vars["image_count"])
		assert.False(t, billingexpr.UsedVars(`header("param") == "fast" ? p * 2 : p`)["param"])
		billingexpr.InvalidateCache()
	}
}
