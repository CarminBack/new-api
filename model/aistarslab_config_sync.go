package model

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"gorm.io/gorm"
)

// AistarsLabChannelSync is one previewed upstream configuration snapshot.
type AistarsLabChannelSync struct {
	Channel                 *Channel
	ExpectedPluginHash      string
	Models                  []string
	Mapping                 string
	Plugin                  *TaskPlugin
	Pricing                 map[string]PricingValues
	ExpectedPricingVersions map[string]string
	ModelMetadata           []Model
	MarkupRate              string
	// Empty preserves the legacy AistarsLab option key.
	SettingsOptionKey string
}

// ApplyAistarsLabChannelSync commits prices, routing and the generated plugin
// together. The existing plugin loader publishes the committed snapshot.
func ApplyAistarsLabChannelSync(sync AistarsLabChannelSync) error {
	optionKey := sync.SettingsOptionKey
	if optionKey == "" {
		optionKey = "AistarsLabMarkupRate"
	}
	if optionKey != "AistarsLabMarkupRate" && optionKey != "YeepaySyncSettings" {
		return errors.New("不支持的同步配置项")
	}
	var yeepayBackup string
	err := mutateModelPricingOptions(func(tx *gorm.DB, values map[string]map[string]any) error {
		var channel Channel
		if err := lockForUpdate(tx).First(&channel, sync.Channel.Id).Error; err != nil {
			return err
		}
		if channel.Type != sync.Channel.Type || !channel.GetSetting().BindsTaskPlugin(sync.Plugin.Key) || channel.Models != sync.Channel.Models || channel.GetModelMapping() != sync.Channel.GetModelMapping() {
			return errors.New("渠道模型或映射已变化，请重新预览后再应用")
		}
		if sync.SettingsOptionKey == "YeepaySyncSettings" {
			before, _ := common.Marshal([]any{sync.Channel.Key, sync.Channel.BaseURL, sync.Channel.Setting, sync.Channel.OtherSettings, sync.Channel.Status, sync.Channel.Group})
			after, _ := common.Marshal([]any{channel.Key, channel.BaseURL, channel.Setting, channel.OtherSettings, channel.Status, channel.Group})
			if string(before) != string(after) {
				return errors.New("渠道设置已变化，请重新预览后再应用")
			}
		}
		var incumbent TaskPlugin
		err := lockForUpdate(tx).Where(&TaskPlugin{Key: sync.Plugin.Key, Active: true}).First(&incumbent).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if incumbent.Id != 0 && !incumbent.Enabled {
			return errors.New("任务插件已禁用，请先启用后再同步")
		}
		if incumbent.SourceHash != sync.ExpectedPluginHash {
			return errors.New("插件源码已变化，请重新预览后再应用")
		}
		for name, version := range sync.ExpectedPricingVersions {
			if ModelPricingVersion(modelPricingValues(values, name)) != version {
				return fmt.Errorf("模型 %s 价格已变化，请重新预览后再应用", name)
			}
		}
		if sync.SettingsOptionKey == "YeepaySyncSettings" {
			names := make([]string, 0, len(sync.Pricing))
			for name := range sync.Pricing {
				names = append(names, name)
			}
			if err := ValidateYeepayPricingScope(lockForUpdate(tx), names); err != nil {
				return err
			}
		}
		if sync.SettingsOptionKey == "YeepaySyncSettings" {
			previousPrices := map[string]PricingValues{}
			for name := range sync.Pricing {
				previousPrices[name] = modelPricingValues(values, name)
			}
			data, err := common.Marshal(map[string]any{"created_at": time.Now().UTC(), "channel_id": channel.Id, "models": channel.Models, "model_mapping": channel.GetModelMapping(), "plugin_version": incumbent.Version, "plugin_source_hash": incumbent.SourceHash, "pricing": previousPrices})
			if err != nil {
				return err
			}
			yeepayBackup = string(data)
			option := Option{Key: "YeepaySyncBackup"}
			if err := tx.FirstOrCreate(&option, Option{Key: option.Key}).Error; err != nil {
				return err
			}
			if err := tx.Model(&option).Update("value", yeepayBackup).Error; err != nil {
				return err
			}
		}
		for name, price := range sync.Pricing {
			draft := modelPricingValues(values, name)
			maps.Copy(draft, price)
			if _, updatingBase := price["billing_setting.billing_expr"]; updatingBase {
				if variants, ok := draft[billing_setting.PluginBillingExprOption].(map[string]any); ok {
					if _, exists := variants[sync.Plugin.Key]; exists {
						variants[sync.Plugin.Key] = price["billing_setting.billing_expr"]
					}
				}
			}
			replaceModelPricing(values, name, draft)
		}
		// Retired channel models keep historical prices and administrator overrides.
		// They may still be referenced by other channels or in-flight tasks.
		var stored TaskPlugin
		err = tx.Where(&TaskPlugin{Key: sync.Plugin.Key, Version: sync.Plugin.Version}).First(&stored).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			sync.Plugin.Icon = incumbent.Icon
			sync.Plugin.CreatedAt = time.Now().Unix()
			if err := tx.Create(sync.Plugin).Error; err != nil {
				return err
			}
			stored = *sync.Plugin
		} else if err != nil {
			return err
		} else if stored.SourceHash != sync.Plugin.SourceHash {
			return errors.New("插件版本源码冲突")
		}
		if err := tx.Model(&TaskPlugin{}).Where(&TaskPlugin{Key: sync.Plugin.Key}).Update("active", false).Error; err != nil {
			return err
		}
		if err := tx.Model(&stored).Updates(map[string]any{"active": true, "enabled": true}).Error; err != nil {
			return err
		}
		if err := tx.Model(&channel).Updates(map[string]any{"models": strings.Join(sync.Models, ","), "model_mapping": sync.Mapping}).Error; err != nil {
			return err
		}
		channel.Models = strings.Join(sync.Models, ",")
		channel.ModelMapping = &sync.Mapping
		if err := channel.UpdateAbilities(tx); err != nil {
			return err
		}
		if len(sync.ModelMetadata) > 0 && tx.Migrator().HasTable(&Model{}) {
			now := common.GetTimestamp()
			for _, meta := range sync.ModelMetadata {
				var existing Model
				err := lockForUpdate(tx).Where("model_name = ?", meta.ModelName).First(&existing).Error
				if errors.Is(err, gorm.ErrRecordNotFound) {
					if err := tx.Model(&Model{}).Create(map[string]any{
						"model_name":    meta.ModelName,
						"description":   meta.Description,
						"icon":          meta.Icon,
						"tags":          meta.Tags,
						"vendor_id":     meta.VendorID,
						"status":        1,
						"sync_official": 0,
						"name_rule":     NameRuleExact,
						"created_time":  now,
						"updated_time":  now,
					}).Error; err != nil {
						return err
					}
				} else if err != nil {
					return err
				} else {
					updates := map[string]any{
						"description":   meta.Description,
						"tags":          meta.Tags,
						"sync_official": 0,
						"status":        1,
						"updated_time":  now,
					}
					if meta.Icon != "" {
						updates["icon"] = meta.Icon
					}
					if meta.VendorID > 0 {
						updates["vendor_id"] = meta.VendorID
					}
					if err := tx.Model(&existing).Updates(updates).Error; err != nil {
						return err
					}
				}
			}
		}
		option := Option{Key: optionKey}
		if err := tx.FirstOrCreate(&option, Option{Key: option.Key}).Error; err != nil {
			return err
		}
		return tx.Model(&option).Update("value", sync.MarkupRate).Error
	})
	if err != nil {
		return err
	}
	if err := updateOptionMap(optionKey, sync.MarkupRate); err != nil {
		return err
	}
	if len(sync.ModelMetadata) > 0 {
		BumpSyncTopic(SyncTopicModels)
	}
	if yeepayBackup != "" {
		if err := updateOptionMap("YeepaySyncBackup", yeepayBackup); err != nil {
			return err
		}
	}
	if common.MemoryCacheEnabled {
		InitChannelCache()
	}
	return nil
}

// Model prices are shared across channels. Refuse cross-provider collisions
// rather than introducing hidden provider pricing or changing unrelated routes.
func ValidateYeepayPricingScope(db *gorm.DB, names []string) error {
	if len(names) == 0 {
		return nil
	}
	var channels []Channel
	if err := db.Select("id", "models", "model_mapping", "setting").Where("id <> ?", 282).Find(&channels).Error; err != nil {
		return err
	}
	selected := make(map[string]bool, len(names))
	for _, name := range names {
		selected[name] = true
	}
	for _, channel := range channels {
		if channel.GetSetting().BindsTaskPlugin("yeepay") {
			continue
		}
		var mapping map[string]string
		if err := common.UnmarshalJsonStr(channel.GetModelMapping(), &mapping); err != nil && channel.GetModelMapping() != "" {
			return errors.New("渠道模型映射格式无效，无法校验 Yeepay 定价范围")
		}
		for _, name := range channel.GetModels() {
			seen := map[string]bool{}
			for name != "" && !seen[name] {
				if selected[name] {
					return fmt.Errorf("模型 %s 已被其他供应商的渠道 %d 使用，请先解决模型名称冲突后再同步价格", name, channel.Id)
				}
				seen[name] = true
				name = mapping[name]
			}
		}
	}
	return nil
}
