package model

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/constant"
	"github.com/c1cadaBob/NexusTok/pkg/jsplugin"
	"github.com/c1cadaBob/NexusTok/relaykit/dto"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type testSystemTaskPayload struct {
	TargetTimestamp int64 `json:"target_timestamp"`
	BatchSize       int   `json:"batch_size"`
}

type testSystemTaskState struct {
	Total     int64 `json:"total"`
	Processed int64 `json:"processed"`
	Progress  int   `json:"progress"`
	Remaining int64 `json:"remaining"`
}

func createLegacyPendingSystemTask(t *testing.T, taskType string) *SystemTask {
	t.Helper()
	taskID, err := GenerateSystemTaskID()
	require.NoError(t, err)
	task := &SystemTask{
		TaskID: taskID,
		Type:   taskType,
		Status: SystemTaskStatusPending,
	}
	require.NoError(t, DB.Create(task).Error)
	return task
}

func setupIsolatedSystemTaskDB(t *testing.T) {
	t.Helper()
	previousDB := DB
	previousLogDB := LOG_DB
	db, err := gorm.Open(
		sqlite.Open("file:system_task_isolated_"+common.GetUUID()+"?mode=memory&cache=shared&_busy_timeout=5000"),
		&gorm.Config{},
	)
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&SystemTask{}, &SystemTaskLock{}))
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(8)
	DB = db
	LOG_DB = db
	t.Cleanup(func() {
		_ = sqlDB.Close()
		DB = previousDB
		LOG_DB = previousLogDB
	})
}

func TestCreateSystemTaskWithActiveKeyIfAbsentHandlesConcurrentCompetition(t *testing.T) {
	setupIsolatedSystemTaskDB(t)

	const workers = 8
	start := make(chan struct{})
	results := make(chan struct {
		task    *SystemTask
		created bool
		err     error
	}, workers)
	var waitGroup sync.WaitGroup
	for range workers {
		waitGroup.Go(func() {
			<-start
			task, created, err := CreateSystemTaskWithActiveKeyIfAbsent(
				SystemTaskTypeSystemUpdate,
				"system_binary_update",
				nil,
				nil,
			)
			results <- struct {
				task    *SystemTask
				created bool
				err     error
			}{task: task, created: created, err: err}
		})
	}
	close(start)
	waitGroup.Wait()
	close(results)

	var taskID string
	createdCount := 0
	for result := range results {
		require.NoError(t, result.err)
		require.NotNil(t, result.task)
		if result.created {
			createdCount++
		}
		if taskID == "" {
			taskID = result.task.TaskID
		}
		assert.Equal(t, taskID, result.task.TaskID)
	}
	assert.Equal(t, 1, createdCount)

	var count int64
	require.NoError(t, DB.Model(&SystemTask{}).
		Where("active_key = ? AND status IN ?", "system_binary_update", activeSystemTaskStatuses()).
		Count(&count).Error)
	assert.Equal(t, int64(1), count)
}

func TestSystemUpdateAndRollbackActiveKeysAreMutuallyExclusive(t *testing.T) {
	setupIsolatedSystemTaskDB(t)

	updateTask, created, err := CreateSystemTaskWithActiveKeyIfAbsent(
		SystemTaskTypeSystemUpdate,
		"system_binary_update",
		nil,
		nil,
	)
	require.NoError(t, err)
	require.True(t, created)

	rollbackTask, created, err := CreateSystemTaskWithActiveKeyIfAbsent(
		SystemTaskTypeSystemRollback,
		"system_binary_update",
		nil,
		nil,
	)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, updateTask.TaskID, rollbackTask.TaskID)
}

func TestTransferSystemTaskLockSupportsHelperHandoffAndRollsBackOnLoss(t *testing.T) {
	setupIsolatedSystemTaskDB(t)

	task, err := CreateSystemTask(SystemTaskTypeSystemUpdate, nil, nil)
	require.NoError(t, err)
	claimed, ok, err := ClaimSystemTask(
		task.ID,
		SystemTaskTypeSystemUpdate,
		"runner-a",
		common.GetTimestamp()+60,
	)
	require.NoError(t, err)
	require.True(t, ok)

	require.NoError(t, TransferSystemTaskLock(
		claimed.TaskID,
		claimed.Type,
		"runner-a",
		"helper-a",
		common.GetTimestamp()+600,
	))
	reloaded, err := GetSystemTaskByTaskID(claimed.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	assert.Equal(t, "helper-a", reloaded.LockedBy)
	assert.ErrorIs(t, RenewSystemTaskLock(claimed.TaskID, "runner-a", common.GetTimestamp()+600), ErrSystemTaskLockLost)

	require.NoError(t, TransferSystemTaskLock(
		claimed.TaskID,
		claimed.Type,
		"helper-a",
		"runner-a",
		common.GetTimestamp()+600,
	))

	require.NoError(t, DB.Where("task_id = ?", claimed.TaskID).Delete(&SystemTaskLock{}).Error)
	assert.ErrorIs(t, TransferSystemTaskLock(
		claimed.TaskID,
		claimed.Type,
		"runner-a",
		"helper-a",
		common.GetTimestamp()+600,
	), ErrSystemTaskLockLost)

	reloaded, err = GetSystemTaskByTaskID(claimed.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	assert.Equal(t, "runner-a", reloaded.LockedBy)
	assert.Equal(t, SystemTaskStatusRunning, reloaded.Status)
}

func TestTransferSystemTaskLockRejectsExpiredLeaseWithoutChangingRunner(t *testing.T) {
	setupIsolatedSystemTaskDB(t)

	task, err := CreateSystemTask(SystemTaskTypeSystemUpdate, nil, nil)
	require.NoError(t, err)
	claimed, ok, err := ClaimSystemTask(
		task.ID,
		SystemTaskTypeSystemUpdate,
		"runner-a",
		common.GetTimestamp()+60,
	)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, DB.Model(&SystemTaskLock{}).
		Where("task_id = ?", claimed.TaskID).
		Updates(map[string]any{"locked_until": common.GetTimestamp() - 1}).Error)

	err = TransferSystemTaskLock(
		claimed.TaskID,
		claimed.Type,
		"runner-a",
		"helper-a",
		common.GetTimestamp()+600,
	)

	assert.ErrorIs(t, err, ErrSystemTaskLockLost)
	reloaded, queryErr := GetSystemTaskByTaskID(claimed.TaskID)
	require.NoError(t, queryErr)
	require.NotNil(t, reloaded)
	assert.Equal(t, "runner-a", reloaded.LockedBy)
	var lock SystemTaskLock
	require.NoError(t, DB.Where("task_id = ?", claimed.TaskID).First(&lock).Error)
	assert.Equal(t, "runner-a", lock.LockedBy)
	assert.Less(t, lock.LockedUntil, common.GetTimestamp())
}

func TestSystemUpdateTaskResponseMasksSensitivePayloadStateResultAndError(t *testing.T) {
	task := &SystemTask{
		TaskID:  "system-update-sensitive",
		Type:    SystemTaskTypeSystemUpdate,
		Status:  SystemTaskStatusFailed,
		Payload: `{"target_version":"v1.2.3","key":"sk-sensitive","env":{"SESSION_SECRET":"session-secret","SQL_DSN":"postgres://user:password@example.test/db"}}`,
		State:   `{"phase":"checking","authorization":"Bearer access-secret","cookie":"refresh-secret"}`,
		Result:  `{"target_version":"v1.2.3","admin_key":"admin-secret","backup_path":"/tmp/nexustok.backup","new_container_id":"container-secret"}`,
		Error:   "update failed: REDIS_CONN_STRING=redis://user:password@example.test/0",
	}

	response := task.ToResponse()
	encoded, err := common.Marshal(response)
	require.NoError(t, err)
	text := string(encoded)
	assert.NotContains(t, text, "sk-sensitive")
	assert.NotContains(t, text, "session-secret")
	assert.NotContains(t, text, "access-secret")
	assert.NotContains(t, text, "refresh-secret")
	assert.NotContains(t, text, "admin-secret")
	assert.NotContains(t, text, "redis://user:password@example.test")
	assert.NotContains(t, text, "/tmp/nexustok.backup")
	assert.NotContains(t, text, "container-secret")
	assert.Contains(t, text, "v1.2.3")
	assert.Contains(t, text, "checking")
	assert.Contains(t, text, "***")
}

func TestSystemTaskDatabaseCompatibility(t *testing.T) {
	for _, test := range []struct{ name, env string }{
		{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dsn := "local"
			if test.env == "" {
				previous := common.SQLitePath
				common.SQLitePath = filepath.Join(t.TempDir(), "system-task.db")
				t.Cleanup(func() { common.SQLitePath = previous })
			} else {
				dsn = strings.TrimSpace(os.Getenv(test.env))
				if dsn == "" {
					t.Skip("未配置 " + test.env)
				}
			}
			t.Setenv("SYSTEM_TASK_TEST_DSN", dsn)
			db, dbType, err := chooseDB("SYSTEM_TASK_TEST_DSN", false)
			require.NoError(t, err)
			prevType := common.MainDatabaseType()
			common.SetMainDatabaseType(dbType)
			initCol()
			t.Cleanup(func() { common.SetMainDatabaseType(prevType); initCol() })
			if test.env == "" {
				var version string
				require.NoError(t, db.Raw("SELECT sqlite_version()").Scan(&version).Error)
				t.Logf("SQLite %s", version)
			}
			var value int
			err = db.Raw("SELECT id FROM missing_system_task_test_table").Scan(&value).Error
			require.EqualError(t, err, "Database error, please contact the administrator")
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(4)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			require.NoError(t, db.AutoMigrate(&SystemTask{}, &SystemTaskLock{}))
			require.NoError(t, db.AutoMigrate(&SystemTask{}, &SystemTaskLock{}))
			require.NoError(t, db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&SystemTaskLock{}).Error)
			require.NoError(t, db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&SystemTask{}).Error)

			previousDB := DB
			previousLogDB := LOG_DB
			DB = db
			LOG_DB = db
			t.Cleanup(func() {
				DB = previousDB
				LOG_DB = previousLogDB
			})

			task, err := CreateSystemTaskWithActiveKey(
				SystemTaskTypeSystemUpdate,
				"system_binary_update",
				nil,
				nil,
			)
			require.NoError(t, err)
			existing, created, err := CreateSystemTaskWithActiveKeyIfAbsent(SystemTaskTypeSystemUpdate, "system_binary_update", nil, nil)
			require.NoError(t, err)
			require.False(t, created)
			require.NotNil(t, existing)
			assert.Equal(t, task.TaskID, existing.TaskID)
			claimed, ok, err := ClaimSystemTask(
				task.ID,
				SystemTaskTypeSystemUpdate,
				"runner-a",
				common.GetTimestamp()+60,
			)
			require.NoError(t, err)
			require.True(t, ok)
			require.NoError(t, TransferSystemTaskLock(
				claimed.TaskID,
				claimed.Type,
				"runner-a",
				"helper-a",
				common.GetTimestamp()+600,
			))
			require.NoError(t, UpdateSystemTaskState(
				claimed.TaskID,
				"helper-a",
				map[string]any{"progress": 50},
			))
			require.NoError(t, FinishSystemTask(
				claimed.TaskID,
				"helper-a",
				SystemTaskStatusSucceeded,
				map[string]any{"completed": true},
				"",
			))

			reloaded, err := GetSystemTaskByTaskID(claimed.TaskID)
			require.NoError(t, err)
			require.NotNil(t, reloaded)
			assert.Equal(t, SystemTaskStatusSucceeded, reloaded.Status)
			assert.Nil(t, reloaded.ActiveKey)
			var lockCount int64
			require.NoError(t, db.Model(&SystemTaskLock{}).
				Where("task_id = ?", claimed.TaskID).
				Count(&lockCount).Error)
			assert.Zero(t, lockCount)
			t.Run("历史保留", testSystemTaskRetention)
			t.Run("配置同步", testSystemSyncWrites)
			t.Run("请求插件与提供商", testPluginPersistence)
			t.Run("市场安装与历史版本切换", testMarketplaceVersionSwitch)
		})
	}
}

func TestFinishSystemTaskPersistsMaskedError(t *testing.T) {
	setupIsolatedSystemTaskDB(t)

	task, err := CreateSystemTask(SystemTaskTypeSystemUpdate, nil, nil)
	require.NoError(t, err)
	claimed, ok, err := ClaimSystemTask(
		task.ID,
		SystemTaskTypeSystemUpdate,
		"runner-secret",
		common.GetTimestamp()+60,
	)
	require.NoError(t, err)
	require.True(t, ok)

	require.NoError(t, FinishSystemTask(
		claimed.TaskID,
		"runner-secret",
		SystemTaskStatusFailed,
		nil,
		"update failed: SESSION_SECRET=hidden-value",
	))

	reloaded, err := GetSystemTaskByTaskID(claimed.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	assert.NotContains(t, reloaded.Error, "hidden-value")
	assert.Contains(t, reloaded.Error, "***")
}

func TestSystemTaskCreateAndActiveLifecycle(t *testing.T) {
	truncateTables(t)

	payload := testSystemTaskPayload{TargetTimestamp: 1000, BatchSize: 100}
	state := testSystemTaskState{}
	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, payload, state)
	require.NoError(t, err)
	require.NotNil(t, task.ActiveKey)
	assert.Equal(t, SystemTaskTypeLogCleanup, *task.ActiveKey)

	var decodedPayload testSystemTaskPayload
	require.NoError(t, task.DecodePayload(&decodedPayload))
	assert.Equal(t, payload, decodedPayload)

	activeTask, err := GetActiveSystemTask(SystemTaskTypeLogCleanup)
	require.NoError(t, err)
	require.NotNil(t, activeTask)
	assert.Equal(t, task.TaskID, activeTask.TaskID)

	runnerID := "runner-a"
	claimedTask, claimed, err := ClaimSystemTask(task.ID, SystemTaskTypeLogCleanup, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	err = FinishSystemTask(claimedTask.TaskID, runnerID, SystemTaskStatusSucceeded, map[string]int64{"deleted_count": 0}, "")
	require.NoError(t, err)

	finishedTask, err := GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, finishedTask)
	assert.Nil(t, finishedTask.ActiveKey)

	activeTask, err = GetActiveSystemTask(SystemTaskTypeLogCleanup)
	require.NoError(t, err)
	require.Nil(t, activeTask)

	_, err = CreateSystemTask(SystemTaskTypeLogCleanup, payload, state)
	require.NoError(t, err)
}

func TestSystemTaskActiveKeyPreventsDuplicateActiveRun(t *testing.T) {
	truncateTables(t)

	payload := testSystemTaskPayload{TargetTimestamp: 1000, BatchSize: 100}
	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, payload, testSystemTaskState{})
	require.NoError(t, err)
	_, err = CreateSystemTask(SystemTaskTypeLogCleanup, payload, testSystemTaskState{})
	require.Error(t, err)

	activeTask, err := GetActiveSystemTask(SystemTaskTypeLogCleanup)
	require.NoError(t, err)
	require.NotNil(t, activeTask)
	assert.Equal(t, task.TaskID, activeTask.TaskID)
}

func TestSystemTaskLockPreventsConcurrentClaim(t *testing.T) {
	truncateTables(t)

	payload := testSystemTaskPayload{TargetTimestamp: 1000, BatchSize: 100}
	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, payload, testSystemTaskState{})
	require.NoError(t, err)
	secondTask := createLegacyPendingSystemTask(t, SystemTaskTypeLogCleanup)

	claimedTask, claimed, err := ClaimSystemTask(task.ID, SystemTaskTypeLogCleanup, "runner-a", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	_, claimed, err = ClaimSystemTask(secondTask.ID, SystemTaskTypeLogCleanup, "runner-b", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.False(t, claimed)

	assert.Equal(t, "runner-a", claimedTask.LockedBy)

	reloadedSecond, err := GetSystemTaskByTaskID(secondTask.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloadedSecond)
	assert.Equal(t, SystemTaskStatusPending, reloadedSecond.Status)
}

func TestExpiredSystemTaskLockFailsOldRunAndClaimsLegacyPendingRun(t *testing.T) {
	truncateTables(t)

	first, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)
	_, claimed, err := ClaimSystemTask(first.ID, SystemTaskTypeLogCleanup, "runner-a", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	require.NoError(t, DB.Model(&SystemTaskLock{}).
		Where("task_id = ?", first.TaskID).
		Update("locked_until", common.GetTimestamp()-1).Error)

	second := createLegacyPendingSystemTask(t, SystemTaskTypeLogCleanup)
	claimedTask, claimed, err := ClaimSystemTask(second.ID, SystemTaskTypeLogCleanup, "runner-b", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	assert.Equal(t, second.TaskID, claimedTask.TaskID)
	assert.Equal(t, "runner-b", claimedTask.LockedBy)

	reloadedFirst, err := GetSystemTaskByTaskID(first.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloadedFirst)
	assert.Equal(t, SystemTaskStatusFailed, reloadedFirst.Status)
	assert.Equal(t, "task lease expired", reloadedFirst.Error)
	assert.Nil(t, reloadedFirst.ActiveKey)
}

func TestExpireStaleSystemTaskLockFailsOldRunAndAllowsNewRun(t *testing.T) {
	truncateTables(t)

	first, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)
	_, claimed, err := ClaimSystemTask(first.ID, SystemTaskTypeLogCleanup, "runner-a", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	require.NoError(t, DB.Model(&SystemTaskLock{}).
		Where("task_id = ?", first.TaskID).
		Update("locked_until", common.GetTimestamp()-1).Error)

	require.NoError(t, ExpireStaleSystemTaskLocks(common.GetTimestamp()))

	reloadedFirst, err := GetSystemTaskByTaskID(first.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloadedFirst)
	assert.Equal(t, SystemTaskStatusFailed, reloadedFirst.Status)
	assert.Equal(t, "task lease expired", reloadedFirst.Error)
	assert.Nil(t, reloadedFirst.ActiveKey)

	var lockCount int64
	require.NoError(t, DB.Model(&SystemTaskLock{}).Where("task_id = ?", first.TaskID).Count(&lockCount).Error)
	assert.Equal(t, int64(0), lockCount)

	second, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)
	require.NotEqual(t, first.TaskID, second.TaskID)
}

func TestFindEarliestPendingSystemTasks(t *testing.T) {
	truncateTables(t)

	empty, err := FindEarliestPendingSystemTasks(nil)
	require.NoError(t, err)
	assert.Empty(t, empty)

	firstA, err := CreateSystemTask("type_a", nil, nil)
	require.NoError(t, err)
	ignoredB, err := CreateSystemTask("type_b", nil, nil)
	require.NoError(t, err)
	_, claimed, err := ClaimSystemTask(ignoredB.ID, "type_b", "runner-b", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, FinishSystemTask(ignoredB.TaskID, "runner-b", SystemTaskStatusFailed, nil, "failed"))
	firstB, err := CreateSystemTask("type_b", nil, nil)
	require.NoError(t, err)
	ignoredC, err := CreateSystemTask("type_c", nil, nil)
	require.NoError(t, err)
	_, claimed, err = ClaimSystemTask(ignoredC.ID, "type_c", "runner-c", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, FinishSystemTask(ignoredC.TaskID, "runner-c", SystemTaskStatusFailed, nil, "failed"))

	tasks, err := FindEarliestPendingSystemTasks([]string{"type_a", "type_b", "type_c", "missing"})
	require.NoError(t, err)
	require.Len(t, tasks, 2)
	assert.Equal(t, firstA.TaskID, tasks["type_a"].TaskID)
	assert.Equal(t, firstB.TaskID, tasks["type_b"].TaskID)
	assert.Nil(t, tasks["type_c"])
	assert.Nil(t, tasks["missing"])
}

func TestGetLatestSystemTask(t *testing.T) {
	truncateTables(t)

	latest, err := GetLatestSystemTask(SystemTaskTypeChannelTest)
	require.NoError(t, err)
	require.Nil(t, latest)

	first, err := CreateSystemTask(SystemTaskTypeChannelTest, nil, nil)
	require.NoError(t, err)

	runnerID := "runner-a"
	_, claimed, err := ClaimSystemTask(first.ID, SystemTaskTypeChannelTest, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, FinishSystemTask(first.TaskID, runnerID, SystemTaskStatusSucceeded, nil, ""))

	second, err := CreateSystemTask(SystemTaskTypeChannelTest, nil, nil)
	require.NoError(t, err)

	latest, err = GetLatestSystemTask(SystemTaskTypeChannelTest)
	require.NoError(t, err)
	require.NotNil(t, latest)
	assert.Equal(t, second.TaskID, latest.TaskID)
}

func TestGetLatestSystemTasks(t *testing.T) {
	truncateTables(t)

	empty, err := GetLatestSystemTasks(nil)
	require.NoError(t, err)
	assert.Empty(t, empty)

	firstA, err := CreateSystemTask("type_a", nil, nil)
	require.NoError(t, err)
	firstB, err := CreateSystemTask("type_b", nil, nil)
	require.NoError(t, err)
	_, claimed, err := ClaimSystemTask(firstA.ID, "type_a", "runner-a", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, FinishSystemTask(firstA.TaskID, "runner-a", SystemTaskStatusSucceeded, nil, ""))
	secondA, err := CreateSystemTask("type_a", nil, nil)
	require.NoError(t, err)

	tasks, err := GetLatestSystemTasks([]string{"type_a", "type_b", "missing"})
	require.NoError(t, err)
	require.Len(t, tasks, 2)
	assert.NotEqual(t, firstA.TaskID, tasks["type_a"].TaskID)
	assert.Equal(t, secondA.TaskID, tasks["type_a"].TaskID)
	assert.Equal(t, firstB.TaskID, tasks["type_b"].TaskID)
	assert.Nil(t, tasks["missing"])
}

func TestRenewSystemTaskLock(t *testing.T) {
	truncateTables(t)

	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)

	runnerID := "runner-a"
	_, claimed, err := ClaimSystemTask(task.ID, SystemTaskTypeLogCleanup, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	newLockUntil := common.GetTimestamp() + 600
	require.NoError(t, RenewSystemTaskLock(task.TaskID, runnerID, newLockUntil))

	var lock SystemTaskLock
	require.NoError(t, DB.Where("task_id = ?", task.TaskID).First(&lock).Error)
	assert.Equal(t, newLockUntil, lock.LockedUntil)

	// A different runner cannot renew a lease it does not hold.
	assert.ErrorIs(t, RenewSystemTaskLock(task.TaskID, "runner-b", common.GetTimestamp()+600), ErrSystemTaskLockLost)

	// After the task finishes it is no longer running, so renew fails.
	require.NoError(t, FinishSystemTask(task.TaskID, runnerID, SystemTaskStatusSucceeded, nil, ""))
	assert.ErrorIs(t, RenewSystemTaskLock(task.TaskID, runnerID, common.GetTimestamp()+600), ErrSystemTaskLockLost)
}

func TestFinishSystemTaskRetainsExecutor(t *testing.T) {
	truncateTables(t)

	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)

	runnerID := "node-1-abc123"
	_, claimed, err := ClaimSystemTask(task.ID, SystemTaskTypeLogCleanup, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	require.NoError(t, FinishSystemTask(task.TaskID, runnerID, SystemTaskStatusSucceeded, nil, ""))

	reloaded, err := GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	assert.Equal(t, SystemTaskStatusSucceeded, reloaded.Status)
	assert.Equal(t, runnerID, reloaded.LockedBy, "executor-of-record must be retained for history")

	var lockCount int64
	require.NoError(t, DB.Model(&SystemTaskLock{}).Where("task_id = ?", task.TaskID).Count(&lockCount).Error)
	assert.Equal(t, int64(0), lockCount)
}

func TestSystemTaskUpdatesRequireCurrentLock(t *testing.T) {
	truncateTables(t)

	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)

	runnerID := "runner-a"
	_, claimed, err := ClaimSystemTask(task.ID, SystemTaskTypeLogCleanup, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	require.NoError(t, DB.Model(&SystemTaskLock{}).
		Where("task_id = ?", task.TaskID).
		Updates(map[string]any{"locked_by": "runner-b"}).Error)

	assert.ErrorIs(t, UpdateSystemTaskState(task.TaskID, runnerID, testSystemTaskState{Progress: 10}), ErrSystemTaskLockLost)
	assert.ErrorIs(t, FinishSystemTask(task.TaskID, runnerID, SystemTaskStatusSucceeded, nil, ""), ErrSystemTaskLockLost)
}

func TestSystemTaskUpdatesRequireUnexpiredLock(t *testing.T) {
	truncateTables(t)

	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)

	runnerID := "runner-a"
	_, claimed, err := ClaimSystemTask(task.ID, SystemTaskTypeLogCleanup, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	require.NoError(t, DB.Model(&SystemTaskLock{}).
		Where("task_id = ?", task.TaskID).
		Update("locked_until", common.GetTimestamp()-1).Error)

	assert.ErrorIs(t, UpdateSystemTaskState(task.TaskID, runnerID, testSystemTaskState{Progress: 10}), ErrSystemTaskLockLost)
	assert.ErrorIs(t, FinishSystemTask(task.TaskID, runnerID, SystemTaskStatusSucceeded, nil, ""), ErrSystemTaskLockLost)

	reloaded, err := GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	assert.Equal(t, SystemTaskStatusRunning, reloaded.Status)
	assert.Empty(t, reloaded.State)
}

func TestUpdateSystemTaskStateIdenticalPayloadDoesNotLoseLock(t *testing.T) {
	// SQLite reports matched rows for unchanged UPDATEs, so this case passed
	// even before the fix. The MySQL regression is covered by
	// TestUpdateSystemTaskStateIdenticalPayloadDoesNotLoseLockConfiguredDatabases.
	truncateTables(t)
	runUpdateSystemTaskStateIdenticalPayloadKeepsLock(t, SystemTaskTypeLogCleanup)
}

func runUpdateSystemTaskStateIdenticalPayloadKeepsLock(t *testing.T, taskType string) {
	t.Helper()
	// Two persists in the same second so MySQL's unchanged-row UPDATE returns 0.

	task, err := CreateSystemTask(taskType, nil, nil)
	require.NoError(t, err)

	runnerID := "runner-a"
	_, claimed, err := ClaimSystemTask(task.ID, taskType, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	state := testSystemTaskState{Total: 10, Processed: 10, Progress: 100, Remaining: 0}
	require.NoError(t, UpdateSystemTaskState(task.TaskID, runnerID, state))
	require.NoError(t, UpdateSystemTaskState(task.TaskID, runnerID, state), "identical state persist must not be treated as lock loss")

	require.NoError(t, FinishSystemTask(task.TaskID, runnerID, SystemTaskStatusSucceeded, map[string]int64{"deleted_count": 10}, ""))
	finished, err := GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, finished)
	assert.Equal(t, SystemTaskStatusSucceeded, finished.Status)
}

func testSystemTaskRetention(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Option{}))
	require.NoError(t, DB.Where(&Option{Key: systemTaskRetentionKey}).Delete(&Option{}).Error)
	now := common.GetTimestamp()
	cutoff := now - 30*86400
	activeKey := "in-use"
	tasks := []SystemTask{
		{TaskID: "pending", Status: SystemTaskStatusPending},
		{TaskID: "running", Status: SystemTaskStatusRunning},
		{TaskID: "active", Status: SystemTaskStatusSucceeded, ActiveKey: &activeKey},
		{TaskID: "boundary", Status: SystemTaskStatusFailed, UpdatedAt: cutoff},
		{TaskID: "recent", Status: SystemTaskStatusSucceeded, UpdatedAt: now - 2*86400},
		{TaskID: "failed", Status: SystemTaskStatusFailed},
	}
	for i := range tasks {
		tasks[i].Type = "batch"
		if tasks[i].UpdatedAt == 0 {
			tasks[i].UpdatedAt = cutoff - 1
		}
	}
	for i := range 501 {
		tasks = append(tasks, SystemTask{TaskID: fmt.Sprintf("old-%d", i), Type: "batch", Status: SystemTaskStatusSucceeded, UpdatedAt: cutoff - 1})
	}
	tasks = append(tasks, SystemTask{TaskID: "latest", Type: "batch", Status: SystemTaskStatusFailed, UpdatedAt: cutoff - 1},
		SystemTask{TaskID: "only", Type: "other", Status: SystemTaskStatusSucceeded, UpdatedAt: cutoff - 1})
	require.NoError(t, DB.CreateInBatches(&tasks, 40).Error)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := DeleteFinishedSystemTasks(ctx, cutoff)
	require.Error(t, err)
	deleted, err := DeleteFinishedSystemTasks(t.Context(), cutoff)
	require.NoError(t, err)
	assert.EqualValues(t, 502, deleted)
	var remaining []string
	require.NoError(t, DB.Model(&SystemTask{}).Where("type IN ?", []string{"batch", "other"}).Pluck("task_id", &remaining).Error)
	assert.ElementsMatch(t, []string{"pending", "running", "active", "boundary", "recent", "latest", "only"}, remaining)
	for _, value := range []string{"0", "-1", "0.1", "9999999999999999", "abc"} {
		require.Error(t, UpdateOption(systemTaskRetentionKey, value))
	}
	require.NoError(t, DB.Create(&Option{Key: systemTaskRetentionKey, Value: "0"}).Error)
	_, err = CleanupSystemTaskHistory(t.Context())
	require.Error(t, err)
	require.NoError(t, DB.Save(&Option{Key: systemTaskRetentionKey, Value: "1"}).Error)
	deleted, err = CleanupSystemTaskHistory(t.Context())
	require.NoError(t, err)
	assert.EqualValues(t, 2, deleted)
	deleted, err = CleanupSystemTaskHistory(t.Context())
	require.NoError(t, err)
	assert.Zero(t, deleted)
}

func testSystemSyncWrites(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Option{}, &CustomOAuthProvider{}, &UserOAuthBinding{}))
	previous := common.OptionMap
	common.OptionMap = map[string]string{}
	t.Cleanup(func() { common.OptionMap = previous })
	require.NoError(t, UpdateOption(systemTaskRetentionKey, "14"))
	first, err := GetLatestSyncRevisions()
	require.NoError(t, err)
	require.Positive(t, first[SyncTopicOptions])
	require.Error(t, UpdateOption(systemTaskRetentionKey, "0"))
	require.Error(t, UpdateOption(oauthSyncLockKey, "1"))
	common.OptionMap[systemTaskRetentionKey] = "30"
	require.NoError(t, LoadOptionsFromDatabase())
	assert.Equal(t, "14", common.OptionMap[systemTaskRetentionKey])
	require.NoError(t, DB.Save(&Option{Key: systemTaskRetentionKey, Value: "-1"}).Error)
	require.Error(t, LoadOptionsFromDatabase())
	assert.Equal(t, "14", common.OptionMap[systemTaskRetentionKey])
	revisions, err := GetLatestSyncRevisions()
	require.NoError(t, err)
	assert.Equal(t, first, revisions)
	require.NoError(t, UpdateOptionsBulk(map[string]string{systemTaskRetentionKey: "21"}))

	provider := &CustomOAuthProvider{Name: "同步测试", Slug: "test-" + strings.ToLower(common.GetUUID()), ClientId: "example", AuthorizationEndpoint: "https://example.test/auth", TokenEndpoint: "https://example.test/token", UserInfoEndpoint: "https://example.test/info"}
	require.NoError(t, CreateCustomOAuthProvider(provider))
	provider.Enabled = true
	require.NoError(t, UpdateCustomOAuthProvider(provider))
	binding := &UserOAuthBinding{UserId: 1, ProviderId: provider.Id, ProviderUserId: "test"}
	require.NoError(t, DB.Create(binding).Error)
	// 同步版本无法写入时，配置删除和用户绑定删除必须一起回滚。
	callback := DB.Callback().Create()
	require.NoError(t, callback.Before("gorm:create").Register("test:sync_failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "system_tasks" {
			tx.AddError(gorm.ErrInvalidData)
		}
	}))
	err = DeleteCustomOAuthProvider(provider.Id)
	require.NoError(t, callback.Remove("test:sync_failure"))
	require.Error(t, err)
	saved, err := GetCustomOAuthProviderById(provider.Id)
	require.NoError(t, err)
	assert.True(t, saved.Enabled)
	_, err = GetUserOAuthBinding(1, provider.Id)
	require.NoError(t, err)
	require.NoError(t, DeleteCustomOAuthProvider(provider.Id))
	require.ErrorIs(t, UpdateCustomOAuthProvider(provider), gorm.ErrRecordNotFound)
	_, err = GetCustomOAuthProviderById(provider.Id)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	var count int64
	require.NoError(t, DB.Model(&UserOAuthBinding{}).Where("provider_id = ?", provider.Id).Count(&count).Error)
	assert.Zero(t, count)
	require.NoError(t, LoadOptionsFromDatabase())
	assert.NotContains(t, common.OptionMap, oauthSyncLockKey)
	latest, err := GetLatestSyncRevisions()
	require.NoError(t, err)
	assert.Greater(t, latest[SyncTopicOptions], first[SyncTopicOptions])
	types, err := PendingSyncTaskTypes()
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{SyncTaskType(SyncTopicOptions), SyncTaskType(SyncTopicOAuthProviders)}, types)
	for topic, revision := range latest {
		taskType := SyncTaskType(topic)
		pending, err := FindPendingSystemTasks(taskType, 10)
		require.NoError(t, err)
		expected := 2
		if topic == SyncTopicOAuthProviders {
			expected = 3
		}
		require.Len(t, pending, expected)
		for _, task := range pending {
			var payload map[string]any
			require.NoError(t, task.DecodePayload(&payload))
			assert.Equal(t, map[string]any{"node": common.NodeName}, payload)
			assert.Nil(t, task.ActiveKey)
		}
		require.NoError(t, UpdateSyncTaskProgress(pending[0], map[string]int{"progress": 50}, ""))
		require.NoError(t, FinishSyncTasks(taskType, revision, nil))
	}
	require.NoError(t, DB.Model(&SystemTask{}).Where("type IN ?", types).Update("updated_at", 1).Error)
	deleted, err := CleanupSystemTaskHistory(t.Context())
	require.NoError(t, err)
	assert.EqualValues(t, 3, deleted)
	after, err := GetLatestSyncRevisions()
	require.NoError(t, err)
	assert.Equal(t, latest, after)
}

func testPluginPersistence(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Channel{}, &TaskPlugin{}, &Option{}))
	previous := common.OptionMap
	common.OptionMap = map[string]string{}
	original, err := common.Marshal(jsplugin.Instances())
	require.NoError(t, err)
	t.Cleanup(func() { common.OptionMap = previous; require.NoError(t, jsplugin.LoadInstances(string(original))) })
	const source = `export const meta={apiVersion:1,key:"matrix-relay",name:"测试",version:"1.0.0",author:{name:"测试"},relay:[{incoming_path:"/v1/responses",upstream_path:"/generate",default_enabled:false}],scope:{models:["re:^x"]}};export function ingress(){return {action:"continue"}}`
	plugin, err := jsplugin.DefaultRegistry.Register(source, jsplugin.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, jsplugin.DefaultRegistry.Unregister(plugin.Meta.Key)) })
	require.NoError(t, SaveTaskPlugin(&TaskPlugin{Key: plugin.Meta.Key, Version: "1.0.0", APIVersion: 1, Source: source, Enabled: true}))
	const value = `[{"id":"a","name":"渠道策略","plugin":"matrix-relay","enabled":true},{"id":"b","name":"范围策略","plugin":"matrix-relay","enabled":true,"plugin_scope":{"models":["re:^x"]}}]`
	require.NoError(t, UpdateOption(jsplugin.InstancesOption, value))
	require.Error(t, UpdateOption(jsplugin.InstancesOption, strings.Replace(value, "re:^x", "re:.*", 1)))
	require.NoError(t, jsplugin.LoadInstances("[]"))
	delete(common.OptionMap, jsplugin.InstancesOption)
	require.NoError(t, LoadOptionsFromDatabase())
	require.Len(t, jsplugin.Instances(), 2)
	assert.True(t, jsplugin.Instances()[1].Matches(plugin, "x1", 1))
	assert.False(t, jsplugin.Instances()[1].Matches(plugin, "y", 1))
	ch := &Channel{Name: "插件回归", Type: constant.ChannelTypeTaskPlugin}
	ch.SetSetting(dto.ChannelSettings{TaskPluginKey: plugin.Meta.Key, PluginRoutes: map[string]bool{"/v1/responses": true}, RequestPlugins: []string{"a"}})
	require.NoError(t, DB.Create(ch).Error)
	var saved Channel
	require.NoError(t, DB.First(&saved, ch.Id).Error)
	_, provider := saved.ProviderRelay()
	require.NotNil(t, provider)
	assert.True(t, provider.SupportsPath("/v1/responses"))
	assert.Equal(t, []string{"a"}, saved.GetSetting().RequestPlugins)
}

func testMarketplaceVersionSwitch(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&TaskPlugin{}))
	const key = "marketplace_probe"
	require.NoError(t, DB.Where(&TaskPlugin{Key: key}).Delete(&TaskPlugin{}).Error)
	v1 := TaskPlugin{Key: key, Version: "1.0.0", SourceHash: "hash-1", Source: "v1"}
	require.NoError(t, InstallMarketplacePlugin(&v1, nil))
	require.True(t, v1.Active && v1.Enabled)
	current := &TaskPluginSelection{Source: "override", Version: v1.Version, SourceHash: v1.SourceHash, Enabled: true}
	v2 := TaskPlugin{Key: key, Version: "2.0.0", SourceHash: "hash-2", Source: "v2"}
	require.ErrorIs(t, InstallMarketplacePlugin(&v2, nil), ErrTaskPluginChanged)
	require.NoError(t, SetTaskPluginEnabled(key, false))
	require.ErrorIs(t, InstallMarketplacePlugin(&v2, current), ErrTaskPluginChanged)
	require.NoError(t, SetTaskPluginEnabled(key, true))
	require.NoError(t, InstallMarketplacePlugin(&v2, current))
	require.True(t, v2.Active && v2.Enabled)
	_, err := DeleteCheckedTaskPluginVersion(key, v2.Version, v2.SourceHash, true)
	require.ErrorIs(t, err, ErrTaskPluginChanged)
	require.ErrorIs(t, ActivateTaskPluginVersion(key, v1.Version, "other"), ErrTaskPluginChanged)
	require.NoError(t, ActivateTaskPluginVersion(key, v1.Version, v1.SourceHash))
	conflict := TaskPlugin{Key: key, Version: v2.Version, SourceHash: "modified", Source: "different"}
	require.Error(t, InstallMarketplacePlugin(&conflict, current))
	active, err := GetTaskPluginVersion(key, "")
	require.NoError(t, err)
	assert.Equal(t, v1.Id, active.Id)
	saved := TaskPlugin{Key: key, Version: v2.Version, SourceHash: v2.SourceHash, Source: v2.Source}
	require.NoError(t, InstallMarketplacePlugin(&saved, current))
	assert.Equal(t, v2.Id, saved.Id)
	require.True(t, saved.Active)
	var count int64
	require.NoError(t, DB.Model(&TaskPlugin{}).Where(&TaskPlugin{Key: key, Active: true}).Count(&count).Error)
	assert.Equal(t, int64(1), count)
	_, err = DeleteCheckedTaskPluginVersion(key, v1.Version, v1.SourceHash, true)
	require.NoError(t, err)
}
