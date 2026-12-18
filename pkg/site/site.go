// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package site generates the static GKE Labs catalog website from per-repo YAML files.
package site

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/gke-labs/.github/pkg/projects"
)

// DefaultBaseURL is the default path prefix for GitHub Pages on gke-labs/.github.
const DefaultBaseURL = "/.github"

const (
	fallbackCategoryTitle = "Other Projects"
	defaultCategoryAccent = "slate"
	defaultCategoryIcon   = "M2.5 2.5h4.5v4.5H2.5ZM9 2.5h4.5v4.5H9ZM2.5 9h4.5v4.5H2.5ZM9 9h4.5v4.5H9Z"
)

//go:embed templates/*.html assets/*
var embeddedFS embed.FS

// Options configures static site generation.
type Options struct {
	ProjectsDir string
	OutDir      string
	BaseURL     string
}

// ProjectCard holds resolved display fields for a single repository card.
type ProjectCard struct {
	Name, Title, Slug, RepoURL, Description, Homepage, HomepageLabel, Language, LanguageKey, Monogram, SearchText, StarsCompact string
	Stars                                                                                                                       int
}

// CategoryGroup holds a category heading and its active projects.
type CategoryGroup struct {
	ID, Title, Summary, Accent, Icon string
	Projects                         []ProjectCard
}

// FilterChip holds a quick-filter control rendered on the landscape toolbar.
type FilterChip struct {
	Kind, Value, Label string
	Count              int
}

type categoryMeta struct{ ID, Title, Summary, Accent, Icon string }

var knownCategories = []categoryMeta{
	{"ai-agents-and-operations", "AI Agents & Operations", "Autonomous agents, coding workflows, and AI/ML serving patterns built on Kubernetes and GKE.", "violet", "M8 1.5 9.6 6.4 14.5 8 9.6 9.6 8 14.5 6.4 9.6 1.5 8 6.4 6.4Z"},
	{"scheduling-scaling-and-workloads", "Scheduling, Scaling & Workloads", "Controllers, operators, and simulators for batch queueing, disruption policies, autoscaling, live migration, and accelerator fleets.", "cyan", "M8 2 14 5.2 8 8.4 2 5.2ZM2 8.2 8 11.4 14 8.2M2 11.2 8 14.4 14 11.2"},
	{"networking-observability-and-storage", "Networking, Observability & Storage", "Zero-instrumentation eBPF observability, Gateway API and DRA networking experiments, distributed storage, and Kubernetes ETL.", "blue", "M1.5 8.5h2.5l1.7-4.5 2.4 8 2-5 1.4 1.5h3"},
	{"sandboxes-and-dev-environments", "Sandboxes & Dev Environments", "Isolated execution environments, credential-safe proxies, and browser-based workspaces for AI agents, RL trainers, and engineers.", "emerald", "M2 3h12v10H2ZM5 6.5 7 8.2 5 9.9M8.5 10h2.5"},
	{"benchmarks-and-evaluation", "Benchmarks & Evaluation", "Harnesses, statistical CI runners, and synthetic workloads for measuring AI agents and Kubernetes infrastructure.", "amber", "M2 13.5h12M4.5 13.5V9M8 13.5V3M11.5 13.5V6"},
	{"tooling-and-infrastructure", "Tooling & Infrastructure", "Shared build automation, container-sandboxed CLI distribution, and cluster discovery utilities supporting the GKE Labs ecosystem.", "rose", "M8 1.5 13.5 4.7v6.6L8 14.5 2.5 11.3V4.7ZM8 5.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 1 0 0-5"},
}

type pageData struct {
	Title, Description, ActiveNav, BaseURL string
	TotalProjects                          int
	Categories                             []CategoryGroup
	QuickFilters                           []FilterChip
}

// Generate reads project YAML files from opts.ProjectsDir and emits the static site into opts.OutDir.
func Generate(opts Options) error {
	if opts.ProjectsDir == "" {
		return errors.New("projects directory must be specified")
	}
	if opts.OutDir == "" {
		return errors.New("output directory must be specified")
	}
	loaded, err := loadProjects(opts.ProjectsDir)
	if err != nil {
		return err
	}
	categories, total := groupProjects(loaded)
	quickFilters := buildQuickFilters(categories)
	baseURL := normalizeBaseURL(opts.BaseURL)

	pages := []struct {
		tmpl, out string
		data      pageData
	}{
		{"templates/index.html", "index.html", pageData{
			Title: "GKE Labs", Description: "Open-source experiments, controllers, AI agents, and benchmarks exploring the future of Kubernetes and GKE.",
			ActiveNav: "projects", BaseURL: baseURL, TotalProjects: total, Categories: categories,
		}},
		{"templates/landscape.html", filepath.Join("landscape", "index.html"), pageData{
			Title: "Landscape · GKE Labs", Description: "Single-screen overview of all active GKE Labs categories and open-source projects.",
			ActiveNav: "landscape", BaseURL: baseURL, TotalProjects: total, Categories: categories, QuickFilters: quickFilters,
		}},
		{"templates/contributing.html", filepath.Join("contributing", "index.html"), pageData{
			Title: "Contributing · GKE Labs", Description: "How to contribute to GKE Labs projects, sign the Google CLA, and follow our community guidelines.",
			ActiveNav: "contributing", BaseURL: baseURL,
		}},
		{"templates/404.html", "404.html", pageData{
			Title: "Page not found · GKE Labs", Description: "The requested GKE Labs page could not be found.", BaseURL: baseURL,
		}},
	}
	for _, p := range pages {
		if err := renderPage(opts.OutDir, p.out, p.tmpl, p.data); err != nil {
			return err
		}
	}
	for _, name := range []string{"style.css", "favicon.svg"} {
		data, err := embeddedFS.ReadFile("assets/" + name)
		if err != nil {
			return fmt.Errorf("reading embedded asset %s: %w", name, err)
		}
		if err := writeFile(filepath.Join(opts.OutDir, name), data); err != nil {
			return err
		}
	}
	return nil
}

func loadProjects(dir string) ([]projects.Project, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading projects directory %s: %w", dir, err)
	}
	var out []projects.Project
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if e.IsDir() || (ext != ".yaml" && ext != ".yml") {
			continue
		}
		p, err := projects.LoadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		if p.Name == "" {
			p.Name = strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		}
		out = append(out, p)
	}
	return out, nil
}

func groupProjects(list []projects.Project) ([]CategoryGroup, int) {
	byTitle := make(map[string][]ProjectCard)
	total := 0
	for _, p := range list {
		if p.GitHub.Archived {
			continue
		}
		cat := strings.TrimSpace(p.Category)
		if cat == "" {
			cat = fallbackCategoryTitle
		}
		byTitle[cat] = append(byTitle[cat], toCard(p, cat))
		total++
	}

	used, usedIDs := make(map[string]bool), make(map[string]bool)
	var groups []CategoryGroup
	addGroup := func(id, title, summary, accent, icon string, cards []ProjectCard) {
		if len(cards) == 0 {
			return
		}
		slices.SortFunc(cards, func(a, b ProjectCard) int {
			if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
				return c
			}
			return strings.Compare(a.Name, b.Name)
		})
		groups = append(groups, CategoryGroup{
			ID: uniqueID(id, usedIDs), Title: title, Summary: summary,
			Accent: accent, Icon: icon, Projects: cards,
		})
	}

	for _, m := range knownCategories {
		used[m.Title] = true
		addGroup(m.ID, m.Title, m.Summary, m.Accent, m.Icon, byTitle[m.Title])
	}
	var custom []string
	for title := range byTitle {
		if !used[title] && title != fallbackCategoryTitle {
			custom = append(custom, title)
		}
	}
	slices.Sort(custom)
	for _, title := range custom {
		addGroup(slugify(title), title, "", defaultCategoryAccent, defaultCategoryIcon, byTitle[title])
	}
	addGroup("other-projects", fallbackCategoryTitle, "Additional and newly synced GKE Labs repositories awaiting categorization.", defaultCategoryAccent, defaultCategoryIcon, byTitle[fallbackCategoryTitle])
	return groups, total
}

func toCard(p projects.Project, category string) ProjectCard {
	title := firstNonEmpty(p.Title, p.Name)
	slug := firstNonEmpty(p.GitHub.FullName, projects.DefaultOrg+"/"+p.Name)
	repoURL := firstNonEmpty(safeHTTPURL(p.GitHub.URL), "https://github.com/"+slug)
	desc := firstNonEmpty(p.Description, p.GitHub.Description)
	homepage := resolveWebsiteURL(repoURL, p.Homepage, p.GitHub.Homepage, p.GitHub.PagesURL)
	label := ""
	if homepage != "" {
		label = firstNonEmpty(p.HomepageLabel, "Website")
	}
	lang := strings.TrimSpace(p.GitHub.Language)
	stars := max(p.GitHub.Stars, 0)
	searchParts := append([]string{p.Name, title, slug, desc, category, lang, label}, p.GitHub.Topics...)
	return ProjectCard{
		Name: p.Name, Title: title, Slug: slug, RepoURL: repoURL, Description: desc,
		Homepage: homepage, HomepageLabel: label, Language: lang, LanguageKey: strings.ToLower(lang),
		Monogram: projectMonogram(title, p.Name), SearchText: strings.ToLower(strings.Join(searchParts, " ")),
		Stars: stars, StarsCompact: formatCompactStars(stars),
	}
}

func formatCompactStars(n int) string {
	if n <= 0 {
		return ""
	}
	if n < 1000 {
		return strconv.Itoa(n)
	}
	if n >= 999950 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e6), ".0") + "m"
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e3), ".0") + "k"
}

func buildQuickFilters(categories []CategoryGroup) []FilterChip {
	counts, labels := make(map[string]int), make(map[string]string)
	live := 0
	for _, cat := range categories {
		for _, p := range cat.Projects {
			if p.LanguageKey != "" {
				counts[p.LanguageKey]++
				labels[p.LanguageKey] = p.Language
			}
			if p.Homepage != "" {
				live++
			}
		}
	}
	chips := make([]FilterChip, 0, len(counts)+1)
	for key, n := range counts {
		chips = append(chips, FilterChip{Kind: "lang", Value: key, Label: labels[key], Count: n})
	}
	slices.SortFunc(chips, func(a, b FilterChip) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Label, b.Label)
	})
	if live > 0 {
		chips = append(chips, FilterChip{Kind: "live", Value: "1", Label: "Live site", Count: live})
	}
	return chips
}

func projectMonogram(title, name string) string {
	words := strings.FieldsFunc(firstNonEmpty(title, name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(words) == 0 {
		return "•"
	}
	if len(words) >= 2 {
		return string([]rune{unicode.ToUpper([]rune(words[0])[0]), unicode.ToUpper([]rune(words[1])[0])})
	}
	w := []rune(words[0])
	for i := 1; i < len(w); i++ {
		if unicode.IsUpper(w[i]) && unicode.IsLower(w[i-1]) {
			return string([]rune{unicode.ToUpper(w[0]), w[i]})
		}
	}
	if len(w) >= 2 {
		return string([]rune{unicode.ToUpper(w[0]), unicode.ToUpper(w[1])})
	}
	return string(unicode.ToUpper(w[0]))
}

func renderPage(outDir, relOut, tmplPath string, data pageData) error {
	funcs := template.FuncMap{"url": func(p string) string { return joinBaseURL(data.BaseURL, p) }}
	tmpl, err := template.New("layout.html").Funcs(funcs).ParseFS(embeddedFS, "templates/layout.html", tmplPath)
	if err != nil {
		return fmt.Errorf("parsing template %s: %w", tmplPath, err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return fmt.Errorf("rendering template %s: %w", tmplPath, err)
	}
	return writeFile(filepath.Join(outDir, relOut), buf.Bytes())
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("creating parent directory for %s: %w", path, err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func normalizeBaseURL(raw string) string {
	if trimmed := strings.Trim(strings.TrimSpace(raw), "/"); trimmed != "" {
		return "/" + trimmed
	}
	return ""
}

func joinBaseURL(base, p string) string {
	return base + "/" + strings.TrimPrefix(p, "/")
}

func safeHTTPURL(raw string) string {
	s := strings.TrimSpace(raw)
	if u, err := url.Parse(s); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		return s
	}
	return ""
}

func resolveWebsiteURL(repoURL string, candidates ...string) string {
	trimmedRepo := strings.TrimRight(repoURL, "/")
	for _, raw := range candidates {
		if u := safeHTTPURL(raw); u != "" && !strings.EqualFold(strings.TrimRight(u, "/"), trimmedRepo) {
			return u
		}
	}
	return ""
}

func slugify(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "&", " and "))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 && b.String()[b.Len()-1] != '-' {
			b.WriteByte('-')
		}
	}
	return firstNonEmpty(strings.TrimRight(b.String(), "-"), "category")
}

func uniqueID(base string, used map[string]bool) string {
	for i := 1; ; i++ {
		cand := base
		if i > 1 {
			cand = fmt.Sprintf("%s-%d", base, i)
		}
		if !used[cand] {
			used[cand] = true
			return cand
		}
	}
}
