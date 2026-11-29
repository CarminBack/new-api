package jsplugin

import "slices"

func copyVideoPointer[T int | bool](value *T) *T {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

// VideoCapabilitiesForModel exposes only a common contract for every active
// provider claiming this video model. An undeclared provider or empty common
// capability set suppresses the declaration rather than choosing one at random.
func (g *RoutingGeneration) VideoCapabilitiesForModel(model string) *VideoCapabilities {
	canonical, ok := g.CanonicalModel(model)
	if !ok {
		return nil
	}
	candidates := g.LookupEndpointCandidates("POST", "/v1/videos", canonical)
	var result *VideoCapabilities
	for _, candidate := range candidates {
		caps, exists := candidate.Plugin.Meta.VideoCapabilities[canonical]
		if !exists {
			return nil
		}
		if result == nil {
			cloned := caps.Clone()
			result = &cloned
			continue
		}
		if result.Modes == nil || caps.Modes == nil {
			result.Modes = nil
		} else {
			result.Modes = slices.DeleteFunc(result.Modes, func(value string) bool { return !slices.Contains(caps.Modes, value) })
			if len(result.Modes) == 0 {
				return nil
			}
		}
		for _, pair := range [][2]*[]string{{&result.Resolutions, &caps.Resolutions}, {&result.Ratios, &caps.Ratios}} {
			if *pair[0] == nil {
				*pair[0] = slices.Clone(*pair[1])
				continue
			}
			if *pair[1] == nil {
				continue
			}
			*pair[0] = slices.DeleteFunc(*pair[0], func(value string) bool { return !slices.Contains(*pair[1], value) })
			if len(*pair[0]) == 0 {
				return nil
			}
		}
		if caps.MinSeconds != nil && (result.MinSeconds == nil || *caps.MinSeconds > *result.MinSeconds) {
			result.MinSeconds = copyVideoPointer(caps.MinSeconds)
		}
		for _, pair := range [][2]**int{{&result.MaxPromptChars, &caps.MaxPromptChars}, {&result.MaxSeconds, &caps.MaxSeconds}, {&result.MaxImages, &caps.MaxImages}, {&result.MaxVideos, &caps.MaxVideos}, {&result.MaxAudios, &caps.MaxAudios}} {
			if *pair[1] != nil && (*pair[0] == nil || **pair[1] < **pair[0]) {
				*pair[0] = copyVideoPointer(*pair[1])
			}
		}
		if result.RequiredImages != nil && caps.RequiredImages != nil && *result.RequiredImages != *caps.RequiredImages {
			return nil
		}
		if caps.RequiredImages != nil {
			result.RequiredImages = copyVideoPointer(caps.RequiredImages)
		}
		frames := result.Frames != nil && *result.Frames && caps.Frames != nil && *caps.Frames
		result.Frames = &frames
		required := (result.ReferenceDurationRequired != nil && *result.ReferenceDurationRequired) || (caps.ReferenceDurationRequired != nil && *caps.ReferenceDurationRequired)
		result.ReferenceDurationRequired = &required
		if result.SecondsSteps == nil {
			result.SecondsSteps = slices.Clone(caps.SecondsSteps)
		} else if caps.SecondsSteps != nil {
			result.SecondsSteps = slices.DeleteFunc(result.SecondsSteps, func(value int) bool { return !slices.Contains(caps.SecondsSteps, value) })
			if len(result.SecondsSteps) == 0 {
				return nil
			}
		}
	}
	if result == nil {
		return nil
	}
	if result.MinSeconds != nil && result.MaxSeconds != nil && *result.MinSeconds > *result.MaxSeconds {
		return nil
	}
	if result.RequiredImages != nil && result.MaxImages != nil && *result.RequiredImages > *result.MaxImages {
		return nil
	}
	if result.SecondsSteps != nil {
		result.SecondsSteps = slices.DeleteFunc(result.SecondsSteps, func(value int) bool {
			return (result.MinSeconds != nil && value < *result.MinSeconds) || (result.MaxSeconds != nil && value > *result.MaxSeconds)
		})
		if len(result.SecondsSteps) == 0 {
			return nil
		}
	}
	return result
}
