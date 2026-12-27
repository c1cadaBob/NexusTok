package service

import (
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/model"

	"github.com/bytedance/gopkg/util/gopool"
)

const nodeSyncFailure = "reload_failed"

type NodeSyncTopicState struct {
	Revision  int64  `json:"revision"`
	AppliedAt int64  `json:"applied_at"`
	Error     string `json:"error,omitempty"`
}

type nodeSyncRegistry struct {
	mu         sync.Mutex
	states     map[string]NodeSyncTopicState
	listFailed bool
}

var nodeSync = &nodeSyncRegistry{states: make(map[string]NodeSyncTopicState)}

// ReadStartupSyncRevisions 先记住版本再加载各类缓存，启动期间新提交的版本由下一轮补齐。
func ReadStartupSyncRevisions() {
	revisions, err := model.GetLatestSyncRevisions()
	if err != nil {
		common.SysError("启动时读取同步版本失败，将重新加载全部配置")
		return
	}
	nodeSync.mu.Lock()
	defer nodeSync.mu.Unlock()
	for _, topic := range model.SyncTopics() {
		nodeSync.states[topic] = NodeSyncTopicState{Revision: revisions[topic], AppliedAt: common.GetTimestamp()}
	}
}

func SyncTopicLoadFailed(topic string) {
	nodeSync.mu.Lock()
	defer nodeSync.mu.Unlock()
	nodeSync.states[topic] = NodeSyncTopicState{Error: nodeSyncFailure}
}

func NodeSyncStates() map[string]NodeSyncTopicState {
	nodeSync.mu.Lock()
	defer nodeSync.mu.Unlock()
	return maps.Clone(nodeSync.states)
}

func StartNodeSync(reloads map[string]func() error) {
	systemTaskWorkers.Add(1)
	gopool.Go(func() {
		defer systemTaskWorkers.Done()
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-systemTaskStop:
				return
			case <-ticker.C:
				if nodeSync.refresh(reloads) {
					reportSystemInstanceWithLog()
				}
			}
		}
	})
}

// 单个加载器失败不得中断其他类别。禁止把数据库错误、插件源码或配置内容带入节点心跳。
func reloadSyncTopic(reload func() error) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("节点配置加载异常")
		}
	}()
	return reload()
}

func (r *nodeSyncRegistry) refresh(reloads map[string]func() error) bool {
	revisions, err := model.GetLatestSyncRevisions()
	if err != nil {
		if !r.listFailed {
			common.SysError("读取节点同步版本失败")
		}
		r.listFailed = true
		return false
	}
	r.listFailed = false
	changed := false
	for _, topic := range model.SyncTopics() {
		reload := reloads[topic]
		if reload == nil {
			continue
		}
		r.mu.Lock()
		state := r.states[topic]
		r.mu.Unlock()
		revision := revisions[topic]
		if state.AppliedAt != 0 && state.Error == "" && revision <= state.Revision {
			continue
		}
		if err := reloadSyncTopic(reload); err != nil {
			if state.Error != "" {
				continue
			}
			state.Error = nodeSyncFailure
			common.SysError("节点配置加载失败，稍后重试，类别 " + topic)
		} else {
			// 仅确认本轮读取前的版本，加载期间发生的写入不能被跳过。
			state = NodeSyncTopicState{Revision: revision, AppliedAt: common.GetTimestamp()}
		}
		r.mu.Lock()
		r.states[topic] = state
		r.mu.Unlock()
		changed = true
	}
	return changed
}

type NodeSyncTopic struct {
	Topic     string `json:"topic"`
	Revision  int64  `json:"revision"`
	UpdatedAt int64  `json:"updated_at"`
	UpdatedBy string `json:"updated_by"`
}

type NodeSyncNodeTopic struct {
	NodeSyncTopicState
	Synced bool `json:"synced"`
}

type NodeSyncNode struct {
	NodeName string                       `json:"node_name"`
	Online   bool                         `json:"online"`
	Topics   map[string]NodeSyncNodeTopic `json:"topics"`
}

type NodeSyncStatus struct {
	Topics []NodeSyncTopic `json:"topics"`
	Nodes  []NodeSyncNode  `json:"nodes"`
}

func GetNodeSyncStatus() (NodeSyncStatus, error) {
	topics := model.SyncTopics()
	newest, err := model.GetLatestSystemTasks(model.SyncTaskTypes())
	if err != nil {
		return NodeSyncStatus{}, err
	}
	instances, err := model.ListSystemInstances()
	if err != nil {
		return NodeSyncStatus{}, err
	}
	status := NodeSyncStatus{Nodes: make([]NodeSyncNode, 0, len(instances))}
	for _, topic := range topics {
		item := NodeSyncTopic{Topic: topic}
		if task := newest[model.SyncTaskType(topic)]; task != nil {
			var payload model.SyncTaskPayload
			_ = task.DecodePayload(&payload)
			item.Revision, item.UpdatedAt, item.UpdatedBy = task.ID, task.CreatedAt, payload.Node
		}
		status.Topics = append(status.Topics, item)
	}
	now := common.GetTimestamp()
	for _, instance := range instances {
		node := NodeSyncNode{NodeName: instance.NodeName, Online: now-instance.LastSeenAt <= model.SystemInstanceStaleAfterSeconds, Topics: make(map[string]NodeSyncNodeTopic, len(topics))}
		states := instanceSyncStates(instance)
		for _, topic := range status.Topics {
			state := states[topic.Topic]
			if state.Error != "" {
				state.Error = nodeSyncFailure
			}
			node.Topics[topic.Topic] = NodeSyncNodeTopic{NodeSyncTopicState: state, Synced: state.Error == "" && state.AppliedAt > 0 && state.Revision >= topic.Revision}
		}
		status.Nodes = append(status.Nodes, node)
	}
	return status, nil
}

func instanceSyncStates(instance *model.SystemInstance) map[string]NodeSyncTopicState {
	var info struct {
		Sync map[string]NodeSyncTopicState `json:"sync"`
	}
	if common.UnmarshalJsonStr(instance.Info, &info) != nil {
		return nil
	}
	return info.Sync
}

// 主节点只汇总在线节点的确认。旧节点尚未上报、心跳损坏、没有在线节点时均不能推断成功。
func finishAppliedSyncTasks() error {
	pending, err := model.PendingSyncTaskTypes()
	if err != nil || len(pending) == 0 {
		return err
	}
	latest, err := model.GetLatestSystemTasks(pending)
	if err != nil {
		return err
	}
	instances, err := model.ListSystemInstances()
	if err != nil {
		return err
	}
	now := common.GetTimestamp()
	var online []map[string]NodeSyncTopicState
	for _, instance := range instances {
		if now-instance.LastSeenAt <= model.SystemInstanceStaleAfterSeconds {
			online = append(online, instanceSyncStates(instance))
		}
	}
	if len(online) == 0 {
		return nil
	}
	for _, topic := range model.SyncTopics() {
		task := latest[model.SyncTaskType(topic)]
		if task == nil {
			continue
		}
		through := task.ID
		progress := SystemTaskProgress{Total: len(online)}
		message := ""
		for _, states := range online {
			state := states[topic]
			if state.AppliedAt == 0 {
				state.Revision = 0
			}
			if state.Error != "" {
				message = nodeSyncFailure
			}
			through = min(through, state.Revision)
			if state.Revision >= task.ID {
				progress.Processed++
			}
		}
		if through > 0 {
			done := SystemTaskProgress{Total: len(online), Processed: len(online), Progress: 100}
			if err := model.FinishSyncTasks(task.Type, through, done); err != nil {
				return err
			}
		}
		if through < task.ID {
			progress.Progress = progress.Processed * 100 / progress.Total
			if err := model.UpdateSyncTaskProgress(task, progress, message); err != nil {
				return err
			}
		}
	}
	return nil
}
