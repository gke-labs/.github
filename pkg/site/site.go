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
	"strings"

	"github.com/gke-labs/.github/pkg/projects"
)

// DefaultBaseURL is the default path prefix for GitHub Pages on gke-labs/.github.
const DefaultBaseURL = "/.github"

const fallbackCategoryTitle = "Other Projects"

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
	Name, Title, Initials, Slug, RepoURL, Description, Homepage, HomepageLabel, Language, SearchText string
}

// CategoryGroup holds a category heading and its active projects.
type CategoryGroup struct {
	ID, Title, Summary, Accent   string
	LandscapeSpan, LandscapeCols int
	Projects                     []ProjectCard
}

type categoryMeta struct{ ID, Title, Summary string }

var knownCategories = []categoryMeta{
	{"ai-agents-and-operations", "AI Agents & Operations", "Autonomous agents, coding workflows, and AI/ML serving patterns built on Kubernetes and GKE."},
	{"scheduling-scaling-and-workloads", "Scheduling, Scaling & Workloads", "Controllers, operators, and simulators for batch queueing, disruption policies, autoscaling, live migration, and accelerator fleets."},
	{"networking-observability-and-storage", "Networking, Observability & Storage", "Zero-instrumentation eBPF observability, Gateway API and DRA networking experiments, distributed storage, and Kubernetes ETL."},
	{"sandboxes-and-dev-environments", "Sandboxes & Dev Environments", "Isolated execution environments, credential-safe proxies, and browser-based workspaces for AI agents, RL trainers, and engineers."},
	{"benchmarks-and-evaluation", "Benchmarks & Evaluation", "Harnesses, statistical CI runners, and synthetic workloads for measuring AI agents and Kubernetes infrastructure."},
	{"tooling-and-infrastructure", "Tooling & Infrastructure", "Shared build automation, container-sandboxed CLI distribution, and cluster discovery utilities supporting the GKE Labs ecosystem."},
}

type pageData struct {
	Title, Description, ActiveNav, BaseURL string
	WideLayout                             bool
	TotalProjects                          int
	Categories                             []CategoryGroup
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
			Title: "Landscape · GKE Labs", Description: "Single-screen visual landscape of GKE Labs open-source projects across Kubernetes and GKE.",
			ActiveNav: "landscape", BaseURL: baseURL, WideLayout: true, TotalProjects: total, Categories: categories,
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
	addGroup := func(id, title, summary, accent string, cards []ProjectCard) {
		if len(cards) == 0 {
			return
		}
		slices.SortFunc(cards, func(a, b ProjectCard) int {
			if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
				return c
			}
			return strings.Compare(a.Name, b.Name)
		})
		span, cols := landscapeLayout(len(cards))
		groups = append(groups, CategoryGroup{
			ID: uniqueID(id, usedIDs), Title: title, Summary: summary, Accent: accent,
			LandscapeSpan: span, LandscapeCols: cols, Projects: cards,
		})
	}

	for i, m := range knownCategories {
		used[m.Title] = true
		addGroup(m.ID, m.Title, m.Summary, fmt.Sprintf("cat-%d", i+1), byTitle[m.Title])
	}
	var custom []string
	for title := range byTitle {
		if !used[title] && title != fallbackCategoryTitle {
			custom = append(custom, title)
		}
	}
	slices.Sort(custom)
	for _, title := range custom {
		addGroup(slugify(title), title, "", "cat-other", byTitle[title])
	}
	addGroup("other-projects", fallbackCategoryTitle, "Additional and newly synced GKE Labs repositories awaiting categorization.", "cat-other", byTitle[fallbackCategoryTitle])
	return groups, total
}

func landscapeLayout(count int) (span, cols int) {
	switch {
	case count >= 7:
		return 4, 4
	case count >= 5:
		return 4, 3
	default:
		return 3, 2
	}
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
	searchParts := append([]string{p.Name, title, slug, desc, category, p.GitHub.Language}, p.GitHub.Topics...)
	return ProjectCard{
		Name: p.Name, Title: title, Initials: projectInitials(title, p.Name), Slug: slug, RepoURL: repoURL, Description: desc,
		Homepage: homepage, HomepageLabel: label, Language: strings.TrimSpace(p.GitHub.Language), SearchText: strings.ToLower(strings.Join(searchParts, " ")),
	}
}

func projectInitials(title, name string) string {
	src := firstNonEmpty(title, name)
	words := strings.FieldsFunc(src, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'))
	})
	if len(words) >= 2 {
		return strings.ToUpper(words[0][:1] + words[1][:1])
	}
	if len(words) == 1 {
		w := words[0]
		for i := 1; i < len(w); i++ {
			if w[i] >= 'A' && w[i] <= 'Z' && w[i-1] >= 'a' && w[i-1] <= 'z' {
				return strings.ToUpper(w[:1] + w[i:i+1])
			}
		}
		if len(w) >= 2 {
			return strings.ToUpper(w[:2])
		}
		return strings.ToUpper(w)
	}
	return "GL"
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
