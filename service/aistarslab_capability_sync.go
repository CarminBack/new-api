package service

import (
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	builtinplugins "github.com/QuantumNous/new-api/plugins"
	"github.com/QuantumNous/new-api/setting/billing_setting"
)

// Generate a normal, persisted task-plugin override. The host's existing atomic
// routing generations and restart loader then use exactly the same capabilities
// as the preview; there is no second frontend-only table of vendor limits.
func buildAistarsLabSyncedPlugin(models []AistarsLabSeedanceModel) (*model.TaskPlugin, *jsplugin.LoadedPlugin, error) {
	source, err := builtinplugins.Source("aistarslab")
	if err != nil {
		return nil, nil, err
	}
	type capability struct {
		Strict       bool     `json:"strict"`
		Resolution   string   `json:"resolution"`
		Modes        []string `json:"modes"`
		Ratios       []string `json:"ratios,omitempty"`
		MinSeconds   *int     `json:"minSeconds,omitempty"`
		MaxSeconds   *int     `json:"maxSeconds,omitempty"`
		SecondsSteps []int    `json:"secondsSteps,omitempty"`
		MaxImages    int      `json:"maxImages"`
		MaxVideos    int      `json:"maxVideos"`
		MaxAudios    int      `json:"maxAudios"`
	}
	data := make(map[string]capability, len(models))
	names := make([]string, 0, len(models))
	for _, item := range models {
		if item.Price < 0 || math.IsNaN(item.Price) || math.IsInf(item.Price, 0) {
			return nil, nil, fmt.Errorf("模型 %s 的上游价格无效", item.PublicModel)
		}
		if item.PublicModel == "" || item.Quality == "" || item.InputImagesMax < 0 || item.InputVideosMax < 0 || item.InputAudiosMax < 0 {
			return nil, nil, fmt.Errorf("模型 %s 的能力参数无效", item.PublicModel)
		}
		for _, mode := range item.Modes {
			if !slices.Contains([]string{"text2video", "image2video", "frames2video", "first-frame-to-video"}, mode) {
				return nil, nil, fmt.Errorf("模型 %s 包含不支持的上游模式 %q", item.PublicModel, mode)
			}
		}
		if len(item.Modes) == 0 || len(item.AspectRatios) == 0 {
			return nil, nil, fmt.Errorf("上游未返回模型 %s 的生成模式或宽高比", item.PublicModel)
		}
		minSec, maxSec := item.DurationMin, item.DurationMax
		steps := slices.Clone(item.DurationOptions)
		if (minSec == nil || maxSec == nil) && len(steps) == 0 {
			return nil, nil, fmt.Errorf("上游未返回模型 %s 的时长约束", item.PublicModel)
		}
		if len(steps) > 0 {
			for _, value := range steps {
				if (minSec != nil && value < *minSec) || (maxSec != nil && value > *maxSec) {
					return nil, nil, fmt.Errorf("模型 %s 的时长选项与范围冲突", item.PublicModel)
				}
			}
			slices.Sort(steps)
			steps = slices.Compact(steps)
			minSec, maxSec = &steps[0], &steps[len(steps)-1]
		}
		for _, value := range []*int{minSec, maxSec} {
			if value != nil && (*value < 1 || *value > constant.MaxTaskDurationSeconds) {
				return nil, nil, fmt.Errorf("模型 %s 的上游时长参数无效", item.PublicModel)
			}
		}
		if minSec != nil && maxSec != nil && *minSec > *maxSec {
			return nil, nil, fmt.Errorf("模型 %s 的上游时长范围无效", item.PublicModel)
		}
		modes := slices.Clone(item.Modes)
		resolution := item.Quality
		if resolution == "4k" || resolution == "2k" {
			resolution = strings.ToUpper(resolution)
		}
		data[item.PublicModel] = capability{true, resolution, modes, slices.Clone(item.AspectRatios), minSec, maxSec, steps, item.InputImagesMax, item.InputVideosMax, item.InputAudiosMax}
		names = append(names, item.PublicModel)
	}
	encoded, err := common.Marshal(data)
	if err != nil {
		return nil, nil, err
	}
	namesJSON, err := common.Marshal(names)
	if err != nil {
		return nil, nil, err
	}
	start := strings.Index(source, "const MODELS = [")
	end := strings.Index(source, "\n];")
	if start < 0 || end < start || strings.Count(source, "const SYNCED_MODELS = {};") != 1 {
		return nil, nil, fmt.Errorf("AistarsLab 插件模板已变更")
	}
	source = source[:start] + "const MODELS = " + string(namesJSON) + ";" + source[end+3:]
	source = strings.Replace(source, "const SYNCED_MODELS = {};", "const SYNCED_MODELS = "+string(encoded)+";", 1)
	source = "// Upstream config synchronized\n" + source
	digest := sha256.Sum256([]byte(source))
	version := "1.1.0+sync." + fmt.Sprintf("%x", digest[:12])
	source = strings.Replace(source, `version: "1.1.0"`, `version: "`+version+`"`, 1)
	loaded, err := jsplugin.NewRegistry().Register(source, jsplugin.Options{})
	if err != nil {
		return nil, nil, err
	}
	for _, item := range models {
		schema, _ := loaded.Meta.UsageForModel(item.PublicModel)
		if !billing_setting.TaskExprCompatible(item.BillingExpression, schema) {
			return nil, nil, fmt.Errorf("模型 %s 的上游计费表达式无效", item.PublicModel)
		}
	}
	if err := jsplugin.PreflightRoutingConflict(jsplugin.DefaultRegistry.Generation(), loaded); err != nil {
		return nil, nil, err
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(source)))
	return &model.TaskPlugin{Key: "aistarslab", APIVersion: 1, Version: version, Source: model.LongText(source), SourceHash: hash, Enabled: true, Remark: "Upstream config synchronized capabilities"}, loaded, nil
}

func aistarsLabInputLimit(value *int) int {
	if value == nil {
		return -1
	}
	return *value
}

func aistarsLabCapabilitiesText(caps *jsplugin.VideoCapabilities) string {
	if caps == nil {
		return ""
	}
	data, _ := common.Marshal(caps)
	return string(data)
}

func aistarsLabPreviewToken(result *AistarsLabSyncResult, sourceHash, channelModels, channelMapping string, versions map[string]string, metadataState map[string]string) string {
	encoded, _ := common.Marshal([]any{result, sourceHash, channelModels, channelMapping, versions, metadataState})
	return fmt.Sprintf("%x", sha256.Sum256(encoded))
}

func aistarsLabModeLabel(mode string) string {
	switch mode {
	case "text2video":
		return "文生视频"
	case "image2video":
		return "全能参考"
	case "first-frame-to-video":
		return "首帧生视频"
	case "frames2video":
		return "首尾帧生视频"
	default:
		return mode
	}
}

func aistarsLabModelFamilyAndVendor(item AistarsLabSeedanceModel) (familyTag, vendorName, fallbackIcon string) {
	raw := strings.ToLower(item.UpstreamModel)
	if idx := strings.Index(raw, ":"); idx >= 0 {
		raw = raw[idx+1:]
	}
	switch {
	case strings.HasPrefix(raw, "seedance"):
		return "seedance", "即梦", "Jimeng.Color"
	case strings.HasPrefix(raw, "happywan"):
		return "happywan", "阿里巴巴", "Qwen.Color"
	case strings.HasPrefix(raw, "wan"):
		return "wan", "阿里巴巴", "Qwen.Color"
	case strings.HasPrefix(raw, "kling"):
		return "kling", "快手", "Kling.Color"
	case strings.HasPrefix(raw, "minimax"):
		return "minimax", "MiniMax", "Minimax.Color"
	case strings.HasPrefix(raw, "grok"):
		return "grok", "xAI", "XAI"
	case strings.HasPrefix(raw, "gemini"):
		return "gemini", "Google", "Gemini.Color"
	case strings.HasPrefix(raw, "muse"):
		return "muse", "", "Jimeng.Color"
	case strings.HasPrefix(raw, "pixverse"):
		return "pixverse", "", "Jimeng.Color"
	case strings.HasPrefix(raw, "magi"):
		return "magi", "", "Jimeng.Color"
	default:
		return "aistarslab", "", "Jimeng.Color"
	}
}

func formatAistarsLabModelDescription(item AistarsLabSeedanceModel) string {
	label := strings.TrimSpace(item.SourceLabel)
	if label == "" {
		raw := strings.TrimSpace(item.UpstreamModel)
		if idx := strings.Index(raw, ":"); idx >= 0 {
			raw = raw[idx+1:]
		}
		label = raw
	}
	resolution := item.Quality
	if resolution == "4k" || resolution == "2k" {
		resolution = strings.ToUpper(resolution)
	}
	header := fmt.Sprintf("%s %s（线路 %s）", label, resolution, item.Channel)
	if title := strings.TrimSpace(item.SourceTitle); title != "" {
		header = fmt.Sprintf("%s %s（%s，线路 %s）", label, resolution, title, item.Channel)
	}

	var parts []string
	if len(item.Modes) > 0 {
		modeLabels := make([]string, 0, len(item.Modes))
		for _, m := range item.Modes {
			lbl := aistarsLabModeLabel(m)
			if !slices.Contains(modeLabels, lbl) {
				modeLabels = append(modeLabels, lbl)
			}
		}
		parts = append(parts, "支持"+strings.Join(modeLabels, "、"))
	}

	billing := "按秒计费"
	if item.BillingUnit == "per_item" {
		billing = "按条计费"
	}
	if item.InputVideosMax > 0 && item.InputVideoMultiplier > 1 {
		billing += fmt.Sprintf("（参考视频 %sx）", strconv.FormatFloat(item.InputVideoMultiplier, 'f', -1, 64))
	}
	parts = append(parts, billing)

	if len(item.AspectRatios) > 0 {
		parts = append(parts, "画幅："+strings.Join(item.AspectRatios, " / "))
	}

	if len(item.DurationOptions) > 0 {
		opts := slices.Clone(item.DurationOptions)
		slices.Sort(opts)
		opts = slices.Compact(opts)
		strOpts := make([]string, 0, len(opts))
		for _, v := range opts {
			strOpts = append(strOpts, strconv.Itoa(v))
		}
		parts = append(parts, "时长："+strings.Join(strOpts, "/")+"秒")
	} else if item.DurationMin != nil && item.DurationMax != nil {
		if *item.DurationMin == *item.DurationMax {
			parts = append(parts, fmt.Sprintf("时长：%d秒", *item.DurationMin))
		} else {
			parts = append(parts, fmt.Sprintf("时长：%d-%d秒", *item.DurationMin, *item.DurationMax))
		}
	}

	var supportedInputs, unsupportedInputs []string
	for _, spec := range []struct {
		max  int
		unit string
		name string
	}{
		{item.InputImagesMax, "图", "图片"},
		{item.InputVideosMax, "视频", "视频"},
		{item.InputAudiosMax, "音频", "音频"},
	} {
		if spec.max > 0 {
			supportedInputs = append(supportedInputs, fmt.Sprintf("%d%s", spec.max, spec.unit))
		} else if spec.max == 0 {
			unsupportedInputs = append(unsupportedInputs, spec.name)
		}
	}
	if len(supportedInputs) > 0 {
		limitText := "参考上限：最多" + strings.Join(supportedInputs, "/")
		if len(unsupportedInputs) > 0 {
			limitText += "，不支持" + strings.Join(unsupportedInputs, "/")
		}
		parts = append(parts, limitText)
	} else if len(unsupportedInputs) > 0 {
		parts = append(parts, "参考上限：不支持参考素材")
	}

	return header + "。" + strings.Join(parts, "；") + "。"
}

func formatAistarsLabModelTags(item AistarsLabSeedanceModel, familyTag string) string {
	tags := []string{"video"}
	add := func(t string) {
		t = strings.TrimSpace(t)
		if t != "" && !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	add(familyTag)
	if item.BillingUnit == "per_item" {
		add("按条")
	} else {
		add("按秒")
	}
	res := item.Quality
	if res == "4k" || res == "2k" {
		res = strings.ToUpper(res)
	}
	add(res)
	if slices.Contains(item.Modes, "frames2video") {
		add("首尾帧")
	}
	lowerName := strings.ToLower(item.PublicModel)
	if strings.Contains(lowerName, "-fast") {
		add("fast")
	}
	if strings.Contains(lowerName, "-flash") {
		add("flash")
	}
	joined := strings.Join(tags, ",")
	if len(joined) > 255 {
		joined = joined[:255]
	}
	return joined
}

func buildAistarsLabModelMetadataDiff(models []AistarsLabSeedanceModel) ([]model.Model, []AistarsLabExpressionChange, map[string]string, error) {
	existingByName := map[string]*model.Model{}
	vendors := map[string]*model.Vendor{}
	if model.DB != nil && model.DB.Migrator().HasTable(&model.Model{}) {
		var rows []*model.Model
		names := make([]string, 0, len(models))
		for _, item := range models {
			names = append(names, item.PublicModel)
		}
		if len(names) > 0 {
			if err := model.DB.Where("model_name IN ?", names).Find(&rows).Error; err != nil {
				return nil, nil, nil, err
			}
			for _, r := range rows {
				existingByName[r.ModelName] = r
			}
		}
	}
	if model.DB != nil && model.DB.Migrator().HasTable(&model.Vendor{}) {
		var vendorRows []*model.Vendor
		if err := model.DB.Find(&vendorRows).Error; err != nil {
			return nil, nil, nil, err
		}
		for _, v := range vendorRows {
			vendors[v.Name] = v
		}
	}

	desired := make([]model.Model, 0, len(models))
	changes := make([]AistarsLabExpressionChange, 0)
	state := make(map[string]string, len(models))
	for _, item := range models {
		familyTag, vendorName, fallbackIcon := aistarsLabModelFamilyAndVendor(item)
		vendorID := 0
		icon := fallbackIcon
		if vendorName != "" {
			if v := model.FindMetadataVendor(vendors, vendorName); v != nil {
				vendorID = v.Id
				if strings.TrimSpace(v.Icon) != "" {
					icon = v.Icon
				}
			}
		}
		desc := formatAistarsLabModelDescription(item)
		tags := formatAistarsLabModelTags(item, familyTag)
		desired = append(desired, model.Model{
			ModelName:   item.PublicModel,
			Description: desc,
			Icon:        icon,
			Tags:        tags,
			VendorID:    vendorID,
			Status:      1,
		})
		oldDesc := ""
		oldTags := ""
		if ex := existingByName[item.PublicModel]; ex != nil {
			oldDesc = ex.Description
			oldTags = ex.Tags
		}
		state[item.PublicModel] = oldDesc + "\n" + oldTags
		if oldDesc != desc || oldTags != tags {
			changes = append(changes, AistarsLabExpressionChange{
				Model: item.PublicModel,
				Old:   oldDesc,
				New:   desc,
			})
		}
	}
	return desired, changes, state, nil
}

func applyAistarsLabCapabilitySync(request AistarsLabSyncRequest, result *AistarsLabSyncResult, channel *model.Channel, plugin *model.TaskPlugin, expectedHash string, versions map[string]string, modelMetadata []model.Model) error {
	names := filterOutAistarsLabModels(channel.GetModels())
	mapping := parseAistarsLabStringMap(channel.GetModelMapping())
	for name := range mapping {
		if slices.Contains(channel.GetModels(), name) && (isAistarsLabSeedanceAlias(name) || isAistarsLabRawModel(name)) {
			delete(mapping, name)
		}
	}
	prices := make(map[string]model.PricingValues, len(result.Models))
	for _, item := range result.Models {
		names = append(names, item.PublicModel)
		mapping[item.PublicModel] = item.UpstreamModel
		prices[item.PublicModel] = model.PricingValues{"billing_setting.billing_mode": "tiered_expr", "billing_setting.billing_expr": item.BillingExpression, "ModelPrice": item.Price}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	encoded, err := common.Marshal(mapping)
	if err != nil {
		return err
	}
	if err := model.ApplyAistarsLabChannelSync(model.AistarsLabChannelSync{Channel: channel, ExpectedPluginHash: expectedHash, Models: names, Mapping: string(encoded), Plugin: plugin, Pricing: prices, ExpectedPricingVersions: versions, ModelMetadata: modelMetadata, MarkupRate: strconv.FormatFloat(request.MarkupRate, 'f', -1, 64)}); err != nil {
		return err
	}
	// The database is authoritative. The controller's existing sync loop publishes
	// it immediately; background workers and other nodes use the same loader.
	return nil
}
