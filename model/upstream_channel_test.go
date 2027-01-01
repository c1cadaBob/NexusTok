package model

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/glebarez/sqlite"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

type upstreamCompatibilityLegacyChannel struct {
	Id       int    `gorm:"primaryKey"`
	Name     string `gorm:"size:255"`
	Key      string `gorm:"type:text"`
	Models   string `gorm:"type:text"`
	Group    string `gorm:"size:64"`
	Status   int
	Priority *int64 `gorm:"bigint"`
}

type upstreamCompatibilityLegacyUpstreamKey struct {
	ID                 uint   `gorm:"primaryKey"`
	UpstreamChannelID  int    `gorm:"bigint"`
	ExternalKeyID      string `gorm:"size:255"`
	CredentialEnvelope string `gorm:"type:text"`
}

func TestCalculateUpstreamKeyWeight(t *testing.T) {
	tests := []struct {
		name            string
		ratio           float64
		expectedWeight  int
		expectedFailure bool
	}{
		{name: "free", ratio: 0, expectedWeight: 2000},
		{name: "discounted", ratio: 0.07, expectedWeight: 1930},
		{name: "one to one", ratio: 1, expectedWeight: 1000},
		{name: "expensive", ratio: 2, expectedWeight: 0},
		{name: "very expensive clamps", ratio: 3, expectedWeight: 0},
		{name: "maximum supported ratio clamps", ratio: MaxUpstreamConversionRatio, expectedWeight: 0},
		{name: "negative rejected", ratio: -0.1, expectedFailure: true},
		{name: "nan rejected", ratio: math.NaN(), expectedFailure: true},
		{name: "ratio above maximum rejected", ratio: MaxUpstreamConversionRatio + 1, expectedFailure: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			weight, err := CalculateUpstreamKeyWeight(test.ratio)
			if test.expectedFailure {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.expectedWeight, weight)
		})
	}
}

func TestNormalizeSub2APIRelayBaseURLRemovesVersionSuffix(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "root version", raw: "https://relay.example/v1", want: "https://relay.example"},
		{name: "nested version", raw: "https://relay.example/openai/v1/", want: "https://relay.example/openai"},
		{name: "root remains unchanged", raw: "https://relay.example/", want: "https://relay.example"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, NormalizeSub2APIRelayBaseURL(test.raw))
		})
	}
}

func TestPlatformSiteGetBaseURLNormalizesNewAPIRelayEndpoint(t *testing.T) {
	baseURL := "https://relay.example/openai/v1/"
	channel := &Channel{
		Type:         constant.ChannelTypeNewAPI,
		UpstreamKind: UpstreamKindPlatformSite,
		BaseURL:      &baseURL,
	}

	assert.Equal(t, "https://relay.example/openai", channel.GetBaseURL())
}

func TestCalculatePlatformKeyConversionRatio(t *testing.T) {
	tests := []struct {
		name            string
		siteRatio       float64
		sourceRatio     float64
		expected        float64
		expectedFailure bool
	}{
		{name: "site ratio only", siteRatio: 0.1, sourceRatio: 1, expected: 0.1},
		{name: "source ratio multiplies site ratio", siteRatio: 0.1, sourceRatio: 0.7, expected: 0.07},
		{name: "free source ratio", siteRatio: 1, sourceRatio: 0, expected: 0},
		{name: "product over limit rejected", siteRatio: 1000, sourceRatio: 2, expectedFailure: true},
		{name: "negative source ratio rejected", siteRatio: 1, sourceRatio: -0.1, expectedFailure: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ratio, err := CalculatePlatformKeyConversionRatio(test.siteRatio, test.sourceRatio)
			if test.expectedFailure {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.InDelta(t, test.expected, ratio, 1e-12)
		})
	}
}

func TestUpstreamKeyFreeWeightCannotBeOverridden(t *testing.T) {
	override := 1
	key := UpstreamKey{
		ConversionRatio: 0,
		Weight:          0,
		WeightOverride:  &override,
	}
	assert.Equal(t, MaxUpstreamKeyWeight, key.EffectiveWeight())
}

func TestUpstreamKeyEffectiveModelsRespectAllowedModels(t *testing.T) {
	tests := []struct {
		name          string
		allowedModels *string
		expected      []string
	}{
		{
			name:     "nil allows all synced models",
			expected: []string{"gpt-a", "gpt-b"},
		},
		{
			name:          "empty list disables all synced models",
			allowedModels: stringPtrForTest("[]"),
			expected:      []string{},
		},
		{
			name:          "non-empty list is intersected with synced models",
			allowedModels: stringPtrForTest(`["gpt-b", "unknown"]`),
			expected:      []string{"gpt-b"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			key := UpstreamKey{
				Models:            "gpt-a,gpt-b",
				AllowedModelsJSON: test.allowedModels,
			}
			assert.Equal(t, test.expected, key.GetEffectiveModels())
		})
	}
}

func TestSortChannelsByModelRatioUsesSpecifiedModel(t *testing.T) {
	previousDB := DB
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "model-ratio-test-secret"
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{},
		&PlatformSiteAccount{},
		&UpstreamKey{},
		&RoutingKey{},
	))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.CryptoSecret = previousSecret
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	channels := []*Channel{
		{
			Id:           901,
			Name:         "ratio-03",
			Status:       common.ChannelStatusEnabled,
			UpstreamKind: UpstreamKindPlatformSite,
		},
		{
			Id:           902,
			Name:         "ratio-05",
			Status:       common.ChannelStatusEnabled,
			UpstreamKind: UpstreamKindPlatformSite,
		},
		{
			Id:           903,
			Name:         "unsupported",
			Status:       common.ChannelStatusEnabled,
			UpstreamKind: UpstreamKindPlatformSite,
		},
		{
			Id:           904,
			Name:         "no-key",
			Status:       common.ChannelStatusEnabled,
			UpstreamKind: UpstreamKindPlatformSite,
		},
	}
	require.NoError(t, db.Create(&channels).Error)
	accounts := []PlatformSiteAccount{
		{ChannelID: 901, SyncStatus: UpstreamSiteSyncSuccess},
		{ChannelID: 902, SyncStatus: UpstreamSiteSyncSuccess},
		{ChannelID: 903, SyncStatus: UpstreamSiteSyncSuccess},
		{ChannelID: 904, SyncStatus: UpstreamSiteSyncSuccess},
	}
	require.NoError(t, db.Create(&accounts).Error)

	secret, err := EncryptPlatformSiteCredential(PlatformSiteCredential{AccessToken: "ratio-test-token"})
	require.NoError(t, err)
	remaining := int64(100)
	keys := []UpstreamKey{
		{
			ChannelID:        901,
			ExternalID:       "ratio-03-key",
			SecretCiphertext: secret,
			Models:           "gpt-4o,claude-3",
			ModelsSynced:     true,
			Status:           UpstreamKeyStatusEnabled,
			ConversionRatio:  0.3,
			Weight:           1700,
			RemainQuota:      &remaining,
		},
		{
			ChannelID:        901,
			ExternalID:       "ratio-01-key",
			SecretCiphertext: secret,
			Models:           "gpt-4o,claude-3",
			ModelsSynced:     true,
			Status:           UpstreamKeyStatusEnabled,
			ConversionRatio:  0.1,
			Weight:           1900,
			RemainQuota:      &remaining,
		},
		{
			ChannelID:        901,
			ExternalID:       "ratio-cheap-non-target-key",
			SecretCiphertext: secret,
			Models:           "claude-3",
			ModelsSynced:     true,
			Status:           UpstreamKeyStatusEnabled,
			ConversionRatio:  0.01,
			Weight:           1990,
			RemainQuota:      &remaining,
		},
		{
			ChannelID:        901,
			ExternalID:       "ratio-disabled-target-key",
			SecretCiphertext: secret,
			Models:           "gpt-4o",
			ModelsSynced:     true,
			Status:           UpstreamKeyStatusManualDisabled,
			ConversionRatio:  0.02,
			Weight:           1980,
			RemainQuota:      &remaining,
		},
		{
			ChannelID:        902,
			ExternalID:       "ratio-05-key",
			SecretCiphertext: secret,
			Models:           "gpt-4o",
			ModelsSynced:     true,
			Status:           UpstreamKeyStatusEnabled,
			ConversionRatio:  0.5,
			Weight:           1500,
			RemainQuota:      &remaining,
		},
		{
			ChannelID:        903,
			ExternalID:       "unsupported-key",
			SecretCiphertext: secret,
			Models:           "claude-3",
			ModelsSynced:     true,
			Status:           UpstreamKeyStatusEnabled,
			ConversionRatio:  0.01,
			Weight:           1990,
			RemainQuota:      &remaining,
		},
	}
	require.NoError(t, db.Create(&keys).Error)

	SortChannelsByModelRatio(channels, "gpt-4o", "asc")
	require.Equal(t, []int{901, 902, 903, 904}, []int{
		channels[0].Id,
		channels[1].Id,
		channels[2].Id,
		channels[3].Id,
	})
	require.NotNil(t, channels[0].ModelRatio)
	assert.InDelta(t, 0.1, *channels[0].ModelRatio, 1e-12)
	require.NotNil(t, channels[1].ModelRatio)
	assert.InDelta(t, 0.5, *channels[1].ModelRatio, 1e-12)
	assert.Nil(t, channels[2].ModelRatio)
	assert.Nil(t, channels[3].ModelRatio)

	SortChannelsByModelRatio(channels, "gpt-4o", "desc")
	assert.Equal(t, []int{902, 901, 903, 904}, []int{
		channels[0].Id,
		channels[1].Id,
		channels[2].Id,
		channels[3].Id,
	})

	PopulateChannelsModelRatio(channels, "gpt")
	ratioChannel := func(id int) *Channel {
		for _, channel := range channels {
			if channel.Id == id {
				return channel
			}
		}
		return nil
	}
	require.NotNil(t, ratioChannel(901))
	assert.InDelta(t, 0.1, *ratioChannel(901).ModelRatio, 1e-12)
	PopulateChannelsModelRatio(channels, "claude-*")
	assert.InDelta(t, 0.01, *ratioChannel(901).ModelRatio, 1e-12)
	PopulateChannelsModelRatio(channels, "missing-*")
	assert.Nil(t, ratioChannel(901).ModelRatio)
}

func TestAdminModelFilterSupportsSubstringAndGlobMatching(t *testing.T) {
	tests := []struct {
		name     string
		model    string
		filter   string
		expected bool
	}{
		{name: "substring", model: "gpt-4o-mini", filter: "4O", expected: true},
		{name: "prefix glob", model: "gpt-4o-mini", filter: "GPT-*", expected: true},
		{name: "single character glob", model: "gpt-4o", filter: "gpt-?o", expected: true},
		{name: "suffix glob", model: "gpt-4o-mini", filter: "*MINI", expected: true},
		{name: "mismatch", model: "claude-3-7", filter: "gpt-*", expected: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(
				t,
				test.expected,
				matchesAdminModelFilter(test.model, test.filter),
			)
		})
	}
}

func TestRoutingKeyHealthSummaryWindow(t *testing.T) {
	previousDB := DB
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&RoutingKeyHealth{}))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	now := time.Unix(2_000_000_000, 0)
	summary := GetRoutingKeyHealthSummary(101, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, now)
	assert.Equal(t, RoutingKeyHealthEnabled, summary.Status)

	for i := range 4 {
		require.NoError(t, RecordRoutingKeyHealthSample(101, 1, RoutingKeySourceKeyChannel, false, 0, now.Unix()+int64(i)))
	}
	summary = GetRoutingKeyHealthSummary(101, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, now)
	assert.Equal(t, RoutingKeyHealthEnabled, summary.Status)
	assert.True(t, RoutingKeyHealthAllowsRouting(101, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, now))

	require.NoError(t, RecordRoutingKeyHealthSample(101, 1, RoutingKeySourceKeyChannel, true, 100, now.Unix()+4))
	summary = GetRoutingKeyHealthSummary(101, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, now)
	assert.Equal(t, RoutingKeyHealthInvalid, summary.Status)
	assert.Equal(t, 1, summary.SuccessCount)
	assert.False(t, RoutingKeyHealthAllowsRouting(101, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, now))

	for i := range 5 {
		require.NoError(t, RecordRoutingKeyHealthSample(102, 1, RoutingKeySourceKeyChannel, i < 2, 100, now.Unix()+int64(i)))
	}
	summary = GetRoutingKeyHealthSummary(102, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, now)
	assert.Equal(t, RoutingKeyHealthDegraded, summary.Status)
	assert.True(t, RoutingKeyHealthAllowsRouting(102, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, now))

	for i := range 5 {
		require.NoError(t, RecordRoutingKeyHealthSample(103, 1, RoutingKeySourcePlatformSite, true, 9_999, now.Unix()+int64(i)))
	}
	summary = GetRoutingKeyHealthSummary(103, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, now)
	assert.Equal(t, RoutingKeyHealthNormal, summary.Status)

	for i := range 5 {
		require.NoError(t, RecordRoutingKeyHealthSample(104, 1, RoutingKeySourcePlatformSite, true, 10_000, now.Unix()+int64(i)))
	}
	summary = GetRoutingKeyHealthSummary(104, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, now)
	assert.Equal(t, RoutingKeyHealthDegraded, summary.Status)

	staleNow := now.Add(25 * time.Hour)
	summary = GetRoutingKeyHealthSummary(101, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, staleNow)
	assert.Equal(t, RoutingKeyHealthEnabled, summary.Status)
	assert.True(t, RoutingKeyHealthAllowsRouting(101, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, staleNow))

	summary = GetRoutingKeyHealthSummary(103, common.ChannelStatusManuallyDisabled, UpstreamAvailabilityRoutable, now)
	assert.Equal(t, RoutingKeyHealthDisabled, summary.Status)
	assert.False(t, RoutingKeyHealthAllowsRouting(103, common.ChannelStatusManuallyDisabled, UpstreamAvailabilityRoutable, now))

	summary = GetRoutingKeyHealthSummary(103, common.ChannelStatusEnabled, UpstreamAvailabilityMissing, now)
	assert.Equal(t, RoutingKeyHealthInvalid, summary.Status)
	assert.False(t, RoutingKeyHealthAllowsRouting(103, common.ChannelStatusEnabled, UpstreamAvailabilityMissing, now))
}

func TestRoutingKeyHealthSamplePersistenceDatabaseMatrix(t *testing.T) {
	databaseTests := []struct {
		name      string
		env       string
		dbType    common.DatabaseType
		dialector func(string) gorm.Dialector
	}{
		{
			name:   "sqlite",
			dbType: common.DatabaseTypeSQLite,
			dialector: func(dsn string) gorm.Dialector {
				return sqlite.Open(dsn)
			},
		},
		{
			name:   "mysql",
			env:    "TEST_MYSQL_DSN",
			dbType: common.DatabaseTypeMySQL,
			dialector: func(dsn string) gorm.Dialector {
				return mysql.Open(dsn)
			},
		},
		{
			name:   "postgres",
			env:    "TEST_POSTGRES_DSN",
			dbType: common.DatabaseTypePostgreSQL,
			dialector: func(dsn string) gorm.Dialector {
				return postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true})
			},
		},
	}

	for _, databaseTest := range databaseTests {
		t.Run(databaseTest.name, func(t *testing.T) {
			dsn := ""
			if databaseTest.name == "sqlite" {
				dsn = filepath.Join(t.TempDir(), "routing-key-health.db")
			} else {
				dsn = strings.TrimSpace(os.Getenv(databaseTest.env))
				if dsn == "" {
					t.Skip(databaseTest.env + " is not configured")
				}
			}

			previousDB := DB
			previousMainType := common.MainDatabaseType()
			previousLogType := common.LogDatabaseType()
			prefix := fmt.Sprintf("routing_health_%d_", time.Now().UnixNano())
			db, err := gorm.Open(databaseTest.dialector(dsn), &gorm.Config{
				NamingStrategy: schema.NamingStrategy{TablePrefix: prefix},
			})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			DB = db
			common.SetDatabaseTypes(databaseTest.dbType, previousLogType)
			t.Cleanup(func() {
				_ = db.Migrator().DropTable(&RoutingKeyHealth{})
				DB = previousDB
				common.SetDatabaseTypes(previousMainType, previousLogType)
				_ = sqlDB.Close()
			})

			require.NoError(t, db.AutoMigrate(&RoutingKeyHealth{}))
			require.NoError(t, db.AutoMigrate(&RoutingKeyHealth{}))

			now := time.Unix(2_100_000_000, 0)
			for index := range 6 {
				errorSummary := ""
				if index == 2 {
					errorSummary = "dial tcp db.internal:5432: i/o timeout"
				}
				if index == 1 {
					errorSummary = "status_code=503 Authorization: Bearer secret-token api_key:secret-key sk-very-secret-key Cookie: session=secret-cookie; X-Session: raw-cookie {\"access_token\":\"json-secret\"} " + strings.Repeat("x", 300)
				}
				require.NoError(t, RecordRoutingKeyHealthSample(
					201,
					1,
					RoutingKeySourceKeyChannel,
					index == 5,
					100+int64(index),
					now.Unix()+int64(index),
					errorSummary,
				))
			}

			summary := GetRoutingKeyHealthSummary(201, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, now.Add(5*time.Second))
			require.Len(t, summary.HealthSamples, routingKeyHealthWindowSize)
			assert.Equal(t, RoutingKeyHealthInvalid, summary.Status)
			assert.Equal(t, int64(2_100_000_001), summary.HealthSamples[0].CreatedAt)
			assert.Equal(t, int64(2_100_000_005), summary.HealthSamples[4].CreatedAt)
			assert.Equal(t, 1, summary.SuccessCount)
			assert.Equal(t, "Network connection failed or server not responding", summary.HealthSamples[1].ErrorSummary)
			assert.Contains(t, summary.HealthSamples[0].ErrorSummary, "status_code=503")
			assert.Contains(t, summary.HealthSamples[0].ErrorSummary, "Authorization: Bearer ***")
			assert.Contains(t, summary.HealthSamples[0].ErrorSummary, "Cookie: ***")
			assert.Contains(t, summary.HealthSamples[0].ErrorSummary, "api_key:***")
			assert.LessOrEqual(t, len([]rune(summary.HealthSamples[0].ErrorSummary)), routingKeyHealthErrorSummaryMaxLength)
			assert.NotContains(t, summary.HealthSamples[0].ErrorSummary, "secret")

			var health RoutingKeyHealth
			require.NoError(t, db.First(&health, 201).Error)
			assert.NotContains(t, health.SamplesJSON, "secret-token")
			assert.NotContains(t, health.SamplesJSON, "secret-cookie")
			assert.NotContains(t, health.SamplesJSON, "raw-cookie")
			assert.NotContains(t, health.SamplesJSON, "secret-key")
			assert.NotContains(t, health.SamplesJSON, "very-secret-key")
			assert.NotContains(t, health.SamplesJSON, "json-secret")

			require.NoError(t, db.Create(&RoutingKeyHealth{
				RoutingKeyID:       202,
				ChannelID:          1,
				Source:             RoutingKeySourceKeyChannel,
				SamplesJSON:        `[{"success":true,"first_latency_ms":80,"created_at":2100000000}]`,
				SampleCount:        1,
				SuccessCount:       1,
				LastFirstLatencyMs: 80,
				LastSampleAt:       2_100_000_000,
			}).Error)
			legacySummary := GetRoutingKeyHealthSummary(202, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, now.Add(time.Second))
			require.Len(t, legacySummary.HealthSamples, 1)
			assert.True(t, legacySummary.HealthSamples[0].Success)
			assert.Empty(t, legacySummary.HealthSamples[0].ErrorSummary)

			for _, phase := range []string{RoutingKeyRecoveryPhaseProbing, RoutingKeyRecoveryPhaseConfirming} {
				require.NoError(t, db.Model(&RoutingKeyHealth{}).Where("routing_key_id = ?", 201).
					Updates(map[string]any{
						"recovery_phase": phase, "recovery_next_test_at": now.Add(time.Hour).Unix(),
						"recovery_confirmations_done": 1, "recovery_confirmations_total": 5,
					}).Error)
				require.NoError(t, RecordRoutingKeyHealthSample(201, 1, RoutingKeySourceKeyChannel, true, 10_000, now.Unix()))
				for range 4 {
					require.NoError(t, RecordRoutingKeyHealthSample(201, 1, RoutingKeySourceKeyChannel, true, 120, now.Unix()))
				}
				assert.Equal(t, phase, GetRoutingKeyRecoveryState(201).Phase, "高延迟窗口不能当作正常")
				require.NoError(t, RecordRoutingKeyHealthSample(201, 1, RoutingKeySourceKeyChannel, true, 120, now.Unix()))
				assert.Equal(t, RoutingKeyRecoveryState{}, GetRoutingKeyRecoveryState(201))
				summary = GetRoutingKeyHealthSummary(201, common.ChannelStatusEnabled, UpstreamAvailabilityRoutable, now)
				assert.Equal(t, RoutingKeyHealthNormal, summary.Status)
				assert.Len(t, summary.HealthSamples, 5)
			}
		})
	}
}

func TestRoutingKeyHealthFiltersRoutableChannelKeys(t *testing.T) {
	previousDB := DB
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "routing-health-filter-secret"
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Channel{}, &RoutingKey{}, &ChannelKey{}, &RoutingKeyHealth{}))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.CryptoSecret = previousSecret
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	channel := &Channel{
		Id:           807,
		Name:         "health-filter",
		Status:       common.ChannelStatusEnabled,
		UpstreamKind: UpstreamKindKeyChannel,
		Models:       "gpt-health",
		Group:        "default",
	}
	require.NoError(t, db.Create(channel).Error)
	invalidKey, err := createChannelKey(db, channel, "sk-invalid", 0, common.ChannelStatusEnabled, "", 0)
	require.NoError(t, err)
	degradedKey, err := createChannelKey(db, channel, "sk-degraded", 1, common.ChannelStatusEnabled, "", 0)
	require.NoError(t, err)
	corruptKey, err := createChannelKey(db, channel, "sk-corrupt", 2, common.ChannelStatusEnabled, "", 0)
	require.NoError(t, err)
	require.NoError(t, db.Model(&ChannelKey{}).
		Where("routing_key_id = ?", corruptKey.RoutingKeyID).
		Update("secret_ciphertext", "not-a-valid-ciphertext").Error)

	now := time.Unix(2_000_000_000, 0)
	for i := range 5 {
		require.NoError(t, RecordRoutingKeyHealthSample(invalidKey.RoutingKeyID, channel.Id, RoutingKeySourceKeyChannel, i == 0, 100, now.Unix()+int64(i)))
		require.NoError(t, RecordRoutingKeyHealthSample(degradedKey.RoutingKeyID, channel.Id, RoutingKeySourceKeyChannel, i < 2, 100, now.Unix()+int64(i)))
	}

	keys := loadRoutableChannelKeys(channel, "default", "gpt-health")
	require.Len(t, keys, 1)
	assert.Equal(t, degradedKey.RoutingKeyID, keys[0].KeyID)
}

func TestListDueRoutingKeyRecoveryCandidatesIncludesInvalidAndAutoDisabledKeys(t *testing.T) {
	previousDB := DB
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "routing-key-recovery-candidate-secret"
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{},
		&RoutingKey{},
		&ChannelKey{},
		&UpstreamKey{},
		&UpstreamKeyAbility{},
		&PlatformSiteAccount{},
		&RoutingKeyHealth{},
	))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.CryptoSecret = previousSecret
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	ordinaryChannel := &Channel{
		Id:           810,
		Name:         "recovery-key-channel",
		Status:       common.ChannelStatusAutoDisabled,
		UpstreamKind: UpstreamKindKeyChannel,
		Models:       "gpt-test",
		Group:        "default",
	}
	require.NoError(t, db.Create(ordinaryChannel).Error)
	ordinaryKey, err := createChannelKey(
		db,
		ordinaryChannel,
		"synthetic-channel-secret",
		0,
		common.ChannelStatusAutoDisabled,
		"upstream failure",
		1,
	)
	require.NoError(t, err)

	invalidKey, err := createChannelKey(
		db,
		ordinaryChannel,
		"synthetic-invalid-secret",
		1,
		common.ChannelStatusEnabled,
		"",
		0,
	)
	require.NoError(t, err)
	now := time.Unix(2_000_100_000, 0)
	for index := range routingKeyHealthWindowSize {
		require.NoError(t, RecordRoutingKeyHealthSample(
			invalidKey.RoutingKeyID,
			ordinaryChannel.Id,
			RoutingKeySourceKeyChannel,
			index == 0,
			100,
			now.Unix()+int64(index),
		))
	}

	manualKey, err := createChannelKey(
		db,
		ordinaryChannel,
		"synthetic-manual-secret",
		2,
		common.ChannelStatusManuallyDisabled,
		"manual operation",
		1,
	)
	require.NoError(t, err)

	platformChannel := &Channel{
		Id:           811,
		Name:         "recovery-platform-channel",
		Status:       common.ChannelStatusAutoDisabled,
		UpstreamKind: UpstreamKindPlatformSite,
		Models:       "gpt-test",
		Group:        "default",
	}
	require.NoError(t, db.Create(platformChannel).Error)
	require.NoError(t, db.Create(&PlatformSiteAccount{
		ChannelID:  platformChannel.Id,
		Platform:   PlatformSub2API,
		BaseURL:    "https://upstream.example",
		SyncStatus: UpstreamSiteSyncSuccess,
		LastSyncAt: now.Unix(),
	}).Error)
	platformCredential, err := EncryptPlatformSiteCredential(PlatformSiteCredential{
		AccessToken: "synthetic-access-token",
	})
	require.NoError(t, err)
	platformKey := &UpstreamKey{
		ChannelID:        platformChannel.Id,
		ExternalID:       "platform-key",
		SecretCiphertext: platformCredential,
		Models:           "gpt-test",
		ModelsSynced:     true,
		Status:           UpstreamKeyStatusAutoDisabled,
	}
	require.NoError(t, db.Create(platformKey).Error)
	require.NoError(t, EnsureRoutingKeyForUpstreamKey(db, platformKey))

	candidates, err := ListDueRoutingKeyRecoveryCandidates(now)
	require.NoError(t, err)
	candidateIDs := make(map[uint]struct{}, len(candidates))
	for _, candidate := range candidates {
		candidateIDs[candidate.RoutingKeyID] = struct{}{}
	}
	_, ordinaryKeyIncluded := candidateIDs[ordinaryKey.RoutingKeyID]
	_, invalidKeyIncluded := candidateIDs[invalidKey.RoutingKeyID]
	_, manualKeyIncluded := candidateIDs[manualKey.RoutingKeyID]
	_, platformKeyIncluded := candidateIDs[platformKey.RoutingKeyID]
	assert.True(t, ordinaryKeyIncluded)
	assert.True(t, invalidKeyIncluded)
	assert.False(t, manualKeyIncluded)
	assert.True(t, platformKeyIncluded)
	platformSelection, err := GetRoutingKeyForRecoveryTest(
		platformChannel,
		platformKey.RoutingKeyID,
		"default",
		"gpt-test",
		now,
	)
	require.NoError(t, err)
	assert.Equal(t, RoutingKeySourcePlatformSite, platformSelection.Source)
	assert.Equal(t, platformKey.ID, platformSelection.UpstreamKeyID)

	manualParent := &Channel{
		Id:           813,
		Name:         "manual-parent",
		Status:       common.ChannelStatusManuallyDisabled,
		UpstreamKind: UpstreamKindKeyChannel,
		Models:       "gpt-test",
		Group:        "default",
	}
	require.NoError(t, db.Create(manualParent).Error)
	manualParentKey, err := createChannelKey(
		db,
		manualParent,
		"synthetic-manual-parent-secret",
		0,
		common.ChannelStatusAutoDisabled,
		"automatic disable",
		1,
	)
	require.NoError(t, err)
	_, err = GetRoutingKeyForRecoveryTest(
		manualParent,
		manualParentKey.RoutingKeyID,
		"default",
		"gpt-test",
		now,
	)
	require.Error(t, err)
}

func TestRoutingKeyRecoveryCadenceRestoresAutoDisabledKey(t *testing.T) {
	previousDB := DB
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "routing-key-recovery-cadence-secret"
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{},
		&RoutingKey{},
		&ChannelKey{},
		&RoutingKeyHealth{},
		&Ability{},
	))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.CryptoSecret = previousSecret
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	channel := &Channel{
		Id:           812,
		Name:         "recovery-cadence",
		Status:       common.ChannelStatusAutoDisabled,
		UpstreamKind: UpstreamKindKeyChannel,
		Models:       "gpt-test",
		Group:        "default",
	}
	require.NoError(t, db.Create(channel).Error)
	key, err := createChannelKey(
		db,
		channel,
		"synthetic-cadence-secret",
		0,
		common.ChannelStatusAutoDisabled,
		"automatic disable",
		1,
	)
	require.NoError(t, err)

	now := time.Unix(2_000_200_000, 0)
	require.Error(t, func() error {
		_, selectionErr := GetRoutableKeyByID(channel, key.RoutingKeyID, "default", "gpt-test")
		return selectionErr
	}())
	selection, err := GetRoutingKeyForRecoveryTest(
		channel,
		key.RoutingKeyID,
		"default",
		"gpt-test",
		now,
	)
	require.NoError(t, err)
	require.NotNil(t, selection)
	assert.Equal(t, key.RoutingKeyID, selection.KeyID)
	manualKey, err := createChannelKey(
		db,
		channel,
		"synthetic-manual-cadence-secret",
		1,
		common.ChannelStatusManuallyDisabled,
		"manual operation",
		1,
	)
	require.NoError(t, err)
	_, err = GetRoutingKeyForRecoveryTest(
		channel,
		manualKey.RoutingKeyID,
		"default",
		"gpt-test",
		now,
	)
	require.Error(t, err)
	require.NoError(t, RecordRoutingKeyRecoverySample(
		key.RoutingKeyID,
		channel.Id,
		RoutingKeySourceKeyChannel,
		false,
		0,
		now,
	))
	var health RoutingKeyHealth
	require.NoError(t, db.First(&health, "routing_key_id = ?", key.RoutingKeyID).Error)
	assert.Equal(t, RoutingKeyRecoveryPhaseProbing, health.RecoveryPhase)
	assert.Equal(t, now.Add(RoutingKeyRecoveryRetryInterval).Unix(), health.RecoveryNextTestAt)
	assert.Equal(t, common.ChannelStatusAutoDisabled, keyStatusForTest(t, db, key.RoutingKeyID))

	now = now.Add(RoutingKeyRecoveryRetryInterval)
	require.NoError(t, RecordRoutingKeyRecoverySample(
		key.RoutingKeyID,
		channel.Id,
		RoutingKeySourceKeyChannel,
		true,
		120,
		now,
	))
	require.NoError(t, db.First(&health, "routing_key_id = ?", key.RoutingKeyID).Error)
	assert.Equal(t, RoutingKeyRecoveryPhaseConfirming, health.RecoveryPhase)
	assert.Equal(t, 0, health.RecoveryConfirmationsDone)
	assert.Equal(t, now.Add(RoutingKeyRecoveryConfirmInterval).Unix(), health.RecoveryNextTestAt)
	assert.Equal(t, common.ChannelStatusEnabled, keyStatusForTest(t, db, key.RoutingKeyID))

	now = now.Add(RoutingKeyRecoveryConfirmInterval)
	require.NoError(t, RecordRoutingKeyRecoverySample(
		key.RoutingKeyID,
		channel.Id,
		RoutingKeySourceKeyChannel,
		false,
		0,
		now,
	))
	require.NoError(t, db.First(&health, "routing_key_id = ?", key.RoutingKeyID).Error)
	assert.Equal(t, RoutingKeyRecoveryPhaseConfirming, health.RecoveryPhase)
	assert.Equal(t, 1, health.RecoveryConfirmationsDone)
	assert.Equal(t, now.Add(RoutingKeyRecoveryConfirmInterval).Unix(), health.RecoveryNextTestAt)

	for range RoutingKeyRecoveryConfirmations - 1 {
		now = now.Add(RoutingKeyRecoveryConfirmInterval)
		require.NoError(t, RecordRoutingKeyRecoverySample(
			key.RoutingKeyID,
			channel.Id,
			RoutingKeySourceKeyChannel,
			true,
			120,
			now,
		))
	}
	require.NoError(t, db.First(&health, "routing_key_id = ?", key.RoutingKeyID).Error)
	assert.Empty(t, health.RecoveryPhase)
	assert.Zero(t, health.RecoveryNextTestAt)
	assert.Equal(t, RoutingKeyRecoveryConfirmations, health.RecoveryConfirmationsDone)
	assert.Equal(t, common.ChannelStatusEnabled, keyStatusForTest(t, db, key.RoutingKeyID))

	// 再次失效后，首次探测和四次确认就足以使窗口恢复正常。
	for range routingKeyHealthWindowSize {
		require.NoError(t, RecordRoutingKeyHealthSample(key.RoutingKeyID, channel.Id, RoutingKeySourceKeyChannel, false, 0, now.Unix()))
	}
	for range 4 {
		now = now.Add(RoutingKeyRecoveryConfirmInterval)
		require.NoError(t, RecordRoutingKeyRecoverySample(key.RoutingKeyID, channel.Id, RoutingKeySourceKeyChannel, true, 120, now))
	}
	assert.Equal(t, 3, GetRoutingKeyRecoveryState(key.RoutingKeyID).ConfirmationsDone)
	now = now.Add(RoutingKeyRecoveryConfirmInterval)
	require.NoError(t, RecordRoutingKeyRecoverySample(key.RoutingKeyID, channel.Id, RoutingKeySourceKeyChannel, true, 120, now))
	assert.Equal(t, RoutingKeyRecoveryState{LastTestAt: now.Unix()}, GetRoutingKeyRecoveryState(key.RoutingKeyID))

	// 升级前遗留的正常密钥不能再被旧的确认计划选中。
	require.NoError(t, db.Model(&RoutingKeyHealth{}).Where("routing_key_id = ?", key.RoutingKeyID).
		Updates(map[string]any{"recovery_phase": RoutingKeyRecoveryPhaseConfirming, "recovery_next_test_at": now.Unix()}).Error)
	candidates, err := ListDueRoutingKeyRecoveryCandidates(now)
	require.NoError(t, err)
	assert.Empty(t, candidates)
	assert.Equal(t, RoutingKeyRecoveryState{LastTestAt: now.Unix()}, GetRoutingKeyRecoveryState(key.RoutingKeyID))
}

func keyStatusForTest(t *testing.T, db *gorm.DB, routingKeyID uint) int {
	t.Helper()
	var key ChannelKey
	require.NoError(t, db.Where("routing_key_id = ?", routingKeyID).First(&key).Error)
	return key.Status
}

func TestPersistPlatformSiteKeyModelsMarksEmptyFetchAsSynced(t *testing.T) {
	previousDB := DB
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Channel{}, &UpstreamKey{}, &UpstreamKeyAbility{}))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	channel := &Channel{
		Id:           905,
		Name:         "empty-fetch",
		Models:       "stale-model",
		UpstreamKind: UpstreamKindPlatformSite,
		Status:       common.ChannelStatusEnabled,
	}
	require.NoError(t, db.Create(channel).Error)
	key := &UpstreamKey{
		ChannelID:      channel.Id,
		ExternalID:     "empty-fetch-key",
		Models:         "stale-model",
		ModelsSynced:   false,
		Status:         UpstreamKeyStatusAutoDisabled,
		DisabledReason: "models_unavailable",
	}
	require.NoError(t, db.Create(key).Error)

	require.NoError(t, PersistPlatformSiteKeyModels(db, channel.Id, key.ID, nil))

	var savedKey UpstreamKey
	require.NoError(t, db.First(&savedKey, key.ID).Error)
	assert.True(t, savedKey.ModelsSynced)
	assert.Empty(t, savedKey.Models)
	assert.Empty(t, savedKey.GetEffectiveModels())
	assert.Equal(t, UpstreamKeyStatusAutoDisabled, savedKey.Status)

	var savedChannel Channel
	require.NoError(t, db.First(&savedChannel, channel.Id).Error)
	assert.Empty(t, savedChannel.Models)
}

func stringPtrForTest(value string) *string {
	return &value
}

func TestKeyChannelRoutingKeyPreservesConfiguredRatioAndWeight(t *testing.T) {
	override := 321
	channel := &Channel{
		KeyPriority:       7,
		ConversionRatio:   1,
		KeyWeightOverride: &override,
	}

	routingKey := buildKeyChannelRoutingKey(channel)

	require.Equal(t, int64(7), routingKey.KeyPriority)
	require.Equal(t, 1.0, routingKey.ConversionRatio)
	require.Equal(t, 321, routingKey.EffectiveWeight())
}

func TestPlatformSiteCredentialEncryptionRoundTrip(t *testing.T) {
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "upstream-credential-test-secret"
	t.Cleanup(func() {
		common.CryptoSecret = previousSecret
	})

	credential := PlatformSiteCredential{
		Username:    "operator@example.invalid",
		Password:    "password-value",
		AccessToken: "access-token-value",
		AdminKey:    "admin-key-value",
		Cookie:      "session-cookie-value",
	}
	ciphertext, err := EncryptPlatformSiteCredential(credential)
	require.NoError(t, err)
	assert.NotContains(t, ciphertext, credential.Password)
	assert.NotContains(t, ciphertext, credential.Cookie)

	decrypted, err := DecryptPlatformSiteCredential(ciphertext)
	require.NoError(t, err)
	assert.Equal(t, credential, decrypted)
}

func TestMigrateUpstreamChannelDefaultsIsIdempotent(t *testing.T) {
	previousDB := DB
	previousMainType := common.MainDatabaseType()
	previousLogType := common.LogDatabaseType()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Channel{}, &Option{}))
	DB = db
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	initCol()
	t.Cleanup(func() {
		DB = previousDB
		common.SetDatabaseTypes(previousMainType, previousLogType)
		initCol()
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	legacy := &Channel{Id: 301, Name: "legacy", ConversionRatio: 0}
	explicitFree := &Channel{
		Id:              302,
		Name:            "explicit-free",
		UpstreamKind:    UpstreamKindKeyChannel,
		ConversionRatio: 0,
	}
	require.NoError(t, db.Create(legacy).Error)
	require.NoError(t, db.Create(explicitFree).Error)

	require.NoError(t, migrateUpstreamChannelDefaults())

	var migratedLegacy Channel
	require.NoError(t, db.First(&migratedLegacy, legacy.Id).Error)
	assert.Equal(t, UpstreamKindKeyChannel, migratedLegacy.UpstreamKind)
	assert.Equal(t, 1.0, migratedLegacy.ConversionRatio)

	require.NoError(t, db.Model(explicitFree).Update("conversion_ratio", 0).Error)
	require.NoError(t, migrateUpstreamChannelDefaults())

	var savedExplicitFree Channel
	require.NoError(t, db.First(&savedExplicitFree, explicitFree.Id).Error)
	assert.Equal(t, 0.0, savedExplicitFree.ConversionRatio)

	var marker Option
	require.NoError(t, db.Where(commonKeyCol+" = ?", "migration.upstream_channel_defaults.v1").First(&marker).Error)
	assert.Equal(t, "1", marker.Value)
}

func TestMigrateUpstreamKeyDefaultsInitializesMissingSourceRatioOnce(t *testing.T) {
	previousDB := DB
	previousMainType := common.MainDatabaseType()
	previousLogType := common.LogDatabaseType()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&UpstreamKey{}, &Option{}))
	DB = db
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	initCol()
	t.Cleanup(func() {
		DB = previousDB
		common.SetDatabaseTypes(previousMainType, previousLogType)
		initCol()
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	require.NoError(t, db.Create(&UpstreamKey{
		ChannelID:        1,
		ExternalID:       "legacy",
		SecretCiphertext: "ciphertext",
	}).Error)
	freeRatio := 0.0
	require.NoError(t, db.Create(&UpstreamKey{
		ChannelID:             1,
		ExternalID:            "free",
		SecretCiphertext:      "ciphertext",
		SourceConversionRatio: &freeRatio,
	}).Error)

	require.NoError(t, migrateUpstreamKeyDefaults())

	var legacy, free UpstreamKey
	require.NoError(t, db.Where("external_id = ?", "legacy").First(&legacy).Error)
	require.NoError(t, db.Where("external_id = ?", "free").First(&free).Error)
	require.NotNil(t, legacy.SourceConversionRatio)
	assert.Equal(t, 1.0, *legacy.SourceConversionRatio)
	require.NotNil(t, free.SourceConversionRatio)
	assert.Equal(t, 0.0, *free.SourceConversionRatio)

	require.NoError(t, db.Model(&legacy).Update("source_conversion_ratio", 0.5).Error)
	require.NoError(t, migrateUpstreamKeyDefaults())
	require.NoError(t, db.First(&legacy, legacy.ID).Error)
	assert.Equal(t, 0.5, *legacy.SourceConversionRatio)
}

func TestMigratePlatformSiteAuthTypesBackfillsDecryptableLegacyAccounts(t *testing.T) {
	previousDB := DB
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "platform-site-auth-migration-secret"
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&PlatformSiteAccount{}, &Option{}))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.CryptoSecret = previousSecret
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	ciphertext, err := EncryptPlatformSiteCredential(PlatformSiteCredential{
		Username:     "operator",
		Password:     "synthetic-password",
		AccessToken:  "stale-access",
		RefreshToken: "stale-refresh",
	})
	require.NoError(t, err)
	require.NoError(t, db.Create(&PlatformSiteAccount{
		ChannelID:            991,
		Platform:             PlatformNewAPI,
		BaseURL:              "https://upstream.example",
		CredentialCiphertext: ciphertext,
	}).Error)

	require.NoError(t, migratePlatformSiteAuthTypes())

	var account PlatformSiteAccount
	require.NoError(t, db.Where("channel_id = ?", 991).First(&account).Error)
	assert.Equal(t, UpstreamAuthPassword, account.AuthType)
}

func TestUpstreamChannelDatabaseCompatibility(t *testing.T) {
	tests := []struct {
		name      string
		env       string
		dbType    common.DatabaseType
		dialector func(string) gorm.Dialector
		dsn       func(*testing.T) string
	}{
		{
			name:   "sqlite",
			dbType: common.DatabaseTypeSQLite,
			dialector: func(dsn string) gorm.Dialector {
				return sqlite.Open(dsn)
			},
			dsn: func(t *testing.T) string {
				t.Helper()
				return filepath.Join(t.TempDir(), "upstream-compatibility.db")
			},
		},
		{
			name:   "mysql",
			env:    "TEST_MYSQL_DSN",
			dbType: common.DatabaseTypeMySQL,
			dialector: func(dsn string) gorm.Dialector {
				return mysql.Open(dsn)
			},
		},
		{
			name:   "postgres",
			env:    "TEST_POSTGRES_DSN",
			dbType: common.DatabaseTypePostgreSQL,
			dialector: func(dsn string) gorm.Dialector {
				return postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true})
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dsn := ""
			if test.dsn != nil {
				dsn = test.dsn(t)
			} else {
				dsn = strings.TrimSpace(os.Getenv(test.env))
				if dsn == "" {
					t.Skip(test.env + " is not configured")
				}
			}

			prefix := fmt.Sprintf("upstream_%d_", time.Now().UnixNano())
			db, err := gorm.Open(test.dialector(dsn), &gorm.Config{
				NamingStrategy: schema.NamingStrategy{TablePrefix: prefix},
			})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { _ = sqlDB.Close() })
			t.Cleanup(func() {
				_ = db.Migrator().DropTable(
					&PlatformSiteUsageCostWindow{},
					&PlatformSiteUsageCost{},
					&UpstreamKeyAbility{},
					&UpstreamKey{},
					&PlatformSiteAccount{},
					&ChannelKey{},
					&RoutingKeyHealth{},
					&RoutingKey{},
					&Ability{},
					&Channel{},
					&Option{},
				)
			})

			previousDB := DB
			previousMainType := common.MainDatabaseType()
			previousLogType := common.LogDatabaseType()
			previousLogDB := LOG_DB
			logDSN := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(test.name+"-"+t.Name(), "/", "_"))
			logDB, err := gorm.Open(sqlite.Open(logDSN), &gorm.Config{})
			require.NoError(t, err)
			require.NoError(t, logDB.AutoMigrate(&Log{}))
			LOG_DB = logDB
			DB = db
			common.SetDatabaseTypes(test.dbType, common.DatabaseTypeSQLite)
			initCol()
			t.Cleanup(func() {
				DB = previousDB
				LOG_DB = previousLogDB
				common.SetDatabaseTypes(previousMainType, previousLogType)
				initCol()
				if sqlDB, closeErr := logDB.DB(); closeErr == nil {
					_ = sqlDB.Close()
				}
			})

			require.NoError(t, db.Table(prefix+"channels").AutoMigrate(&upstreamCompatibilityLegacyChannel{}))
			require.NoError(t, db.Table(prefix+"channels").Create(&upstreamCompatibilityLegacyChannel{
				Id:     41,
				Name:   "legacy channel",
				Key:    "legacy-key",
				Models: "gpt-legacy",
				Group:  "default",
				Status: common.ChannelStatusEnabled,
			}).Error)
			require.NoError(t, db.Table(prefix+"upstream_keys").AutoMigrate(&upstreamCompatibilityLegacyUpstreamKey{}))
			require.NoError(t, db.Table(prefix+"upstream_keys").Create(&upstreamCompatibilityLegacyUpstreamKey{
				UpstreamChannelID:  41,
				ExternalKeyID:      "legacy-external",
				CredentialEnvelope: "legacy-envelope",
			}).Error)

			for range 2 {
				require.NoError(t, archiveIncompatibleUpstreamKeysTable())
				require.NoError(t, db.AutoMigrate(
					&Channel{},
					&RoutingKey{},
					&ChannelKey{},
					&RoutingKeyHealth{},
					&PlatformSiteAccount{},
					&PlatformSiteUsageCost{},
					&PlatformSiteUsageCostWindow{},
					&UpstreamKey{},
					&UpstreamKeyAbility{},
					&Ability{},
					&Option{},
				))
				require.NoError(t, migrateUpstreamChannelDefaults())
			}
			assert.True(t, db.Migrator().HasColumn(&UpstreamKey{}, "LastUsedAt"))
			assert.True(t, db.Migrator().HasTable(&RoutingKeyHealth{}))
			assert.True(t, db.Migrator().HasTable(&PlatformSiteUsageCost{}))
			assert.True(t, db.Migrator().HasTable(&PlatformSiteUsageCostWindow{}))

			var migratedLegacy Channel
			require.NoError(t, db.First(&migratedLegacy, "id = ?", 41).Error)
			assert.Equal(t, UpstreamKindKeyChannel, migratedLegacy.UpstreamKind)
			assert.Equal(t, 1.0, migratedLegacy.ConversionRatio)
			require.NoError(t, migrateRoutingKeys())
			require.NoError(t, migrateRoutingKeys())
			require.NoError(t, db.First(&migratedLegacy, "id = ?", 41).Error)
			assert.Empty(t, migratedLegacy.Key)
			legacyChannelKeys, err := LoadChannelKeys(db, 41, true)
			require.NoError(t, err)
			require.Len(t, legacyChannelKeys, 1)
			assert.Equal(t, "legacy-key", legacyChannelKeys[0].Secret)
			assert.NotZero(t, legacyChannelKeys[0].RoutingKeyID)

			tables, err := db.Migrator().GetTables()
			require.NoError(t, err)
			archivedTables := make([]string, 0, 1)
			for _, table := range tables {
				if strings.HasPrefix(table, prefix+"upstream_keys_legacy_") {
					archivedTables = append(archivedTables, table)
				}
			}
			require.Len(t, archivedTables, 1)
			t.Cleanup(func() { _ = db.Migrator().DropTable(archivedTables[0]) })
			var archivedCount int64
			require.NoError(t, db.Table(archivedTables[0]).Count(&archivedCount).Error)
			assert.EqualValues(t, 1, archivedCount)

			var currentKeyCount int64
			require.NoError(t, db.Model(&UpstreamKey{}).Count(&currentKeyCount).Error)
			assert.Zero(t, currentKeyCount)

			priority := int64(9)
			channel := &Channel{
				Name:         "parent-site",
				Key:          "parent-placeholder",
				Group:        "default",
				Status:       common.ChannelStatusEnabled,
				Priority:     &priority,
				UpstreamKind: UpstreamKindPlatformSite,
			}
			require.NoError(t, db.Create(channel).Error)
			require.NoError(t, UpsertPlatformSiteUsageCost(PlatformSiteUsageCost{
				RequestID: "cost-compatibility-request",
				ChannelID: channel.Id,
				Cost:      125,
				Source:    PlatformSiteUsageCostSourceEstimated,
				UpdatedAt: 1000,
			}))
			require.NoError(t, UpsertPlatformSiteUsageCost(PlatformSiteUsageCost{
				RequestID:         "cost-compatibility-request",
				ChannelID:         channel.Id,
				UpstreamRequestID: "upstream-cost-request",
				Cost:              100,
				Source:            PlatformSiteUsageCostSourceUpstream,
				UpdatedAt:         1100,
			}))
			cost, err := FindPlatformSiteUsageCost("cost-compatibility-request")
			require.NoError(t, err)
			require.NotNil(t, cost)
			assert.Equal(t, int64(100), cost.Cost)
			assert.Equal(t, PlatformSiteUsageCostSourceUpstream, cost.Source)
			require.NoError(t, SavePlatformSiteUsageCostWindow(
				&PlatformSiteUsageCostWindow{ChannelID: channel.Id, WindowStart: 900},
				1000,
				300,
			))
			dueWindows, err := ListDuePlatformSiteUsageCostWindows(channel.Id, 1300, 10)
			require.NoError(t, err)
			require.Len(t, dueWindows, 1)
			require.NoError(t, db.AutoMigrate(&PlatformSiteUsageCost{}, &PlatformSiteUsageCostWindow{}))
			require.NoError(t, db.AutoMigrate(&PlatformSiteUsageCost{}, &PlatformSiteUsageCostWindow{}))
			var preservedCost PlatformSiteUsageCost
			require.NoError(t, db.Where("request_id = ?", "cost-compatibility-request").Take(&preservedCost).Error)
			assert.Equal(t, int64(100), preservedCost.Cost)
			require.NoError(t, logDB.Create(&Log{
				Type:      LogTypeConsume,
				RequestId: "cost-compatibility-request",
				ChannelId: channel.Id,
				CreatedAt: 950,
			}).Error)
			logs, err := ListPlatformSiteUsageCostLogs(channel.Id, 900, 1200)
			require.NoError(t, err)
			require.Len(t, logs, 1)
			require.NoError(t, AttachPlatformSiteUsageCosts([]*Log{&logs[0]}))
			adminLogs := []*Log{{Other: logs[0].Other}}
			FormatRootLogs(adminLogs)
			assert.Contains(t, adminLogs[0].Other, `"upstream_cost":100`)
			FormatAdminLogs(adminLogs)
			assert.NotContains(t, adminLogs[0].Other, "upstream_cost")
			userLogs := []*Log{{Other: logs[0].Other}}
			formatUserLogs(userLogs, 0)
			assert.NotContains(t, userLogs[0].Other, "upstream_cost")

			account := &PlatformSiteAccount{
				ChannelID:       channel.Id,
				Platform:        PlatformNewAPI,
				BaseURL:         "https://upstream.example",
				AuthType:        UpstreamAuthAccessToken,
				ConversionRatio: 0.1,
			}
			require.NoError(t, db.Create(account).Error)
			secret, err := EncryptPlatformSiteCredential(PlatformSiteCredential{AccessToken: "fixture-db-compatibility-secret"})
			require.NoError(t, err)
			remaining := int64(100)
			key := &UpstreamKey{
				ChannelID:        channel.Id,
				ExternalID:       "external-1",
				Name:             "child-searchable",
				SecretCiphertext: secret,
				Models:           "gpt-4o-mini",
				KeyPriority:      3,
				ConversionRatio:  0.1,
				Weight:           1900,
				RemainQuota:      &remaining,
				Status:           UpstreamKeyStatusEnabled,
			}
			require.NoError(t, db.Create(key).Error)
			require.NoError(t, migrateRoutingKeys())
			var routedPlatformKey UpstreamKey
			require.NoError(t, db.First(&routedPlatformKey, key.ID).Error)
			require.NotZero(t, routedPlatformKey.RoutingKeyID)
			platformRoutingKeyID := routedPlatformKey.RoutingKeyID
			require.NoError(t, migrateRoutingKeys())
			require.NoError(t, db.First(&routedPlatformKey, key.ID).Error)
			assert.Equal(t, platformRoutingKeyID, routedPlatformKey.RoutingKeyID)
			require.NoError(t, UpdateUpstreamKeyLastUsed(key.ID, 1_800_000_000))
			var keyWithLastUsed UpstreamKey
			require.NoError(t, db.First(&keyWithLastUsed, key.ID).Error)
			assert.EqualValues(t, 1_800_000_000, keyWithLastUsed.LastUsedAt)
			require.NoError(t, db.Create(&UpstreamKeyAbility{
				UpstreamKeyID: key.ID,
				Group:         "default",
				Model:         "gpt-4o-mini",
				Enabled:       true,
			}).Error)

			duplicateKey := *key
			duplicateKey.ID = 0
			assert.Error(t, db.Create(&duplicateKey).Error)
			assert.Error(t, db.Create(&UpstreamKeyAbility{
				UpstreamKeyID: key.ID,
				Group:         "default",
				Model:         "gpt-4o-mini",
				Enabled:       true,
			}).Error)

			found, err := SearchChannels("child-searchable", "default", "gpt-4o-mini", true)
			require.NoError(t, err)
			require.Len(t, found, 1)
			assert.Equal(t, channel.Id, found[0].Id)

			wildcardFound, err := SearchChannels(
				"child-searchable",
				"default",
				"GPT-*",
				true,
			)
			require.NoError(t, err)
			require.Len(t, wildcardFound, 1)
			assert.Equal(t, channel.Id, wildcardFound[0].Id)

			missingGroup, err := SearchChannels("child-searchable", "vip", "gpt-4o-mini", true)
			require.NoError(t, err)
			assert.Empty(t, missingGroup)

			// 父渠道汇总了不同子密钥的模型。恢复任务只能使用当前密钥允许且分组匹配的模型。
			require.NoError(t, db.Model(account).Update("sync_status", UpstreamSiteSyncSuccess).Error)
			require.NoError(t, db.Model(channel).Updates(map[string]any{
				"models": "seedance2.0-930,gpt-4o-mini", "test_model": "seedance2.0-930",
				"model_mapping": `{"alias":"gpt-4o-mini"}`,
			}).Error)
			require.NoError(t, db.Model(key).Updates(map[string]any{
				"models": "restricted,vip-only,gpt-4o-mini", "models_synced": true,
				"allowed_models": `["vip-only","gpt-4o-mini"]`,
			}).Error)
			require.NoError(t, db.Create(&[]UpstreamKeyAbility{
				{UpstreamKeyID: key.ID, Group: "default", Model: "restricted", Enabled: true},
				{UpstreamKeyID: key.ID, Group: "vip", Model: "vip-only", Enabled: true},
			}).Error)
			now := time.Now()
			for range routingKeyHealthWindowSize {
				require.NoError(t, RecordRoutingKeyHealthSample(platformRoutingKeyID, channel.Id, RoutingKeySourcePlatformSite, false, 10, now.Unix()))
			}
			candidates, err := ListDueRoutingKeyRecoveryCandidates(now)
			require.NoError(t, err)
			require.Len(t, candidates, 1)
			candidate := candidates[0]
			require.Equal(t, platformRoutingKeyID, candidate.RoutingKeyID)
			models, err := candidate.TestModels("default")
			require.NoError(t, err)
			require.Equal(t, []string{"gpt-4o-mini"}, models)
			selected, err := GetRoutingKeyForRecoveryTest(candidate.Channel, candidate.RoutingKeyID, "default", models[0], now)
			require.NoError(t, err)
			assert.Equal(t, key.ID, selected.UpstreamKeyID)
			_, err = GetRoutingKeyForRecoveryTest(candidate.Channel, candidate.RoutingKeyID, "default", "seedance2.0-930", now)
			require.ErrorContains(t, err, "does not support the test model")
			candidate.Channel.TestModel = common.GetPointer("alias")
			models, err = candidate.TestModels("default")
			require.NoError(t, err)
			assert.Equal(t, []string{"alias", "gpt-4o-mini"}, models)
			models, err = candidate.TestModels("vip")
			require.NoError(t, err)
			assert.Equal(t, []string{"vip-only"}, models)
			models, err = candidate.TestModels("other")
			require.NoError(t, err)
			assert.Empty(t, models)

			for range routingKeyHealthWindowSize {
				require.NoError(t, RecordRoutingKeyHealthSample(platformRoutingKeyID, channel.Id, RoutingKeySourcePlatformSite, true, 120, now.Unix()))
			}
			require.NoError(t, db.Model(&RoutingKeyHealth{}).Where("routing_key_id = ?", platformRoutingKeyID).
				Updates(map[string]any{"recovery_phase": RoutingKeyRecoveryPhaseProbing, "recovery_next_test_at": now.Add(time.Minute).Unix()}).Error)
			candidates, err = ListDueRoutingKeyRecoveryCandidates(now)
			require.NoError(t, err)
			assert.Empty(t, candidates)
			assert.Empty(t, GetRoutingKeyRecoveryState(platformRoutingKeyID))

			t.Run("跨渠道零优先级密钥按权重共用一个重试档位", func(t *testing.T) {
				migratedLegacy.Models = "gpt-4o-mini"
				migratedLegacy.Priority = common.GetPointer(int64(-1))
				require.NoError(t, db.Model(&migratedLegacy).Updates(map[string]any{
					"models": migratedLegacy.Models, "priority": migratedLegacy.Priority,
				}).Error)
				require.NoError(t, migratedLegacy.AddAbilities(db))
				migratedLegacy.KeyPriority = 99
				negative, err := createChannelKey(db, &migratedLegacy, "second-legacy-key", 1, common.ChannelStatusEnabled, "", 0)
				require.NoError(t, err)
				require.NotNil(t, negative)

				// 高优先级渠道里的零优先级密钥权重为零，应与普通渠道的零优先级密钥同档。
				zero := &UpstreamKey{
					ChannelID:        channel.Id,
					ExternalID:       "zero-priority",
					SecretCiphertext: secret,
					Status:           UpstreamKeyStatusEnabled,
					Models:           migratedLegacy.Models,
					ModelsSynced:     true,
					KeyPriority:      0,
					ConversionRatio:  2,
				}
				require.NoError(t, db.Create(zero).Error)
				for retry, want := range []struct {
					keyID    uint
					priority int64
				}{
					{platformRoutingKeyID, 903},
					{legacyChannelKeys[0].RoutingKeyID, 0},
					{negative.RoutingKeyID, -1},
				} {
					selected, err := GetChannel("default", migratedLegacy.Models, retry, nil)
					require.NoError(t, err)
					require.NotNil(t, selected)
					require.NotNil(t, selected.SelectedRoutingKey)
					assert.Equal(t, want.keyID, selected.SelectedRoutingKey.KeyID)
					assert.Equal(t, want.priority, selected.SelectedRoutingKey.EffectivePriority)
				}
				exhausted, err := GetChannel("default", migratedLegacy.Models, 3, nil)
				require.NoError(t, err)
				assert.Nil(t, exhausted)
			})

			require.NoError(t, DeleteUpstreamData(db, []int{channel.Id}))
			var accountCount int64
			require.NoError(t, db.Model(&PlatformSiteAccount{}).Where("channel_id = ?", channel.Id).Count(&accountCount).Error)
			assert.Zero(t, accountCount)
			var keyCount int64
			require.NoError(t, db.Model(&UpstreamKey{}).Where("channel_id = ?", channel.Id).Count(&keyCount).Error)
			assert.Zero(t, keyCount)
			var abilityCount int64
			require.NoError(t, db.Model(&UpstreamKeyAbility{}).Where("upstream_key_id = ?", key.ID).Count(&abilityCount).Error)
			assert.Zero(t, abilityCount)
			require.NoError(t, (&Channel{Id: 41}).Delete())
			var legacyRoutingCount int64
			require.NoError(t, db.Model(&RoutingKey{}).Where("channel_id = ?", 41).Count(&legacyRoutingCount).Error)
			assert.Zero(t, legacyRoutingCount)
			var legacyChannelKeyCount int64
			require.NoError(t, db.Model(&ChannelKey{}).Where("channel_id = ?", 41).Count(&legacyChannelKeyCount).Error)
			assert.Zero(t, legacyChannelKeyCount)
		})
	}
}

func TestUpstreamKeyIsRoutable(t *testing.T) {
	now := time.Unix(1_000, 0)
	remaining := int64(100)
	key := UpstreamKey{
		Status:       UpstreamKeyStatusEnabled,
		ModelsSynced: true,
		Models:       "gpt-test",
		RemainQuota:  &remaining,
		ExpiresAt:    ptrTime(now.Add(time.Minute)),
	}
	assert.True(t, key.IsRoutable(now))

	key.ExpiresAt = ptrTime(now)
	assert.False(t, key.IsRoutable(now))

	key.ExpiresAt = nil
	remaining = 0
	assert.False(t, key.IsRoutable(now))

	remaining = 100
	key.MissingSince = now.Unix()
	assert.False(t, key.IsRoutable(now))
}

func TestGetRoutableUpstreamKeyByIDLoadsSecretAndFiltersModels(t *testing.T) {
	previousDB := DB
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "upstream-key-by-id-test-secret"
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{},
		&RoutingKey{},
		&PlatformSiteAccount{},
		&UpstreamKey{},
		&UpstreamKeyAbility{},
	))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.CryptoSecret = previousSecret
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	channel := &Channel{
		Id:           701,
		Name:         "platform-site",
		Status:       common.ChannelStatusEnabled,
		UpstreamKind: UpstreamKindPlatformSite,
		Group:        "default",
	}
	require.NoError(t, db.Create(channel).Error)
	require.NoError(t, db.Create(&PlatformSiteAccount{
		ChannelID:  channel.Id,
		Platform:   PlatformNewAPI,
		BaseURL:    "https://upstream.example",
		AuthType:   UpstreamAuthAccessToken,
		SyncStatus: UpstreamSiteSyncSuccess,
	}).Error)
	secret, err := EncryptPlatformSiteCredential(PlatformSiteCredential{AccessToken: "sk-routable"})
	require.NoError(t, err)
	remaining := int64(100)
	key := &UpstreamKey{
		ChannelID:        channel.Id,
		ExternalID:       "external-routable",
		SecretCiphertext: secret,
		Models:           "gpt-allowed",
		KeyPriority:      3,
		ConversionRatio:  0.2,
		Weight:           1800,
		RemainQuota:      &remaining,
		Status:           UpstreamKeyStatusEnabled,
		ModelsSynced:     true,
	}
	require.NoError(t, db.Create(key).Error)
	require.NoError(t, db.Create(&UpstreamKeyAbility{
		UpstreamKeyID: key.ID,
		Group:         "default",
		Model:         "gpt-allowed",
		Enabled:       true,
	}).Error)

	selected, err := GetRoutableUpstreamKeyByID(channel.Id, key.ID, "default", "gpt-allowed", time.Now())
	require.NoError(t, err)
	assert.Equal(t, key.ID, selected.ID)
	assert.Equal(t, "sk-routable", selected.Secret)

	require.NoError(t, db.Model(&PlatformSiteAccount{}).
		Where("channel_id = ?", channel.Id).
		Updates(map[string]any{
			"sync_status":  UpstreamSiteSyncFailed,
			"last_sync_at": int64(1_700_000_000),
			"disabled_at":  int64(1_700_000_001),
		}).Error)
	selected, err = GetRoutableUpstreamKeyByID(channel.Id, key.ID, "default", "gpt-allowed", time.Now())
	require.NoError(t, err)
	assert.Equal(t, key.ID, selected.ID)

	require.NoError(t, db.Model(&PlatformSiteAccount{}).
		Where("channel_id = ?", channel.Id).
		Updates(map[string]any{
			"sync_status":  UpstreamSiteSyncRunning,
			"last_sync_at": int64(1_700_000_000),
		}).Error)
	selected, err = GetRoutableUpstreamKeyByID(channel.Id, key.ID, "default", "gpt-allowed", time.Now())
	require.NoError(t, err)
	assert.Equal(t, key.ID, selected.ID)

	require.NoError(t, db.Model(&PlatformSiteAccount{}).
		Where("channel_id = ?", channel.Id).
		Updates(map[string]any{
			"sync_status":  UpstreamSiteSyncFailed,
			"last_sync_at": int64(0),
		}).Error)
	_, err = GetRoutableUpstreamKeyByID(channel.Id, key.ID, "default", "gpt-allowed", time.Now())
	require.Error(t, err)

	require.NoError(t, db.Model(&PlatformSiteAccount{}).
		Where("channel_id = ?", channel.Id).
		Updates(map[string]any{
			"sync_status":  UpstreamSiteSyncSuccess,
			"last_sync_at": int64(0),
			"disabled_at":  int64(1_700_000_001),
		}).Error)

	require.NoError(t, db.Model(&Channel{}).
		Where("id = ?", channel.Id).
		Update("status", common.ChannelStatusManuallyDisabled).Error)
	_, err = GetRoutableUpstreamKeyByID(channel.Id, key.ID, "default", "gpt-allowed", time.Now())
	require.Error(t, err)
	require.NoError(t, db.Model(&Channel{}).
		Where("id = ?", channel.Id).
		Update("status", common.ChannelStatusEnabled).Error)

	_, err = GetRoutableUpstreamKeyByID(channel.Id, key.ID, "default", "gpt-blocked", time.Now())
	require.Error(t, err)

	_, err = GetRoutableUpstreamKeyByID(channel.Id+1, key.ID, "default", "gpt-allowed", time.Now())
	require.Error(t, err)
}

func TestGetActivePlatformSiteChannelsReusesLastSuccessfulSnapshot(t *testing.T) {
	previousDB := DB
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Channel{}, &PlatformSiteAccount{}))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	channels := []Channel{
		{Id: 801, Name: "success", UpstreamKind: UpstreamKindPlatformSite, Status: common.ChannelStatusEnabled, Group: "default"},
		{Id: 802, Name: "failed-with-snapshot", UpstreamKind: UpstreamKindPlatformSite, Status: common.ChannelStatusEnabled, Group: "default"},
		{Id: 803, Name: "running-with-snapshot", UpstreamKind: UpstreamKindPlatformSite, Status: common.ChannelStatusEnabled, Group: "default"},
		{Id: 804, Name: "failed-empty", UpstreamKind: UpstreamKindPlatformSite, Status: common.ChannelStatusEnabled, Group: "default"},
		{Id: 805, Name: "disabled-parent", UpstreamKind: UpstreamKindPlatformSite, Status: common.ChannelStatusManuallyDisabled, Group: "default"},
	}
	require.NoError(t, db.Create(&channels).Error)
	require.NoError(t, db.Create(&[]PlatformSiteAccount{
		{ChannelID: 801, SyncStatus: UpstreamSiteSyncSuccess},
		{ChannelID: 802, SyncStatus: UpstreamSiteSyncFailed, LastSyncAt: 1_700_000_000, DisabledAt: 1_700_000_001},
		{ChannelID: 803, SyncStatus: UpstreamSiteSyncRunning, LastSyncAt: 1_700_000_000},
		{ChannelID: 804, SyncStatus: UpstreamSiteSyncFailed},
		{ChannelID: 805, SyncStatus: UpstreamSiteSyncSuccess},
	}).Error)

	active, err := getActivePlatformSiteChannels("default")
	require.NoError(t, err)
	ids := make([]int, 0, len(active))
	for _, channel := range active {
		ids = append(ids, channel.Id)
	}
	assert.ElementsMatch(t, []int{801, 802, 803}, ids)
}

func TestRoutingKeyPriority(t *testing.T) {
	for _, tt := range []struct {
		channel, key, effective int64
	}{
		{100, 0, 0},
		{0, 0, 0},
		{-1, 0, 0},
		{10, 1, 1001},
		{0, 99, 99},
		{-1, 99, -1},
	} {
		t.Run(fmt.Sprintf("渠道%d_密钥%d", tt.channel, tt.key), func(t *testing.T) {
			channel := &Channel{Priority: &tt.channel}
			for _, selected := range []*RoutingKeySelection{
				channelKeySelection(channel, &ChannelKey{KeyPriority: tt.key}),
				upstreamKeySelection(channel, &UpstreamKey{KeyPriority: tt.key}),
			} {
				assert.Equal(t, tt.key, selected.KeyPriority, selected.Source)
				assert.Equal(t, tt.effective, selected.EffectivePriority, selected.Source)
			}
		})
	}
}

func TestSelectChannelByUpstreamKeyMergesParentsAndFiltersChildren(t *testing.T) {
	previousDB := DB
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "upstream-routing-test-secret"
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{},
		&Ability{},
		&RoutingKey{},
		&PlatformSiteAccount{},
		&UpstreamKey{},
		&UpstreamKeyAbility{},
	))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.CryptoSecret = previousSecret
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	priority := int64(5)
	channels := []*Channel{
		{
			Id:           101,
			Name:         "site-a",
			Status:       common.ChannelStatusEnabled,
			UpstreamKind: UpstreamKindPlatformSite,
			Models:       "gpt-4o",
			Group:        "default",
			Priority:     &priority,
		},
		{
			Id:           102,
			Name:         "site-b",
			Status:       common.ChannelStatusEnabled,
			UpstreamKind: UpstreamKindPlatformSite,
			Models:       "gpt-4o",
			Group:        "default",
			Priority:     &priority,
		},
	}
	require.NoError(t, db.Create(&channels).Error)
	require.NoError(t, db.Create(&[]PlatformSiteAccount{
		{
			ChannelID:  101,
			SyncStatus: UpstreamSiteSyncSuccess,
		},
		{
			ChannelID:  102,
			SyncStatus: UpstreamSiteSyncSuccess,
		},
	}).Error)

	secretA, err := EncryptPlatformSiteCredential(PlatformSiteCredential{AccessToken: "sk-a"})
	require.NoError(t, err)
	secretB, err := EncryptPlatformSiteCredential(PlatformSiteCredential{AccessToken: "sk-b"})
	require.NoError(t, err)
	remaining := int64(100)
	keys := []UpstreamKey{
		{
			ChannelID:        101,
			ExternalID:       "a",
			SecretCiphertext: secretA,
			Models:           "gpt-4o",
			KeyPriority:      1,
			ConversionRatio:  0.1,
			Weight:           1900,
			RemainQuota:      &remaining,
			Status:           UpstreamKeyStatusEnabled,
			ModelsSynced:     true,
		},
		{
			ChannelID:        102,
			ExternalID:       "b",
			SecretCiphertext: secretB,
			Models:           "claude-3-7-sonnet",
			KeyPriority:      9,
			ConversionRatio:  1,
			Weight:           1000,
			RemainQuota:      &remaining,
			Status:           UpstreamKeyStatusEnabled,
			ModelsSynced:     true,
		},
	}
	require.NoError(t, db.Create(&keys).Error)
	require.NoError(t, db.Create(&UpstreamKeyAbility{
		UpstreamKeyID: keys[0].ID,
		Group:         "default",
		Model:         "gpt-4o",
		Enabled:       true,
	}).Error)
	require.NoError(t, db.Create(&UpstreamKeyAbility{
		UpstreamKeyID: keys[1].ID,
		Group:         "default",
		Model:         "claude-3-7-sonnet",
		Enabled:       true,
	}).Error)

	selected := selectChannelByUpstreamKey(channels, "default", "gpt-4o")
	require.NotNil(t, selected)
	require.NotNil(t, selected.SelectedUpstreamKey)
	assert.Equal(t, uint(keys[0].ID), selected.SelectedUpstreamKey.ID)
	assert.Equal(t, "sk-a", selected.SelectedUpstreamKey.Secret)
}

func TestPlatformSiteRoutingUsesModelMappingWithChildAbilities(t *testing.T) {
	previousDB := DB
	previousSecret := common.CryptoSecret
	previousMemoryCacheEnabled := common.MemoryCacheEnabled
	previousGroup2Model2Channels := group2model2channels
	previousChannelsIDM := channelsIDM
	previousAdvancedCustomConfig := channel2advancedCustomConfig
	common.CryptoSecret = "upstream-routing-model-mapping-test-secret"
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{},
		&Ability{},
		&RoutingKey{},
		&PlatformSiteAccount{},
		&UpstreamKey{},
		&UpstreamKeyAbility{},
	))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.CryptoSecret = previousSecret
		common.MemoryCacheEnabled = previousMemoryCacheEnabled
		channelSyncLock.Lock()
		group2model2channels = previousGroup2Model2Channels
		channelsIDM = previousChannelsIDM
		channel2advancedCustomConfig = previousAdvancedCustomConfig
		channelSyncLock.Unlock()
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	mappingBytes, err := common.Marshal(map[string]string{"alias-model": "gpt-real"})
	require.NoError(t, err)
	mapping := string(mappingBytes)
	priority := int64(7)
	channel := &Channel{
		Id:           401,
		Name:         "mapped-platform",
		Status:       common.ChannelStatusEnabled,
		UpstreamKind: UpstreamKindPlatformSite,
		Models:       "gpt-real",
		Group:        "default",
		Priority:     &priority,
		ModelMapping: &mapping,
	}
	require.NoError(t, db.Create(channel).Error)
	require.NoError(t, db.Create(&PlatformSiteAccount{
		ChannelID:  channel.Id,
		Platform:   PlatformNewAPI,
		BaseURL:    "https://upstream.example",
		AuthType:   UpstreamAuthAccessToken,
		SyncStatus: UpstreamSiteSyncSuccess,
	}).Error)
	secret, err := EncryptPlatformSiteCredential(PlatformSiteCredential{AccessToken: "sk-real"})
	require.NoError(t, err)
	remaining := int64(100)
	key := &UpstreamKey{
		ChannelID:        channel.Id,
		ExternalID:       "mapped-key",
		SecretCiphertext: secret,
		Models:           "gpt-real",
		KeyPriority:      2,
		ConversionRatio:  0.1,
		Weight:           1900,
		RemainQuota:      &remaining,
		Status:           UpstreamKeyStatusEnabled,
		ModelsSynced:     true,
	}
	require.NoError(t, db.Create(key).Error)
	require.NoError(t, db.Create(&UpstreamKeyAbility{
		UpstreamKeyID: key.ID,
		Model:         "gpt-real",
		Enabled:       true,
	}).Error)

	selected := selectChannelByUpstreamKey([]*Channel{channel}, "default", "alias-model")
	require.NotNil(t, selected)
	require.NotNil(t, selected.SelectedUpstreamKey)
	assert.Equal(t, key.ID, selected.SelectedUpstreamKey.ID)
	assert.Equal(t, "sk-real", selected.SelectedUpstreamKey.Secret)

	common.MemoryCacheEnabled = false
	assert.True(t, IsChannelEnabledForGroupModel("default", "alias-model", channel.Id))
	assert.False(t, IsChannelEnabledForGroupModel("default", "blocked-model", channel.Id))

	require.NoError(t, db.Model(key).Update("key_priority", 0).Error)
	common.MemoryCacheEnabled = true
	InitChannelCache()
	cached, err := GetRandomSatisfiedChannel("default", "alias-model", 0, nil)
	require.NoError(t, err)
	require.NotNil(t, cached)
	require.NotNil(t, cached.SelectedUpstreamKey)
	assert.Equal(t, channel.Id, cached.Id)
	assert.Equal(t, key.ID, cached.SelectedUpstreamKey.ID)
	require.NotNil(t, cached.SelectedRoutingKey)
	assert.Zero(t, cached.SelectedRoutingKey.EffectivePriority)

	assert.Contains(t, GetGroupEnabledModels("default"), "alias-model")
}

func TestSelectRoutableUpstreamKeyForPlatformSiteLoadsRealChildKey(t *testing.T) {
	previousDB := DB
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "upstream-routing-test-selection-secret"
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{},
		&RoutingKey{},
		&PlatformSiteAccount{},
		&UpstreamKey{},
		&UpstreamKeyAbility{},
	))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.CryptoSecret = previousSecret
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	channel := &Channel{
		Id:           455,
		Name:         "test-platform",
		Status:       common.ChannelStatusEnabled,
		UpstreamKind: UpstreamKindPlatformSite,
		Group:        "default",
	}
	require.NoError(t, db.Create(channel).Error)
	require.NoError(t, db.Create(&PlatformSiteAccount{
		ChannelID:  channel.Id,
		Platform:   PlatformNewAPI,
		SyncStatus: UpstreamSiteSyncFailed,
		LastSyncAt: 123,
	}).Error)

	secret, err := EncryptPlatformSiteCredential(PlatformSiteCredential{AccessToken: "sk-real-child"})
	require.NoError(t, err)
	remaining := int64(100)
	key := &UpstreamKey{
		ChannelID:        channel.Id,
		ExternalID:       "child-1",
		SecretCiphertext: secret,
		Models:           "gpt-5.5",
		ModelsSynced:     true,
		KeyPriority:      2,
		ConversionRatio:  0.1,
		Weight:           1900,
		RemainQuota:      &remaining,
		Status:           UpstreamKeyStatusEnabled,
	}
	require.NoError(t, db.Create(key).Error)
	require.NoError(t, db.Create(&UpstreamKeyAbility{
		UpstreamKeyID: key.ID,
		Model:         "gpt-5.5",
		Enabled:       true,
	}).Error)

	selected := SelectRoutableUpstreamKey(channel, "default", "gpt-5.5")
	require.NotNil(t, selected)
	require.NotNil(t, selected.SelectedUpstreamKey)
	assert.Equal(t, key.ID, selected.SelectedUpstreamKey.ID)
	assert.Equal(t, "sk-real-child", selected.SelectedUpstreamKey.Secret)
}

func TestSelectRoutableUpstreamKeyReturnsNilWhenModelDoesNotMatch(t *testing.T) {
	previousDB := DB
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "upstream-routing-model-filter-secret"
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{},
		&RoutingKey{},
		&PlatformSiteAccount{},
		&UpstreamKey{},
		&UpstreamKeyAbility{},
	))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.CryptoSecret = previousSecret
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	channel := &Channel{
		Id:           456,
		Name:         "model-filter-platform",
		Status:       common.ChannelStatusEnabled,
		UpstreamKind: UpstreamKindPlatformSite,
		Group:        "default",
	}
	require.NoError(t, db.Create(channel).Error)
	require.NoError(t, db.Create(&PlatformSiteAccount{
		ChannelID:  channel.Id,
		Platform:   PlatformNewAPI,
		SyncStatus: UpstreamSiteSyncSuccess,
	}).Error)

	secret, err := EncryptPlatformSiteCredential(PlatformSiteCredential{AccessToken: "sk-model-child"})
	require.NoError(t, err)
	require.NoError(t, db.Create(&UpstreamKey{
		ChannelID:        channel.Id,
		ExternalID:       "child-2",
		SecretCiphertext: secret,
		Models:           "gpt-4o",
		ModelsSynced:     true,
		Status:           UpstreamKeyStatusEnabled,
	}).Error)

	assert.Nil(t, SelectRoutableUpstreamKey(channel, "default", "gpt-5.5"))
}

func TestSelectChannelByUpstreamKeyMergesOfficialKeyChannelWithPlatformKey(t *testing.T) {
	previousDB := DB
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "upstream-routing-official-key-test-secret"
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{},
		&Ability{},
		&RoutingKey{},
		&ChannelKey{},
		&PlatformSiteAccount{},
		&UpstreamKey{},
		&UpstreamKeyAbility{},
	))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.CryptoSecret = previousSecret
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	priority := int64(6)
	officialKeyPriority := int64(4)
	platformKeyPriority := int64(4)
	official := &Channel{
		Id:              201,
		Name:            "official",
		Type:            1,
		Key:             "sk-official",
		Status:          common.ChannelStatusEnabled,
		UpstreamKind:    UpstreamKindKeyChannel,
		Models:          "gpt-4o",
		Group:           "default",
		Priority:        &priority,
		KeyPriority:     officialKeyPriority,
		ConversionRatio: 1,
	}
	platform := &Channel{
		Id:           202,
		Name:         "platform",
		Status:       common.ChannelStatusEnabled,
		UpstreamKind: UpstreamKindPlatformSite,
		Models:       "gpt-4o",
		Group:        "default",
		Priority:     &priority,
	}
	require.NoError(t, db.Create(official).Error)
	require.NoError(t, db.Create(platform).Error)
	require.NoError(t, db.Create(&PlatformSiteAccount{
		ChannelID:  platform.Id,
		SyncStatus: UpstreamSiteSyncSuccess,
	}).Error)

	secret, err := EncryptPlatformSiteCredential(PlatformSiteCredential{AccessToken: "sk-platform"})
	require.NoError(t, err)
	remaining := int64(100)
	require.NoError(t, db.Create(&UpstreamKey{
		ChannelID:        platform.Id,
		ExternalID:       "platform-key",
		SecretCiphertext: secret,
		Models:           "gpt-4o",
		KeyPriority:      platformKeyPriority,
		ConversionRatio:  0,
		Weight:           2000,
		RemainQuota:      &remaining,
		Status:           UpstreamKeyStatusEnabled,
		ModelsSynced:     true,
	}).Error)

	for range 10 {
		selected := selectChannelByUpstreamKey([]*Channel{official, platform}, "default", "gpt-4o")
		require.NotNil(t, selected)
		if selected.Id == official.Id {
			require.Empty(t, selected.SelectedUpstreamKey)
		} else {
			require.NotNil(t, selected.SelectedUpstreamKey)
			assert.Equal(t, "sk-platform", selected.SelectedUpstreamKey.Secret)
		}
	}
}

func TestSelectChannelByUpstreamKeyFallsBackWhenAllWeightsAreZero(t *testing.T) {
	previousDB := DB
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "upstream-routing-zero-weight-test-secret"
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{},
		&RoutingKey{},
		&ChannelKey{},
		&PlatformSiteAccount{},
		&UpstreamKey{},
	))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.CryptoSecret = previousSecret
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	priority := int64(1)
	channels := []*Channel{
		{
			Id:              301,
			Name:            "zero-a",
			Status:          common.ChannelStatusEnabled,
			UpstreamKind:    UpstreamKindKeyChannel,
			Key:             "sk-a",
			Models:          "gpt-4o",
			Group:           "default",
			Priority:        &priority,
			KeyPriority:     1,
			ConversionRatio: 2,
		},
		{
			Id:              302,
			Name:            "zero-b",
			Status:          common.ChannelStatusEnabled,
			UpstreamKind:    UpstreamKindKeyChannel,
			Key:             "sk-b",
			Models:          "gpt-4o",
			Group:           "default",
			Priority:        &priority,
			KeyPriority:     1,
			ConversionRatio: 3,
		},
	}

	for range 10 {
		selected := selectChannelByUpstreamKey(channels, "default", "gpt-4o")
		require.NotNil(t, selected)
		assert.Contains(t, []int{301, 302}, selected.Id)
	}
}

func TestPlatformSiteRoutingSelectionRepairsRelationsAndUsesMappedModels(t *testing.T) {
	previousDB := DB
	previousSecret := common.CryptoSecret
	common.CryptoSecret = "platform-routing-selection-test-secret"
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&Channel{},
		&RoutingKey{},
		&PlatformSiteAccount{},
		&UpstreamKey{},
		&UpstreamKeyAbility{},
	))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.CryptoSecret = previousSecret
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	modelMapping := `{"alias-model":"real-model"}`
	channel := &Channel{
		Id:           9101,
		Name:         "mapped-platform-site",
		Status:       common.ChannelStatusEnabled,
		UpstreamKind: UpstreamKindPlatformSite,
		Group:        "default",
		Models:       "alias-model",
		ModelMapping: &modelMapping,
	}
	require.NoError(t, db.Create(channel).Error)
	require.NoError(t, db.Create(&PlatformSiteAccount{
		ChannelID:  channel.Id,
		Platform:   PlatformNewAPI,
		BaseURL:    "https://management.example",
		SyncStatus: UpstreamSiteSyncSuccess,
	}).Error)

	secretCiphertext, err := EncryptPlatformSiteCredential(
		PlatformSiteCredential{AccessToken: "sk-platform-full"},
	)
	require.NoError(t, err)
	remaining := int64(100)
	key := &UpstreamKey{
		ID:               1001,
		ChannelID:        channel.Id,
		ExternalID:       "mapped-key",
		SecretCiphertext: secretCiphertext,
		Models:           "real-model",
		ModelsSynced:     true,
		RemainQuota:      &remaining,
		Status:           UpstreamKeyStatusEnabled,
		ConversionRatio:  1,
	}
	require.NoError(t, db.Create(key).Error)
	require.NoError(t, db.Create(&UpstreamKeyAbility{
		UpstreamKeyID: key.ID,
		Group:         "default",
		Model:         "real-model",
		Enabled:       true,
	}).Error)

	require.NoError(t, db.Create(&RoutingKey{
		ID:          3001,
		ChannelID:   channel.Id,
		Source:      RoutingKeySourcePlatformSite,
		SourceRefID: 9999,
	}).Error)
	require.NoError(t, db.Model(key).Update("routing_key_id", uint(3001)).Error)
	require.NoError(t, db.Create(&RoutingKey{
		ID:          3002,
		ChannelID:   channel.Id,
		Source:      RoutingKeySourcePlatformSite,
		SourceRefID: key.ID,
	}).Error)

	var storedKey UpstreamKey
	require.NoError(t, db.First(&storedKey, key.ID).Error)
	require.NoError(t, EnsureRoutingKeyForUpstreamKey(db, &storedKey))
	assert.Equal(t, uint(3002), storedKey.RoutingKeyID)
	var persistedKey UpstreamKey
	require.NoError(t, db.First(&persistedKey, key.ID).Error)
	assert.Equal(t, uint(3002), persistedKey.RoutingKeyID)

	byRoutingKey, err := GetRoutableKeyByID(channel, 3002, "default", "alias-model")
	require.NoError(t, err)
	assert.Equal(t, key.ID, byRoutingKey.UpstreamKeyID)
	assert.Equal(t, "sk-platform-full", byRoutingKey.Secret)

	byLegacyKeyID, err := GetRoutableKeyByID(channel, key.ID, "default", "alias-model")
	require.NoError(t, err)
	assert.Equal(t, byRoutingKey.KeyID, byLegacyKeyID.KeyID)
	assert.Equal(t, byRoutingKey.UpstreamKeyID, byLegacyKeyID.UpstreamKeyID)

	explicit, err := GetRoutableUpstreamKeyByID(channel.Id, key.ID, "default", "alias-model", time.Now())
	require.NoError(t, err)
	assert.Equal(t, "sk-platform-full", explicit.Secret)

	automatic := SelectRoutableUpstreamKey(channel, "default", "alias-model")
	require.NotNil(t, automatic)
	require.NotNil(t, automatic.SelectedUpstreamKey)
	assert.Equal(t, key.ID, automatic.SelectedUpstreamKey.ID)

	crossChannel := &Channel{
		Id:           9102,
		Name:         "other-platform-site",
		Status:       common.ChannelStatusEnabled,
		UpstreamKind: UpstreamKindPlatformSite,
		Group:        "default",
	}
	require.NoError(t, db.Create(crossChannel).Error)
	require.NoError(t, db.Create(&PlatformSiteAccount{
		ChannelID:  crossChannel.Id,
		Platform:   PlatformNewAPI,
		BaseURL:    "https://other-management.example",
		SyncStatus: UpstreamSiteSyncSuccess,
	}).Error)
	crossSecret, err := EncryptPlatformSiteCredential(
		PlatformSiteCredential{AccessToken: "sk-other"},
	)
	require.NoError(t, err)
	require.NoError(t, db.Create(&UpstreamKey{
		ID:               2001,
		ChannelID:        crossChannel.Id,
		ExternalID:       "cross-channel-key",
		SecretCiphertext: crossSecret,
		Models:           "real-model",
		ModelsSynced:     true,
		RemainQuota:      &remaining,
		Status:           UpstreamKeyStatusEnabled,
		ConversionRatio:  1,
	}).Error)

	_, err = GetRoutableKeyByID(channel, 2001, "default", "alias-model")
	require.Error(t, err)
	assert.ErrorIs(t, err, errRoutingKeySelectionUnavailable)
}

func TestPlatformSiteUsageCostUpgradesEstimateAndRetriesWindow(t *testing.T) {
	previousDB := DB
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&PlatformSiteUsageCost{}, &PlatformSiteUsageCostWindow{}))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	estimate := PlatformSiteUsageCost{
		RequestID: "request-cost-1",
		ChannelID: 42,
		Cost:      150,
		Source:    PlatformSiteUsageCostSourceEstimated,
		UpdatedAt: 1000,
	}
	require.NoError(t, UpsertPlatformSiteUsageCost(estimate))
	upstream := estimate
	upstream.Cost = 125
	upstream.Source = PlatformSiteUsageCostSourceUpstream
	upstream.UpstreamRequestID = "upstream-1"
	upstream.UpdatedAt = 1100
	require.NoError(t, UpsertPlatformSiteUsageCost(upstream))
	// 已确认的实付成本不能随后台重试或后续倍率调整而改变。
	upstream.Cost = 250
	require.NoError(t, UpsertPlatformSiteUsageCost(upstream))
	estimate.Cost = 200
	estimate.UpdatedAt = 1200
	require.NoError(t, UpsertPlatformSiteUsageCost(estimate))

	cost, err := FindPlatformSiteUsageCost("request-cost-1")
	require.NoError(t, err)
	require.NotNil(t, cost)
	assert.Equal(t, PlatformSiteUsageCostSourceUpstream, cost.Source)
	assert.Equal(t, int64(125), cost.Cost)
	assert.Equal(t, "upstream-1", cost.UpstreamRequestID)

	window := &PlatformSiteUsageCostWindow{ChannelID: 42, WindowStart: 900}
	require.NoError(t, SavePlatformSiteUsageCostWindow(window, 1000, 300))
	assert.Equal(t, 1, window.Attempts)
	assert.Equal(t, PlatformSiteUsageCostWindowRetry, window.Status)
	due, err := ListDuePlatformSiteUsageCostWindows(42, 1299, 10)
	require.NoError(t, err)
	assert.Empty(t, due)
	due, err = ListDuePlatformSiteUsageCostWindows(42, 1300, 10)
	require.NoError(t, err)
	require.Len(t, due, 1)

	require.NoError(t, SavePlatformSiteUsageCostWindow(&due[0], 1300, 300))
	latest, err := GetLatestPlatformSiteUsageCostWindow(42)
	require.NoError(t, err)
	require.NotNil(t, latest)
	assert.Equal(t, PlatformSiteUsageCostWindowRetry, latest.Status)
	assert.Equal(t, 2, latest.Attempts)

	due, err = ListDuePlatformSiteUsageCostWindows(42, 1600, 10)
	require.NoError(t, err)
	require.Len(t, due, 1)
	require.NoError(t, SavePlatformSiteUsageCostWindow(&due[0], 1600, 300))
	due, err = ListDuePlatformSiteUsageCostWindows(42, 1900, 10)
	require.NoError(t, err)
	require.Len(t, due, 1)
	require.NoError(t, SavePlatformSiteUsageCostWindow(&due[0], 1900, 0))

	latest, err = GetLatestPlatformSiteUsageCostWindow(42)
	require.NoError(t, err)
	require.NotNil(t, latest)
	assert.Equal(t, PlatformSiteUsageCostWindowComplete, latest.Status)
	assert.Equal(t, 4, latest.Attempts)

	assert.Error(t, UpsertPlatformSiteUsageCost(PlatformSiteUsageCost{
		RequestID: "negative-cost",
		ChannelID: 42,
		Cost:      -1,
		Source:    PlatformSiteUsageCostSourceEstimated,
	}))
}

func TestPlatformSiteUsageCostAccountsExcludeDisabledAccounts(t *testing.T) {
	previousDB := DB
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&PlatformSiteAccount{}))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	require.NoError(t, db.Create(&PlatformSiteAccount{
		ChannelID: 10,
		Platform:  PlatformSub2API,
		BaseURL:   "https://sub2api.example",
	}).Error)
	require.NoError(t, db.Create(&PlatformSiteAccount{
		ChannelID:  11,
		Platform:   PlatformNewAPI,
		BaseURL:    "https://newapi.example",
		DisabledAt: 100,
	}).Error)
	require.NoError(t, db.Create(&PlatformSiteAccount{
		ChannelID: 12,
		Platform:  "other",
		BaseURL:   "https://other.example",
	}).Error)

	accounts, err := ListPlatformSiteUsageCostAccounts()
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	assert.Equal(t, 10, accounts[0].ChannelID)
}

func TestGetPlatformSiteBalanceSummaryIncludesDisabledAccountsOnce(t *testing.T) {
	previousDB := DB
	previousQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500_000
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&PlatformSiteAccount{}))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		common.QuotaPerUnit = previousQuotaPerUnit
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	require.NoError(t, db.Create(&[]PlatformSiteAccount{
		{
			ChannelID:  20,
			Platform:   PlatformSub2API,
			Balance:    1.5,
			LastSyncAt: 100,
		},
		{
			ChannelID:  21,
			Platform:   PlatformNewAPI,
			Balance:    2,
			DisabledAt: 200,
			LastSyncAt: 200,
		},
		{
			ChannelID:  22,
			Platform:   PlatformNewAPI,
			Balance:    0.25,
			LastSyncAt: 300,
		},
		{
			ChannelID:  23,
			Platform:   PlatformSub2API,
			Balance:    -1,
			DisabledAt: 400,
			LastSyncAt: 400,
		},
		{
			ChannelID:  24,
			Platform:   "other",
			Balance:    100,
			LastSyncAt: 500,
		},
	}).Error)

	summary, err := GetPlatformSiteBalanceSummary()
	require.NoError(t, err)
	require.NotNil(t, summary)
	assert.Equal(t, int64(1_875_000), summary.Quota)
	assert.Equal(t, 4, summary.AccountCount)
	assert.Equal(t, int64(400), summary.LastSyncAt)
}

func TestAttachPlatformSiteUsageCostsOnlySurvivesRootFormatting(t *testing.T) {
	previousDB := DB
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&PlatformSiteUsageCost{}))
	DB = db
	t.Cleanup(func() {
		DB = previousDB
		sqlDB, closeErr := db.DB()
		if closeErr == nil {
			_ = sqlDB.Close()
		}
	})
	require.NoError(t, UpsertPlatformSiteUsageCost(PlatformSiteUsageCost{
		RequestID: "request-cost-admin",
		ChannelID: 17,
		Cost:      240,
		Source:    PlatformSiteUsageCostSourceUpstream,
	}))
	require.NoError(t, UpsertPlatformSiteUsageCost(PlatformSiteUsageCost{
		RequestID: "request-cost-error",
		ChannelID: 17,
		Cost:      0,
		Source:    PlatformSiteUsageCostSourceEstimated,
	}))

	logs := []*Log{{
		Type:      LogTypeConsume,
		RequestId: "request-cost-admin",
		ChannelId: 17,
		Other:     `{"large_id":9007199254740993,"admin_info":{"upstream_key_ratio":1.2,"upstream_cost_fallback_reason":"model_or_time_no_match","upstream_cost_fallback_status":429,"upstream_cost_fallback_code":"AUTH_SESSION_ISSUANCE_LIMIT"}}`,
	}, {
		Type:      LogTypeError,
		RequestId: "request-cost-error",
		ChannelId: 17,
	}}
	require.NoError(t, AttachPlatformSiteUsageCosts(logs))
	assert.Contains(t, logs[0].Other, `"large_id":9007199254740993`)
	assert.Contains(t, logs[1].Other, `"upstream_cost":0`)
	assert.Contains(t, logs[1].Other, `"upstream_cost_source":"estimated"`)
	adminLogs := []*Log{{Other: logs[0].Other}}
	FormatRootLogs(adminLogs)
	assert.Contains(t, adminLogs[0].Other, `"upstream_cost":240`)
	assert.Contains(t, adminLogs[0].Other, `"upstream_cost_source":"upstream"`)
	assert.NotContains(t, adminLogs[0].Other, PlatformSiteUsageCostFallbackReasonKey)
	FormatAdminLogs(adminLogs)
	assert.NotContains(t, adminLogs[0].Other, "upstream_cost")
	assert.Contains(t, adminLogs[0].Other, `"upstream_key_ratio":1.2`)

	userLogs := []*Log{{Other: logs[0].Other}}
	formatUserLogs(userLogs, 0)
	assert.NotContains(t, userLogs[0].Other, "upstream_cost")
	assert.NotContains(t, userLogs[0].Other, PlatformSiteUsageCostFallbackReasonKey)

	malformedLogs := []*Log{{
		Type:      LogTypeConsume,
		RequestId: "request-cost-admin",
		ChannelId: 17,
		Other:     "{",
	}}
	require.NoError(t, AttachPlatformSiteUsageCosts(malformedLogs))
	assert.Equal(t, "{", malformedLogs[0].Other)
}

func ptrTime(value time.Time) *time.Time {
	return &value
}

func TestAliasSelectionPerKey(t *testing.T) {
	previousDB, previousSecret, previousAliases := DB, common.CryptoSecret, currentModelAliases.Load()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "alias.db")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Channel{}, &RoutingKey{}, &ChannelKey{}, &PlatformSiteAccount{}, &UpstreamKey{}, &UpstreamKeyAbility{}, &RoutingKeyHealth{}))
	DB = db
	common.CryptoSecret = common.GetUUID()
	t.Cleanup(func() {
		DB, common.CryptoSecret = previousDB, previousSecret
		currentModelAliases.Store(previousAliases)
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
	})
	idx := buildModelAliasIndex([]UpstreamModelAlias{
		{Standard: "standard", Upstream: "global"},
		{Standard: "standard", Upstream: "private", ChannelID: 12},
		{Standard: "standard", Upstream: "secondary", ChannelID: 12, Position: 1},
	})
	currentModelAliases.Store(idx)
	ch := &Channel{Id: 12, Type: constant.ChannelTypeNewAPI, UpstreamKind: UpstreamKindPlatformSite, Status: common.ChannelStatusEnabled, Priority: new(int64(8)), Group: "default", Models: "standard,private,secondary,global"}
	require.NoError(t, db.Create(ch).Error)
	require.NoError(t, db.Create(&PlatformSiteAccount{ChannelID: ch.Id, SyncStatus: UpstreamSiteSyncSuccess}).Error)
	cipher, err := EncryptPlatformSiteCredential(PlatformSiteCredential{AccessToken: "local-fixture"})
	require.NoError(t, err)
	for i, models := range []string{"private,secondary,global", "standard", "private,standard,secondary", "private", "secondary", "global", "private"} {
		key := UpstreamKey{ID: uint(89 + i), RoutingKeyID: uint(108 + i), ChannelID: ch.Id, ExternalID: fmt.Sprint(i), SecretCiphertext: cipher, Models: models, ModelsSynced: true, Status: UpstreamKeyStatusEnabled, ConversionRatio: 1.8}
		switch i {
		case 0:
			key.ConversionRatio = 1.4
		case 3:
			key.AllowedModelsJSON = new("[]")
		case 4:
			key.ExpiresAt = new(time.Unix(1, 0))
		case 5:
			key.RemainQuota = new(int64(0))
		case 6:
			key.Status = UpstreamKeyStatusManualDisabled
		}
		require.NoError(t, db.Create(&key).Error)
		require.NoError(t, db.Create(&RoutingKey{ID: key.RoutingKeyID, ChannelID: ch.Id, Source: RoutingKeySourcePlatformSite, SourceRefID: key.ID}).Error)
	}
	candidates := routingCandidatesForChannels([]*Channel{ch, ch}, "default", "standard")
	require.Len(t, candidates, 3)
	got := map[uint]string{}
	weight := 0
	for _, candidate := range candidates {
		assert.Zero(t, candidate.key.EffectivePriority)
		weight += candidate.key.Weight
		got[candidate.key.KeyID] = candidate.key.SelectedAlias.Upstream
	}
	assert.Equal(t, 1000, weight)
	assert.Equal(t, map[uint]string{108: "private", 109: "", 110: ""}, got)
	assert.Nil(t, ch.SelectedRoutingKey)
	assert.Nil(t, SelectRoutableKey(ch, "default", "private"))
	assert.Nil(t, SelectRoutableKey(ch, "other", "standard"))
	_, err = GetRoutableKeyByID(ch, 108, "other", "standard")
	assert.Error(t, err)
	ratio, ok := calculateChannelModelRatio(ch, "standard")
	require.True(t, ok)
	assert.Equal(t, 1.4, ratio)
	strict := *ch
	strict.Setting = new(`{"pass_through_body_enabled":true}`)
	ratio, ok = calculateChannelModelRatio(&strict, "standard")
	require.True(t, ok)
	assert.Equal(t, 1.8, ratio)
	for _, tc := range []struct {
		name, mapping, settings string
		expected                []uint
	}{
		{"终点优先", `{"standard":"middle","middle":"secondary"}`, "", []uint{108, 110}},
		{"终点缺失", `{"standard":"absent"}`, "", nil},
		{"映射循环", `{"standard":"middle","middle":"standard"}`, "", nil},
		{"仅透传直连", "", "{\"pass_through_body_enabled\":true}", []uint{109, 110}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copy := *ch
			copy.ModelMapping = &tc.mapping
			copy.Setting = &tc.settings
			var keys []uint
			for _, item := range routingCandidatesForChannels([]*Channel{&copy}, "default", "standard") {
				keys = append(keys, item.key.KeyID)
			}
			assert.ElementsMatch(t, tc.expected, keys)
		})
	}
	require.NoError(t, db.Model(&UpstreamKey{}).Where("id = ?", 89).Update("allowed_models", `["secondary","global"]`).Error)
	selection, err := GetRoutableKeyByID(ch, 108, "default", "standard@effort:high")
	require.NoError(t, err)
	assert.Equal(t, "secondary", selection.SelectedAlias.Upstream)
	require.NoError(t, db.Create(&UpstreamKeyAbility{UpstreamKeyID: 89, Group: "other", Model: "secondary", Enabled: true}).Error)
	require.NoError(t, db.Create(&UpstreamKeyAbility{UpstreamKeyID: 89, Group: "default", Model: "global", Enabled: true}).Error)
	selection, err = GetRoutableKeyByID(ch, 108, "default", "standard")
	require.NoError(t, err)
	assert.Equal(t, "global", selection.SelectedAlias.Source)
	candidate := RoutingKeyRecoveryCandidate{Source: RoutingKeySourcePlatformSite, Channel: ch, upstreamKeyID: 89, effectiveModels: []string{"secondary", "global"}}
	names, err := candidate.TestModels("default")
	require.NoError(t, err)
	assert.Equal(t, []string{"standard"}, names)
	assert.False(t, IsPrivateModelName(13, "private"))
	assert.True(t, IsPrivateModelName(13, "global"))
	// 修改或撤销规则后轮询仍固定原密钥，禁用后不能自动切到其他可用密钥。
	task := Task{ChannelId: 12, PrivateData: TaskPrivateData{AliasKeyID: 108, AliasModel: "private"}}
	currentModelAliases.Store(nil)
	_, err = task.AliasCredential(ch)
	require.NoError(t, err)
	require.NoError(t, db.Model(&UpstreamKey{}).Where("id = ?", 89).Update("status", UpstreamKeyStatusManualDisabled).Error)
	_, err = task.AliasCredential(ch)
	assert.Error(t, err)
}
