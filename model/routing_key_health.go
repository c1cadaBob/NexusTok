package model

import (
	"errors"
	"strings"
	"time"

	"github.com/MoeForge/moego/regexp"
	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/relaykit/relayconvert/kitutil"
	"github.com/c1cadaBob/NexusTok/setting/ratio_setting"

	"gorm.io/gorm"
)

const routingKeyHealthErrorSummaryMaxLength = 240

var routingKeyHealthSensitivePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(authorization["']?\s*[:=]\s*(?:bearer\s+)?)[^\s,;"}]+`),
	regexp.MustCompile(`(?i)(\b(?:bearer|token)\s+)[^\s,;]+`),
	regexp.MustCompile(`(?i)((?:cookie|set-cookie)["']?\s*[:=]\s*)[^\r\n}]+`),
	regexp.MustCompile(`(?i)((?:access[_-]?token|refresh[_-]?token|id[_-]?token|api[_-]?key|token|secret|password|passwd|credential)["']?\s*[:=]\s*["']?)[^"',;\s}]+`),
	regexp.MustCompile(`(?i)(\b)sk-[a-z0-9_-]{8,}\b`),
	regexp.MustCompile(`(\b)eyJ[a-z0-9_-]{10,}\.[a-z0-9_-]{10,}\.[a-z0-9_-]{10,}\b`),
	regexp.MustCompile(`(?i)(\b)AIza[a-z0-9_-]{20,}\b`),
	regexp.MustCompile(`(?i)(\b)AKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`(?i)(\b)(?:ghp|github_pat)_[a-z0-9_]{12,}\b`),
}

const (
	RoutingKeyHealthDisabled = "disabled"
	RoutingKeyHealthEnabled  = "enabled"
	RoutingKeyHealthNormal   = "normal"
	RoutingKeyHealthDegraded = "degraded"
	RoutingKeyHealthInvalid  = "invalid"

	routingKeyHealthWindowSize     = 5
	routingKeyHealthFreshDuration  = 24 * time.Hour
	routingKeyHealthNormalLatency  = int64(10_000)
	routingKeyHealthInvalidSuccess = 1

	RoutingKeyRecoveryPhaseProbing    = "probing"
	RoutingKeyRecoveryPhaseConfirming = "confirming"
	RoutingKeyRecoveryConfirmations   = 5
	RoutingKeyRecoveryRetryInterval   = 30 * time.Minute
	RoutingKeyRecoveryConfirmInterval = 5 * time.Minute
)

type RoutingKeyHealth struct {
	RoutingKeyID               uint   `json:"routing_key_id" gorm:"primaryKey;autoIncrement:false"`
	ChannelID                  int    `json:"channel_id" gorm:"not null;index"`
	Source                     string `json:"source" gorm:"type:varchar(32);not null;index"`
	SamplesJSON                string `json:"-" gorm:"type:text;not null"`
	SampleCount                int    `json:"sample_count" gorm:"index"`
	SuccessCount               int    `json:"success_count" gorm:"index"`
	MaxFirstLatencyMs          int64  `json:"max_first_latency_ms" gorm:"bigint"`
	LastFirstLatencyMs         int64  `json:"last_first_latency_ms" gorm:"bigint"`
	LastSampleAt               int64  `json:"last_sample_at" gorm:"bigint;index"`
	UpdatedAt                  int64  `json:"updated_at" gorm:"bigint;index"`
	RecoveryPhase              string `json:"recovery_phase,omitempty" gorm:"type:varchar(32);index"`
	RecoveryNextTestAt         int64  `json:"recovery_next_test_at,omitempty" gorm:"bigint;index"`
	RecoveryLastTestAt         int64  `json:"recovery_last_test_at,omitempty" gorm:"bigint;index"`
	RecoveryConfirmationsDone  int    `json:"recovery_confirmations_done,omitempty"`
	RecoveryConfirmationsTotal int    `json:"recovery_confirmations_total,omitempty"`
}

type RoutingKeyHealthSample struct {
	Success        bool   `json:"success"`
	FirstLatencyMs int64  `json:"first_latency_ms"`
	CreatedAt      int64  `json:"created_at"`
	ErrorSummary   string `json:"error_summary,omitempty"`
}

type RoutingKeyHealthSummary struct {
	Status         string                   `json:"status"`
	Reason         string                   `json:"reason,omitempty"`
	SampleCount    int                      `json:"sample_count"`
	SuccessCount   int                      `json:"success_count"`
	FirstLatencyMs int64                    `json:"first_latency_ms,omitempty"`
	LastSampleAt   int64                    `json:"last_sample_at,omitempty"`
	HealthSamples  []RoutingKeyHealthSample `json:"health_samples,omitempty"`
}

type RoutingKeyRecoveryState struct {
	Phase              string `json:"recovery_phase,omitempty"`
	NextTestAt         int64  `json:"recovery_next_test_at,omitempty"`
	LastTestAt         int64  `json:"recovery_last_test_at,omitempty"`
	ConfirmationsDone  int    `json:"recovery_confirmations_done,omitempty"`
	ConfirmationsTotal int    `json:"recovery_confirmations_total,omitempty"`
}

type RoutingKeyRecoveryCandidate struct {
	RoutingKeyID       uint
	ChannelID          int
	Source             string
	Status             int
	AvailabilityReason string
	Channel            *Channel
	upstreamKeyID      uint
	effectiveModels    []string
}

// TestModels 按当前子密钥的有效模型和测试用户分组筛选恢复模型，优先使用兼容的渠道测试模型。
func (candidate *RoutingKeyRecoveryCandidate) TestModels(group string) ([]string, error) {
	if candidate.Source != RoutingKeySourcePlatformSite || len(candidate.effectiveModels) == 0 {
		return nil, nil
	}
	var abilities []UpstreamKeyAbility
	if err := DB.Where("upstream_key_id = ?", candidate.upstreamKeyID).Find(&abilities).Error; err != nil {
		return nil, err
	}
	supported := make(map[string]bool, len(candidate.effectiveModels))
	for _, name := range candidate.effectiveModels {
		supported[ratio_setting.RoutingMatchModelName(name)] = len(abilities) == 0
	}
	for _, ability := range abilities {
		if !ability.Enabled || ability.Group != "" && ability.Group != group {
			continue
		}
		name := ratio_setting.RoutingMatchModelName(ability.Model)
		if _, exists := supported[name]; exists {
			supported[name] = true
		}
	}
	// 返回映射前的请求名，交给测试入口按正常流程处理端点、模型映射和计费。
	idx := currentModelAliases.Load()
	names := idx.names(candidate.Channel.Id, candidate.effectiveModels)
	if candidate.Channel.TestModel != nil {
		names = append([]string{idx.standard(candidate.Channel.Id, *candidate.Channel.TestModel)}, names...)
	}
	var allowed []string
	if idx != nil {
		for _, raw := range candidate.effectiveModels {
			if supported[ratio_setting.RoutingMatchModelName(raw)] {
				allowed = append(allowed, raw)
			}
		}
	}
	modelMap := parseChannelModelMappingForRouting(candidate.Channel)
	models := make([]string, 0, len(names))
	for _, name := range uniqueModelNames(names) {
		if idx.hasStandard(name) {
			if _, ok := idx.resolve(candidate.Channel, name, allowed, true); ok {
				models = append(models, name)
			}
			continue
		}
		target := resolveMappedModelName(modelMap, name)
		if supported[ratio_setting.RoutingMatchModelName(target)] {
			models = append(models, name)
		}
	}
	return models, nil
}

func routingKeyHealthTableReady(tx *gorm.DB) bool {
	return tx != nil && tx.Migrator().HasTable(&RoutingKeyHealth{})
}

func healthSummaryFromBase(status int, availabilityReason string) (RoutingKeyHealthSummary, bool) {
	switch status {
	case common.ChannelStatusManuallyDisabled:
		return RoutingKeyHealthSummary{Status: RoutingKeyHealthDisabled, Reason: UpstreamAvailabilityManualDisabled}, true
	case common.ChannelStatusEnabled, 0:
	default:
		reason := strings.TrimSpace(availabilityReason)
		if reason == "" {
			reason = UpstreamAvailabilityUpstreamDisabled
		}
		return RoutingKeyHealthSummary{Status: RoutingKeyHealthInvalid, Reason: reason}, true
	}

	reason := strings.TrimSpace(availabilityReason)
	if reason != "" && reason != UpstreamAvailabilityRoutable {
		return RoutingKeyHealthSummary{Status: RoutingKeyHealthInvalid, Reason: reason}, true
	}
	return RoutingKeyHealthSummary{}, false
}

func routingKeyHealthSummaryFromRecord(
	health *RoutingKeyHealth,
	now time.Time,
	includeSamples bool,
) RoutingKeyHealthSummary {
	if health == nil {
		return RoutingKeyHealthSummary{Status: RoutingKeyHealthEnabled, Reason: "not_enough_samples"}
	}
	var samples []RoutingKeyHealthSample
	if includeSamples {
		samples, _ = healthSamplesFromJSON(health.SamplesJSON)
		if len(samples) > routingKeyHealthWindowSize {
			samples = samples[len(samples)-routingKeyHealthWindowSize:]
		}
	}
	if health.SampleCount < routingKeyHealthWindowSize {
		return RoutingKeyHealthSummary{
			Status:        RoutingKeyHealthEnabled,
			Reason:        "not_enough_samples",
			HealthSamples: samples,
		}
	}
	if health.LastSampleAt <= 0 ||
		now.Sub(time.Unix(health.LastSampleAt, 0)) > routingKeyHealthFreshDuration {
		return RoutingKeyHealthSummary{
			Status:         RoutingKeyHealthEnabled,
			Reason:         "stale_samples",
			SampleCount:    health.SampleCount,
			SuccessCount:   health.SuccessCount,
			FirstLatencyMs: health.LastFirstLatencyMs,
			LastSampleAt:   health.LastSampleAt,
			HealthSamples:  samples,
		}
	}

	status := RoutingKeyHealthDegraded
	reason := "recent_degraded"
	if health.SuccessCount <= routingKeyHealthInvalidSuccess {
		status = RoutingKeyHealthInvalid
		reason = "recent_failures"
	} else if health.SuccessCount == routingKeyHealthWindowSize &&
		health.MaxFirstLatencyMs < routingKeyHealthNormalLatency {
		status = RoutingKeyHealthNormal
		reason = ""
	} else if health.SuccessCount == routingKeyHealthWindowSize {
		reason = "high_first_latency"
	}
	return RoutingKeyHealthSummary{
		Status:         status,
		Reason:         reason,
		SampleCount:    health.SampleCount,
		SuccessCount:   health.SuccessCount,
		FirstLatencyMs: health.LastFirstLatencyMs,
		LastSampleAt:   health.LastSampleAt,
		HealthSamples:  samples,
	}
}

func GetRoutingKeyHealthSummary(
	routingKeyID uint,
	status int,
	availabilityReason string,
	now time.Time,
) RoutingKeyHealthSummary {
	return getRoutingKeyHealthSummary(routingKeyID, status, availabilityReason, now, true)
}

func getRoutingKeyHealthSummary(
	routingKeyID uint,
	status int,
	availabilityReason string,
	now time.Time,
	includeSamples bool,
) RoutingKeyHealthSummary {
	baseSummary, hasBaseSummary := healthSummaryFromBase(status, availabilityReason)
	if routingKeyID == 0 || DB == nil || !routingKeyHealthTableReady(DB) {
		if hasBaseSummary {
			return baseSummary
		}
		return RoutingKeyHealthSummary{Status: RoutingKeyHealthEnabled, Reason: "no_health_record"}
	}
	var health RoutingKeyHealth
	query := DB
	if !includeSamples {
		query = query.Omit("SamplesJSON")
	}
	if err := query.Where("routing_key_id = ?", routingKeyID).First(&health).Error; err != nil {
		if hasBaseSummary {
			return baseSummary
		}
		return RoutingKeyHealthSummary{Status: RoutingKeyHealthEnabled, Reason: "no_health_record"}
	}
	if hasBaseSummary {
		if includeSamples {
			baseSummary.HealthSamples, _ = healthSamplesFromJSON(health.SamplesJSON)
			if len(baseSummary.HealthSamples) > routingKeyHealthWindowSize {
				baseSummary.HealthSamples = baseSummary.HealthSamples[len(baseSummary.HealthSamples)-routingKeyHealthWindowSize:]
			}
		}
		return baseSummary
	}
	return routingKeyHealthSummaryFromRecord(&health, now, includeSamples)
}

func RoutingKeyHealthAllowsRouting(
	routingKeyID uint,
	status int,
	availabilityReason string,
	now time.Time,
) bool {
	summary := getRoutingKeyHealthSummary(routingKeyID, status, availabilityReason, now, false)
	return summary.Status != RoutingKeyHealthDisabled && summary.Status != RoutingKeyHealthInvalid
}

func GetRoutingKeyRecoveryState(routingKeyID uint) RoutingKeyRecoveryState {
	if routingKeyID == 0 || DB == nil || !routingKeyHealthTableReady(DB) {
		return RoutingKeyRecoveryState{}
	}
	var health RoutingKeyHealth
	if err := DB.Where("routing_key_id = ?", routingKeyID).First(&health).Error; err != nil {
		return RoutingKeyRecoveryState{}
	}
	return RoutingKeyRecoveryState{
		Phase:              health.RecoveryPhase,
		NextTestAt:         health.RecoveryNextTestAt,
		LastTestAt:         health.RecoveryLastTestAt,
		ConfirmationsDone:  health.RecoveryConfirmationsDone,
		ConfirmationsTotal: health.RecoveryConfirmationsTotal,
	}
}

func healthRecoveryStateDue(health *RoutingKeyHealth, now int64) bool {
	return health == nil || health.RecoveryNextTestAt <= 0 || health.RecoveryNextTestAt <= now
}

// ListDueRoutingKeyRecoveryCandidates 只返回已到期的恢复测试候选。手动禁用的密钥和
// 渠道始终排除。平台子密钥仅携带选模需要的能力快照，实际测试时重新校验。
func ListDueRoutingKeyRecoveryCandidates(now time.Time) ([]RoutingKeyRecoveryCandidate, error) {
	if DB == nil || !routingKeyHealthTableReady(DB) {
		return nil, nil
	}
	if now.IsZero() {
		now = time.Now()
	}

	var routingKeys []RoutingKey
	if err := DB.Order("id ASC").Find(&routingKeys).Error; err != nil {
		return nil, err
	}
	candidates := make([]RoutingKeyRecoveryCandidate, 0)
	nowUnix := now.Unix()
	for index := range routingKeys {
		routingKey := &routingKeys[index]
		var channel Channel
		if err := DB.First(&channel, routingKey.ChannelID).Error; err != nil {
			continue
		}
		if channel.Status == common.ChannelStatusManuallyDisabled {
			continue
		}

		status := common.ChannelStatusEnabled
		availabilityReason := UpstreamAvailabilityRoutable
		var upstreamKey UpstreamKey
		switch routingKey.Source {
		case RoutingKeySourceKeyChannel:
			var key ChannelKey
			if err := DB.Where(
				"routing_key_id = ? AND channel_id = ?",
				routingKey.ID,
				routingKey.ChannelID,
			).First(&key).Error; err != nil {
				continue
			}
			status = key.Status
			if status == 0 {
				status = common.ChannelStatusEnabled
			}
			if status == common.ChannelStatusManuallyDisabled {
				continue
			}
			if status != common.ChannelStatusEnabled &&
				status != common.ChannelStatusAutoDisabled {
				continue
			}
		case RoutingKeySourcePlatformSite:
			key := &upstreamKey
			if err := DB.Where(
				"routing_key_id = ? AND channel_id = ?",
				routingKey.ID,
				routingKey.ChannelID,
			).First(key).Error; err != nil {
				continue
			}
			status = key.Status
			if status == 0 {
				status = common.ChannelStatusEnabled
			}
			if status == UpstreamKeyStatusManualDisabled ||
				status == UpstreamKeyStatusMissing ||
				(status != UpstreamKeyStatusEnabled &&
					status != UpstreamKeyStatusAutoDisabled) {
				continue
			}
			availabilityKey := *key
			if status == UpstreamKeyStatusAutoDisabled {
				availabilityKey.Status = UpstreamKeyStatusEnabled
			}
			availabilityReason = availabilityKey.AvailabilityReason(now)
		default:
			continue
		}

		var health *RoutingKeyHealth
		var savedHealth RoutingKeyHealth
		if err := DB.Omit("SamplesJSON").Where("routing_key_id = ?", routingKey.ID).First(&savedHealth).Error; err == nil {
			health = &savedHealth
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		summary, staticFailure := healthSummaryFromBase(common.ChannelStatusEnabled, availabilityReason)
		if !staticFailure {
			summary = routingKeyHealthSummaryFromRecord(health, now, false)
		}
		if status == common.ChannelStatusEnabled && summary.Status == RoutingKeyHealthNormal {
			// 清理升级前遗留的计划。若窗口已被并发请求改写，留给下一次扫描判断。
			if health.RecoveryPhase != "" {
				if err := DB.Model(&RoutingKeyHealth{}).
					Where("routing_key_id = ? AND recovery_phase = ? AND last_sample_at = ?", routingKey.ID, health.RecoveryPhase, health.LastSampleAt).
					Where("sample_count = ? AND success_count = ? AND max_first_latency_ms = ?", health.SampleCount, health.SuccessCount, health.MaxFirstLatencyMs).
					Updates(map[string]any{
						"recovery_phase": "", "recovery_next_test_at": 0,
						"recovery_confirmations_done": 0, "recovery_confirmations_total": 0,
					}).Error; err != nil {
					return nil, err
				}
			}
			continue
		}
		if summary.Status != RoutingKeyHealthInvalid &&
			status != common.ChannelStatusAutoDisabled &&
			(health == nil || health.RecoveryPhase != RoutingKeyRecoveryPhaseConfirming) {
			continue
		}
		if !healthRecoveryStateDue(health, nowUnix) {
			continue
		}
		candidate := RoutingKeyRecoveryCandidate{
			RoutingKeyID:       routingKey.ID,
			ChannelID:          routingKey.ChannelID,
			Source:             routingKey.Source,
			Status:             status,
			AvailabilityReason: availabilityReason,
			Channel:            &channel,
		}
		if routingKey.Source == RoutingKeySourcePlatformSite && upstreamKey.ModelsSynced {
			candidate.upstreamKeyID = upstreamKey.ID
			candidate.effectiveModels = upstreamKey.GetEffectiveModels()
		}
		candidates = append(candidates, candidate)
	}
	return candidates, nil
}

func healthSamplesFromJSON(raw string) ([]RoutingKeyHealthSample, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var samples []RoutingKeyHealthSample
	if err := common.Unmarshal([]byte(raw), &samples); err != nil {
		return nil, err
	}
	for i := range samples {
		if samples[i].ErrorSummary != "" {
			samples[i].ErrorSummary = sanitizeRoutingKeyHealthErrorSummary(samples[i].ErrorSummary)
		}
	}
	return samples, nil
}

func summarizeHealthSamples(samples []RoutingKeyHealthSample) (int, int, int64, int64, int64) {
	successCount := 0
	maxFirstLatencyMs := int64(0)
	lastFirstLatencyMs := int64(0)
	lastSampleAt := int64(0)
	for _, sample := range samples {
		if sample.Success {
			successCount++
		}
		if sample.FirstLatencyMs > maxFirstLatencyMs {
			maxFirstLatencyMs = sample.FirstLatencyMs
		}
		lastFirstLatencyMs = sample.FirstLatencyMs
		lastSampleAt = sample.CreatedAt
	}
	return len(samples), successCount, maxFirstLatencyMs, lastFirstLatencyMs, lastSampleAt
}

func sanitizeRoutingKeyHealthErrorSummary(summary string) string {
	text := strings.Join(strings.Fields(summary), " ")
	text = common.MaskSensitiveInfo(kitutil.PublicConnectionText(text))
	for _, pattern := range routingKeyHealthSensitivePatterns {
		text = pattern.ReplaceAllString(text, "$1***")
	}
	text = strings.TrimSpace(text)
	if len([]rune(text)) <= routingKeyHealthErrorSummaryMaxLength {
		return text
	}
	return string([]rune(text)[:routingKeyHealthErrorSummaryMaxLength-1]) + "…"
}

func RecordRoutingKeyHealthSample(
	routingKeyID uint,
	channelID int,
	source string,
	success bool,
	firstLatencyMs int64,
	unixTime int64,
	errorSummary ...string,
) error {
	if routingKeyID == 0 || DB == nil {
		return nil
	}
	if unixTime <= 0 {
		unixTime = common.GetTimestamp()
	}
	return recordRoutingKeySample(routingKeyID, channelID, source, success, firstLatencyMs, time.Unix(unixTime, 0), false, errorSummary...)
}

// RecordRoutingKeyRecoverySample 将恢复请求作为普通健康样本记录，并推进恢复测试节奏。
// 只有健康样本重新满足路由条件时才恢复自动禁用状态，手动禁用不会被此函数修改。
func RecordRoutingKeyRecoverySample(
	routingKeyID uint,
	channelID int,
	source string,
	success bool,
	firstLatencyMs int64,
	now time.Time,
	errorSummary ...string,
) error {
	if routingKeyID == 0 || DB == nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	if err := recordRoutingKeySample(routingKeyID, channelID, source, success, firstLatencyMs, now, true, errorSummary...); err != nil {
		return err
	}
	if err := restoreAutoDisabledRoutingKeyIfHealthy(routingKeyID, channelID, success, now); err != nil {
		return err
	}
	return ensureRoutingKeyRecoveryRetryIfStillInvalid(routingKeyID, channelID, now)
}

// 手动测试、真实请求和自动探测共用同一窗口，写入样本时在同一行锁内结束已恢复的计划。
func recordRoutingKeySample(routingKeyID uint, channelID int, source string, success bool, firstLatencyMs int64, now time.Time, recovery bool, errorSummary ...string) error {
	nowUnix := now.Unix()
	if firstLatencyMs < 0 {
		firstLatencyMs = 0
	}
	sanitizedErrorSummary := ""
	if len(errorSummary) > 0 {
		sanitizedErrorSummary = sanitizeRoutingKeyHealthErrorSummary(errorSummary[0])
	}

	var lastErr error
	for range 2 {
		lastErr = DB.Transaction(func(tx *gorm.DB) error {
			if !routingKeyHealthTableReady(tx) {
				return nil
			}
			var health RoutingKeyHealth
			err := lockForUpdate(tx).
				Where("routing_key_id = ?", routingKeyID).
				First(&health).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}

			samples := make([]RoutingKeyHealthSample, 0, routingKeyHealthWindowSize)
			if err == nil {
				parsed, parseErr := healthSamplesFromJSON(health.SamplesJSON)
				if parseErr != nil {
					return parseErr
				}
				samples = append(samples, parsed...)
			}
			samples = append(samples, RoutingKeyHealthSample{
				Success:        success,
				FirstLatencyMs: firstLatencyMs,
				CreatedAt:      nowUnix,
				ErrorSummary:   sanitizedErrorSummary,
			})
			if len(samples) > routingKeyHealthWindowSize {
				samples = samples[len(samples)-routingKeyHealthWindowSize:]
			}
			encoded, marshalErr := common.Marshal(samples)
			if marshalErr != nil {
				return marshalErr
			}
			sampleCount, successCount, maxFirstLatencyMs, lastFirstLatencyMs, lastSampleAt :=
				summarizeHealthSamples(samples)

			health.RoutingKeyID = routingKeyID
			health.ChannelID = channelID
			health.Source = strings.TrimSpace(source)
			health.SamplesJSON = string(encoded)
			health.SampleCount = sampleCount
			health.SuccessCount = successCount
			health.MaxFirstLatencyMs = maxFirstLatencyMs
			health.LastFirstLatencyMs = lastFirstLatencyMs
			health.LastSampleAt = lastSampleAt
			health.UpdatedAt = nowUnix
			if recovery {
				health.RecoveryLastTestAt = nowUnix
			}
			if recovery || health.RecoveryPhase != "" {
				if routingKeyHealthSummaryFromRecord(&health, now, false).Status == RoutingKeyHealthNormal {
					health.RecoveryPhase = ""
					health.RecoveryNextTestAt = 0
					health.RecoveryConfirmationsDone = 0
					health.RecoveryConfirmationsTotal = 0
				} else if recovery {
					health.scheduleNextRecoveryTest(success, now)
				}
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return tx.Create(&health).Error
			}
			return tx.Model(&health).Select("*").Omit("routing_key_id").UpdateColumns(&health).Error
		})
		if lastErr == nil {
			return nil
		}
	}
	return lastErr
}

func (health *RoutingKeyHealth) scheduleNextRecoveryTest(success bool, now time.Time) {
	if health.RecoveryConfirmationsTotal <= 0 {
		health.RecoveryConfirmationsTotal = RoutingKeyRecoveryConfirmations
	}
	if health.RecoveryPhase == RoutingKeyRecoveryPhaseConfirming {
		health.RecoveryConfirmationsDone++
		if health.RecoveryConfirmationsDone >= health.RecoveryConfirmationsTotal {
			health.RecoveryPhase = ""
			health.RecoveryNextTestAt = 0
			return
		}
	} else {
		health.RecoveryConfirmationsDone = 0
		if !success {
			health.RecoveryPhase = RoutingKeyRecoveryPhaseProbing
			health.RecoveryNextTestAt = now.Add(RoutingKeyRecoveryRetryInterval).Unix()
			return
		}
		health.RecoveryPhase = RoutingKeyRecoveryPhaseConfirming
	}
	health.RecoveryNextTestAt = now.Add(RoutingKeyRecoveryConfirmInterval).Unix()
}

func restoreAutoDisabledRoutingKeyIfHealthy(routingKeyID uint, channelID int, success bool, now time.Time) error {
	if !success {
		return nil
	}
	var routingKey RoutingKey
	if err := DB.Where("id = ? AND channel_id = ?", routingKeyID, channelID).First(&routingKey).Error; err != nil {
		return err
	}
	var status int
	availabilityReason := UpstreamAvailabilityRoutable
	switch routingKey.Source {
	case RoutingKeySourceKeyChannel:
		var key ChannelKey
		if err := DB.Where("routing_key_id = ? AND channel_id = ?", routingKeyID, channelID).First(&key).Error; err != nil {
			return err
		}
		status = key.Status
		if status == 0 {
			status = common.ChannelStatusEnabled
		}
	case RoutingKeySourcePlatformSite:
		var key UpstreamKey
		if err := DB.Where("routing_key_id = ? AND channel_id = ?", routingKeyID, channelID).First(&key).Error; err != nil {
			return err
		}
		status = key.Status
		if status == 0 {
			status = common.ChannelStatusEnabled
		}
		enabledKey := key
		enabledKey.Status = UpstreamKeyStatusEnabled
		availabilityReason = enabledKey.AvailabilityReason(now)
	default:
		return nil
	}
	if status != common.ChannelStatusAutoDisabled ||
		availabilityReason != UpstreamAvailabilityRoutable {
		return nil
	}
	health := GetRoutingKeyHealthSummary(
		routingKeyID,
		common.ChannelStatusEnabled,
		availabilityReason,
		now,
	)
	if health.Status == RoutingKeyHealthDisabled || health.Status == RoutingKeyHealthInvalid {
		return nil
	}
	if !UpdateRoutingKeyStatus(channelID, routingKeyID, common.ChannelStatusEnabled, "") {
		return errors.New("failed to restore auto-disabled routing key")
	}
	return nil
}

func ensureRoutingKeyRecoveryRetryIfStillInvalid(routingKeyID uint, channelID int, now time.Time) error {
	var health RoutingKeyHealth
	if err := DB.Where("routing_key_id = ?", routingKeyID).First(&health).Error; err != nil {
		return err
	}
	if health.RecoveryPhase != "" || health.RecoveryNextTestAt != 0 {
		return nil
	}

	var routingKey RoutingKey
	if err := DB.Where("id = ? AND channel_id = ?", routingKeyID, channelID).First(&routingKey).Error; err != nil {
		return err
	}
	status := common.ChannelStatusEnabled
	availabilityReason := UpstreamAvailabilityRoutable
	switch routingKey.Source {
	case RoutingKeySourceKeyChannel:
		var key ChannelKey
		if err := DB.Where("routing_key_id = ? AND channel_id = ?", routingKeyID, channelID).First(&key).Error; err != nil {
			return err
		}
		status = key.Status
		if status == 0 {
			status = common.ChannelStatusEnabled
		}
	case RoutingKeySourcePlatformSite:
		var key UpstreamKey
		if err := DB.Where("routing_key_id = ? AND channel_id = ?", routingKeyID, channelID).First(&key).Error; err != nil {
			return err
		}
		status = key.Status
		if status == 0 {
			status = common.ChannelStatusEnabled
		}
		enabledKey := key
		enabledKey.Status = UpstreamKeyStatusEnabled
		availabilityReason = enabledKey.AvailabilityReason(now)
	default:
		return nil
	}
	summary := GetRoutingKeyHealthSummary(
		routingKeyID,
		common.ChannelStatusEnabled,
		availabilityReason,
		now,
	)
	if status != common.ChannelStatusAutoDisabled &&
		summary.Status != RoutingKeyHealthInvalid {
		return nil
	}
	return DB.Model(&RoutingKeyHealth{}).
		Where("routing_key_id = ?", routingKeyID).
		Updates(map[string]any{
			"recovery_phase":        RoutingKeyRecoveryPhaseProbing,
			"recovery_next_test_at": now.Unix() + int64(RoutingKeyRecoveryRetryInterval.Seconds()),
		}).Error
}
