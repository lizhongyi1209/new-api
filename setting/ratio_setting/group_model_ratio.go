package ratio_setting

import (
	"fmt"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
)

// MaxGroupModelRatio bounds a per-model group ratio so a typo cannot turn a
// discount into an absurd multiplier.
const MaxGroupModelRatio = 100.0

// groupModelRatioMap overrides a group's default ratio for individual models:
// {group: {model name or "prefix*": ratio}}. Stored in option GroupModelRatio.
var groupModelRatioMap = types.NewRWMap[string, map[string]float64]()

func GroupModelRatio2JSONString() string {
	return groupModelRatioMap.MarshalJSONString()
}

func UpdateGroupModelRatioByJSONString(jsonStr string) error {
	if err := CheckGroupModelRatio(jsonStr); err != nil {
		return err
	}
	if strings.TrimSpace(jsonStr) == "" {
		jsonStr = "{}"
	}
	return types.LoadFromJsonString(groupModelRatioMap, jsonStr)
}

func GetGroupModelRatioCopy() map[string]map[string]float64 {
	return groupModelRatioMap.ReadAll()
}

// CheckGroupModelRatio validates the GroupModelRatio option before it is saved.
func CheckGroupModelRatio(jsonStr string) error {
	if strings.TrimSpace(jsonStr) == "" {
		return nil
	}
	parsed := make(map[string]map[string]float64)
	if err := common.UnmarshalJsonStr(jsonStr, &parsed); err != nil {
		return err
	}
	for group, rules := range parsed {
		if strings.TrimSpace(group) == "" {
			return fmt.Errorf("group model ratio: group name must not be empty")
		}
		for pattern, ratio := range rules {
			name := strings.TrimSuffix(pattern, "*")
			if strings.TrimSpace(name) == "" || strings.Contains(name, "*") {
				return fmt.Errorf("group model ratio: invalid model pattern %q in group %s; use an exact model name or a prefix ending with *", pattern, group)
			}
			if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio <= 0 || ratio > MaxGroupModelRatio {
				return fmt.Errorf("group model ratio: ratio for %s in group %s must be greater than 0 and at most %g", pattern, group, MaxGroupModelRatio)
			}
		}
	}
	return nil
}

// MatchGroupModelRatio picks the rule for modelName from one group's rules: an
// exact name wins, otherwise the longest matching "prefix*" rule.
func MatchGroupModelRatio(rules map[string]float64, modelName string) (float64, bool) {
	if modelName == "" || len(rules) == 0 {
		return 0, false
	}
	if ratio, ok := rules[modelName]; ok {
		return ratio, true
	}
	bestLen := -1
	bestRatio := 0.0
	for pattern, ratio := range rules {
		prefix, isPrefix := strings.CutSuffix(pattern, "*")
		if !isPrefix || !strings.HasPrefix(modelName, prefix) || len(prefix) <= bestLen {
			continue
		}
		bestLen = len(prefix)
		bestRatio = ratio
	}
	return bestRatio, bestLen >= 0
}

func GetGroupModelRatio(group, modelName string) (float64, bool) {
	rules, ok := groupModelRatioMap.Get(group)
	if !ok {
		return 0, false
	}
	return MatchGroupModelRatio(rules, modelName)
}

// GroupRatioResolution is the group ratio a request is billed with, together
// with the inputs it was derived from.
type GroupRatioResolution struct {
	// Ratio is the final group ratio used for billing.
	Ratio float64
	// DefaultRatio is the using group's own ratio (GroupRatio).
	DefaultRatio float64
	// SpecialRatio is the user-group special ratio (GroupGroupRatio), when set.
	SpecialRatio    float64
	HasSpecialRatio bool
	// ModelRatio is the per-model override (GroupModelRatio), when matched.
	ModelRatio    float64
	HasModelRatio bool
	// Source names the rule that set Ratio (GroupRatioSource*); filled by
	// ResolveUserGroupRatio. HasUserRatio is set when a per-user rule won.
	Source       string
	HasUserRatio bool
}

// ResolveGroupRatio is the single rule for the group ratio of a request:
//   - no model rule: the user-group special ratio if set, else the group ratio;
//   - a model rule replaces the group ratio;
//   - with both, the special ratio keeps its proportion to the group ratio:
//     model ratio × special ratio ÷ group ratio. A group ratio of 0 makes the
//     proportion undefined, so the special ratio is kept unchanged.
func ResolveGroupRatio(userGroup, usingGroup, modelName string) GroupRatioResolution {
	res := GroupRatioResolution{}
	res.SpecialRatio, res.HasSpecialRatio = GetGroupGroupRatio(userGroup, usingGroup)
	res.ModelRatio, res.HasModelRatio = GetGroupModelRatio(usingGroup, modelName)
	if ratio, ok := groupRatioMap.Get(usingGroup); ok {
		res.DefaultRatio = ratio
	} else if res.HasSpecialRatio {
		// Same fallback as GetGroupRatio, without its "not found" log: a
		// special ratio alone has always been enough to bill this group.
		res.DefaultRatio = 1
	} else {
		res.DefaultRatio = GetGroupRatio(usingGroup)
	}

	switch {
	case !res.HasModelRatio && res.HasSpecialRatio:
		res.Ratio = res.SpecialRatio
	case !res.HasModelRatio:
		res.Ratio = res.DefaultRatio
	case !res.HasSpecialRatio:
		res.Ratio = res.ModelRatio
	case res.DefaultRatio > 0:
		// Rounded so 0.4 × 1.4 ÷ 0.7 is shown and billed as 0.8, not 0.7999999999999999.
		res.Ratio = math.Round(res.ModelRatio*res.SpecialRatio/res.DefaultRatio*1e12) / 1e12
	default:
		res.Ratio = res.SpecialRatio
	}
	return res
}
