package controller

import (
	"testing"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestPlatformSiteUsageCostSyncHandlerEnablementAndCadence(t *testing.T) {
	oldDB := model.DB
	oldMainType := common.MainDatabaseType()
	oldLogType := common.LogDatabaseType()
	db, err := gorm.Open(sqlite.Open("file:platform_cost_sync_handler?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.PlatformSiteAccount{}))
	model.DB = db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Cleanup(func() {
		model.DB = oldDB
		common.SetDatabaseTypes(oldMainType, oldLogType)
		if sqlDB, closeErr := db.DB(); closeErr == nil {
			_ = sqlDB.Close()
		}
	})

	handler := platformSiteUsageCostSyncHandler{}
	assert.Equal(t, model.SystemTaskTypePlatformSiteUsageCost, handler.Type())
	t.Setenv("PLATFORM_SITE_USAGE_COST_SYNC_TASK_ENABLED", "true")
	t.Setenv("PLATFORM_SITE_USAGE_COST_SYNC_TASK_INTERVAL_MINUTES", "7")
	assert.Equal(t, 7*time.Minute, handler.Interval())
	assert.False(t, handler.Enabled())

	require.NoError(t, db.Create(&model.PlatformSiteAccount{
		ChannelID: 17,
		Platform:  model.PlatformNewAPI,
	}).Error)
	assert.True(t, handler.Enabled())

	t.Setenv("PLATFORM_SITE_USAGE_COST_SYNC_TASK_ENABLED", "false")
	assert.False(t, handler.Enabled())
	t.Setenv("PLATFORM_SITE_USAGE_COST_SYNC_TASK_INTERVAL_MINUTES", "0")
	assert.Equal(t, 5*time.Minute, handler.Interval())
}
