package rules_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/user/podcast-creator/internal/articlecleaner/rules"
)

// writeFile is a test helper that creates a file with the given content.
func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write file %s: %v", path, err)
	}
	return path
}

const simpleRule = `
domain: example.com
match:
  hosts:
    - example.com
    - www.example.com
html:
  keep:
    - "article.post"
  strip:
    - ".sidebar"
markdown_post:
  strip_lines:
    - "^Subscribe.*"
`

const anotherRule = `
domain: other.net
match:
  hosts:
    - other.net
html:
  keep:
    - "main"
`

// anotherDomainAs returns a YAML rule string for domain/host with a single
// HTML keep selector, used to build override fixtures inline.
func anotherDomainAs(domain, keepSelector string) string {
	return "domain: " + domain + "\nmatch:\n  hosts:\n    - " + domain + "\nhtml:\n  keep:\n    - \"" + keepSelector + "\"\n"
}

// TestLoad_SingleDir_LoadsRule verifies a single YAML file loads correctly.
func TestLoad_SingleDir_LoadsRule(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", simpleRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	rule := set.Match("https://example.com/article")
	if rule == nil {
		t.Fatal("expected rule for example.com, got nil")
	}
	if rule.Domain != "example.com" {
		t.Errorf("Domain = %q, want %q", rule.Domain, "example.com")
	}
}

// @openspec cleaning-rules#folder-not-there
//
// TestLoad_MissingDir_SkipsGracefully verifies a missing directory is skipped.
func TestLoad_MissingDir_SkipsGracefully(t *testing.T) {
	set, err := rules.Load([]string{"/does/not/exist"})
	if err != nil {
		t.Fatalf("unexpected error for missing dir: %v", err)
	}
	if set == nil {
		t.Fatal("expected non-nil Set even for empty dirs")
	}
}

// TestLoad_EmptyDirList_ReturnsEmptySet ensures an empty dir list yields usable Set.
func TestLoad_EmptyDirList_ReturnsEmptySet(t *testing.T) {
	set, err := rules.Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if set.Match("https://example.com") != nil {
		t.Error("empty set should match nothing")
	}
}

// @openspec cleaning-rules#usual-folder
//
// TestLoad_MalformedYAML_SkipsWithWarning verifies a bad YAML file is skipped.
func TestLoad_MalformedYAML_SkipsWithWarning(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "bad.yaml", "domain: [not: valid: yaml")
	writeFile(t, dir, "example.com.yaml", simpleRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatalf("malformed YAML must not cause Load to return error: %v", err)
	}
	// The good rule still loads.
	if set.Match("https://example.com/article") == nil {
		t.Error("good rule should still load despite bad sibling file")
	}
}

// @openspec cleaning-rules#same-site-twice
//
// TestLoad_HigherPrecedenceOverrides verifies last dir wins on same domain.
func TestLoad_HigherPrecedenceOverrides(t *testing.T) {
	low := t.TempDir()
	high := t.TempDir()

	writeFile(t, low, "example.com.yaml", `
domain: example.com
match:
  hosts:
    - example.com
html:
  keep:
    - "div.low"
`)
	writeFile(t, high, "example.com.yaml", `
domain: example.com
match:
  hosts:
    - example.com
html:
  keep:
    - "div.high"
`)

	set, err := rules.Load([]string{low, high}) // high is higher-precedence
	if err != nil {
		t.Fatal(err)
	}
	rule := set.Match("https://example.com/")
	if rule == nil {
		t.Fatal("expected rule")
	}
	if len(rule.HTML.Keep) == 0 || rule.HTML.Keep[0] != "div.high" {
		t.Errorf("high-precedence rule should win; got keep=%v", rule.HTML.Keep)
	}
}

// @openspec cleaning-rules#listed-host
//
// TestMatch_ExactHost checks that Match returns rule for exact host.
func TestMatch_ExactHost(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", simpleRule)
	writeFile(t, dir, "other.net.yaml", anotherRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatal(err)
	}

	if set.Match("https://example.com/foo") == nil {
		t.Error("expected match for example.com")
	}
	if set.Match("https://other.net/bar") == nil {
		t.Error("expected match for other.net")
	}
	if set.Match("https://unknown.io/baz") != nil {
		t.Error("expected no match for unknown.io")
	}
}

// @openspec cleaning-rules#listed-host
//
// TestMatch_WwwAlias checks that www.example.com matches example.com rule via match.hosts.
func TestMatch_WwwAlias(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", simpleRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatal(err)
	}

	if set.Match("https://www.example.com/article") == nil {
		t.Error("www alias should match via match.hosts")
	}
}

// TestMatch_EmptyURL_ReturnsNil ensures Match is safe on empty/invalid URLs.
func TestMatch_EmptyURL_ReturnsNil(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", simpleRule)
	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if set.Match("") != nil {
		t.Error("Match(\"\") should return nil")
	}
	if set.Match("not-a-url") != nil {
		t.Error("Match(invalid) should return nil")
	}
}

// @openspec cleaning-rules#turned-off
//
// TestTombstone_MasksDomainInLowerLayer verifies _<name>.yaml blocks a lower rule.
func TestTombstone_MasksDomainInLowerLayer(t *testing.T) {
	low := t.TempDir()
	high := t.TempDir()

	writeFile(t, low, "example.com.yaml", simpleRule)
	// tombstone in high layer masks the low-layer rule
	writeFile(t, high, "_example.com.yaml", "domain: example.com\n")

	set, err := rules.Load([]string{low, high})
	if err != nil {
		t.Fatal(err)
	}
	if set.Match("https://example.com/") != nil {
		t.Error("tombstone in higher layer must mask low-layer rule")
	}
}

// @openspec cleaning-rules#given-again
//
// TestTombstone_HigherLayerCanReenable checks that a regular file in an even
// higher layer overrides a tombstone.
func TestTombstone_HigherLayerCanReenable(t *testing.T) {
	low := t.TempDir()
	mid := t.TempDir()
	high := t.TempDir()

	writeFile(t, low, "example.com.yaml", simpleRule)
	writeFile(t, mid, "_example.com.yaml", "domain: example.com\n")
	writeFile(t, high, "example.com.yaml", simpleRule)

	set, err := rules.Load([]string{low, mid, high})
	if err != nil {
		t.Fatal(err)
	}
	if set.Match("https://example.com/") == nil {
		t.Error("highest-layer regular rule must clear tombstone from mid layer")
	}
}

// TestTombstone_NoOtherLayer_NoContribution verifies tombstone with no rule anywhere.
func TestTombstone_NoOtherLayer_NoContribution(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "_example.com.yaml", "domain: example.com\n")

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if set.Match("https://example.com/") != nil {
		t.Error("lone tombstone must not create a rule")
	}
}

// @openspec cleaning-rules#domain-in-the-file
//
// TestTombstone_DomainFieldWins checks that domain: in tombstone beats the basename.
func TestTombstone_DomainFieldWins(t *testing.T) {
	low := t.TempDir()
	high := t.TempDir()

	// rule for other.net in low layer
	writeFile(t, low, "other.net.yaml", anotherRule)
	// tombstone named for different basename but domain: points to other.net
	writeFile(t, high, "_differentname.yaml", "domain: other.net\n")

	set, err := rules.Load([]string{low, high})
	if err != nil {
		t.Fatal(err)
	}
	if set.Match("https://other.net/") != nil {
		t.Error("domain: field in tombstone must win over basename fallback")
	}
}

// TestSources_ReportsWhichLayerContributedEachRule verifies Set.Sources().
func TestSources_ReportsWhichLayerContributedEachRule(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	writeFile(t, dir1, "example.com.yaml", simpleRule)
	writeFile(t, dir2, "other.net.yaml", anotherRule)

	set, err := rules.Load([]string{dir1, dir2})
	if err != nil {
		t.Fatal(err)
	}
	srcs := set.Sources()
	if srcs["example.com"] != dir1 {
		t.Errorf("Sources[example.com] = %q, want %q", srcs["example.com"], dir1)
	}
	if srcs["other.net"] != dir2 {
		t.Errorf("Sources[other.net] = %q, want %q", srcs["other.net"], dir2)
	}
}

// @openspec cleaning-rules#part-of-a-site
//
// TestLoad_PathRegex_NarrowsMatch verifies path_regex narrows matches.
func TestLoad_PathRegex_NarrowsMatch(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", `
domain: example.com
match:
  hosts:
    - example.com
  path_regex: "^/blog/"
html:
  keep:
    - "article"
`)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if set.Match("https://example.com/blog/post") == nil {
		t.Error("path matching /blog/ should match")
	}
	if set.Match("https://example.com/about") != nil {
		t.Error("path not matching /blog/ should not match")
	}
}

// TestRule_HTMLFields verifies Rule exposes HTML keep/strip fields.
func TestRule_HTMLFields(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", simpleRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	rule := set.Match("https://example.com/")
	if rule == nil {
		t.Fatal("expected rule")
	}
	if len(rule.HTML.Keep) != 1 || rule.HTML.Keep[0] != "article.post" {
		t.Errorf("HTML.Keep = %v, want [\"article.post\"]", rule.HTML.Keep)
	}
	if len(rule.HTML.Strip) != 1 || rule.HTML.Strip[0] != ".sidebar" {
		t.Errorf("HTML.Strip = %v, want [\".sidebar\"]", rule.HTML.Strip)
	}
}

// TestRule_MarkdownPostFields verifies Rule exposes markdown_post fields.
func TestRule_MarkdownPostFields(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", simpleRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	rule := set.Match("https://example.com/")
	if rule == nil {
		t.Fatal("expected rule")
	}
	if len(rule.MarkdownPost.StripLines) != 1 || rule.MarkdownPost.StripLines[0] != "^Subscribe.*" {
		t.Errorf("MarkdownPost.StripLines = %v", rule.MarkdownPost.StripLines)
	}
}

// @openspec cleaning-rules#capital-letters
//
// TestMatch_UppercaseURLHost_MatchesLowercaseRule verifies domain name
// case-insensitivity: a URL with an uppercase host must still match a
// rule whose host list uses lowercase.
func TestMatch_UppercaseURLHost_MatchesLowercaseRule(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", simpleRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if set.Match("https://EXAMPLE.COM/article") == nil {
		t.Error("uppercase host in URL should match lowercase rule")
	}
	if set.Match("https://WWW.EXAMPLE.COM/article") == nil {
		t.Error("uppercase www alias in URL should match lowercase rule")
	}
	if set.Match("https://Example.Com/article") == nil {
		t.Error("mixed-case host in URL should match lowercase rule")
	}
}

// @openspec cleaning-rules#capital-letters
//
// TestLoad_UppercaseHostInRule_MatchesLowercaseURL verifies that a rule file
// with an uppercase match.hosts entry is stored normalised to lowercase and
// still matches a canonically-cased URL.
func TestLoad_UppercaseHostInRule_MatchesLowercaseURL(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", `
domain: example.com
match:
  hosts:
    - EXAMPLE.COM
    - WWW.EXAMPLE.COM
html:
  keep:
    - "article"
`)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if set.Match("https://example.com/article") == nil {
		t.Error("uppercase host stored in rule should match lowercase URL")
	}
	if set.Match("https://www.example.com/article") == nil {
		t.Error("uppercase www alias stored in rule should match lowercase URL")
	}
}

// TestTombstone_UppercaseDomainField_MasksLowercaseRule verifies that a
// tombstone whose domain: field is uppercase still masks a lower-layer rule
// with the same domain in lowercase.
func TestTombstone_UppercaseDomainField_MasksLowercaseRule(t *testing.T) {
	low := t.TempDir()
	high := t.TempDir()

	writeFile(t, low, "example.com.yaml", simpleRule)
	writeFile(t, high, "_example.com.yaml", "domain: EXAMPLE.COM\n")

	set, err := rules.Load([]string{low, high})
	if err != nil {
		t.Fatal(err)
	}
	if set.Match("https://example.com/") != nil {
		t.Error("uppercase tombstone domain must mask lowercase lower-layer rule")
	}
}

// TestLoad_UppercaseDomainInRule_OverridesLowercaseRule verifies that a
// higher-layer rule with domain: EXAMPLE.COM replaces a lower-layer rule
// with domain: example.com (same site, different case).
func TestLoad_UppercaseDomainInRule_OverridesLowercaseRule(t *testing.T) {
	low := t.TempDir()
	high := t.TempDir()

	writeFile(t, low, "example.com.yaml", `
domain: example.com
match:
  hosts:
    - example.com
html:
  keep:
    - "div.low"
`)
	writeFile(t, high, "example.com.yaml", `
domain: EXAMPLE.COM
match:
  hosts:
    - example.com
html:
  keep:
    - "div.high"
`)

	set, err := rules.Load([]string{low, high})
	if err != nil {
		t.Fatal(err)
	}
	rule := set.Match("https://example.com/")
	if rule == nil {
		t.Fatal("expected rule")
	}
	if len(rule.HTML.Keep) == 0 || rule.HTML.Keep[0] != "div.high" {
		t.Errorf("high-precedence rule (uppercase domain) should win; got keep=%v", rule.HTML.Keep)
	}
}

// @openspec cleaning-rules#turned-off
//
// TestTombstone_UppercaseFileBasename_MasksLowercaseRule verifies that a
// tombstone derived from an uppercase filename (no domain: field) still
// masks the correct lowercase-domain rule.
func TestTombstone_UppercaseFileBasename_MasksLowercaseRule(t *testing.T) {
	low := t.TempDir()
	high := t.TempDir()

	writeFile(t, low, "example.com.yaml", simpleRule)
	// Tombstone filename is uppercase; no domain: field, so basename is used.
	writeFile(t, high, "_EXAMPLE.COM.yaml", "")

	set, err := rules.Load([]string{low, high})
	if err != nil {
		t.Fatal(err)
	}
	if set.Match("https://example.com/") != nil {
		t.Error("uppercase-basename tombstone must mask lowercase lower-layer rule")
	}
}

// @openspec cleaning-rules#part-of-a-site
//
// TestLoad_SameHost_MultiplePathRules_BothRoutable verifies that two rule files
// targeting the same host with different path_regex values both remain
// accessible — the first file must not be lost when the second is loaded.
func TestLoad_SameHost_MultiplePathRules_BothRoutable(t *testing.T) {
	dir := t.TempDir()
	// Two distinct domains that share the same hostname, distinguished by path.
	writeFile(t, dir, "example-articles.yaml", `
domain: example.com-articles
match:
  hosts:
    - example.com
  path_regex: "^/articles/"
html:
  keep:
    - "article.content"
`)
	writeFile(t, dir, "example-blog.yaml", `
domain: example.com-blog
match:
  hosts:
    - example.com
  path_regex: "^/blog/"
html:
  keep:
    - "div.blog-post"
`)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatal(err)
	}

	articlesRule := set.Match("https://example.com/articles/my-post")
	if articlesRule == nil {
		t.Fatal("expected rule for /articles/ path, got nil")
	}
	if len(articlesRule.HTML.Keep) == 0 || articlesRule.HTML.Keep[0] != "article.content" {
		t.Errorf("articles rule: HTML.Keep = %v, want [\"article.content\"]", articlesRule.HTML.Keep)
	}

	blogRule := set.Match("https://example.com/blog/post-1")
	if blogRule == nil {
		t.Fatal("expected rule for /blog/ path, got nil")
	}
	if len(blogRule.HTML.Keep) == 0 || blogRule.HTML.Keep[0] != "div.blog-post" {
		t.Errorf("blog rule: HTML.Keep = %v, want [\"div.blog-post\"]", blogRule.HTML.Keep)
	}

	// A path not matching either rule should return nil.
	if set.Match("https://example.com/about") != nil {
		t.Error("unmatched path should return nil when all rules have path_regex")
	}
}

// @openspec cleaning-rules#same-site-twice
//
// TestLoad_HigherPrecedence_RemovesHostAlias verifies that when a higher-layer
// rule for the same domain lists fewer hosts than the lower-layer rule, the
// removed aliases are no longer matched after load.
func TestLoad_HigherPrecedence_RemovesHostAlias(t *testing.T) {
	low := t.TempDir()
	high := t.TempDir()

	writeFile(t, low, "example.com.yaml", `
domain: example.com
match:
  hosts:
    - example.com
    - www.example.com
html:
  keep:
    - "article"
`)
	// Higher layer omits www.example.com — the alias should be removed.
	writeFile(t, high, "example.com.yaml", `
domain: example.com
match:
  hosts:
    - example.com
html:
  keep:
    - "article"
`)

	set, err := rules.Load([]string{low, high})
	if err != nil {
		t.Fatal(err)
	}
	if set.Match("https://example.com/") == nil {
		t.Error("example.com must still match after higher-layer override")
	}
	if set.Match("https://www.example.com/") != nil {
		t.Error("www.example.com must not match after higher layer removes the alias")
	}
}

// @openspec cleaning-rules#same-site-twice
//
// TestLoad_HigherPrecedence_NarrowsPathRegex verifies that when a higher-layer
// rule for the same domain adds a path_regex that the lower layer lacked, paths
// outside the regex no longer match (the catch-all is gone).
func TestLoad_HigherPrecedence_NarrowsPathRegex(t *testing.T) {
	low := t.TempDir()
	high := t.TempDir()

	// Lower layer: catch-all for example.com.
	writeFile(t, low, "example.com.yaml", `
domain: example.com
match:
  hosts:
    - example.com
html:
  keep:
    - "article"
`)
	// Higher layer: only match /articles/ paths.
	writeFile(t, high, "example.com.yaml", `
domain: example.com
match:
  hosts:
    - example.com
  path_regex: "^/articles/"
html:
  keep:
    - "article.content"
`)

	set, err := rules.Load([]string{low, high})
	if err != nil {
		t.Fatal(err)
	}
	if set.Match("https://example.com/articles/post") == nil {
		t.Error("/articles/ path must match higher-layer rule")
	}
	if set.Match("https://example.com/blog/post") != nil {
		t.Error("/blog/ path must not match after lower-layer catch-all is replaced")
	}
}

// @openspec cleaning-rules#named-folder-not-there
//
// TestLoadStrict_MissingDir_ReturnsError verifies that LoadStrict returns an
// error when the strict directory does not exist, unlike Load which skips it.
func TestLoadStrict_MissingDir_ReturnsError(t *testing.T) {
	_, err := rules.LoadStrict(nil, "/does/not/exist")
	if err == nil {
		t.Fatal("LoadStrict must return error for missing strict directory")
	}
}

// @openspec cleaning-rules#named-folder
//
// TestLoadStrict_MalformedYAML_ReturnsError verifies that LoadStrict surfaces
// YAML parse errors from the strict directory instead of logging and skipping.
func TestLoadStrict_MalformedYAML_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "bad.yaml", "domain: [not: valid: yaml")

	_, err := rules.LoadStrict(nil, dir)
	if err == nil {
		t.Fatal("LoadStrict must return error for malformed YAML in strict directory")
	}
}

// TestLoadStrict_ValidDir_LoadsRule verifies that LoadStrict correctly loads a
// well-formed rule from the strict directory.
func TestLoadStrict_ValidDir_LoadsRule(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", simpleRule)

	set, err := rules.LoadStrict(nil, dir)
	if err != nil {
		t.Fatalf("LoadStrict must not error for valid dir: %v", err)
	}
	if set.Match("https://example.com") == nil {
		t.Error("LoadStrict must load rule from strict directory")
	}
}

// TestLoadStrict_StrictDirIsHigherPrecedence verifies that the strict directory
// has higher precedence than lenient directories, matching the --rules-dir intent.
func TestLoadStrict_StrictDirIsHigherPrecedence(t *testing.T) {
	low := t.TempDir()
	strict := t.TempDir()
	writeFile(t, low, "example.com.yaml", simpleRule)
	writeFile(t, strict, "example.com.yaml", anotherDomainAs("example.com", "article.override"))

	set, err := rules.LoadStrict([]string{low}, strict)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	rule := set.Match("https://example.com")
	if rule == nil {
		t.Fatal("rule must be found for example.com")
	}
	if len(rule.HTML.Keep) == 0 || rule.HTML.Keep[0] != "article.override" {
		t.Errorf("strict dir must override lenient dir; HTML.Keep=%v", rule.HTML.Keep)
	}
}

const invalidStripLinesRule = `
domain: example.com
match:
  hosts:
    - example.com
markdown_post:
  strip_lines:
    - "[unclosed bracket"
`

const invalidStripBlocksRule = `
domain: example.com
match:
  hosts:
    - example.com
markdown_post:
  strip_blocks:
    - between: ["[unclosed", "end"]
`

// @openspec cleaning-rules#usual-folder
//
// TestLoad_InvalidStripLinesRegex_SkipsWithWarning verifies that a rule with
// an invalid strip_lines regex is skipped in a lenient directory (not an error).
func TestLoad_InvalidStripLinesRegex_SkipsWithWarning(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "bad.yaml", invalidStripLinesRule)
	writeFile(t, dir, "other.net.yaml", anotherRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatalf("invalid strip_lines must not cause Load to error in lenient dir: %v", err)
	}
	// Bad rule skipped; sibling rule still loads.
	if set.Match("https://other.net") == nil {
		t.Error("sibling rule must load even when strip_lines rule is invalid")
	}
	if set.Match("https://example.com") != nil {
		t.Error("rule with invalid strip_lines must be skipped")
	}
}

// @openspec cleaning-rules#usual-folder
//
// TestLoad_InvalidStripBlocksRegex_SkipsWithWarning verifies that a rule with
// an invalid strip_blocks regex is skipped in a lenient directory.
func TestLoad_InvalidStripBlocksRegex_SkipsWithWarning(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "bad.yaml", invalidStripBlocksRule)
	writeFile(t, dir, "other.net.yaml", anotherRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatalf("invalid strip_blocks must not cause Load to error in lenient dir: %v", err)
	}
	if set.Match("https://other.net") == nil {
		t.Error("sibling rule must load even when strip_blocks rule is invalid")
	}
	if set.Match("https://example.com") != nil {
		t.Error("rule with invalid strip_blocks must be skipped")
	}
}

// @openspec cleaning-rules#named-folder
//
// TestLoadStrict_InvalidStripLinesRegex_ReturnsError verifies that a rule with
// an invalid strip_lines regex surfaces as an error in a strict directory.
func TestLoadStrict_InvalidStripLinesRegex_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", invalidStripLinesRule)

	_, err := rules.LoadStrict(nil, dir)
	if err == nil {
		t.Fatal("LoadStrict must return error for invalid strip_lines regex")
	}
}

// TestLoadStrict_InvalidStripBlocksRegex_ReturnsError verifies that a rule with
// an invalid strip_blocks regex surfaces as an error in a strict directory.
func TestLoadStrict_InvalidStripBlocksRegex_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", invalidStripBlocksRule)

	_, err := rules.LoadStrict(nil, dir)
	if err == nil {
		t.Fatal("LoadStrict must return error for invalid strip_blocks regex")
	}
}

// @openspec cleaning-rules#two-rules-for-a-host
//
// TestMatch_CatchAllAndPathSpecific_PathSpecificWins verifies that a path-specific
// rule is selected over a catch-all rule for the same host, regardless of file
// load order. A catch-all (no path_regex) must only match when no path-specific
// rule matches.
func TestMatch_CatchAllAndPathSpecific_PathSpecificWins(t *testing.T) {
	dir := t.TempDir()
	// Path-specific rule — loaded first alphabetically, prepended first.
	writeFile(t, dir, "a-example-blog.yaml", `
domain: example.com-blog
match:
  hosts:
    - example.com
  path_regex: "^/blog/"
html:
  keep:
    - "article.blog"
`)
	// Catch-all rule — loaded second, prepended after specific rule, so it
	// ends up at index 0 in byHost["example.com"]. Without the fix, Match
	// returns the catch-all immediately for /blog/ paths.
	writeFile(t, dir, "b-example-catchall.yaml", `
domain: example.com-catchall
match:
  hosts:
    - example.com
html:
  keep:
    - "div.catchall"
`)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatal(err)
	}

	// /blog/ path must match the specific rule, not the catch-all.
	blogRule := set.Match("https://example.com/blog/my-post")
	if blogRule == nil {
		t.Fatal("expected rule for /blog/ path, got nil")
	}
	if len(blogRule.HTML.Keep) == 0 || blogRule.HTML.Keep[0] != "article.blog" {
		t.Errorf("blog rule: HTML.Keep = %v, want [\"article.blog\"]", blogRule.HTML.Keep)
	}

	// Unmatched path falls back to catch-all.
	fallbackRule := set.Match("https://example.com/about")
	if fallbackRule == nil {
		t.Fatal("expected catch-all rule for unmatched path, got nil")
	}
	if len(fallbackRule.HTML.Keep) == 0 || fallbackRule.HTML.Keep[0] != "div.catchall" {
		t.Errorf("fallback rule: HTML.Keep = %v, want [\"div.catchall\"]", fallbackRule.HTML.Keep)
	}
}

// TestSet_Len_Empty_ReturnsZero verifies Len returns 0 for a freshly loaded
// empty set (all dirs missing), so callers can detect a misconfigured install.
func TestSet_Len_Empty_ReturnsZero(t *testing.T) {
	set, err := rules.Load([]string{"/does/not/exist"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := set.Len(); got != 0 {
		t.Errorf("Len() = %d, want 0 for empty set", got)
	}
}

// TestSet_Len_AfterLoad_ReturnsCount verifies Len returns the number of loaded
// rule files so callers can distinguish a populated set from an empty one.
func TestSet_Len_AfterLoad_ReturnsCount(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", simpleRule)
	writeFile(t, dir, "other.net.yaml", anotherRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := set.Len(); got != 2 {
		t.Errorf("Len() = %d, want 2", got)
	}
}

const emptyStripLineRule = `
domain: example.com
match:
  hosts:
    - example.com
markdown_post:
  strip_lines:
    - ""
`

const emptyStripBlockStartRule = `
domain: example.com
match:
  hosts:
    - example.com
markdown_post:
  strip_blocks:
    - between: ["", "end marker"]
`

const emptyStripBlockEndRule = `
domain: example.com
match:
  hosts:
    - example.com
markdown_post:
  strip_blocks:
    - between: ["start marker", ""]
`

// @openspec cleaning-rules#usual-folder
//
// TestLoad_EmptyStripLinesPattern_SkipsWithWarning verifies that an empty
// strip_lines pattern is rejected at load time in a lenient directory. An empty
// pattern compiles to regexp("") which matches every line and would silently
// strip all content.
func TestLoad_EmptyStripLinesPattern_SkipsWithWarning(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "bad.yaml", emptyStripLineRule)
	writeFile(t, dir, "other.net.yaml", anotherRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatalf("empty strip_lines must not cause Load to error in lenient dir: %v", err)
	}
	if set.Match("https://other.net") == nil {
		t.Error("sibling rule must load even when strip_lines pattern is empty")
	}
	if set.Match("https://example.com") != nil {
		t.Error("rule with empty strip_lines pattern must be skipped")
	}
}

// TestLoad_EmptyStripBlockStartPattern_SkipsWithWarning verifies that a
// strip_blocks entry with an empty start pattern is rejected at load time.
func TestLoad_EmptyStripBlockStartPattern_SkipsWithWarning(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "bad.yaml", emptyStripBlockStartRule)
	writeFile(t, dir, "other.net.yaml", anotherRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatalf("empty strip_blocks start must not cause Load to error in lenient dir: %v", err)
	}
	if set.Match("https://other.net") == nil {
		t.Error("sibling rule must load even when strip_blocks start is empty")
	}
	if set.Match("https://example.com") != nil {
		t.Error("rule with empty strip_blocks start pattern must be skipped")
	}
}

// TestLoad_EmptyStripBlockEndPattern_SkipsWithWarning verifies that a
// strip_blocks entry with an empty end pattern is rejected at load time.
func TestLoad_EmptyStripBlockEndPattern_SkipsWithWarning(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "bad.yaml", emptyStripBlockEndRule)
	writeFile(t, dir, "other.net.yaml", anotherRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatalf("empty strip_blocks end must not cause Load to error in lenient dir: %v", err)
	}
	if set.Match("https://other.net") == nil {
		t.Error("sibling rule must load even when strip_blocks end is empty")
	}
	if set.Match("https://example.com") != nil {
		t.Error("rule with empty strip_blocks end pattern must be skipped")
	}
}

// TestLoadStrict_EmptyStripLinesPattern_ReturnsError verifies that an empty
// strip_lines pattern surfaces as an error in a strict directory.
func TestLoadStrict_EmptyStripLinesPattern_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", emptyStripLineRule)

	_, err := rules.LoadStrict(nil, dir)
	if err == nil {
		t.Fatal("LoadStrict must return error for empty strip_lines pattern")
	}
}

// TestLoadStrict_EmptyStripBlockStartPattern_ReturnsError verifies that an
// empty strip_blocks start pattern surfaces as an error in a strict directory.
func TestLoadStrict_EmptyStripBlockStartPattern_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", emptyStripBlockStartRule)

	_, err := rules.LoadStrict(nil, dir)
	if err == nil {
		t.Fatal("LoadStrict must return error for empty strip_blocks start pattern")
	}
}

// TestLoadStrict_EmptyStripBlockEndPattern_ReturnsError verifies that an empty
// strip_blocks end pattern surfaces as an error in a strict directory.
func TestLoadStrict_EmptyStripBlockEndPattern_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", emptyStripBlockEndRule)

	_, err := rules.LoadStrict(nil, dir)
	if err == nil {
		t.Fatal("LoadStrict must return error for empty strip_blocks end pattern")
	}
}

// TestSet_Len_AllRulesTombstoned_ReturnsZero verifies that Len() returns 0
// when every rule from a lower layer is suppressed by a tombstone in a higher
// layer. A non-zero historical load count must not mask the fact that zero
// effective rules are matchable, or validateRules would pass and podcast clean
// would tag every note through the no_rule passthrough.
func TestSet_Len_AllRulesTombstoned_ReturnsZero(t *testing.T) {
	low := t.TempDir()
	high := t.TempDir()

	writeFile(t, low, "example.com.yaml", simpleRule)
	writeFile(t, low, "other.net.yaml", anotherRule)
	// Tombstone both rules in the higher layer.
	writeFile(t, high, "_example.com.yaml", "")
	writeFile(t, high, "_other.net.yaml", "")

	set, err := rules.Load([]string{low, high})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := set.Len(); got != 0 {
		t.Errorf("Len() = %d after all rules tombstoned, want 0", got)
	}
}

// TestLoadStrict_MalformedTombstone_ReturnsError verifies that a tombstone
// file with malformed YAML in the strict directory surfaces as an error
// instead of silently masking the wrong domain via filename fallback.
func TestLoadStrict_MalformedTombstone_ReturnsError(t *testing.T) {
	low := t.TempDir()
	strict := t.TempDir()

	writeFile(t, low, "example.com.yaml", simpleRule)
	// Malformed YAML in tombstone: parse will fail.
	writeFile(t, strict, "_example.com.yaml", "domain: [not: valid: yaml")

	_, err := rules.LoadStrict([]string{low}, strict)
	if err == nil {
		t.Fatal("LoadStrict must return error for malformed tombstone YAML in strict directory")
	}
}

// TestLoad_MalformedTombstone_FallsBackToFilename verifies that a tombstone
// file with malformed YAML in a lenient directory falls back to the filename
// instead of erroring, preserving existing lenient-load behaviour.
func TestLoad_MalformedTombstone_FallsBackToFilename(t *testing.T) {
	low := t.TempDir()
	high := t.TempDir()

	writeFile(t, low, "example.com.yaml", simpleRule)
	// Malformed tombstone named _example.com.yaml: basename fallback should
	// mask example.com just as a well-formed tombstone would.
	writeFile(t, high, "_example.com.yaml", "domain: [not: valid: yaml")

	set, err := rules.Load([]string{low, high})
	if err != nil {
		t.Fatalf("Load must not error for malformed tombstone in lenient directory: %v", err)
	}
	if set.Match("https://example.com/") != nil {
		t.Error("malformed tombstone in lenient dir must still mask rule via filename fallback")
	}
}

// TestSet_Len_OverrideDoesNotDouble verifies that overriding a rule in a
// higher layer replaces rather than adds to the effective count.
func TestSet_Len_OverrideDoesNotDouble(t *testing.T) {
	low := t.TempDir()
	high := t.TempDir()

	writeFile(t, low, "example.com.yaml", simpleRule)
	writeFile(t, high, "example.com.yaml", anotherDomainAs("example.com", "article.override"))

	set, err := rules.Load([]string{low, high})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := set.Len(); got != 1 {
		t.Errorf("Len() = %d after same-domain override, want 1", got)
	}
}

// makeDanglingSymlink creates a tombstone entry whose ReadFile will fail by
// symlinking to a non-existent target, exercising the read-error path without
// requiring chmod tricks that break under root.
func makeDanglingSymlink(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.Symlink(filepath.Join(dir, "nonexistent"), filepath.Join(dir, name)); err != nil {
		t.Fatalf("symlink: %v", err)
	}
}

// TestLoadStrict_UnreadableTombstone_ReturnsError verifies that an unreadable
// tombstone file in a strict directory surfaces as an error. Previously,
// ReadFile failures were silently treated as empty-file and fell back to the
// filename, violating LoadStrict's contract.
func TestLoadStrict_UnreadableTombstone_ReturnsError(t *testing.T) {
	low := t.TempDir()
	strict := t.TempDir()

	writeFile(t, low, "example.com.yaml", simpleRule)
	makeDanglingSymlink(t, strict, "_example.com.yaml")

	_, err := rules.LoadStrict([]string{low}, strict)
	if err == nil {
		t.Fatal("LoadStrict must return error for unreadable tombstone in strict directory")
	}
}

// TestLoad_UnreadableTombstone_LogsAndFallsBackToFilename verifies that an
// unreadable tombstone in a lenient directory is logged and falls back to the
// filename-derived domain, masking the lower-layer rule rather than silently
// accepting the unreadable entry as a no-op.
func TestLoad_UnreadableTombstone_LogsAndFallsBackToFilename(t *testing.T) {
	low := t.TempDir()
	high := t.TempDir()

	writeFile(t, low, "example.com.yaml", simpleRule)
	makeDanglingSymlink(t, high, "_example.com.yaml")

	set, err := rules.Load([]string{low, high})
	if err != nil {
		t.Fatalf("Load must not error for unreadable tombstone in lenient directory: %v", err)
	}
	// Filename fallback derives "example.com" → rule must be masked.
	if set.Match("https://example.com/") != nil {
		t.Error("unreadable tombstone in lenient dir must still mask rule via filename fallback")
	}
}

const invalidKeepSelectorRule = `
domain: example.com
match:
  hosts:
    - example.com
html:
  keep:
    - "article[unclosed"
`

const invalidStripSelectorRule = `
domain: example.com
match:
  hosts:
    - example.com
html:
  keep:
    - "article"
  strip:
    - "div[unclosed"
`

// @openspec cleaning-rules#usual-folder
//
// TestLoad_InvalidHTMLKeepSelector_SkipsWithWarning verifies that a rule with
// an invalid CSS selector in html.keep is rejected at load time in a lenient
// directory. A malformed selector would otherwise panic or return wrong results
// at clean time, turning a rule typo into a runtime failure.
func TestLoad_InvalidHTMLKeepSelector_SkipsWithWarning(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "bad.yaml", invalidKeepSelectorRule)
	writeFile(t, dir, "other.net.yaml", anotherRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatalf("invalid html.keep selector must not cause Load to error in lenient dir: %v", err)
	}
	if set.Match("https://other.net") == nil {
		t.Error("sibling rule must load even when html.keep selector is invalid")
	}
	if set.Match("https://example.com") != nil {
		t.Error("rule with invalid html.keep selector must be skipped")
	}
}

// @openspec cleaning-rules#usual-folder
//
// TestLoad_InvalidHTMLStripSelector_SkipsWithWarning verifies that a rule with
// an invalid CSS selector in html.strip is rejected at load time in a lenient
// directory.
func TestLoad_InvalidHTMLStripSelector_SkipsWithWarning(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "bad.yaml", invalidStripSelectorRule)
	writeFile(t, dir, "other.net.yaml", anotherRule)

	set, err := rules.Load([]string{dir})
	if err != nil {
		t.Fatalf("invalid html.strip selector must not cause Load to error in lenient dir: %v", err)
	}
	if set.Match("https://other.net") == nil {
		t.Error("sibling rule must load even when html.strip selector is invalid")
	}
	if set.Match("https://example.com") != nil {
		t.Error("rule with invalid html.strip selector must be skipped")
	}
}

// @openspec cleaning-rules#named-folder
//
// TestLoadStrict_InvalidHTMLKeepSelector_ReturnsError verifies that an invalid
// css selector in html.keep surfaces as an error in a strict directory.
func TestLoadStrict_InvalidHTMLKeepSelector_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", invalidKeepSelectorRule)

	_, err := rules.LoadStrict(nil, dir)
	if err == nil {
		t.Fatal("LoadStrict must return error for invalid html.keep selector")
	}
}

// TestLoadStrict_InvalidHTMLStripSelector_ReturnsError verifies that an invalid
// CSS selector in html.strip surfaces as an error in a strict directory.
func TestLoadStrict_InvalidHTMLStripSelector_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "example.com.yaml", invalidStripSelectorRule)

	_, err := rules.LoadStrict(nil, dir)
	if err == nil {
		t.Fatal("LoadStrict must return error for invalid html.strip selector")
	}
}
