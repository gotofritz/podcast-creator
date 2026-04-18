// Package markdown handles extraction and cleaning of Joplin note bodies
// into plain speakable text suitable for TTS.
package markdown

// Article holds the extracted content from a Joplin note body.
type Article struct {
	Title       string
	Description string // from frontmatter, or first 2-3 sentences
	Body        string // cleaned plain text, capped at 4000 words
}

// SpeakableText returns the full text to pass to TTS, including the spoken intro.
func (a *Article) SpeakableText() string {
	intro := "The following article is titled " + a.Title + ". "
	return intro + a.Body
}
