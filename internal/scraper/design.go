package scraper

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type DesignTokens struct {
	Colors      []string
	Fonts       []string
	FontSizes   []string
	Spacing     []string
	Radii       []string
	Shadows     []string
	Breakpoints []string
	Assets      map[string][]string
}

func (s *Scraper) generateDesignDoc() error {
	outputDir := s.dl.OutputDir()
	tokens := DesignTokens{
		Assets: map[string][]string{
			"CSS":        listFiles(filepath.Join(outputDir, "assets", "css")),
			"JavaScript": listFiles(filepath.Join(outputDir, "assets", "js")),
			"Images":     listFiles(filepath.Join(outputDir, "assets", "images")),
			"Fonts":      listFiles(filepath.Join(outputDir, "assets", "fonts")),
			"Media":      listFiles(filepath.Join(outputDir, "assets", "media")),
		},
	}

	extractFromCSS(filepath.Join(outputDir, "assets", "css"), &tokens)

	md := buildDesignMarkdown(s.cfg.TargetURL, tokens)

	path := filepath.Join(outputDir, "DESIGN.md")
	if err := os.WriteFile(path, []byte(md), 0o644); err != nil {
		return fmt.Errorf("write DESIGN.md: %w", err)
	}

	fmt.Fprintf(os.Stderr, "  Generated DESIGN.md\n")
	return nil
}

func listFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

func extractFromCSS(cssDir string, tokens *DesignTokens) {
	entries, err := os.ReadDir(cssDir)
	if err != nil {
		return
	}

	colorSet := map[string]bool{}
	fontSet := map[string]bool{}
	sizeSet := map[string]bool{}
	spaceSet := map[string]bool{}
	radiusSet := map[string]bool{}
	shadowSet := map[string]bool{}
	bpSet := map[string]bool{}

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".css") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(cssDir, e.Name()))
		if err != nil {
			continue
		}
		css := string(data)

		for _, m := range colorTokenRe.FindAllString(css, -1) {
			colorSet[strings.TrimSpace(m)] = true
		}
		for _, m := range fontFamilyRe.FindAllStringSubmatch(css, -1) {
			for _, f := range strings.Split(m[1], ",") {
				f = strings.Trim(f, ` "'`)
				f = strings.TrimRight(f, ")")
				if isConcreteValue(f) {
					fontSet[f] = true
				}
			}
		}
		for _, m := range fontSizeRe.FindAllStringSubmatch(css, -1) {
			sizeSet[m[1]] = true
		}
		for _, m := range spacingRe.FindAllStringSubmatch(css, -1) {
			spaceSet[m[1]] = true
		}
		for _, m := range borderRadiusRe.FindAllStringSubmatch(css, -1) {
			radiusSet[m[1]] = true
		}
		for _, m := range boxShadowRe.FindAllStringSubmatch(css, -1) {
			shadowSet[m[1]] = true
		}
		for _, m := range breakpointRe.FindAllStringSubmatch(css, -1) {
			bpSet[m[1]] = true
		}
	}

	tokens.Colors = sortedKeys(colorSet)
	tokens.Fonts = sortedKeys(fontSet)
	tokens.FontSizes = sortedKeys(sizeSet)
	tokens.Spacing = sortedKeys(spaceSet)
	tokens.Radii = sortedKeys(radiusSet)
	tokens.Shadows = sortedKeys(shadowSet)
	tokens.Breakpoints = sortedKeys(bpSet)
}

var (
	colorTokenRe = regexp.MustCompile(
		`#[0-9a-fA-F]{3,8}|` +
			`rgba?\([^)]+\)|` +
			`hsla?\([^)]+\)|` +
			`oklch\([^)]+\)|` +
			`oklab\([^)]+\)|` +
			`color-mix\([^)]+\)|` +
			`--color-[a-zA-Z0-9-]+|` +
			`var\(--(?:primary|secondary|ring|border|background|foreground|destructive|muted|accent|input|card|popover)[\w-]*\)`,
	)

	fontFamilyRe = regexp.MustCompile(`font-family\s*:\s*([^;}]+)`)
	fontSizeRe   = regexp.MustCompile(`font-size\s*:\s*([0-9.]+(?:px|rem|em|%))`)

	spacingRe = regexp.MustCompile(`(?:margin|padding|gap|inset|top|right|bottom|left)(?:-[^:]+)?\s*:\s*([0-9.]+(?:px|rem|em|%))`)

	borderRadiusRe = regexp.MustCompile(`border-radius\s*:\s*([0-9.]+(?:px|rem|em|%))`)

	boxShadowRe  = regexp.MustCompile(`box-shadow\s*:\s*([^;}{]+?)(?:;|}|\s*!important)`)
	breakpointRe = regexp.MustCompile(`@media\s*\([^)]*width[^)]*:\s*(\d+px)`)
)

func isConcreteValue(v string) bool {
	return v != "" &&
		!strings.HasPrefix(v, "var(") &&
		!strings.HasPrefix(v, "inherit") &&
		!strings.HasPrefix(v, "initial") &&
		!strings.HasPrefix(v, "current") &&
		!strings.Contains(v, "\"") &&
		v != "sans-serif" &&
		v != "monospace" &&
		!strings.HasPrefix(v, "monospace") &&
		!strings.HasSuffix(v, ")")
}

func sortedKeys(m map[string]bool) []string {
	var keys []string
	for k := range m {
		k = strings.TrimSpace(k)
		if k == "" || k == "none" || k == "0" || k == "0px" || k == "0%" || k == "0rem" || k == "0em" {
			continue
		}
		if junkColor(k) {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func junkColor(v string) bool {
	return strings.Contains(v, "rgb(from red") ||
		strings.Contains(v, "color-mix(in lab,red") ||
		strings.Contains(v, "in lab") && strings.Contains(v, "red") ||
		strings.HasPrefix(v, "color-mix(in lab")
}

func buildDesignMarkdown(url string, t DesignTokens) string {
	var b strings.Builder

	b.WriteString(fmt.Sprintf("# Design System — %s\n\n", url))
	b.WriteString("Extracted from downloaded assets. Use this to replicate the visual identity.\n\n")

	if len(t.Colors) > 0 {
		b.WriteString("## Color Palette\n\n")
		for _, c := range t.Colors {
			swatch := ""
			if strings.HasPrefix(c, "#") && len(c) >= 7 {
				h := strings.TrimPrefix(c, "#")
				swatch = fmt.Sprintf("![%s](https://placehold.co/16x16/%s/%s?text=+)", c, h, h)
				b.WriteString(fmt.Sprintf("- %s `%s`\n", swatch, c))
			} else {
				b.WriteString(fmt.Sprintf("- `%s`\n", c))
			}
		}
		b.WriteString("\n")
	}

	if len(t.Fonts) > 0 {
		b.WriteString("## Typography\n\n### Font Families\n\n")
		for _, f := range t.Fonts {
			b.WriteString(fmt.Sprintf("- `%s`\n", f))
		}
		b.WriteString("\n")
	}
	if len(t.FontSizes) > 0 {
		b.WriteString("### Font Sizes\n\n")
		for _, s := range dedupeSorted(t.FontSizes) {
			b.WriteString(fmt.Sprintf("- `%s`\n", s))
		}
		b.WriteString("\n")
	}

	if len(t.Spacing) > 0 {
		b.WriteString("## Spacing Scale\n\n")
		for _, s := range dedupeSorted(t.Spacing) {
			b.WriteString(fmt.Sprintf("- `%s`\n", s))
		}
		b.WriteString("\n")
	}

	if len(t.Radii) > 0 {
		b.WriteString("## Border Radius\n\n")
		for _, r := range dedupeSorted(t.Radii) {
			b.WriteString(fmt.Sprintf("- `%s`\n", r))
		}
		b.WriteString("\n")
	}

	if len(t.Shadows) > 0 {
		b.WriteString("## Shadows\n\n")
		for _, s := range dedupeSorted(t.Shadows) {
			b.WriteString(fmt.Sprintf("- `%s`\n", strings.TrimSpace(s)))
		}
		b.WriteString("\n")
	}

	if len(t.Breakpoints) > 0 {
		b.WriteString("## Breakpoints\n\n")
		for _, bp := range dedupeSorted(t.Breakpoints) {
			b.WriteString(fmt.Sprintf("- `%s`\n", bp))
		}
		b.WriteString("\n")
	}

	b.WriteString("## Asset Inventory\n\n")
	for _, category := range []string{"CSS", "JavaScript", "Images", "Fonts", "Media"} {
		files := t.Assets[category]
		if len(files) > 0 {
			b.WriteString(fmt.Sprintf("### %s\n\n", category))
			for _, f := range files {
				b.WriteString(fmt.Sprintf("- `%s`\n", f))
			}
			b.WriteString("\n")
		}
	}

	return b.String()
}

func dedupeSorted(vals []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range vals {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}
