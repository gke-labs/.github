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

	// Archived repo must be skipped, along with its now-empty category.
	if strings.Contains(indexHTML, "legacy-archived") {
		t.Errorf("index.html should not contain archived repo legacy-archived")
	}
	if strings.Contains(indexHTML, "Tooling &amp; Infrastructure") {
		t.Errorf("index.html should not render empty category Tooling & Infrastructure")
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
		pos := strings.Index(indexHTML, marker)
		if pos < 0 {
			t.Fatalf("index.html missing expected category marker %s", marker)
		}
		if pos <= prevPos {
			t.Errorf("category marker %s appeared out of order (pos %d <= prev %d)", marker, pos, prevPos)
		}
		prevPos = pos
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
	if strings.Contains(indexHTML, "javascript:alert") {
		t.Errorf("index.html must not emit unsafe javascript: homepage URL")
	}
	if strings.Count(indexHTML, "project-link-website") != 2 {
		t.Errorf("got %d website links, want 2 (k8s-ai-bench and kube-agents only)", strings.Count(indexHTML, "project-link-website"))
	}
	if strings.Count(indexHTML, "project-link-code") != 4 {
		t.Errorf("got %d code links, want 4 (one per active project)", strings.Count(indexHTML, "project-link-code"))
	}

	landscapeHTML := mustReadFile(t, filepath.Join(outDir, "landscape", "index.html"))
	if strings.Contains(landscapeHTML, "legacy-archived") {
		t.Errorf("landscape/index.html should not contain archived repo legacy-archived")
	}
	if strings.Contains(landscapeHTML, "javascript:alert") {
		t.Errorf("landscape/index.html must not emit unsafe javascript: homepage URL")
	}
	for _, s := range []string{
		`4 projects · 4 categories`,
		`data-slug="gke-labs/k8s-ai-bench"`,
		`data-homepage="https://gke-labs.github.io/k8s-ai-bench/"`,
		`data-homepage-label="Leaderboard"`,
		`data-description="Custom category repo &lt;test&gt;."`,
		`data-slug="gke-labs/newly-synced"`,
	} {
		if !strings.Contains(landscapeHTML, s) {
			t.Errorf("landscape/index.html missing expected substring %q", s)
		}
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
		wantContribRef string
	}{
		{
			name:           "default github pages subpath",
			baseURL:        "/.github",
			wantPrefix:     "/.github",
			wantHomeHref:   `href="/.github/"`,
			wantStyleHref:  `href="/.github/style.css"`,
			wantContribRef: `href="/.github/contributing/"`,
		},
		{
			name:           "trailing slash normalized",
			baseURL:        "/.github/",
			wantPrefix:     "/.github",
			wantHomeHref:   `href="/.github/"`,
			wantStyleHref:  `href="/.github/style.css"`,
			wantContribRef: `href="/.github/contributing/"`,
		},
		{
			name:           "root slash base",
			baseURL:        "/",
			wantPrefix:     "",
			wantHomeHref:   `href="/"`,
			wantStyleHref:  `href="/style.css"`,
			wantContribRef: `href="/contributing/"`,
		},
		{
			name:           "empty base",
			baseURL:        "",
			wantPrefix:     "",
			wantHomeHref:   `href="/"`,
			wantStyleHref:  `href="/style.css"`,
			wantContribRef: `href="/contributing/"`,
		},
		{
			name:           "nested subpath",
			baseURL:        "/labs/site/",
			wantPrefix:     "/labs/site",
			wantHomeHref:   `href="/labs/site/"`,
			wantStyleHref:  `href="/labs/site/style.css"`,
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

			indexHTML := mustReadFile(t, filepath.Join(outDir, "index.html"))
			for _, want := range []string{tc.wantHomeHref, tc.wantStyleHref, tc.wantContribRef} {
				if !strings.Contains(indexHTML, want) {
					t.Errorf("index.html missing %s", want)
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

	indexHTML := mustReadFile(t, filepath.Join(outDir, "index.html"))
	if !strings.Contains(indexHTML, "No active public projects are listed yet.") {
		t.Errorf("index.html missing empty-state message")
	}
	landscapeHTML := mustReadFile(t, filepath.Join(outDir, "landscape", "index.html"))
	if !strings.Contains(landscapeHTML, "No active public projects are listed yet.") {
		t.Errorf("landscape/index.html missing empty-state message")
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
