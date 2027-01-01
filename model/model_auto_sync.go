package model

import (
	"errors"
	"strings"

	"github.com/c1cadaBob/NexusTok/common"
	"github.com/c1cadaBob/NexusTok/pkg/jsplugin"
	"github.com/c1cadaBob/NexusTok/setting/ratio_setting"
	"gorm.io/gorm"
)

const (
	ModelAutoSyncOption       = "ModelAutoSync"
	autoPricingVersionsOption = "model_auto_pricing_versions"
)

// 两个任务的开关和周期一次保存，避免新开关配合旧周期提前触发。
type ModelAutoSyncSettings struct {
	MetadataEnabled bool   `json:"metadata_enabled"`
	MetadataMinutes int    `json:"metadata_minutes"`
	Locale          string `json:"locale"`
	PricingEnabled  bool   `json:"pricing_enabled"`
	PricingMinutes  int    `json:"pricing_minutes"`
}

var defaultModelAutoSync = ModelAutoSyncSettings{MetadataMinutes: 1440, Locale: "zh", PricingMinutes: 1440}

func parseModelAutoSyncSettings(raw string) (ModelAutoSyncSettings, error) {
	var settings ModelAutoSyncSettings
	if err := common.UnmarshalJsonStr(raw, &settings); err != nil {
		return defaultModelAutoSync, errors.New("模型自动同步配置格式无效")
	}
	if settings.MetadataMinutes < 1 || settings.MetadataMinutes > 525600 || settings.PricingMinutes < 1 || settings.PricingMinutes > 525600 {
		return defaultModelAutoSync, errors.New("自动同步间隔须为 1 到 525600 的整数分钟")
	}
	if settings.Locale != "zh" && settings.Locale != "en" && settings.Locale != "ja" {
		return defaultModelAutoSync, errors.New("模型资料语言无效")
	}
	return settings, nil
}

func GetModelAutoSyncSettings() ModelAutoSyncSettings {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[ModelAutoSyncOption]
	common.OptionMapRWMutex.RUnlock()
	if raw == "" {
		return defaultModelAutoSync
	}
	settings, _ := parseModelAutoSyncSettings(raw)
	return settings
}

// ApplyAutomaticPricing 在定价写锁内校验上一次自动写入的版本。管理员改价后，
// 即使上游再次变价也不能覆盖本地配置。版本和价格在同一事务内提交。
func ApplyAutomaticPricing(prices map[string]PricingValues) (int, error) {
	// 插件别名可能需要查库，在进入价格事务前完成解析和校验。
	eligible := make(map[string]PricingValues, len(prices))
	generation := jsplugin.DefaultRegistry.Generation()
	for name, price := range prices {
		if strings.Contains(name, "*") || ratio_setting.FormatMatchingModelName(name) != name {
			continue
		}
		if _, ok := generation.GetByModel(name); ok {
			continue
		}
		if _, ok := ResolveTaskModelAlias(generation, name); ok {
			continue
		}
		if err := ValidateModelPricing(name, price); err != nil {
			return 0, err
		}
		eligible[name] = price
	}
	if len(eligible) == 0 {
		return 0, nil
	}
	unchanged := errors.New("无需更新模型价格")
	updated := 0
	// 与删除模型时的加锁顺序一致，避免同步资料和价格同时写入 SQLite。
	metadataMutationMu.Lock()
	defer metadataMutationMu.Unlock()
	err := mutateModelPricingOptions(func(tx *gorm.DB, values map[string]map[string]any) error {
		if err := lockMetadataMutation(tx); err != nil {
			return err
		}
		if tx.Migrator().HasTable(&UpstreamModelAlias{}) {
			var private []string
			if err := tx.Model(&UpstreamModelAlias{}).Pluck("upstream", &private).Error; err != nil {
				return err
			}
			for _, name := range private {
				delete(eligible, name)
			}
		}
		var row Option
		err := lockForUpdate(tx).Where(commonKeyCol+" = ?", autoPricingVersionsOption).Take(&row).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		versions := make(map[string]string)
		if err == nil {
			if err := common.UnmarshalJsonStr(row.Value, &versions); err != nil || versions == nil {
				return errors.New("自动同步价格的版本记录无效")
			}
		}
		var protected []string
		if err := lockForUpdate(tx).Model(&Model{}).Where("sync_official = ? OR name_rule <> ?", 0, NameRuleExact).Pluck("model_name", &protected).Error; err != nil {
			return err
		}
		blocked := make(map[string]bool, len(protected))
		for _, name := range protected {
			blocked[name] = true
		}
		defaults := defaultPricingMaps()
		for name, price := range eligible {
			if blocked[name] {
				continue
			}
			current := modelPricingValues(values, name)
			version := ModelPricingVersion(current)
			previous, managed := versions[name]
			if managed && version != previous {
				continue
			}
			if !managed && len(current) > 0 && version != ModelPricingVersion(modelPricingValues(defaults, name)) {
				continue
			}
			next := ModelPricingVersion(price)
			if next == version {
				continue
			}
			replaceModelPricing(values, name, price)
			versions[name] = next
			updated++
		}
		if updated == 0 {
			return unchanged
		}
		encoded, err := common.Marshal(versions)
		if err != nil {
			return err
		}
		return tx.Save(&Option{Key: autoPricingVersionsOption, Value: string(encoded)}).Error
	})
	if errors.Is(err, unchanged) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return updated, nil
}
