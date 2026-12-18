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

package site

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func writeFixtures(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("MkdirAll(%s): %v", path, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile(%s): %v", path, err)
		}
	}
}

func sampleFixtures() map[string]string {
	return map[string]string{
		"k8s-ai-bench.yaml": `name: k8s-ai-bench
title: K8s AI Bench
category: Benchmarks & Evaluation
description: Benchmark evaluating LLMs & agents on Kubernetes.
homepage: https://gke-labs.github.io/k8s-ai-bench/
homepageLabel: Leaderboard
github:
  fullName: gke-labs/k8s-ai-bench
  url: https://github.com/gke-labs/k8s-ai-bench
  language: Go
  topics:
    - ai
    - benchmarks
  archived: false
`,
		"kube-agents.yaml": `name: kube-agents
category: AI Agents & Operations
github:
  fullName: gke-labs/kube-agents
  url: https://github.com/gke-labs/kube-agents
  description: Autonomous Kubernetes fleet agents.
  homepage: https://gke-labs.github.io/kube-agents/
  language: Go
  archived: false
`,
		"custom-cat.yaml": `name: custom-cat
category: Experimental Storage
description: Custom category repo <test>.
homepage: javascript:alert(1)
github:
  fullName: gke-labs/custom-cat
  url: https://github.com/gke-labs/custom-cat
  archived: false
`,
		"newly-synced.yaml": `name: newly-synced
github:
  fullName: gke-labs/newly-synced
  url: https://github.com/gke-labs/newly-synced
  homepage: https://github.com/gke-labs/newly-synced/
  description: Freshly synced repository without a category.
  archived: false
`,
		"legacy-archived.yaml": `name: legacy-archived
category: Tooling & Infrastructure
description: Should never appear on the site.
github:
  fullName: gke-labs/legacy-archived
  url: https://github.com/gke-labs/legacy-archived
  archived: true
`,
		"README.md": "ignored non-yaml file",
	}
}

func TestGenerateAndCategoryGrouping(t *testing.T) {
	projectsDir := t.TempDir()
	writeFixtures(t, projectsDir, sampleFixtures())
	if err := os.Mkdir(filepath.Join(projectsDir, "subdir"), 0o755); err != nil {
		t.Fatalf("creating subdir: %v", err)
	}

	outDir := filepath.Join(t.TempDir(), "dist")
	err := Generate(Options{
		ProjectsDir: projectsDir,
		OutDir:      outDir,
		BaseURL:     DefaultBaseURL,
	})
	if err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	requiredFiles := []string{
		"index.html",
		filepath.Join("landscape", "index.html"),
		filepath.Join("contributing", "index.html"),
		"404.html",
		"style.css",
		"favicon.svg",
	}
	for _, rel := range requiredFiles {
		info, err := os.Stat(filepath.Join(outDir, rel))
		if err != nil {
			t.Fatalf("missing required output file %s: %v", rel, err)
		}
		if info.Size() == 0 {
			t.Errorf("output file %s is empty", rel)
		}
	}

	indexHTML := mustReadFile(t, filepath.Join(outDir, "index.html"))
	landscapeHTML := mustReadFile(t, filepath.Join(outDir, "landscape", "index.html"))

	for _, page := range []struct {
		name, html string
	}{
		{"index.html", indexHTML},
		{"landscape/index.html", landscapeHTML},
	} {
		// Archived repo must be skipped, along with its now-empty category.
		if strings.Contains(page.html, "legacy-archived") {
			t.Errorf("%s should not contain archived repo legacy-archived", page.name)
		}
		if strings.Contains(page.html, "Tooling &amp; Infrastructure") {
			t.Errorf("%s should not render empty category Tooling & Infrastructure", page.name)
		}

		// Verify category ordering: known categories first, then custom, then uncategorized fallback.
		wantOrder := []string{
			`id="ai-agents-and-operations"`,
			`id="benchmarks-and-evaluation"`,
			`id="experimental-storage"`,
			`id="other-projects"`,
		}
		prevPos := -1
		for _, marker := range wantOrder {
			pos := strings.Index(page.html, marker)
			if pos < 0 {
				t.Fatalf("%s missing expected category marker %s", page.name, marker)
			}
			if pos <= prevPos {
				t.Errorf("%s category marker %s appeared out of order (pos %d <= prev %d)", page.name, marker, pos, prevPos)
			}
			prevPos = pos
		}
		if strings.Contains(page.html, "javascript:alert") {
			t.Errorf("%s must not emit unsafe javascript: homepage URL", page.name)
		}
	}

	// Verify project cards, curated overrides, GitHub fallbacks, escaping, and safe URL filtering.
	wantIndexSubstrings := []string{
		`Showing 4 projects across 4 categories`,
		`K8s AI Bench`,
		`gke-labs/k8s-ai-bench`,
		`https://gke-labs.github.io/k8s-ai-bench/`,
		`Leaderboard ↗`,
		`gke-labs/kube-agents`,
		`Autonomous Kubernetes fleet agents.`,
		`https://gke-labs.github.io/kube-agents/`,
		`Website ↗`,
		`Custom category repo &lt;test&gt;.`,
		`gke-labs/newly-synced`,
		`Other Projects`,
	}
	for _, s := range wantIndexSubstrings {
		if !strings.Contains(indexHTML, s) {
			t.Errorf("index.html missing expected substring %q", s)
		}
	}
	if strings.Count(indexHTML, "project-link-website") != 2 {
		t.Errorf("got %d website links, want 2 (k8s-ai-bench and kube-agents only)", strings.Count(indexHTML, "project-link-website"))
	}
	if strings.Count(indexHTML, "project-link-code") != 4 {
		t.Errorf("got %d code links, want 4 (one per active project)", strings.Count(indexHTML, "project-link-code"))
	}

	wantLandscapeSubstrings := []string{
		`href="/.github/landscape/" aria-current="page">Landscape</a>`,
		`Showing 4 projects across 4 categories`,
		`data-title="K8s AI Bench"`,
		`data-slug="gke-labs/k8s-ai-bench"`,
		`data-homepage="https://gke-labs.github.io/k8s-ai-bench/"`,
		`data-homepage-label="Leaderboard"`,
		`data-repo="https://github.com/gke-labs/k8s-ai-bench"`,
		`data-homepage="https://gke-labs.github.io/kube-agents/"`,
		`data-homepage-label="Website"`,
		`data-description="Custom category repo &lt;test&gt;."`,
		`benchmarks`,
		`gke-labs/newly-synced`,
	}
	for _, s := range wantLandscapeSubstrings {
		if !strings.Contains(landscapeHTML, s) {
			t.Errorf("landscape/index.html missing expected substring %q", s)
		}
	}
	if got := strings.Count(landscapeHTML, `class="landscape-tile"`); got != 4 {
		t.Errorf("landscape/index.html got %d project tiles, want 4", got)
	}
	if got := strings.Count(landscapeHTML, `data-homepage="`); got != 2 {
		t.Errorf("landscape/index.html got %d tiles with safe homepage, want 2", got)
	}
	if got := strings.Count(landscapeHTML, `href="/.github/landscape/" aria-current="page">Landscape</a>`); got != 2 {
		t.Errorf("landscape/index.html got %d active Landscape nav/footer links, want 2", got)
	}
	if strings.Contains(indexHTML, `href="/.github/landscape/" aria-current="page"`) {
		t.Errorf("index.html should not mark Landscape link as aria-current")
	}

	verifyInternalLinks(t, outDir, DefaultBaseURL)
}

func TestProjectCardLinks(t *testing.T) {
	projectsDir := t.TempDir()
	writeFixtures(t, projectsDir, map[string]string{
		"pages-only.yaml": `name: pages-only
category: AI Agents & Operations
github:
  fullName: gke-labs/pages-only
  url: https://github.com/gke-labs/pages-only
  pagesURL: https://gke-labs.github.io/pages-only/
  archived: false
`,
		"curated-override.yaml": `name: curated-override
category: Benchmarks & Evaluation
homepage: https://bench.example.com/
homepageLabel: Leaderboard
github:
  fullName: gke-labs/curated-override
  url: https://github.com/gke-labs/curated-override
  homepage: https://github-homepage.example.com/
  pagesURL: https://gke-labs.github.io/curated-override/
  archived: false
`,
		"github-homepage-wins.yaml": `name: github-homepage-wins
category: AI Agents & Operations
github:
  fullName: gke-labs/github-homepage-wins
  url: https://github.com/gke-labs/github-homepage-wins
  homepage: https://docs.example.com/
  pagesURL: https://gke-labs.github.io/github-homepage-wins/
  archived: false
`,
		"duplicate-homepage-falls-back-to-pages.yaml": `name: duplicate-homepage-falls-back-to-pages
category: AI Agents & Operations
github:
  fullName: gke-labs/duplicate-homepage-falls-back-to-pages
  url: https://github.com/gke-labs/duplicate-homepage-falls-back-to-pages
  homepage: https://github.com/gke-labs/duplicate-homepage-falls-back-to-pages/
  pagesURL: https://gke-labs.github.io/duplicate-homepage-falls-back-to-pages/
  archived: false
`,
		"code-only.yaml": `name: code-only
category: Tooling & Infrastructure
github:
  fullName: gke-labs/code-only
  url: https://github.com/gke-labs/code-only
  archived: false
`,
	})

	outDir := filepath.Join(t.TempDir(), "dist")
	if err := Generate(Options{ProjectsDir: projectsDir, OutDir: outDir, BaseURL: DefaultBaseURL}); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	indexHTML := mustReadFile(t, filepath.Join(outDir, "index.html"))
	cards := extractProjectCards(t, indexHTML)

	tests := []struct {
		slug            string
		wantCodeHref    string
		wantWebsiteHTML string
		forbidSubstr    []string
	}{
		{
			slug:            "gke-labs/pages-only",
			wantCodeHref:    `https://github.com/gke-labs/pages-only`,
			wantWebsiteHTML: `<a class="project-link project-link-website" href="https://gke-labs.github.io/pages-only/">Website ↗</a>`,
		},
		{
			slug:            "gke-labs/curated-override",
			wantCodeHref:    `https://github.com/gke-labs/curated-override`,
			wantWebsiteHTML: `<a class="project-link project-link-website" href="https://bench.example.com/">Leaderboard ↗</a>`,
			forbidSubstr:    []string{`https://github-homepage.example.com/`, `https://gke-labs.github.io/curated-override/`, `Website ↗`},
		},
		{
			slug:            "gke-labs/github-homepage-wins",
			wantCodeHref:    `https://github.com/gke-labs/github-homepage-wins`,
			wantWebsiteHTML: `<a class="project-link project-link-website" href="https://docs.example.com/">Website ↗</a>`,
			forbidSubstr:    []string{`https://gke-labs.github.io/github-homepage-wins/`},
		},
		{
			slug:            "gke-labs/duplicate-homepage-falls-back-to-pages",
			wantCodeHref:    `https://github.com/gke-labs/duplicate-homepage-falls-back-to-pages`,
			wantWebsiteHTML: `<a class="project-link project-link-website" href="https://gke-labs.github.io/duplicate-homepage-falls-back-to-pages/">Website ↗</a>`,
		},
		{
			slug:         "gke-labs/code-only",
			wantCodeHref: `https://github.com/gke-labs/code-only`,
			forbidSubstr: []string{`project-link-website`, `Website ↗`},
		},
	}

	for _, tc := range tests {
		t.Run(tc.slug, func(t *testing.T) {
			card, ok := cards[tc.slug]
			if !ok {
				t.Fatalf("missing rendered project card for %s", tc.slug)
			}
			wantCodeHTML := `<a class="project-link project-link-code" href="` + tc.wantCodeHref + `">Code ↗</a>`
			if !strings.Contains(card, wantCodeHTML) {
				t.Errorf("card %s missing code link %q\ncard:\n%s", tc.slug, wantCodeHTML, card)
			}
			if tc.wantWebsiteHTML != "" && !strings.Contains(card, tc.wantWebsiteHTML) {
				t.Errorf("card %s missing website link %q\ncard:\n%s", tc.slug, tc.wantWebsiteHTML, card)
			}
			for _, bad := range tc.forbidSubstr {
				if strings.Contains(card, bad) {
					t.Errorf("card %s unexpectedly contains %q\ncard:\n%s", tc.slug, bad, card)
				}
			}
		})
	}

	verifyInternalLinks(t, outDir, DefaultBaseURL)
}

var (
	projectCardRe = regexp.MustCompile(`(?s)<article class="project-card".*?</article>`)
	projectSlugRe = regexp.MustCompile(`<code class="project-repo">([^<]+)</code>`)
)

func extractProjectCards(t *testing.T, html string) map[string]string {
	t.Helper()
	cards := make(map[string]string)
	for _, card := range projectCardRe.FindAllString(html, -1) {
		m := projectSlugRe.FindStringSubmatch(card)
		if len(m) != 2 {
			t.Fatalf("project card missing slug:\n%s", card)
		}
		cards[m[1]] = card
	}
	return cards
}

func TestGenerateBaseURLVariants(t *testing.T) {
	projectsDir := t.TempDir()
	writeFixtures(t, projectsDir, sampleFixtures())

	tests := []struct {
		name           string
		baseURL        string
		wantPrefix     string
		wantHomeHref   string
		wantStyleHref  string
		wantLandHref   string
		wantContribRef string
	}{
		{
			name:           "default github pages subpath",
			baseURL:        "/.github",
			wantPrefix:     "/.github",
			wantHomeHref:   `href="/.github/"`,
			wantStyleHref:  `href="/.github/style.css"`,
			wantLandHref:   `href="/.github/landscape/"`,
			wantContribRef: `href="/.github/contributing/"`,
		},
		{
			name:           "trailing slash normalized",
			baseURL:        "/.github/",
			wantPrefix:     "/.github",
			wantHomeHref:   `href="/.github/"`,
			wantStyleHref:  `href="/.github/style.css"`,
			wantLandHref:   `href="/.github/landscape/"`,
			wantContribRef: `href="/.github/contributing/"`,
		},
		{
			name:           "root slash base",
			baseURL:        "/",
			wantPrefix:     "",
			wantHomeHref:   `href="/"`,
			wantStyleHref:  `href="/style.css"`,
			wantLandHref:   `href="/landscape/"`,
			wantContribRef: `href="/contributing/"`,
		},
		{
			name:           "empty base",
			baseURL:        "",
			wantPrefix:     "",
			wantHomeHref:   `href="/"`,
			wantStyleHref:  `href="/style.css"`,
			wantLandHref:   `href="/landscape/"`,
			wantContribRef: `href="/contributing/"`,
		},
		{
			name:           "nested subpath",
			baseURL:        "/labs/site/",
			wantPrefix:     "/labs/site",
			wantHomeHref:   `href="/labs/site/"`,
			wantStyleHref:  `href="/labs/site/style.css"`,
			wantLandHref:   `href="/labs/site/landscape/"`,
			wantContribRef: `href="/labs/site/contributing/"`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			outDir := filepath.Join(t.TempDir(), "dist")
			err := Generate(Options{
				ProjectsDir: projectsDir,
				OutDir:      outDir,
				BaseURL:     tc.baseURL,
			})
			if err != nil {
				t.Fatalf("Generate(BaseURL=%q) failed: %v", tc.baseURL, err)
			}

			for _, rel := range []string{"index.html", filepath.Join("landscape", "index.html")} {
				pageHTML := mustReadFile(t, filepath.Join(outDir, rel))
				for _, want := range []string{tc.wantHomeHref, tc.wantStyleHref, tc.wantLandHref, tc.wantContribRef} {
					if !strings.Contains(pageHTML, want) {
						t.Errorf("%s missing %s", rel, want)
					}
				}
			}

			verifyInternalLinks(t, outDir, tc.wantPrefix)
		})
	}
}

func TestGenerateEmptyProjectsDir(t *testing.T) {
	projectsDir := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "dist")

	if err := Generate(Options{ProjectsDir: projectsDir, OutDir: outDir, BaseURL: DefaultBaseURL}); err != nil {
		t.Fatalf("Generate() on empty dir failed: %v", err)
	}

	for _, rel := range []string{"index.html", filepath.Join("landscape", "index.html")} {
		pageHTML := mustReadFile(t, filepath.Join(outDir, rel))
		if !strings.Contains(pageHTML, "No active public projects are listed yet.") {
			t.Errorf("%s missing empty-state message", rel)
		}
	}
	landscapeHTML := mustReadFile(t, filepath.Join(outDir, "landscape", "index.html"))
	if strings.Contains(landscapeHTML, `class="landscape-tile"`) {
		t.Errorf("landscape/index.html should not render tiles for an empty projects directory")
	}
	if strings.Contains(landscapeHTML, `class="filter-chip"`) {
		t.Errorf("landscape/index.html should not render quick-filter chips for an empty projects directory")
	}
	verifyInternalLinks(t, outDir, DefaultBaseURL)
}

func TestLandscapeAccentsMetadataAndFilters(t *testing.T) {
	projectsDir := t.TempDir()
	writeFixtures(t, projectsDir, map[string]string{
		"ai.yaml": `name: ai-ops
category: AI Agents & Operations
github:
  fullName: gke-labs/ai-ops
  url: https://github.com/gke-labs/ai-ops
  language: Python
  archived: false
`,
		"sched.yaml": `name: workload-class
title: WorkloadClass
category: Scheduling, Scaling & Workloads
github:
  fullName: gke-labs/workload-class
  url: https://github.com/gke-labs/workload-class
  language: Go
  archived: false
`,
		"net.yaml": `name: net-obs
category: Networking, Observability & Storage
homepage: https://gke-labs.github.io/net-obs/
github:
  fullName: gke-labs/net-obs
  url: https://github.com/gke-labs/net-obs
  language: Go
  archived: false
`,
		"sand.yaml": `name: workspaces
category: Sandboxes & Dev Environments
github:
  fullName: gke-labs/workspaces
  url: https://github.com/gke-labs/workspaces
  language: TypeScript
  archived: false
`,
		"bench.yaml": `name: k8s-ai-bench
category: Benchmarks & Evaluation
homepage: https://gke-labs.github.io/k8s-ai-bench/
homepageLabel: Leaderboard
github:
  fullName: gke-labs/k8s-ai-bench
  url: https://github.com/gke-labs/k8s-ai-bench
  language: Go
  archived: false
`,
		"tool.yaml": `name: clix
category: Tooling & Infrastructure
github:
  fullName: gke-labs/clix
  url: https://github.com/gke-labs/clix
  language: Go
  archived: false
`,
		"custom.yaml": `name: custom-tool
category: Custom Domain
homepage: javascript:alert(1)
github:
  fullName: gke-labs/custom-tool
  url: https://github.com/gke-labs/custom-tool
  archived: false
`,
		"other.yaml": `name: uncategorized
github:
  fullName: gke-labs/uncategorized
  url: https://github.com/gke-labs/uncategorized
  archived: false
`,
		"archived-rust.yaml": `name: old-rust
category: Tooling & Infrastructure
homepage: https://old.example.com/
github:
  fullName: gke-labs/old-rust
  url: https://github.com/gke-labs/old-rust
  language: Rust
  archived: true
`,
	})

	outDir := filepath.Join(t.TempDir(), "dist")
	if err := Generate(Options{ProjectsDir: projectsDir, OutDir: outDir, BaseURL: DefaultBaseURL}); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	html := mustReadFile(t, filepath.Join(outDir, "landscape", "index.html"))

	// Every known category must get a distinct accent and SVG icon; custom and Other Projects share neutral fallback.
	catRe := regexp.MustCompile(`(?s)<section class="landscape-category" id="([^"]+)"[^>]*data-accent="([^"]+)"[^>]*>.*?<path d="([^"]+)"/>`)
	matches := catRe.FindAllStringSubmatch(html, -1)
	if len(matches) != 8 {
		t.Fatalf("got %d landscape categories with accent+icon, want 8", len(matches))
	}
	accents, icons := make(map[string]string), make(map[string]string)
	for _, m := range matches {
		accents[m[1]] = m[2]
		icons[m[1]] = m[3]
	}
	seenAccents, seenIcons := make(map[string]string), make(map[string]string)
	for _, k := range knownCategories {
		acc := accents[k.ID]
		if acc == "" || acc == defaultCategoryAccent {
			t.Errorf("known category %s got neutral/empty accent %q", k.ID, acc)
		}
		if prev, dup := seenAccents[acc]; dup {
			t.Errorf("known categories %s and %s share accent %q", prev, k.ID, acc)
		}
		seenAccents[acc] = k.ID
		ico := icons[k.ID]
		if ico == "" || ico == defaultCategoryIcon {
			t.Errorf("known category %s got fallback/empty icon %q", k.ID, ico)
		}
		if prev, dup := seenIcons[ico]; dup {
			t.Errorf("known categories %s and %s share icon", prev, k.ID)
		}
		seenIcons[ico] = k.ID
	}
	for _, fallbackID := range []string{"custom-domain", "other-projects"} {
		if accents[fallbackID] != defaultCategoryAccent {
			t.Errorf("fallback category %s got accent %q, want %q", fallbackID, accents[fallbackID], defaultCategoryAccent)
		}
		if icons[fallbackID] != defaultCategoryIcon {
			t.Errorf("fallback category %s did not use neutral fallback icon", fallbackID)
		}
	}

	// Verify monogram computation, language cues, and safe live-site badges.
	for _, want := range []string{
		`data-title="WorkloadClass"`, `data-monogram="WC"`,
		`data-title="clix"`, `data-monogram="CL"`,
		`data-title="k8s-ai-bench"`, `data-monogram="KA"`, `<span class="tile-badge">Leaderboard</span>`,
		`data-title="net-obs"`, `<span class="tile-badge">Website</span>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("landscape/index.html missing %q", want)
		}
	}
	if got := strings.Count(html, `<span class="tile-badge">`); got != 2 {
		t.Errorf("got %d live-site tile badges, want 2 (unsafe javascript: and archived repos excluded)", got)
	}

	// Quick-filter chips must exclude archived languages and sort languages by descending count, followed by Live site.
	chipRe := regexp.MustCompile(`(?s)data-filter-kind="([^"]+)" data-filter-value="([^"]+)"[^>]*>.*?<span class="chip-count">(\d+)</span>`)
	chipMatches := chipRe.FindAllStringSubmatch(html, -1)
	wantChips := [][3]string{
		{"lang", "go", "4"},
		{"lang", "python", "1"},
		{"lang", "typescript", "1"},
		{"live", "1", "2"},
	}
	if len(chipMatches) != len(wantChips) {
		t.Fatalf("got %d quick-filter chips, want %d", len(chipMatches), len(wantChips))
	}
	for i, w := range wantChips {
		got := [3]string{chipMatches[i][1], chipMatches[i][2], chipMatches[i][3]}
		if got != w {
			t.Errorf("chip[%d] = %v, want %v", i, got, w)
		}
	}
	for _, unsafe := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML"} {
		if strings.Contains(html, unsafe) {
			t.Errorf("landscape/index.html must not use %s", unsafe)
		}
	}
}

func TestLandscapeStarCounts(t *testing.T) {
	projectsDir := t.TempDir()
	writeFixtures(t, projectsDir, map[string]string{
		"high-stars.yaml": `name: high-stars
category: AI Agents & Operations
github:
  fullName: gke-labs/high-stars
  url: https://github.com/gke-labs/high-stars
  language: Go
  stars: 7614
  archived: false
`,
		"exact-thousand.yaml": `name: exact-thousand
category: AI Agents & Operations
github:
  fullName: gke-labs/exact-thousand
  url: https://github.com/gke-labs/exact-thousand
  language: Go
  stars: 1000
  archived: false
`,
		"under-thousand.yaml": `name: under-thousand
category: AI Agents & Operations
github:
  fullName: gke-labs/under-thousand
  url: https://github.com/gke-labs/under-thousand
  language: Python
  stars: 999
  archived: false
`,
		"one-star-only.yaml": `name: one-star-only
category: Tooling & Infrastructure
github:
  fullName: gke-labs/one-star-only
  url: https://github.com/gke-labs/one-star-only
  stars: 1
  archived: false
`,
		"million-stars.yaml": `name: million-stars
category: Tooling & Infrastructure
github:
  fullName: gke-labs/million-stars
  url: https://github.com/gke-labs/million-stars
  stars: 1200000
  archived: false
`,
		"zero-stars.yaml": `name: zero-stars
category: Tooling & Infrastructure
github:
  fullName: gke-labs/zero-stars
  url: https://github.com/gke-labs/zero-stars
  language: Go
  stars: 0
  archived: false
`,
		"zero-stars-bare.yaml": `name: zero-stars-bare
category: Tooling & Infrastructure
github:
  fullName: gke-labs/zero-stars-bare
  url: https://github.com/gke-labs/zero-stars-bare
  stars: 0
  archived: false
`,
	})

	outDir := filepath.Join(t.TempDir(), "dist")
	if err := Generate(Options{ProjectsDir: projectsDir, OutDir: outDir, BaseURL: DefaultBaseURL}); err != nil {
		t.Fatalf("Generate() failed: %v", err)
	}

	html := mustReadFile(t, filepath.Join(outDir, "landscape", "index.html"))
	tileRe := regexp.MustCompile(`(?s)<button type="button" class="landscape-tile".*?</button>`)
	slugRe := regexp.MustCompile(`data-slug="([^"]+)"`)
	tiles := make(map[string]string)
	for _, tile := range tileRe.FindAllString(html, -1) {
		m := slugRe.FindStringSubmatch(tile)
		if len(m) != 2 {
			t.Fatalf("landscape tile missing data-slug:\n%s", tile)
		}
		tiles[m[1]] = tile
	}

	cases := []struct {
		slug          string
		wantDataStars string
		wantCompact   string
		wantUnit      string
		forbid        []string
	}{
		{
			slug:          "gke-labs/high-stars",
			wantDataStars: `data-stars="7614"`,
			wantCompact:   `7.6k`,
			wantUnit:      ` stars</span>`,
		},
		{
			slug:          "gke-labs/exact-thousand",
			wantDataStars: `data-stars="1000"`,
			wantCompact:   `1k`,
			wantUnit:      ` stars</span>`,
			forbid:        []string{`1.0k`},
		},
		{
			slug:          "gke-labs/under-thousand",
			wantDataStars: `data-stars="999"`,
			wantCompact:   `999`,
			wantUnit:      ` stars</span>`,
		},
		{
			slug:          "gke-labs/one-star-only",
			wantDataStars: `data-stars="1"`,
			wantCompact:   `1`,
			wantUnit:      ` star</span>`,
		},
		{
			slug:          "gke-labs/million-stars",
			wantDataStars: `data-stars="1200000"`,
			wantCompact:   `1.2m`,
			wantUnit:      ` stars</span>`,
		},
		{
			slug:   "gke-labs/zero-stars",
			forbid: []string{`data-stars=`, `tile-stars`},
		},
		{
			slug:   "gke-labs/zero-stars-bare",
			forbid: []string{`data-stars=`, `tile-stars`, `tile-meta`},
		},
	}

	for _, tc := range cases {
		t.Run(tc.slug, func(t *testing.T) {
			tile, ok := tiles[tc.slug]
			if !ok {
				t.Fatalf("missing rendered landscape tile for %s", tc.slug)
			}
			if tc.wantDataStars != "" {
				if !strings.Contains(tile, tc.wantDataStars) {
					t.Errorf("tile %s missing %q\ntile:\n%s", tc.slug, tc.wantDataStars, tile)
				}
				wantBadge := `</svg>` + tc.wantCompact + `<span class="sr-only">` + tc.wantUnit
				if !strings.Contains(tile, `class="tile-stars"`) || !strings.Contains(tile, wantBadge) {
					t.Errorf("tile %s missing star badge %q\ntile:\n%s", tc.slug, wantBadge, tile)
				}
			}
			for _, bad := range tc.forbid {
				if strings.Contains(tile, bad) {
					t.Errorf("tile %s unexpectedly contains %q\ntile:\n%s", tc.slug, bad, tile)
				}
			}
		})
	}

	if got := strings.Count(html, `class="tile-stars"`); got != 5 {
		t.Errorf("landscape/index.html got %d tile star badges, want 5 (0-star repos omitted)", got)
	}
	if !strings.Contains(html, `id="landscape-dialog-stars"`) {
		t.Errorf("landscape/index.html missing dialog star element")
	}
	for _, unsafe := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML"} {
		if strings.Contains(html, unsafe) {
			t.Errorf("landscape/index.html must not use %s", unsafe)
		}
	}
	verifyInternalLinks(t, outDir, DefaultBaseURL)
}

func TestGenerateErrors(t *testing.T) {
	tmp := t.TempDir()
	badDir := filepath.Join(tmp, "bad-yaml")
	writeFixtures(t, badDir, map[string]string{
		"broken.yaml": "name: [unclosed",
	})

	cases := []struct {
		name string
		opts Options
	}{
		{name: "missing projects dir", opts: Options{OutDir: tmp}},
		{name: "missing out dir", opts: Options{ProjectsDir: tmp}},
		{name: "nonexistent projects dir", opts: Options{ProjectsDir: filepath.Join(tmp, "missing"), OutDir: tmp}},
		{name: "invalid yaml", opts: Options{ProjectsDir: badDir, OutDir: filepath.Join(tmp, "out")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := Generate(tc.opts); err == nil {
				t.Errorf("Generate() succeeded for %s, want error", tc.name)
			}
		})
	}
}

var (
	attrURLRe = regexp.MustCompile(`\b(?:href|src)="([^"]+)"`)
	htmlIDRe  = regexp.MustCompile(`\bid="([^"]+)"`)
)

// verifyInternalLinks walks every emitted HTML file in outDir and asserts that
// every non-external href/src reference respects basePrefix and resolves to an
// existing file in outDir (and that every #fragment matches an id on that page).
func verifyInternalLinks(t *testing.T, outDir, basePrefix string) {
	t.Helper()

	var htmlFiles []string
	err := filepath.WalkDir(outDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".html") {
			htmlFiles = append(htmlFiles, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", outDir, err)
	}
	if len(htmlFiles) == 0 {
		t.Fatalf("no HTML files found under %s", outDir)
	}

	checkedLinks := 0
	for _, file := range htmlFiles {
		relPage, _ := filepath.Rel(outDir, file)
		content := mustReadFile(t, file)

		pageIDs := make(map[string]bool)
		for _, m := range htmlIDRe.FindAllStringSubmatch(content, -1) {
			pageIDs[m[1]] = true
		}

		for _, m := range attrURLRe.FindAllStringSubmatch(content, -1) {
			raw := m[1]
			if strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") ||
				strings.HasPrefix(raw, "mailto:") || strings.HasPrefix(raw, "tel:") {
				continue
			}

			checkedLinks++
			if strings.HasPrefix(raw, "#") {
				frag := strings.TrimPrefix(raw, "#")
				if !pageIDs[frag] {
					t.Errorf("%s: broken fragment link %q (no matching id=%q)", relPage, raw, frag)
				}
				continue
			}

			pathPart, frag, _ := strings.Cut(raw, "#")
			pathPart, _, _ = strings.Cut(pathPart, "?")

			if !strings.HasPrefix(pathPart, "/") {
				t.Errorf("%s: unexpected relative internal URL %q (want root-relative)", relPage, raw)
				continue
			}

			relTarget := pathPart
			if basePrefix != "" {
				if pathPart != basePrefix && !strings.HasPrefix(pathPart, basePrefix+"/") {
					t.Errorf("%s: internal link %q does not start with base prefix %q", relPage, raw, basePrefix)
					continue
				}
				relTarget = strings.TrimPrefix(pathPart, basePrefix)
			}
			relTarget = strings.Trim(relTarget, "/")

			var resolved string
			if relTarget == "" {
				cand := filepath.Join(outDir, "index.html")
				if isRegularFile(cand) {
					resolved = cand
				}
			} else {
				fileCand := filepath.Join(outDir, filepath.FromSlash(relTarget))
				dirCand := filepath.Join(outDir, filepath.FromSlash(relTarget), "index.html")
				switch {
				case isRegularFile(fileCand):
					resolved = fileCand
				case isRegularFile(dirCand):
					resolved = dirCand
				}
			}
			if resolved == "" {
				t.Errorf("%s: broken internal link %q (does not resolve under %s)", relPage, raw, outDir)
				continue
			}

			if frag != "" {
				targetContent := mustReadFile(t, resolved)
				if !strings.Contains(targetContent, `id="`+frag+`"`) {
					t.Errorf("%s: broken cross-page fragment %q (no id=%q in %s)", relPage, raw, frag, resolved)
				}
			}
		}
	}

	if checkedLinks == 0 {
		t.Fatalf("verified 0 internal links across %d HTML files; expected internal assets and nav links", len(htmlFiles))
	}
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func mustReadFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", path, err)
	}
	return string(b)
}
