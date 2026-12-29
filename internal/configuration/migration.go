package configuration

import (
	"slices"
	"strings"
	"time"
)

// upgradeConfig translates one snapshot in isolation. Only the upgraded draft
// is persisted. Historical releases retain their original definition and YAML.
func upgradeConfig(c Config) (Config, *MigrationReport) {
	var report *MigrationReport
	if c.TagNames == nil {
		if hasLegacyPools(c) {
			report = &MigrationReport{CompletedAt: time.Now().UTC()}
			c = migrateConfig(c, report)
		}
		c = withTagNames(c)
	}
	// Do not modify a stored release through a shared slice when comparing
	// the draft to a previous publication. A nil list is also valid in v3.
	c.Groups = slices.Clone(c.Groups)
	for i := range c.Groups {
		g := &c.Groups[i]
		if g.Members == nil {
			g.Members = append([]string{}, g.Builtins...)
			g.Builtins = nil
		}
	}
	return c, report
}

func hasLegacyPools(c Config) bool {
	for _, s := range c.Subscriptions {
		if strings.TrimSpace(s.Pool) != "" {
			return true
		}
	}
	for _, g := range c.Groups {
		if len(g.Pools) > 0 {
			return true
		}
	}
	return false
}

func releaseConfig(c Config) Config {
	result, _ := upgradeConfig(c)
	return result
}

func migrateConfig(c Config, report *MigrationReport) Config {
	c = Clone(c)
	for i := range c.Subscriptions {
		s := &c.Subscriptions[i]
		legacy := strings.TrimSpace(s.Pool)
		tags := append([]string{}, s.Tags...)
		switch legacy {
		case "quality":
			tags = append(tags, "高质量")
			report.QualityMappings++
		case "quota":
			tags = append(tags, "高流量")
			report.QuotaMappings++
		case "":
		case SystemUnclassifiedTag:
			// The old model had no system label; treat it as fallback.
			report.UnknownMappings++
		default:
			report.UnknownMappings++
			report.Warnings = append(report.Warnings, "订阅「"+s.Name+"」的旧分组值已归入未分类")
		}
		normalized := make([]string, 0, len(tags))
		for _, tag := range tags {
			value := strings.TrimSpace(tag)
			if value == "" || value == SystemUnclassifiedTag {
				continue
			}
			if len([]rune(value)) > maxTagLength || strings.ContainsAny(value, "\r\n,，") {
				report.UnknownMappings++
				report.Warnings = append(report.Warnings, "订阅「"+s.Name+"」存在无法识别的标签，已归入未分类")
				continue
			}
			normalized = append(normalized, value)
		}
		if deduped, err := NormalizeTags(normalized, false); err == nil {
			s.Tags = deduped
		} else {
			s.Tags = nil
			report.UnknownMappings++
			report.Warnings = append(report.Warnings, "订阅「"+s.Name+"」的标签超出限制，已归入未分类")
		}
		s.Pool = ""
		report.Subscriptions++
	}
	for i := range c.Groups {
		g := &c.Groups[i]
		tags := append([]string{}, g.Tags...)
		for _, legacy := range g.Pools {
			switch strings.TrimSpace(legacy) {
			case "quality":
				tags = append(tags, "高质量")
			case "quota":
				tags = append(tags, "高流量")
			case "", SystemUnclassifiedTag:
				if legacy == SystemUnclassifiedTag {
					tags = append(tags, SystemUnclassifiedTag)
				}
			default:
				report.UnknownMappings++
				report.Warnings = append(report.Warnings, "策略组「"+g.Name+"」的旧分组值已归入未分类")
			}
		}
		if len(tags) == 0 {
			tags = []string{SystemUnclassifiedTag}
		}
		if normalized, err := NormalizeTags(tags, true); err == nil {
			g.Tags = normalized
		} else {
			g.Tags = []string{SystemUnclassifiedTag}
			report.UnknownMappings++
			report.Warnings = append(report.Warnings, "策略组「"+g.Name+"」的标签无法识别，已归入未分类")
		}
		g.Pools = nil
		report.Groups++
	}
	return c
}
