package controller

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/model"
	"github.com/c1cadaBob/NexusTok/setting/billing_setting"
)

// 分开注册任务，资料源故障不会阻止价格更新，两个周期也可独立调整。
type modelSyncHandler string

func (h modelSyncHandler) Type() string { return string(h) }

func (h modelSyncHandler) Enabled() bool {
	settings := model.GetModelAutoSyncSettings()
	if h == model.SystemTaskTypeModelMetadataSync {
		return settings.MetadataEnabled
	}
	return settings.PricingEnabled
}

func (h modelSyncHandler) Interval() time.Duration {
	settings := model.GetModelAutoSyncSettings()
	if h == model.SystemTaskTypeModelMetadataSync {
		return time.Duration(settings.MetadataMinutes) * time.Minute
	}
	return time.Duration(settings.PricingMinutes) * time.Minute
}

func (modelSyncHandler) NewPayload() any { return nil }

type modelSyncResult struct {
	Created  int  `json:"created_count"`
	Updated  int  `json:"updated_count"`
	Skipped  int  `json:"skipped_count"`
	Disabled bool `json:"disabled,omitempty"`
}

func (h modelSyncHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	var result modelSyncResult
	var err error
	switch {
	case !h.Enabled():
		result.Disabled = true
	case h == model.SystemTaskTypeModelMetadataSync:
		result, err = syncModelMetadata(ctx)
	default:
		result, err = syncModelPricing(ctx, modelsDevPresetBaseURL+modelsDevPath)
	}
	if err != nil {
		finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, nil, err)
		return
	}
	finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusSucceeded, result, nil)
}

func syncModelMetadata(ctx context.Context) (modelSyncResult, error) {
	var result modelSyncResult
	settings := model.GetModelAutoSyncSettings()
	_, upstream, vendors, err := fetchMetadataCatalog(ctx, settings.Locale)
	if err != nil {
		return result, err
	}
	if len(upstream) == 0 {
		return result, errors.New("上游模型资料为空")
	}
	candidates, err := metadataSyncCandidates(upstream, vendors)
	if err != nil {
		return result, err
	}
	var updates []model.MetadataSyncUpdate
	for _, item := range candidates {
		if item.Scope != "site" {
			continue
		}
		if item.Kind != "create" && item.Kind != "update" {
			result.Skipped++
			continue
		}
		selection := model.MetadataSyncSelection{ModelName: item.ModelName, RecordVersion: item.RecordVersion, Create: item.Kind == "create"}
		// 已有模型只补充或刷新非空资料，保持本地端点、匹配规则和广场可见性。
		if !selection.Create {
			for _, diff := range item.Fields {
				switch diff.Field {
				case "description", "icon", "tags", "vendor":
					if value, ok := diff.Upstream.(string); ok && strings.TrimSpace(value) != "" {
						selection.Fields = append(selection.Fields, diff.Field)
					}
				}
			}
			if len(selection.Fields) == 0 {
				result.Skipped++
				continue
			}
		}
		updates = append(updates, model.MetadataSyncUpdate{MetadataSyncSelection: selection, Values: *item.Upstream})
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if current := model.GetModelAutoSyncSettings(); !current.MetadataEnabled || current.Locale != settings.Locale {
		return modelSyncResult{Disabled: true}, nil
	}
	if len(updates) == 0 {
		return result, nil
	}
	applied, err := model.ApplyMetadataSync(updates, vendors)
	if err != nil {
		return result, err
	}
	result.Created = len(applied.CreatedModels)
	result.Updated = len(applied.UpdatedModels)
	return result, nil
}

// 仅使用公开价格预设，沿用手动同步的供应商选择、倍率和阶梯表达式转换。
func syncModelPricing(ctx context.Context, endpoint string) (modelSyncResult, error) {
	var result modelSyncResult
	ctx, cancel := context.WithTimeout(ctx, time.Duration(common.GetEnvOrDefault("SYNC_HTTP_TIMEOUT_SECONDS", 30))*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return result, err
	}
	resp, err := getHTTPClient().Do(req)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, fmt.Errorf("获取 models.dev 价格失败，HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRatioConfigBytes+1))
	if err != nil {
		return result, err
	}
	if len(body) > maxRatioConfigBytes {
		return result, errors.New("models.dev 价格响应过大")
	}
	raw, err := convertModelsDevToRatioData(bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	data := effectivePricingSyncData(raw)
	locals, _, err := siteSyncModels()
	if err != nil {
		return result, err
	}
	keys := map[string]string{
		"model_ratio": "ModelRatio", "completion_ratio": "CompletionRatio",
		"cache_ratio": "CacheRatio", "create_cache_ratio": "CreateCacheRatio",
		"audio_ratio": "AudioRatio", "audio_completion_ratio": "AudioCompletionRatio",
		billing_setting.BillingModeField: "billing_setting.billing_mode",
		billing_setting.BillingExprField: "billing_setting.billing_expr",
	}
	prices := make(map[string]model.PricingValues)
	for name, local := range locals {
		if local != nil && (local.SyncOfficial == 0 || local.NameRule != model.NameRuleExact) {
			continue
		}
		fields := modelPricingSyncValues(data, name)
		// 缺价或零倍率不自动替换本站价格，免费定价交给管理员确认。
		ratio, _ := fields["model_ratio"].(float64)
		if ratio <= 0 && fields[billing_setting.BillingModeField] != billing_setting.BillingModeTieredExpr {
			continue
		}
		price := make(model.PricingValues)
		for key, value := range fields {
			if target, ok := keys[key]; ok {
				price[target] = value
			}
		}
		prices[name] = price
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if !model.GetModelAutoSyncSettings().PricingEnabled {
		return modelSyncResult{Disabled: true}, nil
	}
	result.Updated, err = model.ApplyAutomaticPricing(prices)
	result.Skipped = len(locals) - result.Updated
	return result, err
}
