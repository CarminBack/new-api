package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/shopspring/decimal"
)

// YeepaySyncRequest always requires explicit pricing inputs. No legacy price
// policy is silently inherited from another provider or an old deployment.
type YeepaySyncRequest struct {
	DryRun        bool    `json:"dry_run"`
	ChannelID     int     `json:"channel_id"`
	PreviewToken  string  `json:"preview_token"`
	CreditRate    float64 `json:"credit_rate"`
	MarkupRate    float64 `json:"markup_rate"`
	DecimalPlaces int     `json:"decimal_places"`
	AllModels     bool    `json:"all_models"`
	UpdatePrices  bool    `json:"update_prices"`
}

type yeepayCatalogModel struct {
	ID             string `json:"id"`
	CapabilityType string `json:"capability_type"`
	Capabilities   struct {
		DurationOptions []int           `json:"duration_options"`
		Resolutions     []string        `json:"resolution_options"`
		Ratios          []string        `json:"aspect_ratio_options"`
		MinSeconds      *int            `json:"min_duration_seconds"`
		MaxSeconds      *int            `json:"max_duration_seconds"`
		MaxImages       *int            `json:"max_image_refs"`
		MaxAudios       *int            `json:"max_audio_refs"`
		MaxVideos       *int            `json:"max_video_refs"`
		Materials       []string        `json:"reference_materials"`
		Support         map[string]bool `json:"reference_support"`
		VideoModes      []string        `json:"video_reference_modes"`
	} `json:"capabilities"`
	Pricing struct {
		Currency         string   `json:"currency"`
		Mode             string   `json:"mode"`
		Base             *float64 `json:"base_price"`
		Seconds          *float64 `json:"generated_second_price"`
		WithVideo        *float64 `json:"generated_second_price_with_video"`
		ReferenceBilling string   `json:"reference_video_billing"`
		Reference        *float64 `json:"reference_video_second_price"`
		Tokens           *float64 `json:"token_price_no_video_per_million"`
		VideoTokens      *float64 `json:"token_price_with_video_per_million"`
	} `json:"pricing"`
}

type YeepaySyncResult struct {
	AistarsLabSyncResult
	Settings YeepaySyncRequest `json:"settings"`
}

func isAllowedYeepaySyncHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "zenveo.vip", "www.zenveo.vip", "www.yeepay.top":
		return true
	default:
		return false
	}
}

func validateYeepaySyncRoot(baseURL string) (string, error) {
	root := strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(baseURL), "/"), "/v1")
	parsed, err := url.Parse(root)
	if err != nil || parsed.Scheme != "https" || !isAllowedYeepaySyncHost(parsed.Hostname()) || parsed.Port() != "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Path != "" {
		return "", errors.New("Yeepay 同步要求渠道 Base URL 必须为 https://zenveo.vip（或 https://www.yeepay.top）")
	}
	return root, nil
}

func fetchYeepayCatalog(ctx context.Context, channel *model.Channel) ([]yeepayCatalogModel, error) {
	root, err := validateYeepaySyncRoot(channel.GetBaseURL())
	if err != nil {
		return nil, err
	}
	key, _, keyErr := channel.GetNextEnabledKey()
	if keyErr != nil {
		return nil, errors.New("渠道没有可用的 API Key")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, root+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	settings := channel.GetSetting()
	client, err := GetHttpClientWithProxySettings(settings.Proxy, settings)
	if err != nil {
		return nil, errors.New("渠道 HTTP 客户端配置无效")
	}
	// Do not forward the channel key to any redirect target, including another
	// provider host; the model directory is a single documented endpoint.
	scoped := *client
	scoped.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := scoped.Do(req)
	if err != nil {
		return nil, errors.New("请求 Yeepay 模型目录失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Yeepay 模型目录接口返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (10<<20)+1))
	if err != nil || len(body) > 10<<20 {
		return nil, errors.New("Yeepay 模型目录响应无效或超出大小限制")
	}
	var envelope struct {
		Data []yeepayCatalogModel `json:"data"`
	}
	if err = common.Unmarshal(body, &envelope); err != nil || len(envelope.Data) == 0 {
		return nil, errors.New("Yeepay 返回了空或无效的模型目录")
	}
	for _, item := range envelope.Data {
		if item.CapabilityType != "" || item.Pricing.Currency != "" {
			return envelope.Data, nil
		}
	}
	return fetchNewAPIPricingAsYeepayCatalog(ctx, &scoped, root, envelope.Data)
}

type newAPIPricingItem struct {
	ModelName              string   `json:"model_name"`
	DisplayCategory        string   `json:"display_category"`
	SupportedEndpointTypes []string `json:"supported_endpoint_types"`
	AllowedResolutions     []string `json:"allowed_resolutions"`
	BillingMode            string   `json:"billing_mode"`
	BillingExpr            string   `json:"billing_expr"`
	ModelPrice             float64  `json:"model_price"`
	BillingUsageSchema     map[string]struct {
		Enum []string `json:"enum"`
	} `json:"billing_usage_schema"`
}

var (
	zenveoVideoCountExprPattern   = regexp.MustCompile(`u\("video_count"\)\s*\*\s*([0-9]+(?:\.[0-9]+)?)`)
	zenveoVideoSecondsExprPattern = regexp.MustCompile(`u\("video_seconds"\)\s*\*\s*([0-9]+(?:\.[0-9]+)?)`)
)

func fetchNewAPIPricingAsYeepayCatalog(ctx context.Context, client *http.Client, root string, models []yeepayCatalogModel) ([]yeepayCatalogModel, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, root+"/api/pricing", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("请求上游定价接口 /api/pricing 失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("上游定价接口 /api/pricing 返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (10<<20)+1))
	if err != nil || len(body) > 10<<20 {
		return nil, errors.New("上游定价接口响应无效或超出大小限制")
	}
	var pricingEnvelope struct {
		Data []newAPIPricingItem `json:"data"`
	}
	if err = common.Unmarshal(body, &pricingEnvelope); err != nil || len(pricingEnvelope.Data) == 0 {
		return nil, errors.New("上游定价接口返回了空或无效的数据")
	}
	return convertNewAPIPricingToYeepayCatalog(models, pricingEnvelope.Data), nil
}

func inferZenveoResolutions(item newAPIPricingItem) []string {
	if len(item.AllowedResolutions) > 0 {
		return slices.Clone(item.AllowedResolutions)
	}
	if resSchema, ok := item.BillingUsageSchema["resolution"]; ok && len(resSchema.Enum) > 0 {
		return slices.Clone(resSchema.Enum)
	}
	lower := strings.ToLower(item.ModelName)
	switch {
	case strings.Contains(lower, "4k"):
		return []string{"4K"}
	case strings.Contains(lower, "2k"):
		return []string{"2K"}
	case strings.Contains(lower, "1080"):
		return []string{"1080p"}
	case strings.Contains(lower, "768"):
		return []string{"768p"}
	case strings.Contains(lower, "720"):
		return []string{"720p"}
	case strings.Contains(lower, "480"):
		return []string{"480p"}
	default:
		return []string{"720p", "1080p"}
	}
}

func maxExprFactor(re *regexp.Regexp, expr string) (float64, bool) {
	matches := re.FindAllStringSubmatch(expr, -1)
	if len(matches) == 0 {
		return 0, false
	}
	best := -1.0
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		v, err := decimal.NewFromString(m[1])
		if err != nil {
			continue
		}
		f, _ := v.Float64()
		if f >= 0 && f > best {
			best = f
		}
	}
	if best < 0 {
		return 0, false
	}
	return best, true
}

func convertNewAPIPricingToYeepayCatalog(models []yeepayCatalogModel, pricing []newAPIPricingItem) []yeepayCatalogModel {
	available := make(map[string]bool, len(models))
	for _, m := range models {
		if m.ID != "" {
			available[m.ID] = true
		}
	}
	minSec, maxSec := 4, 15
	durationOptions := []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	defaultRatios := []string{"16:9", "9:16", "1:1", "4:3", "3:4"}
	out := make([]yeepayCatalogModel, 0, len(pricing))
	for _, item := range pricing {
		if !available[item.ModelName] {
			continue
		}
		isVideo := item.DisplayCategory == "video" || slices.Contains(item.SupportedEndpointTypes, "openai-video")
		if !isVideo {
			continue
		}
		expr := strings.TrimSpace(item.BillingExpr)
		var mode string
		var unitUSD float64
		var ok bool
		if unitUSD, ok = maxExprFactor(zenveoVideoSecondsExprPattern, expr); ok {
			mode = "per_generated_second"
		} else if unitUSD, ok = maxExprFactor(zenveoVideoCountExprPattern, expr); ok {
			mode = "per_request"
		} else if item.ModelPrice > 0 {
			mode = "per_request"
			unitUSD = item.ModelPrice
			ok = true
		}
		if !ok {
			continue
		}
		entry := yeepayCatalogModel{
			ID:             item.ModelName,
			CapabilityType: "video",
		}
		entry.Capabilities.MinSeconds = &minSec
		entry.Capabilities.MaxSeconds = &maxSec
		entry.Capabilities.DurationOptions = slices.Clone(durationOptions)
		entry.Capabilities.Resolutions = inferZenveoResolutions(item)
		entry.Capabilities.Ratios = slices.Clone(defaultRatios)
		entry.Capabilities.Materials = []string{"first_frame", "last_frame"}
		entry.Capabilities.Support = map[string]bool{"image": true, "audio": true, "video": true}
		entry.Pricing.Currency = "usd"
		entry.Pricing.Mode = mode
		val := unitUSD
		if mode == "per_generated_second" {
			entry.Pricing.Seconds = &val
		} else {
			entry.Pricing.Base = &val
		}
		out = append(out, entry)
	}
	return out
}

func SyncYeepayConfig(ctx context.Context, request YeepaySyncRequest) (*YeepaySyncResult, error) {
	if request.ChannelID != 282 {
		return nil, errors.New("请选择 Yeepay 渠道 282")
	}
	if request.CreditRate <= 0 || request.MarkupRate < 1 || math.IsNaN(request.CreditRate) || math.IsInf(request.CreditRate, 0) || math.IsNaN(request.MarkupRate) || math.IsInf(request.MarkupRate, 0) || request.DecimalPlaces < 0 || request.DecimalPlaces > 6 {
		return nil, errors.New("汇率、加价比例或保留小数位数无效")
	}
	channel, err := model.GetChannelById(request.ChannelID, true)
	if err != nil {
		return nil, err
	}
	if channel.Type != constant.ChannelTypeTaskPlugin || channel.GetSetting().TaskPluginKey != "yeepay" {
		return nil, errors.New("请选择绑定 Yeepay 任务插件的渠道")
	}
	var current model.TaskPlugin
	if err = model.DB.Where(&model.TaskPlugin{Key: "yeepay", Active: true}).First(&current).Error; err != nil {
		return nil, errors.New("需要先存在并激活 Yeepay 插件")
	}
	if !current.Enabled {
		return nil, errors.New("请先启用 Yeepay 插件后再同步")
	}
	catalog, err := fetchYeepayCatalog(ctx, channel)
	if err != nil {
		return nil, err
	}
	return syncYeepaySnapshot(request, channel, &current, catalog)
}

// syncYeepaySnapshot shares the existing atomic price/channel/plugin transaction.
// Both preview and apply compute the same candidate afresh and reject drift.
func syncYeepaySnapshot(request YeepaySyncRequest, channel *model.Channel, current *model.TaskPlugin, catalog []yeepayCatalogModel) (*YeepaySyncResult, error) {
	incumbent, err := jsplugin.NewRegistry().Register(string(current.Source), jsplugin.Options{})
	if err != nil {
		return nil, errors.New("当前 Yeepay 插件编译失败")
	}
	plugin, loaded, models, warnings, err := buildYeepaySyncedPlugin(string(current.Source), catalog, request)
	if err != nil {
		return nil, err
	}
	names := slices.Clone(channel.GetModels())
	mapping := map[string]string{}
	if strings.TrimSpace(channel.GetModelMapping()) != "" {
		if err = common.UnmarshalJsonStr(channel.GetModelMapping(), &mapping); err != nil {
			return nil, errors.New("渠道模型映射 JSON 格式无效")
		}
	}
	// Add-new respects intentional exclusions; all-models is an explicit opt-in.
	for _, item := range models {
		if request.AllModels || !slices.Contains(incumbent.Meta.Models, item.PublicModel) {
			names = append(names, item.PublicModel)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	snapshot, err := model.GetModelPricingSnapshot(append(slices.Clone(names), loaded.Meta.Models...))
	if err != nil {
		return nil, err
	}
	versions := map[string]string{}
	entries := map[string]model.ModelPricingEntry{}
	for _, e := range snapshot.Entries {
		versions[e.ModelName] = e.Version
		entries[e.ModelName] = e
	}
	result := &YeepaySyncResult{AistarsLabSyncResult: AistarsLabSyncResult{DryRun: true, ChannelID: channel.Id, CreditRate: request.CreditRate, MarkupRate: request.MarkupRate, TotalModels: len(names), PluginVersion: plugin.Version, PreviousPluginVersion: current.Version, Warnings: warnings, Models: models}, Settings: request}
	result.Settings.DryRun = true
	result.Settings.PreviewToken = ""
	result.AddedModels = []string{}
	result.RemovedModels = []string{}
	result.MappingChanges = []AistarsLabMappingChange{}
	for _, n := range names {
		if !slices.Contains(channel.GetModels(), n) {
			result.AddedModels = append(result.AddedModels, n)
		}
	}
	prices := map[string]model.PricingValues{}
	for _, item := range models {
		n := item.PublicModel
		if !slices.Contains(names, n) {
			continue
		}
		// A mapping alias inherits the canonical target's price; never replace
		// administrator aliases or manufacture provider route IDs.
		if target := mapping[n]; target != "" && target != n {
			result.Warnings = append(result.Warnings, n+": 已保留原有映射关系，映射模型的价格请人工核对")
			continue
		}
		oldExpr := ""
		if variants, ok := entries[n].Configured[billing_setting.PluginBillingExprOption].(map[string]any); ok {
			oldExpr, _ = variants["yeepay"].(string)
		}
		if oldExpr == "" {
			oldExpr, _ = entries[n].Configured["billing_setting.billing_expr"].(string)
		}
		hasExisting := oldExpr != "" || entries[n].Configured["ModelPrice"] != nil || entries[n].Configured["ModelRatio"] != nil
		if request.UpdatePrices || !hasExisting {
			// Model-level pricing remains authoritative; preserve other provider variants.
			variants := map[string]any{}
			if value, ok := entries[n].Configured[billing_setting.PluginBillingExprOption].(map[string]any); ok {
				for k, v := range value {
					variants[k] = v
				}
			}
			delete(variants, "yeepay")
			prices[n] = model.PricingValues{"billing_setting.billing_mode": "tiered_expr", "billing_setting.billing_expr": item.BillingExpression, "ModelPrice": item.Price, billing_setting.PluginBillingExprOption: variants}
			var oldPrice *float64
			if value, ok := entries[n].Configured["ModelPrice"].(float64); ok {
				oldPrice = &value
			}
			result.PriceChanges = append(result.PriceChanges, AistarsLabPriceChange{Model: n, Old: oldPrice, New: &item.Price})
			if oldExpr != item.BillingExpression {
				result.ExpressionChanges = append(result.ExpressionChanges, AistarsLabExpressionChange{Model: n, Old: oldExpr, New: item.BillingExpression})
			}
		} else if oldExpr != "" {
			schema, _ := loaded.Meta.UsageForModel(n)
			if err = billing_setting.SmokeTestTaskExpr(oldExpr, schema); err != nil {
				return nil, fmt.Errorf("%s: 现有计费公式与同步后的模型能力不兼容，请勾选“更新已有 Yeepay 售价”或修正现有价格", n)
			}
		}
	}
	for _, item := range models {
		before := incumbent.Meta.VideoCapabilities[item.PublicModel]
		after := loaded.Meta.VideoCapabilities[item.PublicModel]
		oldText, newText := aistarsLabCapabilitiesText(&before), aistarsLabCapabilitiesText(&after)
		if oldText != newText {
			result.CapabilityChanges = append(result.CapabilityChanges, AistarsLabExpressionChange{Model: item.PublicModel, Old: oldText, New: newText})
		}
	}
	available := make(map[string]bool, len(models))
	for _, item := range models {
		available[item.PublicModel] = true
	}
	for _, name := range channel.GetModels() {
		if !available[name] && mapping[name] == "" {
			result.Warnings = append(result.Warnings, name+": 上游目录已不再包含该模型，已暂保留供人工核对")
		}
	}
	priceNames := make([]string, 0, len(prices))
	for name := range prices {
		priceNames = append(priceNames, name)
	}
	if err := model.ValidateYeepayPricingScope(model.DB, priceNames); err != nil {
		return nil, err
	}
	result.Warnings = append(result.Warnings, "现有渠道选择、模型映射和已下线模型将保留；采用模型级定价，跨供应商同名冲突将被拒绝。请在应用前核对所有变更。")
	encoded, err := common.Marshal([]any{result, current.SourceHash, channel.Models, channel.GetModelMapping(), channel.Setting, channel.OtherSettings, channel.BaseURL, channel.Key, channel.Status, channel.Group, versions, catalog})
	if err != nil {
		return nil, err
	}
	// channel contains credentials only in memory; only the digest leaves the server.
	result.PreviewToken = fmt.Sprintf("%x", sha256.Sum256(encoded))
	if request.DryRun {
		return result, nil
	}
	if request.PreviewToken == "" || request.PreviewToken != result.PreviewToken {
		return nil, errors.New("上游或本地配置已变化，请重新预览后再应用")
	}
	settings := request
	settings.DryRun = true
	settings.PreviewToken = ""
	saved, _ := common.Marshal(settings)
	if err = model.ApplyAistarsLabChannelSync(model.AistarsLabChannelSync{Channel: channel, ExpectedPluginHash: current.SourceHash, Models: names, Mapping: channel.GetModelMapping(), Plugin: plugin, Pricing: prices, ExpectedPricingVersions: versions, MarkupRate: string(saved), SettingsOptionKey: "YeepaySyncSettings"}); err != nil {
		return nil, err
	}
	result.DryRun = false
	model.RefreshPricing()
	return result, nil
}

var yeepayRatioPattern = regexp.MustCompile(`^[1-9][0-9]*:[1-9][0-9]*$`)

func yeepaySalePrice(value *float64, currency string, request YeepaySyncRequest) (string, error) {
	if value == nil || *value < 0 || math.IsNaN(*value) || math.IsInf(*value, 0) {
		return "", errors.New("上游价格缺失或无效")
	}
	base := decimal.NewFromFloat(*value)
	if !strings.EqualFold(currency, "usd") {
		base = base.Div(decimal.NewFromFloat(request.CreditRate))
	}
	sale := base.Mul(decimal.NewFromFloat(request.MarkupRate)).RoundCeil(int32(request.DecimalPlaces))
	if sale.GreaterThan(decimal.NewFromInt(math.MaxInt32)) {
		return "", errors.New("单价超出支持上限")
	}
	return sale.String(), nil
}
