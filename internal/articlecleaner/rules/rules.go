// Package rules loads per-domain YAML rule files and resolves which rule
// applies to a given URL. It supports a layered directory merge (low→high
// precedence) and tombstone files (prefix _) that suppress rules from lower
// layers.
package rules

import (
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/andybalholm/cascadia"
	"gopkg.in/yaml.v3"
)

// HTMLSpec holds the keep/strip CSS selector lists.
type HTMLSpec struct {
	Keep  []string `yaml:"keep"`
	Strip []string `yaml:"strip"`
}

// MarkdownSpec holds strip_lines and strip_blocks for markdown processing.
type MarkdownSpec struct {
	StripLines  []string     `yaml:"strip_lines"`
	StripBlocks []StripBlock `yaml:"strip_blocks"`
}

// StripBlock defines a block to remove between two line-anchored regexes.
type StripBlock struct {
	Between [2]string `yaml:"between"`
}

// IsMarkdownOnly reports whether this rule has no HTML fetch/conversion stage.
// A rule is markdown-only when it has no html.keep/strip selectors and no
// markdown_post transforms (which are applied after HTML-to-markdown
// conversion). Such rules operate entirely on the existing Joplin markdown
// body; fetching HTML for them is unnecessary and incorrect.
func (r *Rule) IsMarkdownOnly() bool {
	return len(r.HTML.Keep) == 0 &&
		len(r.HTML.Strip) == 0 &&
		len(r.MarkdownPost.StripLines) == 0 &&
		len(r.MarkdownPost.StripBlocks) == 0
}

// Match holds the host list and optional path regex for a rule.
type Match struct {
	Hosts     []string `yaml:"hosts"`
	PathRegex string   `yaml:"path_regex"`
}

// Rule is the parsed form of one per-domain YAML file.
type Rule struct {
	Domain       string       `yaml:"domain"`
	Match        Match        `yaml:"match"`
	HTML         HTMLSpec     `yaml:"html"`
	MarkdownPost MarkdownSpec `yaml:"markdown_post"`
	MarkdownOnly MarkdownSpec `yaml:"markdown_only"`

	pathRe *regexp.Regexp // compiled PathRegex, nil when empty
}

// Set is the merged result of loading one or more rule directories.
type Set struct {
	rules   []*Rule
	byHost  map[string][]*Rule // exact host → ordered candidate rules (higher-precedence first)
	sources map[string]string  // domain key → directory that contributed it
}

// Len returns the number of effective rules in the set — domains that are
// currently matchable after tombstones and higher-precedence overrides are
// applied. Zero means no rule files are active, which typically indicates a
// configuration problem. Uses sources rather than the raw load slice because
// tombstones call delete(sources, domain) and overrides replace the entry,
// keeping sources exactly in sync with byHost.
func (s *Set) Len() int { return len(s.sources) }

// Sources returns a map from domain key to the directory that contributed it.
// Used by config doctor to report layer provenance.
func (s *Set) Sources() map[string]string {
	out := make(map[string]string, len(s.sources))
	for k, v := range s.sources {
		out[k] = v
	}
	return out
}

// Match returns the effective rule for rawURL, or nil when no rule matches.
// Resolution: path-specific rules (with path_regex) are tried first in
// precedence order; catch-all rules (no path_regex) are tried second. This
// ensures a same-host catch-all never shadows a more-specific path rule
// regardless of file load order.
func (s *Set) Match(rawURL string) *Rule {
	if rawURL == "" {
		return nil
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return nil
	}
	host := strings.ToLower(u.Hostname())

	candidates := s.byHost[host]
	for _, rule := range candidates {
		if rule.pathRe != nil && rule.pathRe.MatchString(u.Path) {
			return rule
		}
	}
	for _, rule := range candidates {
		if rule.pathRe == nil {
			return rule
		}
	}
	return nil
}

// Load reads *.yaml files from each directory in dirs and merges them into a
// single Set. dirs is ordered low→high precedence: the last element wins when
// the same domain key appears in multiple directories. Missing directories are
// skipped silently. Malformed YAML files are logged and skipped.
func Load(dirs []string) (*Set, error) {
	return loadDirs(dirs, nil)
}

// LoadStrict behaves like Load for lenientDirs, then applies strictDir at the
// highest precedence. Unlike lenient directories:
//   - a missing strictDir is an error, not a silent skip.
//   - malformed YAML files in strictDir surface as errors instead of being
//     logged and skipped.
func LoadStrict(lenientDirs []string, strictDir string) (*Set, error) {
	allDirs := append(lenientDirs, strictDir)
	return loadDirs(allDirs, map[string]bool{strictDir: true})
}

// loadDirs is the shared implementation for Load and LoadStrict. strict marks
// directories that should fail hard on missing-dir or bad-YAML errors.
func loadDirs(dirs []string, strict map[string]bool) (*Set, error) {
	set := &Set{
		byHost:  make(map[string][]*Rule),
		sources: make(map[string]string),
	}

	// masked tracks domains suppressed by a tombstone; a regular rule at the
	// same or higher layer can clear the mask.
	masked := make(map[string]bool)

	for _, dir := range dirs {
		isStrict := strict[dir]
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) && !isStrict {
				continue
			}
			return nil, fmt.Errorf("read rules dir %s: %w", dir, err)
		}

		// Separate tombstones from regular files.
		var tombstones, regular []os.DirEntry
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
				continue
			}
			if strings.HasPrefix(e.Name(), "_") {
				tombstones = append(tombstones, e)
			} else {
				regular = append(regular, e)
			}
		}

		// Apply tombstones first.
		for _, e := range tombstones {
			domain, err := tombstoneDomain(dir, e)
			if err != nil {
				if isStrict {
					return nil, fmt.Errorf("rules: malformed tombstone %s: %w", filepath.Join(dir, e.Name()), err)
				}
				log.Printf("rules: malformed tombstone %s: %v; falling back to filename", filepath.Join(dir, e.Name()), err)
				domain = tombstoneFallback(e)
			}
			if domain == "" {
				domain = tombstoneFallback(e)
			}
			if domain == "" {
				continue
			}
			// Remove all candidate rules for this domain and mark masked.
			for host, candidates := range set.byHost {
				filtered := candidates[:0]
				for _, r := range candidates {
					if r.Domain != domain {
						filtered = append(filtered, r)
					}
				}
				if len(filtered) == 0 {
					delete(set.byHost, host)
				} else {
					set.byHost[host] = filtered
				}
			}
			delete(set.sources, domain)
			masked[domain] = true
		}

		// Apply regular rules.
		for _, e := range regular {
			path := filepath.Join(dir, e.Name())
			rule, err := loadFile(path)
			if err != nil {
				if isStrict {
					return nil, fmt.Errorf("rules: load %s: %w", path, err)
				}
				log.Printf("rules: skipping %s: %v", path, err)
				continue
			}
			// A regular rule at this layer clears any earlier tombstone mask.
			if masked[rule.Domain] {
				delete(masked, rule.Domain)
			}
			// Remove any existing candidates for this domain from all host buckets
			// before registering the new rule. This ensures higher-precedence layers
			// completely replace lower-layer rules for the same domain, including
			// host aliases or path_regex constraints that the override removes.
			for host, candidates := range set.byHost {
				var filtered []*Rule
				for _, r := range candidates {
					if r.Domain != rule.Domain {
						filtered = append(filtered, r)
					}
				}
				if len(filtered) == 0 {
					delete(set.byHost, host)
				} else {
					set.byHost[host] = filtered
				}
			}
			// Prepend rule to each host's candidate slice so higher-precedence
			// rules (loaded from later directories) are checked first by Match.
			// Rules from the same directory are prepended in file order, so the
			// last file wins within a layer — consistent with prior behaviour.
			// (domain names are case-insensitive per RFC 4343)
			hosts := rule.Match.Hosts
			if len(hosts) == 0 {
				hosts = []string{rule.Domain}
			}
			for _, h := range hosts {
				host := strings.ToLower(h)
				set.byHost[host] = append([]*Rule{rule}, set.byHost[host]...)
			}
			set.sources[rule.Domain] = dir
			set.rules = append(set.rules, rule)
		}
	}
	return set, nil
}

// tombstoneFallback derives a domain from the tombstone filename by stripping
// the leading _ and trailing .yaml suffix.
func tombstoneFallback(e os.DirEntry) string {
	base := strings.TrimSuffix(strings.TrimPrefix(e.Name(), "_"), ".yaml")
	return strings.ToLower(base)
}

// tombstoneDomain resolves the domain a tombstone file suppresses.
// Returns (domain, nil) when the YAML body contains a valid domain: field.
// Returns ("", nil) when the file is empty or has no domain: field (caller
// should fall back to tombstoneFallback).
// Returns ("", err) when the YAML is malformed (caller decides how to handle).
func tombstoneDomain(dir string, e os.DirEntry) (string, error) {
	path := filepath.Join(dir, e.Name())
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err // read failure: caller decides strict vs lenient
	}
	if len(data) == 0 {
		return "", nil // empty file: use filename fallback
	}
	var stub struct {
		Domain string `yaml:"domain"`
	}
	if yerr := yaml.Unmarshal(data, &stub); yerr != nil {
		return "", yerr // parse failure: caller decides strict vs lenient
	}
	if stub.Domain == "" {
		return "", nil // no domain field: use filename fallback
	}
	return strings.ToLower(stub.Domain), nil
}

// validateHTMLSpec checks that all html.keep and html.strip entries are valid
// CSS selectors. A malformed selector is accepted by YAML and goquery but
// panics or returns wrong results at clean time; rejecting it at load time
// mirrors the existing regex validation for Markdown patterns.
func validateHTMLSpec(spec HTMLSpec) error {
	for _, sel := range spec.Keep {
		if _, err := cascadia.ParseGroup(sel); err != nil {
			return fmt.Errorf("invalid html.keep selector %q: %w", sel, err)
		}
	}
	for _, sel := range spec.Strip {
		if _, err := cascadia.ParseGroup(sel); err != nil {
			return fmt.Errorf("invalid html.strip selector %q: %w", sel, err)
		}
	}
	return nil
}

// validateMarkdownSpec checks that all strip_lines and strip_blocks patterns in
// spec are non-empty valid regular expressions. Empty patterns compile to
// regexp("") which matches every line and would silently strip all content.
func validateMarkdownSpec(spec MarkdownSpec) error {
	for _, pat := range spec.StripLines {
		if pat == "" {
			return fmt.Errorf("strip_lines contains an empty pattern")
		}
		if _, err := regexp.Compile(pat); err != nil {
			return fmt.Errorf("invalid strip_lines pattern %q: %w", pat, err)
		}
	}
	for _, b := range spec.StripBlocks {
		if b.Between[0] == "" {
			return fmt.Errorf("strip_blocks entry has empty start pattern")
		}
		if b.Between[1] == "" {
			return fmt.Errorf("strip_blocks entry has empty end pattern")
		}
		if _, err := regexp.Compile(b.Between[0]); err != nil {
			return fmt.Errorf("invalid strip_blocks start pattern %q: %w", b.Between[0], err)
		}
		if _, err := regexp.Compile(b.Between[1]); err != nil {
			return fmt.Errorf("invalid strip_blocks end pattern %q: %w", b.Between[1], err)
		}
	}
	return nil
}

// loadFile parses a single YAML rule file and compiles path_regex if set.
// It also validates all Markdown regex patterns so callers get a load-time
// error rather than a silent runtime skip for broken transforms.
func loadFile(path string) (*Rule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rule Rule
	if err := yaml.Unmarshal(data, &rule); err != nil {
		return nil, err
	}
	if rule.Domain == "" {
		return nil, fmt.Errorf("missing domain field")
	}
	rule.Domain = strings.ToLower(rule.Domain)
	if rule.Match.PathRegex != "" {
		re, err := regexp.Compile(rule.Match.PathRegex)
		if err != nil {
			return nil, fmt.Errorf("invalid path_regex %q: %w", rule.Match.PathRegex, err)
		}
		rule.pathRe = re
	}
	if err := validateHTMLSpec(rule.HTML); err != nil {
		return nil, err
	}
	if err := validateMarkdownSpec(rule.MarkdownPost); err != nil {
		return nil, fmt.Errorf("markdown_post: %w", err)
	}
	if err := validateMarkdownSpec(rule.MarkdownOnly); err != nil {
		return nil, fmt.Errorf("markdown_only: %w", err)
	}
	return &rule, nil
}
