package service

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/setting/billing_setting"
)

// Marked generated sections are replaced, never stacked. The persisted plugin
// is the protocol implementation; upstream JSON is data and never JS source.
const yeepaySyncStart = "// BEGIN YEEPAY CATALOG SYNC\n"
const yeepaySyncEnd = "// END YEEPAY CATALOG SYNC\n"

func buildYeepaySyncedPlugin(source string, catalog []yeepayCatalogModel, request YeepaySyncRequest) (*model.TaskPlugin, *jsplugin.LoadedPlugin, []AistarsLabSeedanceModel, []string, error) {
	incumbent, originalErr := jsplugin.NewRegistry().Register(source, jsplugin.Options{})
	if originalErr != nil {
		return nil, nil, nil, nil, originalErr
	}
	if len(catalog) == 0 {
		return nil, nil, nil, nil, errors.New("Yeepay 上游模型目录为空")
	}
	// Keep legacy declarations for pinned historical tasks and retired models.
	start := strings.Index(source, "const ROWS = ")
	if start < 0 {
		return nil, nil, nil, nil, errors.New("Yeepay 插件模板已变更，需要人工适配")
	}
	end := strings.Index(source[start:], ";")
	if end < 0 {
		return nil, nil, nil, nil, errors.New("Yeepay 插件模型表格式无效")
	}
	end += start
	var rows [][]any
	if err := common.UnmarshalJsonStr(source[start+len("const ROWS = "):end], &rows); err != nil {
		return nil, nil, nil, nil, errors.New("Yeepay 插件模型表不是合法 JSON，需要人工核对")
	}
	indexes := map[string]int{}
	indexesLower := map[string]int{}
	for i, r := range rows {
		if len(r) != 10 {
			return nil, nil, nil, nil, errors.New("Yeepay 插件模型表列结构已变更")
		}
		name, ok := r[0].(string)
		if !ok {
			return nil, nil, nil, nil, errors.New("插件中存在无效的历史模型行")
		}
		indexes[name] = i
		indexesLower[strings.ToLower(name)] = i
	}
	capsMap := map[string]jsplugin.VideoCapabilities{}
	wireResolutions := map[string]map[string]string{}
	const wirePrefix = "const YEEPAY_SYNC_WIRE_RESOLUTIONS = "
	if at := strings.Index(source, wirePrefix); at >= 0 {
		tail := source[at+len(wirePrefix):]
		end := strings.Index(tail, ";")
		if end < 0 {
			return nil, nil, nil, nil, errors.New("插件中的分辨率映射配置无效")
		}
		if err := common.UnmarshalJsonStr(tail[:end], &wireResolutions); err != nil {
			return nil, nil, nil, nil, err
		}
	}
	var warnings []string
	var models []AistarsLabSeedanceModel
	seen := map[string]bool{}
	seenLower := map[string]string{}
	foreignPluginModels := map[string]struct {
		plugin string
		model  string
	}{}
	if gen := jsplugin.DefaultRegistry.Generation(); gen != nil {
		for _, other := range gen.Plugins() {
			if other == nil || other.Meta.Key == "yeepay" {
				continue
			}
			for _, m := range other.Meta.Models {
				foreignPluginModels[strings.ToLower(m)] = struct {
					plugin string
					model  string
				}{plugin: other.Meta.Key, model: m}
			}
		}
	}
	catalog = slices.Clone(catalog)
	slices.SortFunc(catalog, func(a, b yeepayCatalogModel) int { return strings.Compare(a.ID, b.ID) })
	for _, item := range catalog {
		if item.CapabilityType != "video" {
			continue
		}
		name := item.ID
		if name == "" || strings.TrimSpace(name) != name || strings.ContainsAny(name, ",\r\n") || seen[name] {
			return nil, nil, nil, nil, errors.New("Yeepay 模型名称无效或重复")
		}
		seen[name] = true
		lowerName := strings.ToLower(name)
		if first, exists := seenLower[lowerName]; exists {
			warnings = append(warnings, fmt.Sprintf("%s: 与 %s 仅大小写不同，已跳过以避免模型名冲突", name, first))
			continue
		}
		if conflict, exists := foreignPluginModels[lowerName]; exists {
			warnings = append(warnings, fmt.Sprintf("%s: 与插件 %s 的模型 %s 冲突，已跳过", name, conflict.plugin, conflict.model))
			continue
		}
		seenLower[lowerName] = name
		c, p := item.Capabilities, item.Pricing
		if (p.Currency != "credits" && p.Currency != "usd") || (p.Mode != "per_request" && p.Mode != "per_generated_second") {
			return nil, nil, nil, nil, fmt.Errorf("%s: 不支持的计费币种或计费模式，需要人工适配", name)
		}
		for _, v := range []*float64{p.Tokens, p.VideoTokens} {
			if v != nil && *v != 0 {
				return nil, nil, nil, nil, fmt.Errorf("%s: Token 计费模式需要人工适配", name)
			}
		}
		if c.MinSeconds == nil || c.MaxSeconds == nil || *c.MinSeconds < 1 || *c.MaxSeconds > constant.MaxTaskDurationSeconds || *c.MinSeconds > *c.MaxSeconds || len(c.DurationOptions) == 0 {
			return nil, nil, nil, nil, fmt.Errorf("%s: 缺少有效的时长约束参数", name)
		}
		steps := slices.Clone(c.DurationOptions)
		slices.Sort(steps)
		if len(slices.Compact(slices.Clone(steps))) != len(steps) || steps[0] != *c.MinSeconds || steps[len(steps)-1] != *c.MaxSeconds {
			return nil, nil, nil, nil, fmt.Errorf("%s: 时长选项与最小/最大时长范围不一致", name)
		}
		caps := jsplugin.VideoCapabilities{RequestFormat: "unified_video_v1", MinSeconds: c.MinSeconds, MaxSeconds: c.MaxSeconds, SecondsSteps: steps, Resolutions: slices.Clone(c.Resolutions)}
		wireResolutions[name] = map[string]string{}
		for _, resolution := range c.Resolutions {
			wireResolutions[name][strings.ToLower(resolution)] = resolution
		}
		for i, resolution := range caps.Resolutions {
			if strings.EqualFold(resolution, "2k") || strings.EqualFold(resolution, "4k") {
				caps.Resolutions[i] = strings.ToUpper(resolution)
			} else {
				caps.Resolutions[i] = strings.ToLower(resolution)
			}
		}
		for _, r := range c.Ratios {
			if yeepayRatioPattern.MatchString(r) {
				caps.Ratios = append(caps.Ratios, r)
			} else {
				warnings = append(warnings, name+": 已忽略自动/自适应或未知宽高比（"+r+"）")
			}
		}
		refTypeLabel := map[string]string{"image": "图片", "audio": "音频", "video": "视频"}
		for _, pair := range []struct {
			typ string
			raw *int
			dst **int
		}{{"image", c.MaxImages, &caps.MaxImages}, {"audio", c.MaxAudios, &caps.MaxAudios}, {"video", c.MaxVideos, &caps.MaxVideos}} {
			supported, ok := c.Support[pair.typ]
			if !ok {
				return nil, nil, nil, nil, fmt.Errorf("%s: 缺少 %s 参考能力标记", name, refTypeLabel[pair.typ])
			}
			if !supported {
				zero := 0
				*pair.dst = &zero
				continue
			}
			if pair.raw == nil || *pair.raw == 99999 {
				warnings = append(warnings, name+": "+refTypeLabel[pair.typ]+"参考数量上限未知，已按不限制处理")
				continue
			}
			if *pair.raw < 0 {
				return nil, nil, nil, nil, fmt.Errorf("%s: %s参考数量上限无效", name, refTypeLabel[pair.typ])
			}
			*pair.dst = pair.raw
		}
		frames := slices.Contains(c.Materials, "first_frame") && slices.Contains(c.Materials, "last_frame")
		if slices.Contains(c.Materials, "first_frame") != slices.Contains(c.Materials, "last_frame") {
			return nil, nil, nil, nil, fmt.Errorf("%s: 仅支持首帧模式，需要人工适配", name)
		}
		caps.Frames = &frames
		if len(c.VideoModes) > 0 {
			warnings = append(warnings, name+": 仅适配普通参考视频，暂未启用编辑/续写模式")
		}
		capsMap[name] = caps
		unit := "request"
		rawPrice := p.Base
		fact := "videos"
		if p.Mode == "per_generated_second" {
			unit = "second"
			rawPrice = p.Seconds
			fact = "seconds"
		}
		price, err := yeepaySalePrice(rawPrice, p.Currency, request)
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("%s: %w", name, err)
		}
		expression := fmt.Sprintf(`tier("base", u("%s") * %s)`, fact, price)
		if unit == "second" && p.WithVideo != nil && *p.WithVideo != 0 {
			withPrice, err := yeepaySalePrice(p.WithVideo, p.Currency, request)
			if err != nil {
				return nil, nil, nil, nil, fmt.Errorf("%s: %w", name, err)
			}
			expression = fmt.Sprintf(`u("video_input") == "video" ? tier("with_video", u("seconds") * %s) : %s`, withPrice, expression)
		}
		referenceBilling := false
		if p.Reference != nil && *p.Reference != 0 {
			if !c.Support["video"] {
				warnings = append(warnings, name+": 已禁用参考视频，参考视频按秒单价不生效")
			} else {
				if p.Mode != "per_generated_second" || p.ReferenceBilling != "separate_seconds" {
					return nil, nil, nil, nil, fmt.Errorf("%s: 参考视频按秒计费配置不一致，需要人工核对", name)
				}
				referenceBilling = true
				referencePrice, err := yeepaySalePrice(p.Reference, p.Currency, request)
				if err != nil {
					return nil, nil, nil, nil, fmt.Errorf("%s: %w", name, err)
				}
				output := fmt.Sprintf(`u("seconds") * %s`, price)
				if p.WithVideo != nil && *p.WithVideo != 0 {
					withPrice, err := yeepaySalePrice(p.WithVideo, p.Currency, request)
					if err != nil {
						return nil, nil, nil, nil, err
					}
					output = fmt.Sprintf(`(u("video_input") == "video" ? u("seconds") * %s : u("seconds") * %s)`, withPrice, price)
				}
				expression = fmt.Sprintf(`tier("base", %s + u("reference_seconds") * %s)`, output, referencePrice)
				required := true
				caps.ReferenceDurationRequired = &required
				capsMap[name] = caps
			}
		}
		row := []any{name, caps.Resolutions, *caps.MinSeconds, *caps.MaxSeconds, steps, caps.MaxImages, caps.MaxAudios, caps.MaxVideos, unit, referenceBilling}
		if i, ok := indexes[name]; ok {
			rows[i] = row
		} else if i, ok := indexesLower[lowerName]; ok {
			rows[i] = row
			indexes[name] = i
		} else {
			indexes[name] = len(rows)
			indexesLower[lowerName] = len(rows)
			rows = append(rows, row)
		}
		numericPrice, _ := strconv.ParseFloat(price, 64)
		models = append(models, AistarsLabSeedanceModel{Price: numericPrice, PublicModel: name, UpstreamModel: name, BillingUnit: p.Mode, BillingExpression: expression, DurationMin: caps.MinSeconds, DurationMax: caps.MaxSeconds, DurationOptions: steps})
	}
	if len(models) == 0 {
		return nil, nil, nil, nil, errors.New("没有受支持的 Yeepay 视频模型")
	}
	encoded, err := common.Marshal(rows)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	source = source[:start] + "const ROWS = " + string(encoded) + source[end:]
	// Remove our previous generated sections before regenerating. Unmarked manual
	// protocol edits stay present and are checked by the template anchors/compiler.
	for strings.Contains(source, yeepaySyncStart) {
		a := strings.Index(source, yeepaySyncStart)
		b := strings.Index(source[a:], yeepaySyncEnd)
		if b < 0 {
			return nil, nil, nil, nil, errors.New("Yeepay 插件中自动生成的代码区块不完整")
		}
		source = source[:a] + source[a+b+len(yeepaySyncEnd):]
	}
	// Preserve metadata for retired models that are still declared in ROWS.
	// Active catalog entries are rebuilt from the authenticated directory; skip
	// entries whose casing was replaced in ROWS so manifest validation never sees
	// an undeclared videoCapabilities key.
	declaredModels := make(map[string]bool, len(rows))
	for _, r := range rows {
		if n, ok := r[0].(string); ok {
			declaredModels[n] = true
		}
	}
	for name, c := range incumbent.Meta.VideoCapabilities {
		if !declaredModels[name] {
			continue
		}
		if _, ok := capsMap[name]; !ok {
			capsMap[name] = c
		}
	}
	wireJSON, err := common.Marshal(wireResolutions)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	capsJSON, err := common.Marshal(capsMap)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	anchor := "const UNIT_PRICE = "
	if strings.Count(source, anchor) != 1 || strings.Count(source, "  if (references.length) body.references = references;") != 1 {
		return nil, nil, nil, nil, errors.New("Yeepay 插件模板已变更，请核对手动修改内容")
	}
	source = strings.Replace(source, anchor, yeepaySyncStart+"const YEEPAY_SYNC_CAPS = "+string(capsJSON)+";\n"+wirePrefix+string(wireJSON)+";\nObject.assign(CAPABILITIES, YEEPAY_SYNC_CAPS);\n"+yeepaySyncEnd+anchor, 1)
	validation := `  const caps = YEEPAY_SYNC_CAPS[body.model];
  if (caps) {
    if (body.duration !== undefined && caps.secondsSteps && !caps.secondsSteps.includes(body.duration)) throw new Error("duration is not supported by this model");
    if (body.resolution && caps.resolutions && !caps.resolutions.some(function (v) { return v.toLowerCase() === body.resolution.toLowerCase(); })) throw new Error("resolution is not supported by this model");
    const wireResolution = YEEPAY_SYNC_WIRE_RESOLUTIONS[body.model];
    if (body.resolution && wireResolution) body.resolution = wireResolution[body.resolution.toLowerCase()] || body.resolution;
    if (body.ratio && caps.ratios && !caps.ratios.includes(body.ratio)) throw new Error("aspect ratio is not supported by this model");
    if ((first || last) && caps.frames === false) throw new Error("frame references are not supported by this model");
    for (const pair of [["image", "maxImages"], ["audio", "maxAudios"], ["video", "maxVideos"]]) {
      if (caps[pair[1]] !== undefined && references.filter(function (ref) { return ref.type === pair[0]; }).length > caps[pair[1]]) throw new Error(pair[0] + " reference limit exceeded");
    }
    if (req.omni_reference_task_type !== undefined) throw new Error("explicit reference edit/extend modes are not adapted");
  }
`
	source = strings.Replace(source, "  if (references.length) body.references = references;", yeepaySyncStart+validation+yeepaySyncEnd+"  if (references.length) body.references = references;", 1)
	nullFix := "  for (const field of [\"maxImages\", \"maxAudios\", \"maxVideos\"]) if (caps[field] === null) delete caps[field];\n"
	if !strings.Contains(source, nullFix) {
		source = strings.Replace(source, "  if (row[1]) caps.resolutions = row[1];", nullFix+"  if (row[1]) caps.resolutions = row[1];", 1)
	}
	// Empty usage groups are invalid manifests. Existing templates may already
	// filter them; never duplicate filters or alter their nonempty definitions.
	source = strings.Replace(source, "  ],\n  protocols:", "  ].filter(function (profile) { return profile.models.length > 0; }),\n  protocols:", 1)
	versionPattern := regexp.MustCompile(`version: "[^"]+"`)
	if len(versionPattern.FindAllString(source, -1)) != 1 {
		return nil, nil, nil, nil, errors.New("Yeepay 插件版本号声明不唯一")
	}
	source = versionPattern.ReplaceAllString(source, `version: "1.0.3"`)
	digest := sha256.Sum256([]byte(source))
	version := fmt.Sprintf("1.0.3+sync.%x", digest[:12])
	source = versionPattern.ReplaceAllString(source, `version: "`+version+`"`)
	loaded, err := jsplugin.NewRegistry().Register(source, jsplugin.Options{})
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("生成的 Yeepay 插件校验未通过: %w", err)
	}
	for _, item := range models {
		schema, _ := loaded.Meta.UsageForModel(item.PublicModel)
		if err = billing_setting.SmokeTestTaskExpr(item.BillingExpression, schema); err != nil {
			return nil, nil, nil, nil, fmt.Errorf("%s: 生成的计费表达式无效", item.PublicModel)
		}
	}
	if err = jsplugin.PreflightRoutingConflict(jsplugin.DefaultRegistry.Generation(), loaded); err != nil {
		return nil, nil, nil, nil, err
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(source)))
	return &model.TaskPlugin{Key: "yeepay", APIVersion: 1, Version: version, Source: model.LongText(source), SourceHash: hash, Enabled: true, Remark: "Yeepay upstream catalog synchronization"}, loaded, models, warnings, nil
}
