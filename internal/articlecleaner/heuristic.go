package articlecleaner

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/PuerkitoBio/goquery"
	"github.com/user/podcast-creator/internal/articlecleaner/rules"
)

// HeuristicCleaner implements ArticleCleaner using per-domain YAML rules.
type HeuristicCleaner struct {
	ruleSet *rules.Set
}

// NewHeuristicCleaner constructs a HeuristicCleaner backed by the given rule set.
func NewHeuristicCleaner(set *rules.Set) ArticleCleaner {
	return &HeuristicCleaner{ruleSet: set}
}

// NeedsHTML implements HTMLNeedChecker. Returns true when sourceURL matches a
// rule that requires HTML input. Returns false for pure markdown_only rules
// (no html or markdown_post sections) so callers skip the fetch entirely.
func (h *HeuristicCleaner) NeedsHTML(sourceURL string) bool {
	if sourceURL == "" {
		return false
	}
	rule := h.ruleSet.Match(sourceURL)
	return rule != nil && !rule.IsMarkdownOnly()
}

// Clean implements ArticleCleaner.
func (h *HeuristicCleaner) Clean(_ context.Context, in Input) (Result, error) {
	start := time.Now()

	if in.SourceURL == "" {
		return Result{
			Output:        in.LiveBody,
			Path:          PathPassthrough,
			UsedFallback:  true,
			FailureReason: "no_source_url",
			Duration:      time.Since(start),
		}, nil
	}

	rule := h.ruleSet.Match(in.SourceURL)

	if in.HTML != "" && rule != nil && !rule.IsMarkdownOnly() {
		result, err := h.cleanHTML(in, rule, start)
		return result, err
	}

	// No HTML and no rule: passthrough.
	if rule == nil {
		log.Printf("articlecleaner: no rule for %s; skipping", in.SourceURL)
		return Result{
			Output:        in.LiveBody,
			Path:          PathPassthrough,
			UsedFallback:  true,
			FailureReason: "no_rule",
			Duration:      time.Since(start),
		}, nil
	}

	// No HTML but rule found and Markdown available: markdown-only path.
	if in.Markdown != "" {
		output := strings.TrimSpace(applyMarkdownSpec(in.Markdown, rule.MarkdownOnly))
		switch {
		case output == "":
			log.Printf("articlecleaner: empty output after markdown-only cleaning %s; falling back", in.SourceURL)
			return Result{
				Output:        in.LiveBody,
				Path:          PathPassthrough,
				UsedFallback:  true,
				FailureReason: "empty_output",
				RuleApplied:   rule.Domain,
				Duration:      time.Since(start),
			}, nil
		case output == strings.TrimSpace(in.Markdown):
			// Transforms were a no-op: nothing changed. Do not tag as cleaned so
			// a future run with fresh HTML can still process this note.
			return Result{
				Output:        in.LiveBody,
				Path:          PathPassthrough,
				UsedFallback:  true,
				FailureReason: "no_change",
				RuleApplied:   rule.Domain,
				Duration:      time.Since(start),
			}, nil
		}
		return Result{
			Output:      output,
			Path:        PathMarkdownOnly,
			RuleApplied: rule.Domain,
			Duration:    time.Since(start),
		}, nil
	}

	// Rule matched but no content (HTML empty, Markdown empty).
	log.Printf("articlecleaner: rule %q matched %s but no HTML or Markdown available", rule.Domain, in.SourceURL)
	return Result{
		Output:        in.LiveBody,
		Path:          PathPassthrough,
		UsedFallback:  true,
		FailureReason: "no_content",
		RuleApplied:   rule.Domain,
		Duration:      time.Since(start),
	}, nil
}

// cleanHTML runs the HTML keep/strip → HTML→Markdown → markdown_post pipeline.
func (h *HeuristicCleaner) cleanHTML(in Input, rule *rules.Rule, start time.Time) (Result, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(in.HTML))
	if err != nil {
		return Result{}, fmt.Errorf("parse HTML: %w", err)
	}

	// Apply html.keep: identify the root element to keep.
	// When keep is non-empty, scan for first matching selector; failure is an
	// explicit error (not a fallback). When keep is empty, use the whole body.
	var root *goquery.Selection
	if len(rule.HTML.Keep) > 0 {
		for _, sel := range rule.HTML.Keep {
			if s := doc.Find(sel); s.Length() > 0 {
				root = s.First()
				break
			}
		}
		if root == nil {
			log.Printf("articlecleaner: keep selectors %v matched nothing on %s", rule.HTML.Keep, in.SourceURL)
			return Result{
				Output:        in.LiveBody,
				Path:          PathPassthrough,
				UsedFallback:  true,
				FailureReason: "keep_no_match",
				RuleApplied:   rule.Domain,
				Duration:      time.Since(start),
			}, nil
		}
	} else {
		root = doc.Find("body")
	}

	// Apply html.strip selectors within the kept root.
	for _, sel := range rule.HTML.Strip {
		root.Find(sel).Remove()
	}

	// Get HTML of the kept root and convert to Markdown.
	htmlStr, htmlErr := renderSelection(root, len(rule.HTML.Keep) > 0)
	if htmlErr != nil {
		return Result{}, fmt.Errorf("render HTML: %w", htmlErr)
	}
	markdown, mdErr := htmltomarkdown.ConvertString(htmlStr)
	if mdErr != nil {
		return Result{}, fmt.Errorf("html-to-markdown: %w", mdErr)
	}

	// Apply markdown_post rules.
	output := strings.TrimSpace(applyMarkdownSpec(markdown, rule.MarkdownPost))
	if output == "" {
		log.Printf("articlecleaner: empty output after cleaning %s; falling back", in.SourceURL)
		return Result{
			Output:        in.LiveBody,
			Path:          PathPassthrough,
			UsedFallback:  true,
			FailureReason: "empty_output",
			RuleApplied:   rule.Domain,
			Duration:      time.Since(start),
		}, nil
	}

	return Result{
		Output:      output,
		Path:        PathHTML,
		RuleApplied: rule.Domain,
		Duration:    time.Since(start),
	}, nil
}

// applyMarkdownSpec applies strip_lines and strip_blocks to the input markdown.
func applyMarkdownSpec(input string, spec rules.MarkdownSpec) string {
	// Compile strip_lines patterns.
	linePatterns := make([]*regexp.Regexp, 0, len(spec.StripLines))
	for _, pat := range spec.StripLines {
		if re, err := regexp.Compile(pat); err == nil {
			linePatterns = append(linePatterns, re)
		} else {
			log.Printf("articlecleaner: invalid strip_lines pattern %q: %v", pat, err)
		}
	}

	lines := strings.Split(input, "\n")
	var out []string

	// Compile strip_blocks patterns.
	type blockRange struct {
		start *regexp.Regexp
		end   *regexp.Regexp
	}
	blocks := make([]blockRange, 0, len(spec.StripBlocks))
	for _, b := range spec.StripBlocks {
		startRe, err1 := regexp.Compile(b.Between[0])
		endRe, err2 := regexp.Compile(b.Between[1])
		if err1 != nil || err2 != nil {
			log.Printf("articlecleaner: invalid strip_blocks pattern: %v %v", err1, err2)
			continue
		}
		blocks = append(blocks, blockRange{start: startRe, end: endRe})
	}

	inBlock := false
	var blockEnd *regexp.Regexp
	for _, line := range lines {
		// Check if we're entering a strip block.
		if !inBlock {
			for _, b := range blocks {
				if b.start.MatchString(line) {
					inBlock = true
					blockEnd = b.end
					break
				}
			}
			if inBlock {
				continue // skip the start anchor line itself
			}
		} else {
			// Check if we've hit the end anchor (non-inclusive).
			if blockEnd.MatchString(line) {
				inBlock = false
				// Fall through to process this line normally.
			} else {
				continue // still inside block; skip
			}
		}

		// Apply strip_lines patterns.
		skip := false
		for _, re := range linePatterns {
			if re.MatchString(line) {
				skip = true
				break
			}
		}
		if !skip {
			out = append(out, line)
		}
	}

	var buf bytes.Buffer
	buf.WriteString(strings.Join(out, "\n"))
	return buf.String()
}

// renderSelection returns the HTML string for sel.
// When outerHTML is true it includes the element's own tag; otherwise just inner HTML.
func renderSelection(sel *goquery.Selection, outerHTML bool) (string, error) {
	if outerHTML {
		return goquery.OuterHtml(sel)
	}
	return sel.Html()
}
