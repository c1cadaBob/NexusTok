package model

import (
	"strings"

	"github.com/c1cadaBob/NexusTok/common"
	"gorm.io/gorm"
)

// 只传递变更的类别和来源节点，配置内容仍由各节点从主库读取。
const (
	SyncTopicAuthz             = "authz"
	SyncTopicChannels          = "channels"
	SyncTopicModels            = "models"
	SyncTopicOAuthProviders    = "oauth_providers"
	SyncTopicOptions           = "options"
	SyncTopicPlugins           = "plugins"
	SyncTopicSubscriptionPlans = "subscription_plans"
)

func SyncTopics() []string {
	return []string{SyncTopicOptions, SyncTopicChannels, SyncTopicAuthz, SyncTopicPlugins, SyncTopicOAuthProviders, SyncTopicModels, SyncTopicSubscriptionPlans}
}

const syncTaskPrefix = "sync_"

func SyncTaskType(topic string) string { return syncTaskPrefix + topic }

func SyncTaskTypes() []string {
	types := SyncTopics()
	for i, topic := range types {
		types[i] = SyncTaskType(topic)
	}
	return types
}

func PendingSyncTaskTypes() ([]string, error) {
	var pending []string
	err := DB.Model(&SystemTask{}).Where("type IN ? AND status = ?", SyncTaskTypes(), SystemTaskStatusPending).Distinct().Pluck("type", &pending).Error
	return pending, err
}

type SyncTaskPayload struct {
	Node string `json:"node"`
}

// BumpSyncTopic 仅用于写入提交后。周期重载和缓存过期仍可在通知失败时兜底。
func BumpSyncTopic(topic string) {
	if err := addSyncTask(DB, topic); err != nil {
		common.SysError("写入节点同步任务失败，类别 " + topic)
	}
}

func addSyncTask(tx *gorm.DB, topic string) error {
	id, err := GenerateSystemTaskID()
	if err != nil {
		return err
	}
	payload, err := marshalSystemTaskJSON(SyncTaskPayload{Node: common.NodeName})
	if err != nil {
		return err
	}
	// 同一类别可同时有多次变更，不能占用普通任务的 active_key。
	return tx.Create(&SystemTask{TaskID: id, Type: SyncTaskType(topic), Payload: payload, Status: SystemTaskStatusPending}).Error
}

// GetLatestSyncRevisions 每轮只查询固定的同步类型，不加载任务内容或扫描其他业务任务。
func GetLatestSyncRevisions() (map[string]int64, error) {
	var rows []struct {
		Type string
		ID   int64
	}
	if err := DB.Model(&SystemTask{}).Select("type, MAX(id) AS id").Where("type IN ?", SyncTaskTypes()).Group("type").Scan(&rows).Error; err != nil {
		return nil, err
	}
	revisions := make(map[string]int64, len(rows))
	for _, row := range rows {
		if topic, ok := strings.CutPrefix(row.Type, syncTaskPrefix); ok {
			revisions[topic] = row.ID
		}
	}
	return revisions, nil
}

// FinishSyncTasks 只确认所有在线节点都已加载的版本，新写入的任务留到下一轮。
func FinishSyncTasks(taskType string, throughID int64, state any) error {
	content, err := marshalSystemTaskJSON(state)
	if err != nil {
		return err
	}
	return DB.Model(&SystemTask{}).Where("type = ? AND status = ? AND id <= ?", taskType, SystemTaskStatusPending, throughID).
		Updates(map[string]any{"status": SystemTaskStatusSucceeded, "state": content, "error": "", "updated_at": common.GetTimestamp()}).Error
}

func UpdateSyncTaskProgress(task *SystemTask, state any, message string) error {
	content, err := marshalSystemTaskJSON(state)
	if err != nil {
		return err
	}
	if content == task.State && message == task.Error {
		return nil
	}
	return DB.Model(&SystemTask{}).Where("id = ? AND status = ?", task.ID, SystemTaskStatusPending).
		Updates(map[string]any{"state": content, "error": message, "updated_at": common.GetTimestamp()}).Error
}
