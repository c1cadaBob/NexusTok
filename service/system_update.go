// Package service - system_update.go
// 该文件实现系统维护更新能力。裸机和 Docker 更新/回滚都从后端校验过的 GitHub
// Release 解析目标版本，并在切换前创建数据备份；裸机校验 SHA256 后原子替换二进制，
// Docker 则通过 Docker Engine API 和 helper 重建正式容器。所有会改变运行形态的动作
// 都挂在 SystemTask 上，便于 Root 管理员观察目标版本、进度、失败原因和数据恢复状态。
package service

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moego/regexp"
	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/logger"
	"github.com/c1cadaBob/NexusTok/model"
)

const (
	systemUpdateDefaultGitHubRepo = "c1cadaBob/NexusTok"
	systemUpdateCacheTTL          = 20 * time.Minute
	systemUpdateMaxDownloadSize   = 500 * 1024 * 1024
	systemUpdateChecksumMaxSize   = 2 * 1024 * 1024

	systemUpdateAllowedDownloadHost = "github.com"

	systemUpdateBuildRelease   = "release"
	systemUpdateBuildSource    = "source"
	systemUpdateBuildContainer = "container"
	systemUpdateActiveKey      = "system_binary_update"

	systemUpdateReleaseStatusPublished = "published"
	systemUpdateReleaseStatusNone      = "none"

	systemUpdateDeploymentBinary           = "binary"
	systemUpdateDeploymentDockerRun        = "docker_run"
	systemUpdateDeploymentDockerCompose    = "docker_compose"
	systemUpdateDeploymentContainerUnknown = "container_unknown"
	systemUpdateDeploymentSource           = "source"

	systemUpdateComparisonNewer   = "newer"
	systemUpdateComparisonLatest  = "latest"
	systemUpdateComparisonOlder   = "older"
	systemUpdateComparisonUnknown = "unknown"

	systemUpdateMethodBinaryReplace = "binary_replace"
	systemUpdateMethodDockerEngine  = "docker_engine"
	systemUpdateMethodDockerCompose = "docker_compose"
	systemUpdateMethodManual        = "manual"

	systemUpdateDefaultDockerImage = "c1cadabob/nexustok:latest"
)

const (
	SystemUpdatePhaseChecking            = "checking"
	SystemUpdatePhaseDownloading         = "downloading"
	SystemUpdatePhaseVerifying           = "verifying"
	SystemUpdatePhaseBackingUp           = "backing_up"
	SystemUpdatePhaseReplacing           = "replacing"
	SystemUpdatePhaseReady               = "ready"
	SystemUpdatePhaseRollingBack         = "rolling_back"
	SystemUpdatePhaseBackingUpData       = "backing_up_data"
	SystemUpdatePhaseRestoringData       = "restoring_data"
	SystemUpdatePhasePullingImage        = "pulling_image"
	SystemUpdatePhaseStartingHelper      = "starting_helper"
	SystemUpdatePhaseRecreatingContainer = "recreating_container"
	SystemUpdatePhaseProbing             = "probing"
)

var (
	systemUpdateAllowedAssetHosts = [...]string{
		"objects.githubusercontent.com",
		"release-assets.githubusercontent.com",
	}
	ErrSystemUpdateUnavailable = errors.New("no system update available")
	ErrSystemUpdateDisabled    = errors.New("system update cannot be applied")
	ErrSystemRollbackDisabled  = errors.New("no other published release is available for rollback")
	ErrSystemUpdateNoRelease   = errors.New("no published GitHub release was found")
	ErrSystemUpdateHandedOff   = errors.New("system update task handed off to docker helper")
)

var (
	systemUpdateSensitiveValuePattern = regexp.MustCompile(`(?i)(["']?\b(?:SESSION_SECRET(?:_FILE)?|SQL_DSN|REDIS_CONN_STRING|DATABASE_URL|MYSQL_DSN|POSTGRES(?:QL)?_DSN|ACCESS[_-]?TOKEN|REFRESH[_-]?TOKEN|API[_-]?KEY|ADMIN[_-]?KEY|AUTHORIZATION|SET[_-]?COOKIE|COOKIE|PASSWORD|PASSPHRASE|SECRET|KEY)\b["']?\s*[:=]\s*)(?:"[^"\r\n]*"|'[^'\r\n]*'|Bearer\s+[^\s,;\]\}]+|[^\s,;\]\}]+)`)
	systemUpdateComposePathPattern    = regexp.MustCompile(`(?i)/(?:[A-Za-z0-9._~%+\-]+/)*[A-Za-z0-9._~%+\-]+\.ya?ml`)
	systemUpdateGitHubRepoPattern     = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	systemUpdateRename                = os.Rename
)

// SystemUpdateInfo 是系统更新检查接口返回给前端的完整视图。
type SystemUpdateInfo struct {
	CurrentVersion         string                   `json:"current_version"`
	LatestVersion          string                   `json:"latest_version"`
	HasUpdate              bool                     `json:"has_update"`
	Cached                 bool                     `json:"cached"`
	ReleaseInfo            *SystemUpdateReleaseInfo `json:"release_info,omitempty"`
	MatchedAsset           *SystemUpdateAsset       `json:"matched_asset,omitempty"`
	ChecksumAsset          *SystemUpdateAsset       `json:"checksum_asset,omitempty"`
	Runtime                SystemUpdateRuntime      `json:"runtime"`
	BuildType              string                   `json:"build_type"`
	DeploymentMode         string                   `json:"deployment_mode"`
	ComparisonStatus       string                   `json:"comparison_status"`
	UpdateMethod           string                   `json:"update_method"`
	TargetImage            string                   `json:"target_image,omitempty"`
	Docker                 *SystemUpdateDockerInfo  `json:"docker,omitempty"`
	AvailableReleases      []SystemUpdateRelease    `json:"available_releases,omitempty"`
	DockerControlAvailable bool                     `json:"docker_control_available"`
	CanApply               bool                     `json:"can_apply"`
	ApplyDisabledReason    string                   `json:"apply_disabled_reason,omitempty"`
	RollbackAvailable      bool                     `json:"rollback_available"`
	Warning                string                   `json:"warning,omitempty"`
	ReleaseStatus          string                   `json:"release_status"`
	ManualUpdateHint       string                   `json:"manual_update_hint,omitempty"`
}

// SystemUpdateRuntime 描述当前进程运行平台，用于前端解释自动更新可用性。
type SystemUpdateRuntime struct {
	GOOS                 string `json:"goos"`
	GOARCH               string `json:"goarch"`
	IsRunningInContainer bool   `json:"is_running_in_container"`
}

// SystemUpdateDockerInfo 描述当前 Docker 部署的可更新信息。
type SystemUpdateDockerInfo struct {
	ContainerID          string `json:"-"`
	ContainerName        string `json:"container_name,omitempty"`
	CurrentImage         string `json:"current_image,omitempty"`
	CurrentImageID       string `json:"current_image_id,omitempty"`
	TargetImage          string `json:"target_image,omitempty"`
	SocketPath           string `json:"-"`
	SocketAvailable      bool   `json:"socket_available"`
	ComposeProject       string `json:"-"`
	ComposeService       string `json:"-"`
	ComposeWorkingDir    string `json:"-"`
	ComposeConfigFiles   string `json:"-"`
	OneTimeEnableCommand string `json:"one_time_enable_command,omitempty"`
	ManualUpdateCommand  string `json:"manual_update_command,omitempty"`
	HealthStatus         string `json:"health_status,omitempty"`
	HealthcheckAvailable bool   `json:"healthcheck_available"`
	HealthcheckDegraded  bool   `json:"healthcheck_degraded"`
}

// SystemUpdateReleaseInfo 是 GitHub Release 中用于维护页展示的字段。
type SystemUpdateReleaseInfo struct {
	TagName     string              `json:"tag_name"`
	Name        string              `json:"name"`
	Body        string              `json:"body"`
	HTMLURL     string              `json:"html_url"`
	PublishedAt string              `json:"published_at"`
	Assets      []SystemUpdateAsset `json:"assets,omitempty"`
}

// SystemUpdateRelease 描述维护页面可以选择的已发布版本及其平台适配结果。
type SystemUpdateRelease struct {
	TagName           string `json:"tag_name"`
	Name              string `json:"name"`
	PublishedAt       string `json:"published_at"`
	HTMLURL           string `json:"html_url"`
	Current           bool   `json:"current"`
	Prerelease        bool   `json:"prerelease"`
	Available         bool   `json:"available"`
	BinaryAvailable   bool   `json:"binary_available"`
	ChecksumAvailable bool   `json:"checksum_available"`
	DockerTargetImage string `json:"docker_target_image,omitempty"`
	UnavailableReason string `json:"unavailable_reason,omitempty"`
}

// SystemUpdateAsset 表示一个 GitHub Release 产物。
type SystemUpdateAsset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"download_url"`
	Size        int64  `json:"size"`
}

// SystemUpdateTaskPayload 保存系统更新任务的目标版本和产物快照。
type SystemUpdateTaskPayload struct {
	TargetVersion string `json:"target_version,omitempty"`
	AssetName     string `json:"asset_name,omitempty"`
	Mode          string `json:"mode,omitempty"`
	TargetImage   string `json:"target_image,omitempty"`
	BackupID      string `json:"backup_id,omitempty"`
}

// SystemUpdateTaskState 是更新/回滚任务的可观察进度。
type SystemUpdateTaskState struct {
	Phase                string `json:"phase"`
	Progress             int    `json:"progress"`
	DownloadedBytes      int64  `json:"downloaded_bytes,omitempty"`
	TotalBytes           int64  `json:"total_bytes,omitempty"`
	TargetVersion        string `json:"target_version,omitempty"`
	AssetName            string `json:"asset_name,omitempty"`
	Mode                 string `json:"mode,omitempty"`
	TargetImage          string `json:"target_image,omitempty"`
	HealthStatus         string `json:"health_status,omitempty"`
	HealthcheckAvailable bool   `json:"healthcheck_available"`
	HealthcheckDegraded  bool   `json:"healthcheck_degraded"`
	BackupID             string `json:"backup_id,omitempty"`
	BackupStatus         string `json:"backup_status,omitempty"`
	RestoreStatus        string `json:"restore_status,omitempty"`
	DataRestoreFailed    bool   `json:"data_restore_failed"`
}

// SystemUpdateTaskResult 保存更新任务完成后的关键信息，方便前端提示重启和回滚。
type SystemUpdateTaskResult struct {
	CurrentVersion       string `json:"current_version"`
	TargetVersion        string `json:"target_version,omitempty"`
	AssetName            string `json:"asset_name,omitempty"`
	SHA256               string `json:"sha256,omitempty"`
	HTMLURL              string `json:"html_url,omitempty"`
	PublishedAt          string `json:"published_at,omitempty"`
	RestartRequired      bool   `json:"restart_required"`
	RollbackAvailable    bool   `json:"rollback_available"`
	Mode                 string `json:"mode,omitempty"`
	TargetImage          string `json:"target_image,omitempty"`
	OldContainerID       string `json:"old_container_id,omitempty"`
	NewContainerID       string `json:"new_container_id,omitempty"`
	HealthStatus         string `json:"health_status,omitempty"`
	HealthcheckAvailable bool   `json:"healthcheck_available"`
	HealthcheckDegraded  bool   `json:"healthcheck_degraded"`
	BackupID             string `json:"backup_id,omitempty"`
	BackupStatus         string `json:"backup_status,omitempty"`
	RestoreStatus        string `json:"restore_status,omitempty"`
	DataRestoreFailed    bool   `json:"data_restore_failed"`
}

// SystemRestartResult 描述一次重启请求是否已被调度。
type SystemRestartResult struct {
	RestartSupported bool   `json:"restart_supported"`
	RestartScheduled bool   `json:"restart_scheduled"`
	ManualRequired   bool   `json:"manual_required"`
	Message          string `json:"message"`
}

// SystemUpdateGitHubClient 抽象 GitHub Release 请求，便于测试中替换为本地实现。
type SystemUpdateGitHubClient interface {
	FetchLatestRelease(ctx context.Context, repo string) (*systemUpdateGitHubRelease, error)
	ListReleases(ctx context.Context, repo string) ([]*systemUpdateGitHubRelease, error)
	DownloadFile(ctx context.Context, rawURL string, dest string, maxSize int64, onProgress func(downloaded, total int64)) error
	FetchFile(ctx context.Context, rawURL string, maxSize int64) ([]byte, error)
}

type systemUpdateGitHubRelease struct {
	TagName     string                    `json:"tag_name"`
	Name        string                    `json:"name"`
	Body        string                    `json:"body"`
	PublishedAt string                    `json:"published_at"`
	HTMLURL     string                    `json:"html_url"`
	Draft       bool                      `json:"draft"`
	Prerelease  bool                      `json:"prerelease"`
	Assets      []systemUpdateGitHubAsset `json:"assets"`
}

type systemUpdateGitHubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type systemUpdateHTTPClient struct {
	metadataClient       *http.Client
	downloadClient       *http.Client
	downloadURLValidator func(string) error
	metadataURLValidator func(string) error
}

// NewSystemUpdateHTTPClient 创建默认 GitHub Release 客户端。
//
// 元数据请求和下载请求使用不同超时：检查更新应快速返回，二进制下载则允许更长时间。
func NewSystemUpdateHTTPClient() SystemUpdateGitHubClient {
	return &systemUpdateHTTPClient{
		metadataClient: &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: systemUpdateRedirectChecker(validateSystemUpdateGitHubAPIURL),
		},
		downloadClient: &http.Client{
			Timeout:       10 * time.Minute,
			CheckRedirect: systemUpdateRedirectChecker(validateSystemUpdateDownloadURL),
		},
		metadataURLValidator: validateSystemUpdateGitHubAPIURL,
		downloadURLValidator: validateSystemUpdateDownloadURL,
	}
}

// SystemUpdateService 封装系统更新检查、执行、回滚和重启。
type SystemUpdateService struct {
	githubClient SystemUpdateGitHubClient

	currentVersionFn     func() string
	goosFn               func() string
	goarchFn             func() string
	isContainerFn        func() bool
	executableFn         func() (string, error)
	evalSymlinksFn       func(string) (string, error)
	dockerSocketPathFn   func() string
	currentContainerIDFn func() string
	nowFn                func() time.Time
	backupFn             func(context.Context, string) (*SystemUpdateBackup, error)
	restoreFn            func(context.Context, string) error

	cacheMu  sync.Mutex
	cached   *SystemUpdateInfo
	cachedAt time.Time
}

var defaultSystemUpdateService = NewSystemUpdateService(NewSystemUpdateHTTPClient())

// getSystemUpdateGitHubRepo 返回系统更新使用的 GitHub 仓库。
//
// 这里不能依赖 Go module 路径：历史 module path 仍是 github.com/c1cada/NexusTok，
// 但真实 Release 仓库可能迁移 owner。通过环境变量允许私有部署指向自己的 fork，
// 默认值则使用当前项目实际远程仓库，避免维护页查询不存在的 owner 后只暴露 404。
func getSystemUpdateGitHubRepo() string {
	repo := strings.TrimSpace(common.GetEnvOrDefaultString("SYSTEM_UPDATE_GITHUB_REPO", systemUpdateDefaultGitHubRepo))
	if repo == "" {
		return systemUpdateDefaultGitHubRepo
	}
	return repo
}

// NewSystemUpdateService 创建系统更新服务。
func NewSystemUpdateService(githubClient SystemUpdateGitHubClient) *SystemUpdateService {
	return &SystemUpdateService{
		githubClient:         githubClient,
		currentVersionFn:     func() string { return common.Version },
		goosFn:               func() string { return runtime.GOOS },
		goarchFn:             func() string { return runtime.GOARCH },
		isContainerFn:        common.IsRunningInContainer,
		executableFn:         os.Executable,
		evalSymlinksFn:       filepath.EvalSymlinks,
		dockerSocketPathFn:   systemUpdateDockerSocketPath,
		currentContainerIDFn: systemUpdateCurrentContainerID,
		nowFn:                time.Now,
		backupFn:             CreateSystemUpdateBackup,
		restoreFn:            RestoreSystemUpdateBackup,
	}
}

func init() {
	RegisterSystemTaskHandler(systemUpdateHandler{})
	RegisterSystemTaskHandler(systemRollbackHandler{})
}

// CheckLatestSystemUpdate 使用默认服务检查最新版本。
func CheckLatestSystemUpdate(ctx context.Context, force bool) (*SystemUpdateInfo, error) {
	return defaultSystemUpdateService.CheckLatest(ctx, force)
}

// StartSystemUpdateTask 创建系统更新任务。
//
// 创建任务前会先做一次强制检查，避免在 Docker、源码构建或无可用产物时排入必然失败的
// 后台任务。任务执行时仍会再次检查并校验下载内容，保证使用最新 Release 状态。
func StartSystemUpdateTask(ctx context.Context) (*model.SystemTask, error) {
	activeTask, err := model.GetActiveSystemTaskByActiveKey(systemUpdateActiveKey)
	if err != nil {
		return nil, err
	}
	if activeTask != nil {
		return activeTask, nil
	}

	info, err := CheckLatestSystemUpdate(ctx, true)
	if err != nil {
		return nil, err
	}
	targetRelease := selectLatestAvailableRelease(info)
	if targetRelease == nil ||
		targetRelease.Current ||
		(info.ComparisonStatus != systemUpdateComparisonOlder &&
			info.ComparisonStatus != systemUpdateComparisonUnknown) {
		return nil, ErrSystemUpdateUnavailable
	}
	if !info.CanApply {
		if info.ApplyDisabledReason != "" {
			return nil, fmt.Errorf("%w: %s", ErrSystemUpdateDisabled, info.ApplyDisabledReason)
		}
		return nil, ErrSystemUpdateDisabled
	}

	payload := SystemUpdateTaskPayload{
		TargetVersion: targetRelease.TagName,
		Mode:          info.DeploymentMode,
		TargetImage:   targetRelease.DockerTargetImage,
	}
	if !info.Runtime.IsRunningInContainer {
		release, resolveErr := defaultSystemUpdateService.resolveTargetRelease(ctx, info, targetRelease.TagName)
		if resolveErr != nil {
			return nil, resolveErr
		}
		asset := matchSystemUpdateAsset(
			convertSystemUpdateRelease(release).Assets,
			info.Runtime.GOOS,
			info.Runtime.GOARCH,
			release.TagName,
		)
		if asset != nil {
			payload.AssetName = asset.Name
		}
	}

	task, created, err := model.CreateSystemTaskWithActiveKeyIfAbsent(model.SystemTaskTypeSystemUpdate, systemUpdateActiveKey, payload, SystemUpdateTaskState{
		Phase:         SystemUpdatePhaseChecking,
		Progress:      0,
		TargetVersion: payload.TargetVersion,
		AssetName:     payload.AssetName,
		Mode:          payload.Mode,
		TargetImage:   payload.TargetImage,
	})
	if err != nil {
		return nil, err
	}
	if created {
		notifySystemTaskRunner()
	}
	return task, nil
}

func selectLatestAvailableRelease(info *SystemUpdateInfo) *SystemUpdateRelease {
	if info == nil {
		return nil
	}
	for index := range info.AvailableReleases {
		release := &info.AvailableReleases[index]
		if release.Available {
			return release
		}
	}
	return nil
}

func selectLatestAvailableNonCurrentRelease(info *SystemUpdateInfo) *SystemUpdateRelease {
	if info == nil {
		return nil
	}
	for index := range info.AvailableReleases {
		release := &info.AvailableReleases[index]
		if release.Available && !release.Current {
			return release
		}
	}
	return nil
}

// StartSystemRollbackTask 创建系统回滚任务。
func StartSystemRollbackTask(ctx context.Context, targetVersion string) (*model.SystemTask, error) {
	activeTask, err := model.GetActiveSystemTaskByActiveKey(systemUpdateActiveKey)
	if err != nil {
		return nil, err
	}
	if activeTask != nil {
		return activeTask, nil
	}

	info, err := defaultSystemUpdateService.CheckLatest(ctx, true)
	if err != nil {
		return nil, err
	}
	release, err := defaultSystemUpdateService.resolveTargetRelease(ctx, info, targetVersion)
	if err != nil {
		return nil, err
	}
	candidate := defaultSystemUpdateService.describeRelease(release, info)
	payload := SystemUpdateTaskPayload{
		TargetVersion: release.TagName,
		Mode:          info.DeploymentMode,
		TargetImage:   candidate.DockerTargetImage,
	}
	if !info.Runtime.IsRunningInContainer {
		asset := matchSystemUpdateAsset(convertSystemUpdateRelease(release).Assets, info.Runtime.GOOS, info.Runtime.GOARCH, release.TagName)
		if asset != nil {
			payload.AssetName = asset.Name
		}
	}
	task, created, err := model.CreateSystemTaskWithActiveKeyIfAbsent(
		model.SystemTaskTypeSystemRollback,
		systemUpdateActiveKey,
		payload,
		SystemUpdateTaskState{
			Phase:         SystemUpdatePhaseRollingBack,
			Progress:      0,
			TargetVersion: payload.TargetVersion,
			Mode:          payload.Mode,
			TargetImage:   payload.TargetImage,
		},
	)
	if err != nil {
		return nil, err
	}
	if created {
		notifySystemTaskRunner()
	}
	return task, nil
}

// RestartSystemService 调度服务重启。
//
// Linux 裸机部署通常由 systemd/supervisor 配置 Restart=always；这里延迟退出当前进程，
// 给 HTTP 响应和日志留出刷写时间。非 Linux 平台不假定进程管理器能力，只返回手动重启提示。
func RestartSystemService() SystemRestartResult {
	return restartSystemService()
}

// CheckLatest 检查最新 GitHub Release，并补充当前部署是否允许自动应用。
func (s *SystemUpdateService) CheckLatest(ctx context.Context, force bool) (*SystemUpdateInfo, error) {
	if !force {
		if cached := s.getCachedInfo(); cached != nil {
			return cached, nil
		}
	}

	releases, err := s.githubClient.ListReleases(ctx, getSystemUpdateGitHubRepo())
	if err != nil {
		if errors.Is(err, ErrSystemUpdateNoRelease) {
			info := s.buildNoReleaseInfo()
			s.setCachedInfo(info)
			return cloneSystemUpdateInfo(info), nil
		}
		if cached := s.getCachedInfo(); cached != nil {
			cached.Warning = "Using cached update data: " + SystemUpdateErrorMessage(err)
			return cached, nil
		}
		return nil, err
	}

	publishedReleases := make([]*systemUpdateGitHubRelease, 0, len(releases))
	for _, release := range releases {
		if release == nil || release.Draft ||
			strings.TrimSpace(release.PublishedAt) == "" {
			continue
		}
		if _, ok := parseSystemUpdateVersion(release.TagName); !ok {
			continue
		}
		publishedReleases = append(publishedReleases, release)
	}
	releases = publishedReleases
	if len(releases) == 0 {
		info := s.buildNoReleaseInfo()
		s.setCachedInfo(info)
		return cloneSystemUpdateInfo(info), nil
	}
	sort.SliceStable(releases, func(i, j int) bool {
		left, leftOK := parseSystemUpdateVersion(releases[i].TagName)
		right, rightOK := parseSystemUpdateVersion(releases[j].TagName)
		if leftOK && rightOK {
			return compareParsedSystemUpdateVersion(left, right) > 0
		}
		return releases[i].PublishedAt > releases[j].PublishedAt
	})
	info := s.buildUpdateInfo(releases)
	s.setCachedInfo(info)
	return cloneSystemUpdateInfo(info), nil
}

func (s *SystemUpdateService) buildNoReleaseInfo() *SystemUpdateInfo {
	currentVersion := strings.TrimSpace(s.currentVersionFn())
	_, currentOK := parseSystemUpdateVersion(currentVersion)
	buildType := s.buildType(currentOK)
	info := &SystemUpdateInfo{
		CurrentVersion: currentVersion,
		LatestVersion:  "",
		HasUpdate:      false,
		Runtime: SystemUpdateRuntime{
			GOOS:                 s.goosFn(),
			GOARCH:               s.goarchFn(),
			IsRunningInContainer: s.isContainerFn(),
		},
		BuildType:           buildType,
		DeploymentMode:      s.deploymentMode(buildType),
		ComparisonStatus:    systemUpdateComparisonUnknown,
		UpdateMethod:        systemUpdateMethodManual,
		RollbackAvailable:   false,
		ReleaseStatus:       systemUpdateReleaseStatusNone,
		ManualUpdateHint:    systemUpdateManualUpdateHint(buildType),
		CanApply:            false,
		ApplyDisabledReason: "No published GitHub release was found.",
		Warning:             "No published GitHub release was found.",
	}
	s.enrichDockerInfo(context.Background(), info)
	s.syncApplicability(info)
	return info
}

func (s *SystemUpdateService) buildUpdateInfo(releases []*systemUpdateGitHubRelease) *SystemUpdateInfo {
	release := releases[0]
	currentVersion := strings.TrimSpace(s.currentVersionFn())
	latestVersion := strings.TrimSpace(release.TagName)
	if latestVersion == "" {
		latestVersion = strings.TrimSpace(release.Name)
	}

	currentParsed, currentOK := parseSystemUpdateVersion(currentVersion)
	latestParsed, latestOK := parseSystemUpdateVersion(latestVersion)
	hasUpdate := false
	comparisonStatus := systemUpdateComparisonUnknown
	warning := ""
	if currentOK && latestOK {
		compareResult := compareParsedSystemUpdateVersion(currentParsed, latestParsed)
		switch {
		case compareResult < 0:
			comparisonStatus = systemUpdateComparisonOlder
			hasUpdate = true
		case compareResult == 0:
			comparisonStatus = systemUpdateComparisonLatest
		default:
			comparisonStatus = systemUpdateComparisonNewer
		}
	} else {
		warning = "Unable to compare current version with latest release."
	}

	releaseInfo := convertSystemUpdateRelease(release)
	matchedAsset := matchSystemUpdateAsset(releaseInfo.Assets, s.goosFn(), s.goarchFn(), latestVersion)
	checksumAsset := matchSystemUpdateChecksumAsset(releaseInfo.Assets, s.goosFn(), latestVersion)
	info := &SystemUpdateInfo{
		CurrentVersion: currentVersion,
		LatestVersion:  latestVersion,
		HasUpdate:      hasUpdate,
		ReleaseInfo:    releaseInfo,
		MatchedAsset:   matchedAsset,
		ChecksumAsset:  checksumAsset,
		Runtime: SystemUpdateRuntime{
			GOOS:                 s.goosFn(),
			GOARCH:               s.goarchFn(),
			IsRunningInContainer: s.isContainerFn(),
		},
		BuildType:         s.buildType(currentOK),
		DeploymentMode:    s.deploymentMode(s.buildType(currentOK)),
		ComparisonStatus:  comparisonStatus,
		UpdateMethod:      systemUpdateMethodManual,
		RollbackAvailable: false,
		Warning:           warning,
		ReleaseStatus:     systemUpdateReleaseStatusPublished,
	}
	s.enrichDockerInfo(context.Background(), info)
	info.AvailableReleases = s.buildAvailableReleases(releases, info)
	if targetRelease := selectLatestAvailableNonCurrentRelease(info); targetRelease != nil {
		for _, candidate := range releases {
			if candidate == nil || strings.TrimSpace(candidate.TagName) != targetRelease.TagName {
				continue
			}
			assets := convertSystemUpdateRelease(candidate).Assets
			info.MatchedAsset = matchSystemUpdateAsset(assets, s.goosFn(), s.goarchFn(), candidate.TagName)
			info.ChecksumAsset = matchSystemUpdateChecksumAsset(assets, s.goosFn(), candidate.TagName)
			break
		}
	}
	if s.isContainerFn() {
		if targetRelease := selectLatestAvailableRelease(info); targetRelease != nil && !targetRelease.Current {
			info.TargetImage = targetRelease.DockerTargetImage
		}
		if info.Docker != nil {
			info.Docker.TargetImage = info.TargetImage
		}
	}
	info.RollbackAvailable = slices.ContainsFunc(info.AvailableReleases, func(item SystemUpdateRelease) bool {
		return item.Available && !item.Current
	})
	s.syncApplicability(info)
	return info
}

func (s *SystemUpdateService) buildAvailableReleases(releases []*systemUpdateGitHubRelease, info *SystemUpdateInfo) []SystemUpdateRelease {
	currentVersion := strings.TrimSpace(s.currentVersionFn())
	repositoryImage := ""
	if info != nil && info.Docker != nil {
		repositoryImage = info.Docker.CurrentImage
	}
	if repositoryImage == "" {
		repositoryImage = systemUpdateDefaultDockerImage
	}
	result := make([]SystemUpdateRelease, 0, len(releases))
	for _, release := range releases {
		if release == nil || release.Draft || strings.TrimSpace(release.PublishedAt) == "" {
			continue
		}
		tagName := strings.TrimSpace(release.TagName)
		if _, ok := parseSystemUpdateVersion(tagName); !ok {
			continue
		}
		matchedAsset := matchSystemUpdateAsset(
			convertSystemUpdateRelease(release).Assets,
			s.goosFn(),
			s.goarchFn(),
			tagName,
		)
		checksumAsset := matchSystemUpdateChecksumAsset(
			convertSystemUpdateRelease(release).Assets,
			s.goosFn(),
			tagName,
		)
		item := SystemUpdateRelease{
			TagName:     tagName,
			Name:        release.Name,
			PublishedAt: release.PublishedAt,
			HTMLURL:     release.HTMLURL,
			Current:     systemUpdateVersionsEqual(tagName, currentVersion),
			Prerelease:  release.Prerelease,
		}
		if s.isContainerFn() {
			item.DockerTargetImage = systemUpdateDockerImageForVersion(repositoryImage, tagName)
			item.Available = item.DockerTargetImage != ""
		} else {
			item.BinaryAvailable = matchedAsset != nil
			item.ChecksumAvailable = checksumAsset != nil
			item.Available = item.BinaryAvailable && item.ChecksumAvailable
		}
		if !item.Available {
			switch {
			case !s.isContainerFn() && matchedAsset == nil:
				item.UnavailableReason = fmt.Sprintf("No compatible release asset found for %s/%s.", s.goosFn(), s.goarchFn())
			case !s.isContainerFn() && checksumAsset == nil:
				item.UnavailableReason = "No checksum file is available for this platform."
			default:
				item.UnavailableReason = "No compatible target image is available."
			}
		}
		result = append(result, item)
	}
	return result
}

func (s *SystemUpdateService) resolveTargetRelease(ctx context.Context, info *SystemUpdateInfo, targetVersion string) (*systemUpdateGitHubRelease, error) {
	targetVersion = strings.TrimSpace(targetVersion)
	if targetVersion == "" {
		return nil, errors.New("target version is required")
	}
	if _, ok := parseSystemUpdateVersion(targetVersion); !ok {
		return nil, errors.New("target version must be a semantic version tag")
	}
	releases, err := s.githubClient.ListReleases(ctx, getSystemUpdateGitHubRepo())
	if err != nil {
		return nil, err
	}
	currentVersion := strings.TrimSpace(s.currentVersionFn())
	for _, release := range releases {
		if release == nil || release.Draft ||
			strings.TrimSpace(release.PublishedAt) == "" ||
			strings.TrimSpace(release.TagName) != targetVersion {
			continue
		}
		if systemUpdateVersionsEqual(targetVersion, currentVersion) {
			return nil, errors.New("target version is already running")
		}
		candidate := s.describeRelease(release, info)
		if !candidate.Available {
			if candidate.UnavailableReason != "" {
				return nil, errors.New(candidate.UnavailableReason)
			}
			return nil, ErrSystemUpdateDisabled
		}
		return release, nil
	}
	return nil, errors.New("target version is not a published GitHub release")
}

func (s *SystemUpdateService) describeRelease(release *systemUpdateGitHubRelease, info *SystemUpdateInfo) SystemUpdateRelease {
	if release == nil {
		return SystemUpdateRelease{}
	}
	assets := convertSystemUpdateRelease(release).Assets
	item := SystemUpdateRelease{
		TagName:     release.TagName,
		Name:        release.Name,
		PublishedAt: release.PublishedAt,
		HTMLURL:     release.HTMLURL,
		Prerelease:  release.Prerelease,
		Current:     strings.TrimSpace(release.TagName) == strings.TrimSpace(s.currentVersionFn()),
	}
	if s.isContainerFn() {
		currentImage := ""
		if info != nil && info.Docker != nil {
			currentImage = info.Docker.CurrentImage
		}
		item.DockerTargetImage = systemUpdateDockerImageForVersion(currentImage, release.TagName)
		item.Available = item.DockerTargetImage != ""
	} else {
		item.BinaryAvailable = matchSystemUpdateAsset(assets, s.goosFn(), s.goarchFn(), release.TagName) != nil
		item.ChecksumAvailable = matchSystemUpdateChecksumAsset(assets, s.goosFn(), release.TagName) != nil
		item.Available = item.BinaryAvailable && item.ChecksumAvailable
	}
	if !item.Available {
		if !s.isContainerFn() && !item.BinaryAvailable {
			item.UnavailableReason = fmt.Sprintf("No compatible release asset found for %s/%s.", s.goosFn(), s.goarchFn())
		} else if !s.isContainerFn() && !item.ChecksumAvailable {
			item.UnavailableReason = "No checksum file is available for this platform."
		} else {
			item.UnavailableReason = "No compatible target image is available."
		}
	}
	return item
}

func (s *SystemUpdateService) buildType(versionComparable bool) string {
	if s.isContainerFn() {
		return systemUpdateBuildContainer
	}
	version := strings.TrimSpace(s.currentVersionFn())
	if version == "" || version == "v0.0.0" || version == "0.0.0" || !versionComparable {
		return systemUpdateBuildSource
	}
	return systemUpdateBuildRelease
}

func (s *SystemUpdateService) deploymentMode(buildType string) string {
	switch buildType {
	case systemUpdateBuildContainer:
		return systemUpdateDeploymentContainerUnknown
	case systemUpdateBuildSource:
		return systemUpdateDeploymentSource
	default:
		return systemUpdateDeploymentBinary
	}
}

func (s *SystemUpdateService) syncApplicability(info *SystemUpdateInfo) {
	switch {
	case info.BuildType == systemUpdateBuildContainer:
		s.syncDockerApplicability(info)
	case info.ReleaseStatus == systemUpdateReleaseStatusNone:
		info.CanApply = false
		info.ApplyDisabledReason = "No published GitHub release was found."
		info.ManualUpdateHint = systemUpdateManualUpdateHint(info.BuildType)
	case !info.HasUpdate:
		info.CanApply = false
		info.ApplyDisabledReason = "Already running the latest version."
	case info.BuildType == systemUpdateBuildSource:
		info.CanApply = false
		info.ApplyDisabledReason = "Source or development builds cannot be replaced safely from the dashboard."
		info.ManualUpdateHint = systemUpdateManualUpdateHint(info.BuildType)
	case info.Runtime.GOOS == "windows":
		info.CanApply = false
		info.ApplyDisabledReason = "Automatic replacement is not supported while a Windows executable is running."
		info.ManualUpdateHint = "Download the matching Windows release asset, stop the service, replace the executable, and start it again manually."
	case info.MatchedAsset == nil:
		info.CanApply = false
		info.ApplyDisabledReason = fmt.Sprintf("No compatible release asset found for %s/%s.", info.Runtime.GOOS, info.Runtime.GOARCH)
	case info.ChecksumAsset == nil:
		info.CanApply = false
		info.ApplyDisabledReason = "No checksum file is available for this platform."
	default:
		info.CanApply = true
		info.ApplyDisabledReason = ""
	}
}

func (s *SystemUpdateService) syncDockerApplicability(info *SystemUpdateInfo) {
	info.UpdateMethod = systemUpdateMethodDockerEngine
	if info.DeploymentMode == systemUpdateDeploymentDockerCompose {
		// 第一版仍通过 Docker Engine helper 原子重建当前容器；Compose 标签用于识别和展示
		// 手动命令。这样不依赖镜像内 docker CLI，也避免把 compose 文件路径挂入应用容器。
		info.UpdateMethod = systemUpdateMethodDockerCompose
	}
	if info.TargetImage == "" {
		if release := selectLatestAvailableRelease(info); release != nil && !release.Current {
			info.TargetImage = release.DockerTargetImage
		}
	}
	if info.Docker != nil {
		info.DockerControlAvailable = info.Docker.SocketAvailable
	}
	if !info.DockerControlAvailable {
		info.CanApply = false
		info.ApplyDisabledReason = "Docker automatic updates require mounting /var/run/docker.sock into the NexusTok container."
		info.ManualUpdateHint = systemUpdateManualUpdateHint(info.BuildType)
		return
	}
	targetRelease := selectLatestAvailableRelease(info)
	if targetRelease == nil ||
		targetRelease.Current ||
		(info.ComparisonStatus != systemUpdateComparisonOlder &&
			info.ComparisonStatus != systemUpdateComparisonUnknown) {
		info.CanApply = false
		info.ApplyDisabledReason = "No other published release is available for this deployment."
		return
	}
	info.CanApply = true
	info.ApplyDisabledReason = ""
	if info.ReleaseStatus == systemUpdateReleaseStatusNone {
		info.Warning = "No published GitHub release was found. Docker update will pull the configured target image."
	}
}

func systemUpdateManualUpdateHint(buildType string) string {
	switch buildType {
	case systemUpdateBuildContainer:
		return systemUpdateDockerManualUpdateHint()
	case systemUpdateBuildSource:
		return "Source or development builds should be updated by pulling the latest code, rebuilding, and restarting the service manually."
	default:
		return "Publish a GitHub Release with matching binary assets and checksums before applying dashboard updates."
	}
}

func systemUpdateDockerManualUpdateHint() string {
	return "Docker deployments should update by pulling c1cadabob/nexustok:latest and recreating the container with the same mounted data directories."
}

// RollbackAvailable 保留兼容调用入口；可回滚性现在由已发布版本列表决定。
func (s *SystemUpdateService) RollbackAvailable() bool {
	return false
}

// PerformUpdate 下载并替换当前可执行文件。
func (s *SystemUpdateService) PerformUpdate(ctx context.Context, task *model.SystemTask, runnerID string) (*SystemUpdateTaskResult, error) {
	state := SystemUpdateTaskState{Phase: SystemUpdatePhaseChecking, Progress: 5}
	if err := updateSystemUpdateTaskState(task, runnerID, state); err != nil {
		return nil, err
	}

	info, err := s.CheckLatest(ctx, true)
	if err != nil {
		return nil, err
	}
	payload := SystemUpdateTaskPayload{}
	if task != nil {
		if err := task.DecodePayload(&payload); err != nil {
			return nil, fmt.Errorf("decode system update payload failed: %w", err)
		}
	}
	if payload.TargetVersion == "" {
		payload.TargetVersion = info.LatestVersion
	}
	release, err := s.resolveTargetRelease(ctx, info, payload.TargetVersion)
	if err != nil {
		return nil, err
	}
	if info.BuildType == systemUpdateBuildContainer {
		payload.TargetImage = systemUpdateDockerImageForVersion(info.Docker.CurrentImage, release.TagName)
		if payload.TargetImage == "" {
			return nil, ErrSystemUpdateDisabled
		}
		info.TargetImage = payload.TargetImage
		info.LatestVersion = release.TagName
		return s.HandOffDockerUpdate(ctx, task, runnerID, info, release.TagName)
	}
	releaseInfo := convertSystemUpdateRelease(release)
	matchedAsset := matchSystemUpdateAsset(releaseInfo.Assets, s.goosFn(), s.goarchFn(), release.TagName)
	checksumAsset := matchSystemUpdateChecksumAsset(releaseInfo.Assets, s.goosFn(), release.TagName)
	if matchedAsset == nil || checksumAsset == nil {
		return nil, ErrSystemUpdateDisabled
	}

	if err := validateSystemUpdateDownloadURL(matchedAsset.DownloadURL); err != nil {
		return nil, fmt.Errorf("invalid release asset URL: %w", err)
	}
	if err := validateSystemUpdateDownloadURL(checksumAsset.DownloadURL); err != nil {
		return nil, fmt.Errorf("invalid checksum asset URL: %w", err)
	}

	exePath, err := s.executablePath()
	if err != nil {
		return nil, err
	}
	executableInfo, err := os.Stat(exePath)
	if err != nil {
		return nil, fmt.Errorf("stat current executable failed: %w", err)
	}
	if !executableInfo.Mode().IsRegular() || executableInfo.Size() <= 0 {
		return nil, errors.New("current executable is not a regular non-empty file")
	}
	exeDir := filepath.Dir(exePath)
	tempDir, err := os.MkdirTemp(exeDir, ".nexustok-update-*")
	if err != nil {
		return nil, fmt.Errorf("create update temp dir failed: %w", err)
	}
	defer func() { _ = os.RemoveAll(tempDir) }()

	assetName := filepath.Base(matchedAsset.Name)
	downloadPath := filepath.Join(tempDir, assetName)
	state = SystemUpdateTaskState{
		Phase:         SystemUpdatePhaseDownloading,
		Progress:      10,
		TargetVersion: release.TagName,
		AssetName:     assetName,
		TotalBytes:    matchedAsset.Size,
	}
	if err := updateSystemUpdateTaskState(task, runnerID, state); err != nil {
		return nil, err
	}

	progressReporter := newSystemUpdateDownloadProgressReporter(task, runnerID, state)
	if err := s.githubClient.DownloadFile(ctx, matchedAsset.DownloadURL, downloadPath, systemUpdateMaxDownloadSize, progressReporter); err != nil {
		return nil, fmt.Errorf("download update failed: %w", err)
	}

	state.Phase = SystemUpdatePhaseVerifying
	state.Progress = 75
	if err := updateSystemUpdateTaskState(task, runnerID, state); err != nil {
		return nil, err
	}

	checksumData, err := s.githubClient.FetchFile(ctx, checksumAsset.DownloadURL, systemUpdateChecksumMaxSize)
	if err != nil {
		return nil, fmt.Errorf("download checksum failed: %w", err)
	}
	actualSHA256, err := verifySystemUpdateChecksum(downloadPath, assetName, checksumData)
	if err != nil {
		return nil, err
	}

	if err := validateSystemUpdateBinary(downloadPath, s.goosFn(), executableInfo.Mode().Perm()); err != nil {
		return nil, err
	}

	state.Phase = SystemUpdatePhaseBackingUpData
	state.Progress = 80
	if err := updateSystemUpdateTaskState(task, runnerID, state); err != nil {
		return nil, err
	}
	backup, err := s.createUpdateBackup(ctx, task, runnerID, release.TagName, state)
	if err != nil {
		return nil, err
	}
	state.BackupID = backup.ID
	state.BackupStatus = backup.Status
	state.Progress = 90
	if err := updateSystemUpdateTaskState(task, runnerID, state); err != nil {
		return nil, err
	}

	state.Phase = SystemUpdatePhaseReplacing
	state.Progress = 95
	if err := updateSystemUpdateTaskState(task, runnerID, state); err != nil {
		return nil, err
	}

	if err := replaceSystemUpdateExecutableAtomically(exePath, downloadPath); err != nil {
		return nil, err
	}

	state.Phase = SystemUpdatePhaseReady
	state.Progress = 100
	if err := updateSystemUpdateTaskState(task, runnerID, state); err != nil {
		return nil, err
	}

	return &SystemUpdateTaskResult{
		CurrentVersion:    info.CurrentVersion,
		TargetVersion:     release.TagName,
		AssetName:         assetName,
		SHA256:            actualSHA256,
		HTMLURL:           release.HTMLURL,
		PublishedAt:       release.PublishedAt,
		RestartRequired:   true,
		RollbackAvailable: false,
		Mode:              systemUpdateDeploymentBinary,
		BackupID:          backup.ID,
		BackupStatus:      backup.Status,
	}, nil
}

// PerformRollback 下载指定发布版本并替换当前可执行文件。
func (s *SystemUpdateService) PerformRollback(ctx context.Context, task *model.SystemTask, runnerID string) (*SystemUpdateTaskResult, error) {
	if s.isContainerFn() {
		payload := SystemUpdateTaskPayload{}
		if task != nil {
			if err := task.DecodePayload(&payload); err != nil {
				return nil, fmt.Errorf("decode system rollback payload failed: %w", err)
			}
		}
		info, err := s.CheckLatest(ctx, true)
		if err != nil {
			return nil, err
		}
		release, err := s.resolveTargetRelease(ctx, info, payload.TargetVersion)
		if err != nil {
			return nil, err
		}
		info.TargetImage = systemUpdateDockerImageForVersion(info.Docker.CurrentImage, release.TagName)
		info.LatestVersion = release.TagName
		return s.HandOffDockerRollback(ctx, task, runnerID, info, release.TagName)
	}
	if s.goosFn() == "windows" {
		return nil, fmt.Errorf("%w: automatic executable rollback is not supported while a Windows process is running", ErrSystemUpdateDisabled)
	}
	state := SystemUpdateTaskState{Phase: SystemUpdatePhaseRollingBack, Progress: 20}
	if err := updateSystemUpdateTaskState(task, runnerID, state); err != nil {
		return nil, err
	}

	exePath, err := s.executablePath()
	if err != nil {
		return nil, err
	}
	payload := SystemUpdateTaskPayload{}
	if task != nil {
		if err := task.DecodePayload(&payload); err != nil {
			return nil, fmt.Errorf("decode system rollback payload failed: %w", err)
		}
	}
	info, err := s.CheckLatest(ctx, true)
	if err != nil {
		return nil, err
	}
	release, err := s.resolveTargetRelease(ctx, info, payload.TargetVersion)
	if err != nil {
		return nil, err
	}
	releaseInfo := convertSystemUpdateRelease(release)
	matchedAsset := matchSystemUpdateAsset(releaseInfo.Assets, s.goosFn(), s.goarchFn(), release.TagName)
	checksumAsset := matchSystemUpdateChecksumAsset(releaseInfo.Assets, s.goosFn(), release.TagName)
	if matchedAsset == nil || checksumAsset == nil {
		return nil, ErrSystemUpdateDisabled
	}
	if err := validateSystemUpdateDownloadURL(matchedAsset.DownloadURL); err != nil {
		return nil, fmt.Errorf("invalid rollback asset URL: %w", err)
	}
	if err := validateSystemUpdateDownloadURL(checksumAsset.DownloadURL); err != nil {
		return nil, fmt.Errorf("invalid rollback checksum URL: %w", err)
	}
	tempDir, err := os.MkdirTemp(filepath.Dir(exePath), ".nexustok-rollback-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tempDir) }()
	assetName := filepath.Base(matchedAsset.Name)
	downloadPath := filepath.Join(tempDir, assetName)
	if err := s.githubClient.DownloadFile(ctx, matchedAsset.DownloadURL, downloadPath, systemUpdateMaxDownloadSize, nil); err != nil {
		return nil, fmt.Errorf("download rollback update failed: %w", err)
	}
	checksumData, err := s.githubClient.FetchFile(ctx, checksumAsset.DownloadURL, systemUpdateChecksumMaxSize)
	if err != nil {
		return nil, fmt.Errorf("download rollback checksum failed: %w", err)
	}
	actualSHA256, err := verifySystemUpdateChecksum(downloadPath, assetName, checksumData)
	if err != nil {
		return nil, err
	}
	executableInfo, err := os.Stat(exePath)
	if err != nil {
		return nil, err
	}
	if err := validateSystemUpdateBinary(downloadPath, s.goosFn(), executableInfo.Mode().Perm()); err != nil {
		return nil, err
	}
	state.Phase = SystemUpdatePhaseBackingUpData
	state.Progress = 70
	if err := updateSystemUpdateTaskState(task, runnerID, state); err != nil {
		return nil, err
	}
	backup, err := s.createUpdateBackup(ctx, task, runnerID, release.TagName, state)
	if err != nil {
		return nil, err
	}
	if err := replaceSystemUpdateExecutableAtomically(exePath, downloadPath); err != nil {
		return nil, err
	}
	state.Phase = SystemUpdatePhaseReady
	state.Progress = 100
	state.BackupID = backup.ID
	state.BackupStatus = backup.Status
	if err := updateSystemUpdateTaskState(task, runnerID, state); err != nil {
		return nil, err
	}

	return &SystemUpdateTaskResult{
		CurrentVersion:    s.currentVersionFn(),
		TargetVersion:     release.TagName,
		SHA256:            actualSHA256,
		HTMLURL:           release.HTMLURL,
		PublishedAt:       release.PublishedAt,
		RestartRequired:   true,
		RollbackAvailable: false,
		BackupID:          backup.ID,
		BackupStatus:      backup.Status,
	}, nil
}

func (s *SystemUpdateService) createUpdateBackup(ctx context.Context, task *model.SystemTask, runnerID string, version string, state SystemUpdateTaskState) (*SystemUpdateBackup, error) {
	if s.backupFn == nil {
		return nil, errors.New("system update data backup is not configured")
	}
	backup, err := s.backupFn(ctx, version)
	if err != nil {
		state.BackupStatus = systemUpdateBackupStatusFailed
		_ = updateSystemUpdateTaskState(task, runnerID, state)
		return nil, fmt.Errorf("create system update data backup failed: %w", err)
	}
	if task != nil {
		payload := SystemUpdateTaskPayload{}
		if err := task.DecodePayload(&payload); err != nil {
			return nil, fmt.Errorf("decode system update payload failed: %w", err)
		}
		payload.BackupID = backup.ID
		if err := model.UpdateSystemTaskPayload(task.TaskID, runnerID, payload); err != nil {
			return nil, fmt.Errorf("save system update backup id failed: %w", err)
		}
		payloadData, err := common.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("encode system update payload failed: %w", err)
		}
		task.Payload = string(payloadData)
	}
	return backup, nil
}

func (s *SystemUpdateService) executablePath() (string, error) {
	exePath, err := s.executableFn()
	if err != nil {
		return "", fmt.Errorf("get executable path failed: %w", err)
	}
	resolved, err := s.evalSymlinksFn(exePath)
	if err != nil {
		return "", fmt.Errorf("resolve executable symlink failed: %w", err)
	}
	return resolved, nil
}

func (s *SystemUpdateService) getCachedInfo() *SystemUpdateInfo {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if s.cached == nil || s.nowFn().Sub(s.cachedAt) > systemUpdateCacheTTL {
		return nil
	}
	info := cloneSystemUpdateInfo(s.cached)
	info.Cached = true
	s.syncApplicability(info)
	return info
}

func (s *SystemUpdateService) setCachedInfo(info *SystemUpdateInfo) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	cached := cloneSystemUpdateInfo(info)
	cached.Cached = false
	s.cached = cached
	s.cachedAt = s.nowFn()
}

func (systemUpdateHandler) Type() string {
	return model.SystemTaskTypeSystemUpdate
}

type systemUpdateHandler struct{}

func (systemUpdateHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	result, err := defaultSystemUpdateService.PerformUpdate(ctx, task, runnerID)
	if errors.Is(err, ErrSystemUpdateHandedOff) {
		return
	}
	status := model.SystemTaskStatusSucceeded
	errorMessage := ""
	if err != nil {
		status = model.SystemTaskStatusFailed
		errorMessage = SystemUpdateErrorMessage(err)
		logger.LogWarn(ctx, fmt.Sprintf("system update task %s failed: %s", task.TaskID, errorMessage))
	}
	if finishErr := model.FinishSystemTask(task.TaskID, runnerID, status, result, errorMessage); finishErr != nil {
		logger.LogWarn(ctx, fmt.Sprintf("system update task %s failed to save result: %s", task.TaskID, SystemUpdateErrorMessage(finishErr)))
	}
}

type systemRollbackHandler struct{}

func (systemRollbackHandler) Type() string {
	return model.SystemTaskTypeSystemRollback
}

func (systemRollbackHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	result, err := defaultSystemUpdateService.PerformRollback(ctx, task, runnerID)
	if errors.Is(err, ErrSystemUpdateHandedOff) {
		return
	}
	status := model.SystemTaskStatusSucceeded
	errorMessage := ""
	if err != nil {
		status = model.SystemTaskStatusFailed
		errorMessage = SystemUpdateErrorMessage(err)
		logger.LogWarn(ctx, fmt.Sprintf("system rollback task %s failed: %s", task.TaskID, errorMessage))
	}
	if finishErr := model.FinishSystemTask(task.TaskID, runnerID, status, result, errorMessage); finishErr != nil {
		logger.LogWarn(ctx, fmt.Sprintf("system rollback task %s failed to save result: %s", task.TaskID, SystemUpdateErrorMessage(finishErr)))
	}
}

// SystemUpdateErrorMessage 返回可以写入任务记录和管理响应的脱敏错误。
func SystemUpdateErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	return maskSystemUpdateSensitiveInfo(err.Error())
}

func maskSystemUpdateSensitiveInfo(text string) string {
	if text == "" {
		return ""
	}
	protectedText, protectedPaths := protectSystemUpdateComposePaths(text)
	protectedText = common.MaskSensitiveInfo(protectedText)
	protectedText = systemUpdateSensitiveValuePattern.ReplaceAllString(protectedText, "$1***")
	for index, path := range protectedPaths {
		token := fmt.Sprintf("__NEXUSTOK_COMPOSE_PATH_%d__", index)
		protectedText = strings.ReplaceAll(protectedText, token, path)
	}
	return protectedText
}

func protectSystemUpdateComposePaths(text string) (string, []string) {
	matches := systemUpdateComposePathPattern.FindAllStringIndex(text, -1)
	if len(matches) == 0 {
		return text, nil
	}
	protectedPaths := make([]string, 0, len(matches))
	var builder strings.Builder
	lastIndex := 0
	for _, match := range matches {
		if !isSystemUpdateLocalComposePath(text, match[0]) {
			continue
		}
		builder.WriteString(text[lastIndex:match[0]])
		builder.WriteString(fmt.Sprintf("__NEXUSTOK_COMPOSE_PATH_%d__", len(protectedPaths)))
		protectedPaths = append(protectedPaths, text[match[0]:match[1]])
		lastIndex = match[1]
	}
	if len(protectedPaths) == 0 {
		return text, nil
	}
	builder.WriteString(text[lastIndex:])
	return builder.String(), protectedPaths
}

func isSystemUpdateLocalComposePath(text string, pathIndex int) bool {
	start := strings.LastIndexAny(text[:pathIndex], " \t\r\n\"'=:([{")
	if start >= 0 {
		start++
	} else {
		start = 0
	}
	return !strings.Contains(text[start:pathIndex], "://")
}

func (c *systemUpdateHTTPClient) FetchLatestRelease(ctx context.Context, repo string) (*systemUpdateGitHubRelease, error) {
	if !systemUpdateGitHubRepoPattern.MatchString(repo) {
		return nil, errors.New("invalid GitHub repository")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "NexusTok-Updater")

	if c.metadataURLValidator != nil {
		if err := c.metadataURLValidator(req.URL.String()); err != nil {
			return nil, err
		}
	}
	resp, err := c.metadataClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusNotFound {
			return nil, ErrSystemUpdateNoRelease
		}
		return nil, fmt.Errorf("GitHub releases API returned %d", resp.StatusCode)
	}

	var release systemUpdateGitHubRelease
	if err := common.DecodeJson(resp.Body, &release); err != nil {
		return nil, err
	}
	return &release, nil
}

func (c *systemUpdateHTTPClient) ListReleases(ctx context.Context, repo string) ([]*systemUpdateGitHubRelease, error) {
	if !systemUpdateGitHubRepoPattern.MatchString(repo) {
		return nil, errors.New("invalid GitHub repository")
	}
	const (
		pageSize = 100
		maxPages = 3
	)
	releases := make([]*systemUpdateGitHubRelease, 0, pageSize)
	for page := 1; page <= maxPages; page++ {
		requestURL := fmt.Sprintf(
			"https://api.github.com/repos/%s/releases?page=%d&per_page=%d",
			repo,
			page,
			pageSize,
		)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "NexusTok-Updater")
		if c.metadataURLValidator != nil {
			if err := c.metadataURLValidator(req.URL.String()); err != nil {
				return nil, err
			}
		}
		resp, err := c.metadataClient.Do(req)
		if err != nil {
			return nil, err
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode == http.StatusNotFound {
			if page == 1 {
				return nil, ErrSystemUpdateNoRelease
			}
			break
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("GitHub releases API returned %d", resp.StatusCode)
		}
		var pageReleases []systemUpdateGitHubRelease
		if err := common.Unmarshal(data, &pageReleases); err != nil {
			return nil, err
		}
		if len(pageReleases) == 0 {
			break
		}
		for i := range pageReleases {
			release := pageReleases[i]
			if release.Draft || strings.TrimSpace(release.PublishedAt) == "" {
				continue
			}
			if _, ok := parseSystemUpdateVersion(release.TagName); !ok {
				continue
			}
			releaseCopy := release
			releases = append(releases, &releaseCopy)
		}
		if len(pageReleases) < pageSize {
			break
		}
	}
	if len(releases) == 0 {
		return nil, ErrSystemUpdateNoRelease
	}
	return releases, nil
}

func (c *systemUpdateHTTPClient) DownloadFile(ctx context.Context, rawURL string, dest string, maxSize int64, onProgress func(downloaded, total int64)) error {
	if c.downloadURLValidator != nil {
		if err := c.downloadURLValidator(rawURL); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := c.downloadClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned %d", resp.StatusCode)
	}
	if resp.ContentLength > maxSize {
		return fmt.Errorf("download size %d exceeds maximum %d", resp.ContentLength, maxSize)
	}

	out, err := os.Create(dest)
	if err != nil {
		return err
	}

	buf := make([]byte, 128*1024)
	var written int64
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > maxSize {
				_ = out.Close()
				_ = os.Remove(dest)
				return fmt.Errorf("download exceeded maximum size of %d bytes", maxSize)
			}
			if _, err := out.Write(buf[:n]); err != nil {
				_ = out.Close()
				_ = os.Remove(dest)
				return err
			}
			if onProgress != nil {
				onProgress(written, resp.ContentLength)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = out.Close()
			_ = os.Remove(dest)
			return readErr
		}
	}

	if err := out.Close(); err != nil {
		_ = os.Remove(dest)
		return err
	}
	return nil
}

func (c *systemUpdateHTTPClient) FetchFile(ctx context.Context, rawURL string, maxSize int64) ([]byte, error) {
	if c.downloadURLValidator != nil {
		if err := c.downloadURLValidator(rawURL); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.downloadClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download returned %d", resp.StatusCode)
	}
	if resp.ContentLength > maxSize {
		return nil, fmt.Errorf("file size %d exceeds maximum %d", resp.ContentLength, maxSize)
	}
	limited := io.LimitReader(resp.Body, maxSize+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxSize {
		return nil, fmt.Errorf("download exceeded maximum size of %d bytes", maxSize)
	}
	return data, nil
}

func convertSystemUpdateRelease(release *systemUpdateGitHubRelease) *SystemUpdateReleaseInfo {
	assets := make([]SystemUpdateAsset, 0, len(release.Assets))
	for _, asset := range release.Assets {
		assets = append(assets, SystemUpdateAsset{
			Name:        asset.Name,
			DownloadURL: asset.BrowserDownloadURL,
			Size:        asset.Size,
		})
	}
	return &SystemUpdateReleaseInfo{
		TagName:     release.TagName,
		Name:        release.Name,
		Body:        release.Body,
		HTMLURL:     release.HTMLURL,
		PublishedAt: release.PublishedAt,
		Assets:      assets,
	}
}

func matchSystemUpdateAsset(assets []SystemUpdateAsset, goos string, goarch string, version string) *SystemUpdateAsset {
	expectedNames := expectedSystemUpdateAssetNames(goos, goarch, version)
	for _, expectedName := range expectedNames {
		for i := range assets {
			if assets[i].Name == expectedName {
				asset := assets[i]
				return &asset
			}
		}
	}
	return nil
}

func expectedSystemUpdateAssetNames(goos string, goarch string, version string) []string {
	versionCandidates := uniqueSystemUpdateVersionCandidates(version)
	names := make([]string, 0, len(versionCandidates)*5)
	appendName := func(format string, args ...any) {
		name := fmt.Sprintf(format, args...)
		if !containsSystemUpdateAssetName(names, name) {
			names = append(names, name)
		}
	}
	for _, v := range versionCandidates {
		switch goos {
		case "linux":
			if goarch == "amd64" {
				appendName("nexustok-linux-amd64-%s", v)
				appendName("nexustok-amd64-%s", v)
				appendName("nexustok-%s", v)
			}
			if goarch == "arm64" {
				appendName("nexustok-linux-arm64-%s", v)
				appendName("nexustok-arm64-%s", v)
				appendName("nexustok-%s", v)
			}
		case "darwin":
			appendName("nexustok-darwin-%s-%s", goarch, v)
			appendName("nexustok-macos-%s-%s", goarch, v)
			appendName("nexustok-macos-%s", v)
		case "windows":
			if goarch == "amd64" {
				appendName("nexustok-windows-amd64-%s.exe", v)
				appendName("nexustok-amd64-%s.exe", v)
				appendName("nexustok-%s.exe", v)
			}
		}
	}
	return names
}

func containsSystemUpdateAssetName(names []string, name string) bool {
	return slices.Contains(names, name)
}

func uniqueSystemUpdateVersionCandidates(version string) []string {
	trimmed := strings.TrimSpace(version)
	if trimmed == "" {
		return nil
	}
	candidates := []string{trimmed}
	withoutV := strings.TrimPrefix(trimmed, "v")
	if withoutV != trimmed {
		candidates = append(candidates, withoutV)
	}
	return candidates
}

func matchSystemUpdateChecksumAsset(assets []SystemUpdateAsset, goos string, version ...string) *SystemUpdateAsset {
	versionValue := ""
	if len(version) > 0 {
		versionValue = version[0]
	}
	checksumNames := expectedSystemUpdateChecksumNames(goos, versionValue)
	if len(checksumNames) == 0 {
		return nil
	}
	for _, checksumName := range checksumNames {
		for i := range assets {
			if assets[i].Name == checksumName {
				asset := assets[i]
				return &asset
			}
		}
	}
	return nil
}

func expectedSystemUpdateChecksumName(goos string) string {
	switch goos {
	case "linux":
		return "checksums-linux.txt"
	case "darwin":
		return "checksums-macos.txt"
	case "windows":
		return "checksums-windows.txt"
	default:
		return ""
	}
}

func expectedSystemUpdateChecksumNames(goos string, version string) []string {
	baseName := expectedSystemUpdateChecksumName(goos)
	if baseName == "" {
		return nil
	}
	if strings.TrimSpace(version) == "" {
		return []string{baseName}
	}

	names := make([]string, 0, 5)
	appendName := func(name string) {
		if !containsSystemUpdateAssetName(names, name) {
			names = append(names, name)
		}
	}
	for _, candidate := range uniqueSystemUpdateVersionCandidates(version) {
		switch goos {
		case "darwin":
			appendName(fmt.Sprintf("checksums-darwin-%s.txt", candidate))
			appendName(fmt.Sprintf("checksums-macos-%s.txt", candidate))
		default:
			appendName(fmt.Sprintf("checksums-%s-%s.txt", goos, candidate))
		}
	}
	appendName(baseName)
	return names
}

func validateSystemUpdateDownloadURL(rawURL string) error {
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if parsedURL.Scheme != "https" || parsedURL.User != nil || parsedURL.Port() != "" {
		return errors.New("only HTTPS download URLs are allowed")
	}
	host := strings.ToLower(parsedURL.Hostname())
	if host == "" || parsedURL.Path == "" {
		return errors.New("download host is empty")
	}
	if host == systemUpdateAllowedDownloadHost {
		return nil
	}
	for _, allowedHost := range systemUpdateAllowedAssetHosts {
		if host == allowedHost || strings.HasSuffix(host, "."+allowedHost) {
			return nil
		}
	}
	return fmt.Errorf("download from untrusted host: %s", host)
}

func validateSystemUpdateGitHubAPIURL(rawURL string) error {
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid GitHub API URL: %w", err)
	}
	if parsedURL.Scheme != "https" || parsedURL.User != nil || parsedURL.Port() != "" {
		return errors.New("only HTTPS GitHub API URLs are allowed")
	}
	if strings.ToLower(parsedURL.Hostname()) != "api.github.com" || parsedURL.Path == "" {
		return errors.New("GitHub API redirect target is not trusted")
	}
	return nil
}

func systemUpdateRedirectChecker(validator func(string) error) func(*http.Request, []*http.Request) error {
	return func(request *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects while downloading system update data")
		}
		if validator == nil {
			return nil
		}
		if err := validator(request.URL.String()); err != nil {
			return fmt.Errorf("untrusted system update redirect: %w", err)
		}
		return nil
	}
}

func verifySystemUpdateChecksum(filePath string, assetName string, checksumData []byte) (string, error) {
	expectedHash, err := findSystemUpdateChecksum(checksumData, assetName)
	if err != nil {
		return "", err
	}
	actualHash, err := sha256File(filePath)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(expectedHash, actualHash) {
		return "", fmt.Errorf("checksum mismatch: expected %s, got %s", expectedHash, actualHash)
	}
	return actualHash, nil
}

func findSystemUpdateChecksum(checksumData []byte, assetName string) (string, error) {
	scanner := bufio.NewScanner(strings.NewReader(string(checksumData)))
	for scanner.Scan() {
		parts := strings.Fields(scanner.Text())
		if len(parts) < 2 {
			continue
		}
		fileName := strings.TrimPrefix(parts[len(parts)-1], "*")
		if fileName == assetName {
			return strings.ToLower(parts[0]), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("checksum not found for %s", assetName)
}

func sha256File(filePath string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()

	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func replaceSystemUpdateExecutableAtomically(exePath string, newBinaryPath string) error {
	executableInfo, err := validateSystemUpdateRegularFile(exePath, "inspect current executable failed")
	if err != nil {
		return err
	}
	if err := os.Chmod(newBinaryPath, executableInfo.Mode().Perm()); err != nil {
		return fmt.Errorf("preserve executable permissions failed: %w", err)
	}
	swapID := common.GetUUID()
	oldPath := filepath.Join(filepath.Dir(exePath), ".nexustok-old-executable-"+swapID)
	currentMoved := false
	newInstalled := false
	restore := func(operationErr error) error {
		var restoreErrs []string
		if newInstalled {
			if err := os.Remove(exePath); err != nil && !os.IsNotExist(err) {
				restoreErrs = append(restoreErrs, "remove new executable: "+err.Error())
			}
		}
		if currentMoved {
			if err := systemUpdateRename(oldPath, exePath); err != nil {
				restoreErrs = append(restoreErrs, "restore current executable: "+err.Error())
			}
		}
		if len(restoreErrs) > 0 {
			return fmt.Errorf("%w; executable recovery failed: %s", operationErr, strings.Join(restoreErrs, "; "))
		}
		return operationErr
	}
	if err := systemUpdateRename(exePath, oldPath); err != nil {
		return fmt.Errorf("stage current executable failed: %w", err)
	}
	currentMoved = true
	if err := systemUpdateRename(newBinaryPath, exePath); err != nil {
		return restore(fmt.Errorf("install new executable failed: %w", err))
	}
	newInstalled = true
	if err := os.Remove(oldPath); err != nil {
		return restore(fmt.Errorf("remove staged old executable failed: %w", err))
	}
	currentMoved = false
	return nil
}

func validateSystemUpdateRegularFile(path string, description string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", description, err)
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return nil, fmt.Errorf("%s is not a regular non-empty file", description)
	}
	return info, nil
}

func validateSystemUpdateBinary(path string, goos string, permissions os.FileMode) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat downloaded executable failed: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return errors.New("downloaded update is not a regular non-empty file")
	}
	if goos != "windows" && permissions&0111 == 0 {
		return errors.New("current executable does not have executable permissions")
	}
	if err := os.Chmod(path, permissions.Perm()); err != nil {
		return fmt.Errorf("preserve executable permissions failed: %w", err)
	}
	return nil
}

func updateSystemUpdateTaskState(task *model.SystemTask, runnerID string, state SystemUpdateTaskState) error {
	if task == nil {
		return nil
	}
	if state.Progress < 0 {
		state.Progress = 0
	}
	if state.Progress > 100 {
		state.Progress = 100
	}
	return model.UpdateSystemTaskState(task.TaskID, runnerID, state)
}

func newSystemUpdateDownloadProgressReporter(task *model.SystemTask, runnerID string, baseState SystemUpdateTaskState) func(downloaded, total int64) {
	const minWriteInterval = 2 * time.Second
	var (
		lastProgress = -1
		lastWriteAt  time.Time
	)
	return func(downloaded, total int64) {
		progress := 35
		if total > 0 {
			progress = 10 + int(downloaded*60/total)
		}
		if progress > 70 {
			progress = 70
		}
		if progress < 10 {
			progress = 10
		}
		if progress == lastProgress && !lastWriteAt.IsZero() && time.Since(lastWriteAt) < minWriteInterval {
			return
		}
		lastProgress = progress
		lastWriteAt = time.Now()
		state := baseState
		state.Progress = progress
		state.DownloadedBytes = downloaded
		if total > 0 {
			state.TotalBytes = total
		}
		if err := updateSystemUpdateTaskState(task, runnerID, state); err != nil {
			logSystemTaskLockError(context.Background(), task, err)
		}
	}
}

type parsedSystemUpdateVersion struct {
	major      int
	minor      int
	patch      int
	prerelease string
}

func parseSystemUpdateVersion(version string) (parsedSystemUpdateVersion, bool) {
	normalized := strings.TrimSpace(version)
	normalized = strings.TrimPrefix(normalized, "v")
	if normalized == "" {
		return parsedSystemUpdateVersion{}, false
	}
	if plusIndex := strings.Index(normalized, "+"); plusIndex >= 0 {
		if plusIndex == len(normalized)-1 ||
			strings.Contains(normalized[plusIndex+1:], "+") ||
			!validSystemUpdateBuild(normalized[plusIndex+1:]) {
			return parsedSystemUpdateVersion{}, false
		}
		normalized = normalized[:plusIndex]
	}
	prerelease := ""
	if dashIndex := strings.Index(normalized, "-"); dashIndex >= 0 {
		if dashIndex == len(normalized)-1 {
			return parsedSystemUpdateVersion{}, false
		}
		prerelease = normalized[dashIndex+1:]
		normalized = normalized[:dashIndex]
		if !validSystemUpdatePrerelease(prerelease) {
			return parsedSystemUpdateVersion{}, false
		}
	}
	parts := strings.Split(normalized, ".")
	if len(parts) != 3 {
		return parsedSystemUpdateVersion{}, false
	}
	numbers := [3]int{}
	for i := 0; i < 3; i++ {
		if !validSystemUpdateNumericIdentifier(parts[i]) {
			return parsedSystemUpdateVersion{}, false
		}
		value, err := strconv.Atoi(parts[i])
		if err != nil {
			return parsedSystemUpdateVersion{}, false
		}
		numbers[i] = value
	}
	return parsedSystemUpdateVersion{
		major:      numbers[0],
		minor:      numbers[1],
		patch:      numbers[2],
		prerelease: prerelease,
	}, true
}

func compareParsedSystemUpdateVersion(current parsedSystemUpdateVersion, latest parsedSystemUpdateVersion) int {
	if current.major != latest.major {
		return compareInt(current.major, latest.major)
	}
	if current.minor != latest.minor {
		return compareInt(current.minor, latest.minor)
	}
	if current.patch != latest.patch {
		return compareInt(current.patch, latest.patch)
	}
	if current.prerelease == latest.prerelease {
		return 0
	}
	if current.prerelease != "" && latest.prerelease == "" {
		return -1
	}
	if current.prerelease == "" && latest.prerelease != "" {
		return 1
	}
	currentParts := strings.Split(current.prerelease, ".")
	latestParts := strings.Split(latest.prerelease, ".")
	for i := 0; i < min(len(currentParts), len(latestParts)); i++ {
		currentPart := currentParts[i]
		latestPart := latestParts[i]
		currentNumeric := isSystemUpdateNumericIdentifier(currentPart)
		latestNumeric := isSystemUpdateNumericIdentifier(latestPart)
		switch {
		case currentNumeric && latestNumeric:
			if len(currentPart) != len(latestPart) {
				return compareInt(len(currentPart), len(latestPart))
			}
			if currentPart != latestPart {
				return strings.Compare(currentPart, latestPart)
			}
		case currentNumeric != latestNumeric:
			if currentNumeric {
				return -1
			}
			return 1
		case currentPart != latestPart:
			return strings.Compare(currentPart, latestPart)
		}
	}
	return compareInt(len(currentParts), len(latestParts))
}

func systemUpdateVersionsEqual(left string, right string) bool {
	leftParsed, leftOK := parseSystemUpdateVersion(left)
	rightParsed, rightOK := parseSystemUpdateVersion(right)
	if leftOK && rightOK {
		return compareParsedSystemUpdateVersion(leftParsed, rightParsed) == 0
	}
	return strings.TrimSpace(left) == strings.TrimSpace(right)
}

func validSystemUpdateNumericIdentifier(value string) bool {
	if value == "" {
		return false
	}
	if len(value) > 1 && value[0] == '0' {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func isSystemUpdateNumericIdentifier(value string) bool {
	return validSystemUpdateNumericIdentifier(value)
}

func validSystemUpdatePrerelease(value string) bool {
	for _, identifier := range strings.Split(value, ".") {
		if identifier == "" {
			return false
		}
		if isSystemUpdateNumericIdentifier(identifier) {
			continue
		}
		if allSystemUpdateDigits(identifier) {
			return false
		}
		for _, char := range identifier {
			if !((char >= '0' && char <= '9') ||
				(char >= 'A' && char <= 'Z') ||
				(char >= 'a' && char <= 'z') ||
				char == '-') {
				return false
			}
		}
	}
	return true
}

func validSystemUpdateBuild(value string) bool {
	if value == "" {
		return false
	}
	for _, identifier := range strings.Split(value, ".") {
		if identifier == "" {
			return false
		}
		for _, char := range identifier {
			if !((char >= '0' && char <= '9') ||
				(char >= 'A' && char <= 'Z') ||
				(char >= 'a' && char <= 'z') ||
				char == '-') {
				return false
			}
		}
	}
	return true
}

func allSystemUpdateDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func compareInt(a int, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func cloneSystemUpdateInfo(info *SystemUpdateInfo) *SystemUpdateInfo {
	if info == nil {
		return nil
	}
	clone := *info
	if info.ReleaseInfo != nil {
		releaseClone := *info.ReleaseInfo
		releaseClone.Assets = append([]SystemUpdateAsset(nil), info.ReleaseInfo.Assets...)
		clone.ReleaseInfo = &releaseClone
	}
	if info.MatchedAsset != nil {
		assetClone := *info.MatchedAsset
		clone.MatchedAsset = &assetClone
	}
	if info.ChecksumAsset != nil {
		assetClone := *info.ChecksumAsset
		clone.ChecksumAsset = &assetClone
	}
	if info.Docker != nil {
		dockerClone := *info.Docker
		clone.Docker = &dockerClone
	}
	clone.AvailableReleases = append([]SystemUpdateRelease(nil), info.AvailableReleases...)
	return &clone
}

var (
	systemRestartGOOS  = func() string { return runtime.GOOS }
	systemRestartExit  = os.Exit
	systemRestartDelay = 100 * time.Millisecond
)

func restartSystemService() SystemRestartResult {
	if systemRestartGOOS() != "linux" {
		return SystemRestartResult{
			RestartSupported: false,
			RestartScheduled: false,
			ManualRequired:   true,
			Message:          "Automatic restart is only supported on Linux deployments managed by systemd or another supervisor.",
		}
	}

	go func() {
		time.Sleep(systemRestartDelay)
		systemRestartExit(0)
	}()

	return SystemRestartResult{
		RestartSupported: true,
		RestartScheduled: true,
		ManualRequired:   false,
		Message:          "Restart scheduled. The process will exit and should be restarted by the configured service manager.",
	}
}
