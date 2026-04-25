package feed

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
	"text/template"
	"time"

	"github.com/user/podcast-creator/internal/episode"
)

// Config holds the feed-level metadata for the RSS channel.
type Config struct {
	Title       string
	Description string
	Author      string
	Email       string
	Language    string
	BaseURL     string
	ImageURL    string
}

const rssTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
  <channel>
    <title>{{xmlEscape .Config.Title}}</title>
    <description>{{xmlEscape .Config.Description}}</description>
    <language>{{xmlEscape .Config.Language}}</language>
    <link>{{xmlEscape .Config.BaseURL}}</link>
    <itunes:author>{{xmlEscape .Config.Author}}</itunes:author>
    <itunes:owner>
      <itunes:name>{{xmlEscape .Config.Author}}</itunes:name>
      <itunes:email>{{xmlEscape .Config.Email}}</itunes:email>
    </itunes:owner>
    <itunes:image href="{{xmlEscape .Config.ImageURL}}"/>{{range .Episodes}}
    <item>
      <title>{{xmlEscape .Title}}</title>
      <description>{{xmlEscape .Description}}</description>
      <pubDate>{{formatDate .PublishedAt}}</pubDate>
      <enclosure url="{{xmlEscape (episodeURL $.Config.BaseURL .Slug)}}" length="{{.FileSizeBytes}}" type="audio/mpeg"/>
      <itunes:duration>{{formatDuration .DurationSeconds}}</itunes:duration>
      <guid>{{xmlEscape (episodeURL $.Config.BaseURL .Slug)}}</guid>
    </item>{{end}}
  </channel>
</rss>`

func xmlEscape(s string) string {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		panic(fmt.Sprintf("xmlEscape: %v", err))
	}
	return b.String()
}

func episodeURL(baseURL, slug string) string {
	return baseURL + "/" + slug + ".mp3"
}

func formatDuration(seconds int) string {
	h := seconds / 3600
	m := (seconds % 3600) / 60
	s := seconds % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func formatDate(t time.Time) string {
	return t.UTC().Format("Mon, 02 Jan 2006 15:04:05 +0000")
}

// Build generates an RSS 2.0 feed XML string for the given config and episodes.
func Build(cfg Config, episodes []episode.Meta) (string, error) {
	funcMap := template.FuncMap{
		"formatDate":     formatDate,
		"formatDuration": formatDuration,
		"xmlEscape":      xmlEscape,
		"episodeURL":     episodeURL,
	}
	tmpl, err := template.New("rss").Funcs(funcMap).Parse(rssTemplate)
	if err != nil {
		return "", fmt.Errorf("parse template: %w", err)
	}

	data := struct {
		Config   Config
		Episodes []episode.Meta
	}{cfg, episodes}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("execute template: %w", err)
	}
	return buf.String(), nil
}
