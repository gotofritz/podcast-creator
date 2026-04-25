package feed

import (
	"bytes"
	"fmt"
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
    <title>{{.Config.Title}}</title>
    <description>{{.Config.Description}}</description>
    <language>{{.Config.Language}}</language>
    <link>{{.Config.BaseURL}}</link>
    <itunes:author>{{.Config.Author}}</itunes:author>
    <itunes:owner>
      <itunes:name>{{.Config.Author}}</itunes:name>
      <itunes:email>{{.Config.Email}}</itunes:email>
    </itunes:owner>
    <itunes:image href="{{.Config.ImageURL}}"/>{{range .Episodes}}
    <item>
      <title>{{.Title}}</title>
      <description>{{.Description}}</description>
      <pubDate>{{formatDate .PublishedAt}}</pubDate>
      <enclosure url="{{$.Config.BaseURL}}/{{.Slug}}.mp3" length="{{.FileSizeBytes}}" type="audio/mpeg"/>
      <itunes:duration>{{formatDuration .DurationSeconds}}</itunes:duration>
      <guid>{{$.Config.BaseURL}}/{{.Slug}}.mp3</guid>
    </item>{{end}}
  </channel>
</rss>`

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
