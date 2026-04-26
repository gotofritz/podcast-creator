# Joplin Podcast CLI — TDD Implementation Plan
_Created: 2026-04-19_

---

## Approach

Red → Green → Refactor for each cycle.
Write the test. Run it. Watch it fail. Write the minimum code to pass. Clean up only if needed.

Each cycle is small enough to complete in one sitting.
Cycles are ordered by dependency: pure logic first, I/O last, commands last of all.

---

## Cycle 1 — Markdown: strip frontmatter

**Package:** `internal/markdown`

**Red — write this test in `internal/markdown/strip_test.go`:**
```go
func TestStripFrontmatter(t *testing.T) {
    input := "---\ntitle: Foo\n---\n\n# Real content\n\nSome text."
    got := StripFrontmatter(input)
    want := "# Real content\n\nSome text."
    if got != want {
        t.Errorf("got %q, want %q", got, want)
    }
}

func TestStripFrontmatter_NonePresent(t *testing.T) {
    input := "# No frontmatter\n\nJust text."
    got := StripFrontmatter(input)
    if got != input {
        t.Errorf("should be unchanged, got %q", got)
    }
}
```

**Green:** Add `StripFrontmatter(s string) string` to a new file `internal/markdown/strip.go`.
Trim leading `---\n…\n---\n` with a simple strings scan; return the remainder.

---

## Cycle 2 — Markdown: extract title

**Red — add to `internal/markdown/strip_test.go`:**
```go
func TestExtractTitle_FromHeading(t *testing.T) {
    body := "# Why Rust Wins\n\nSome text."
    title, rest := ExtractTitle(body)
    if title != "Why Rust Wins" { t.Errorf("title: got %q", title) }
    if rest != "Some text."    { t.Errorf("rest: got %q", rest) }
}

func TestExtractTitle_None(t *testing.T) {
    body := "No heading here."
    title, rest := ExtractTitle(body)
    if title != ""      { t.Errorf("expected empty title") }
    if rest != body     { t.Errorf("rest should be unchanged") }
}
```

**Green:** Add `ExtractTitle(s string) (title, rest string)`.
Split on newlines; if the first non-blank line starts with `# `, strip the prefix, return remainder joined.

---

## Cycle 3 — Markdown: extract description

**Red:**
```go
func TestExtractDescription(t *testing.T) {
    body := "First sentence. Second sentence. Third sentence. Fourth sentence."
    desc := ExtractDescription(body)
    // must be ≤300 chars and end on a sentence boundary
    if len(desc) > 300 { t.Errorf("too long: %d chars", len(desc)) }
    if !strings.HasSuffix(desc, ".") { t.Errorf("must end with period") }
}

func TestExtractDescription_Short(t *testing.T) {
    body := "Short."
    if ExtractDescription(body) != "Short." { t.Fail() }
}
```

**Green:** Add `ExtractDescription(s string) string`.
Split on `. `, accumulate sentences until adding the next would exceed 300 chars, stop at 3 sentences max.

---

## Cycle 4 — Markdown: strip markdown syntax

**Red:**
```go
func TestStripMarkdown(t *testing.T) {
    cases := []struct{ in, want string }{
        {"[link](http://x.com)", "link"},
        {"![img](http://x.com/a.png)", ""},
        {"`code`", "code"},
        {"```\nblock\n```", ""},
        {"| col | col |\n|-----|-----|\n| a   | b   |", ""},
        {"**bold**", "bold"},
        {"_italic_", "italic"},
    }
    for _, c := range cases {
        got := StripMarkdown(c.in)
        if strings.TrimSpace(got) != c.want {
            t.Errorf("in=%q: got %q, want %q", c.in, got, c.want)
        }
    }
}
```

**Green:** Add `StripMarkdown(s string) string`.
Apply regex replacements in order: fenced code blocks, inline code, images, links (keep text), tables (whole lines), bold/italic markers.

---

## Cycle 5 — Markdown: word cap

**Red:**
```go
func TestCapWords(t *testing.T) {
    words := strings.Repeat("word ", 5000)
    got := CapWords(words, 4000)
    count := len(strings.Fields(got))
    if count != 4000 { t.Errorf("got %d words", count) }
}

func TestCapWords_UnderLimit(t *testing.T) {
    s := "only three words"
    if CapWords(s, 4000) != s { t.Fail() }
}
```

**Green:** Add `CapWords(s string, max int) string`. `strings.Fields` → slice → rejoin.

---

## Cycle 6 — Markdown: Parse pipeline (integration)

**Red — `internal/markdown/parse_test.go`:**
```go
func TestParse(t *testing.T) {
    raw := "---\ntitle: Foo\ndescription: From frontmatter.\n---\n\n# Real Title\n\nFirst sentence. Second sentence.\n\n[a link](http://x.com) and `code`."
    art, err := Parse(raw)
    if err != nil { t.Fatal(err) }
    if art.Title != "Real Title"          { t.Errorf("title: %q", art.Title) }
    if art.Description == ""              { t.Error("description empty") }
    if strings.Contains(art.Body, "[")    { t.Error("link syntax not stripped") }
    if strings.Contains(art.Body, "`")    { t.Error("code syntax not stripped") }
}
```

**Green:** Add `Parse(raw string) (*Article, error)` in `internal/markdown/parse.go`.
Compose the functions from Cycles 1–5 in pipeline order (per spec).

---

## Cycle 7 — Markdown: SpeakableText

**Red — `internal/markdown/article_test.go`:**
```go
func TestSpeakableText(t *testing.T) {
    a := &Article{Title: "Rust Wins", Body: "Some body text."}
    got := a.SpeakableText()
    if !strings.HasPrefix(got, "The following article is titled Rust Wins. ") {
        t.Errorf("wrong intro: %q", got)
    }
    if !strings.Contains(got, "Some body text.") {
        t.Errorf("body missing")
    }
}
```

**Green:** The stub in `article.go` already passes this — run the test to confirm green from the start.

---

## Cycle 8 — Joplin HTTP client: SearchNotes

**Package:** `internal/joplin`

**Red — `internal/joplin/http_client_test.go`:**
```go
func TestSearchNotes_ReturnsNotes(t *testing.T) {
    srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if r.URL.Path != "/notes" { http.NotFound(w, r); return }
        json.NewEncoder(w).Encode(map[string]any{
            "items": []map[string]any{
                {"id": "abc", "title": "Article One", "user_created_time": 1700000000000},
            },
            "has_more": false,
        })
    }))
    defer srv.Close()

    c := NewHTTPClient(srv.URL, "token", "podcast:queued", "podcast:published")
    notes, err := c.SearchNotes(context.Background(), 10)
    if err != nil   { t.Fatal(err) }
    if len(notes) != 1 { t.Fatalf("want 1 note, got %d", len(notes)) }
    if notes[0].ID != "abc" { t.Errorf("wrong id") }
}
```

**Green:** Create `internal/joplin/http_client.go` with struct `HTTPClient` and `NewHTTPClient`.
Implement `SearchNotes`: GET `/notes?order_by=user_created_time&order_dir=DESC&limit=N&token=…`,
decode response `{items: [], has_more: bool}`.

---

## Cycle 9 — Joplin HTTP client: GetNoteBody

**Red:**
```go
func TestGetNoteBody(t *testing.T) {
    srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        json.NewEncoder(w).Encode(map[string]any{"id": "abc", "body": "# Hello\n\nWorld."})
    }))
    defer srv.Close()

    c := NewHTTPClient(srv.URL, "token", "", "")
    body, err := c.GetNoteBody(context.Background(), "abc")
    if err != nil  { t.Fatal(err) }
    if body != "# Hello\n\nWorld." { t.Errorf("got %q", body) }
}
```

**Green:** Add `GetNoteBody` to `HTTPClient`: GET `/notes/{id}?fields=id,body&token=…`, return `.Body`.

---

## Cycle 10 — Joplin HTTP client: AddTag

**Red:**
```go
func TestAddTag_CreatesAndApplies(t *testing.T) {
    var gotMethod, gotPath string
    srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        gotMethod = r.Method
        gotPath   = r.URL.Path
        switch {
        case r.Method == "GET" && r.URL.Path == "/tags":
            json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false})
        case r.Method == "POST" && r.URL.Path == "/tags":
            json.NewEncoder(w).Encode(map[string]any{"id": "tag1"})
        case r.Method == "POST":
            w.WriteHeader(http.StatusOK)
        }
    }))
    defer srv.Close()

    c := NewHTTPClient(srv.URL, "token", "", "")
    err := c.AddTag(context.Background(), "note1", "podcast:queued")
    if err != nil { t.Fatal(err) }
}
```

**Green:** Add `AddTag` to `HTTPClient`.
GET `/tags` to find existing tag → if absent POST `/tags` to create → POST `/tags/{tagID}/notes` to link.

---

## Cycle 11 — Episode meta.yaml: write and read

**Package:** `internal/episode`  _(new package)_

**Red — `internal/episode/meta_test.go`:**
```go
func TestWriteAndReadMeta(t *testing.T) {
    dir := t.TempDir()
    m := &Meta{
        Title:           "Rust Wins",
        Slug:            "rust-wins",
        JoplinID:        "abc123",
        SourceURL:       "https://example.com",
        PublishedAt:     time.Date(2026, 2, 28, 9, 0, 0, 0, time.UTC),
        DurationSeconds: 342,
        FileSizeBytes:   5482340,
        Description:     "First sentence.",
    }
    if err := m.WriteTo(dir); err != nil { t.Fatal(err) }

    got, err := ReadMeta(filepath.Join(dir, "rust-wins.meta.yaml"))
    if err != nil               { t.Fatal(err) }
    if got.Title != m.Title     { t.Errorf("title mismatch") }
    if got.DurationSeconds != m.DurationSeconds { t.Errorf("duration mismatch") }
}
```

**Green:** Create `internal/episode/meta.go`.
`Meta` struct tagged with `yaml:`. `WriteTo(dir)` marshals to `<dir>/<slug>.meta.yaml`.
`ReadMeta(path)` unmarshals. Add `gopkg.in/yaml.v3` to go.mod.

---

## Cycle 12 — Episode: slug generation

**Red:**
```go
func TestSlugify(t *testing.T) {
    cases := []struct{ in, want string }{
        {"Why Rust is eating C++'s lunch", "why-rust-is-eating-cpps-lunch"},
        {"  Spaces  & symbols!! ", "spaces-symbols"},
        {"Already-fine", "already-fine"},
    }
    for _, c := range cases {
        if got := Slugify(c.in); got != c.want {
            t.Errorf("%q → %q, want %q", c.in, got, c.want)
        }
    }
}
```

**Green:** Add `Slugify(s string) string` in `internal/episode/slug.go`.
Lowercase → replace non-alphanumeric runs with `-` → trim leading/trailing `-`.

---

## Cycle 13 — TTS: SayProvider

**Package:** `internal/tts`

This shells out to `say` and `ffmpeg`, so tests use a fake executor rather than the real binaries.

**Red — `internal/tts/say_test.go`:**
```go
func TestSayProvider_CallsCorrectCommands(t *testing.T) {
    var cmds [][]string
    exec := func(name string, args ...string) *exec.Cmd {
        cmds = append(cmds, append([]string{name}, args...))
        return exec.Command("true") // no-op
    }

    p := &SayProvider{Voice: "Ava", Rate: 175, execCmd: exec}
    err := p.Synthesise(context.Background(), "Hello world.", "/tmp/out.mp3")
    if err != nil { t.Fatal(err) }

    if len(cmds) != 2 { t.Fatalf("expected 2 commands, got %d", len(cmds)) }
    if cmds[0][0] != "say" { t.Errorf("first command should be say") }
    if cmds[1][0] != "ffmpeg" { t.Errorf("second command should be ffmpeg") }
}
```

**Green:** Create `internal/tts/say.go` with `SayProvider` struct.
Fields: `Voice`, `Rate`, `execCmd` (injectable, defaults to `exec.Command`).
`Synthesise`: run `say -v Voice -r Rate -o tmp.aiff text`, then `ffmpeg -i tmp.aiff -codec:a libmp3lame outPath`, clean up AIFF.

---

## Cycle 14 — Feed builder: RSS 2.0

**Package:** `internal/feed`  _(new package)_

**Red — `internal/feed/build_test.go`:**
```go
func TestBuild_ValidRSS(t *testing.T) {
    cfg := Config{
        Title:       "My Podcast",
        Description: "Test feed",
        Author:      "Alice",
        Email:       "alice@example.com",
        Language:    "en",
        BaseURL:     "https://alice.github.io/podcast",
        ImageURL:    "https://alice.github.io/podcast/artwork.png",
    }
    episodes := []episode.Meta{
        {
            Title:           "Ep 1",
            Slug:            "ep-1",
            PublishedAt:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
            DurationSeconds: 300,
            FileSizeBytes:   1000000,
            Description:     "First episode.",
        },
    }
    xml, err := Build(cfg, episodes)
    if err != nil { t.Fatal(err) }

    if !strings.Contains(xml, "<rss") { t.Error("missing <rss>") }
    if !strings.Contains(xml, "My Podcast") { t.Error("missing title") }
    if !strings.Contains(xml, "ep-1.mp3") { t.Error("missing episode URL") }
    if !strings.Contains(xml, "<itunes:duration>") { t.Error("missing itunes duration") }
}
```

**Green:** Create `internal/feed/build.go`.
Use `encoding/xml` to build RSS 2.0 with iTunes namespace.
`<channel>` contains feed-level fields; one `<item>` per episode with `<enclosure>`, `<itunes:duration>`, `<pubDate>`.

---

## Cycle 15 — Feed builder: scan output dir

**Red:**
```go
func TestScanMetas(t *testing.T) {
    dir := t.TempDir()
    m := episode.Meta{Title: "T", Slug: "t", PublishedAt: time.Now()}
    m.WriteTo(dir)
    ioutil.WriteFile(filepath.Join(dir, "t.mp3"), []byte("fake"), 0644)

    metas, err := ScanMetas(dir)
    if err != nil      { t.Fatal(err) }
    if len(metas) != 1 { t.Fatalf("want 1, got %d", len(metas)) }
}
```

**Green:** Add `ScanMetas(dir string) ([]episode.Meta, error)` in `internal/feed/scan.go`.
Glob `*.meta.yaml`, read each, return slice sorted by `PublishedAt` descending.

---

## ~~Cycle 16 — Git: publish shell-out~~

**Package:** `internal/git`  _(new package)_

**Red — `internal/git/publish_test.go`:**
```go
func TestPublish_RunsGitCommands(t *testing.T) {
    var ran []string
    fakeRun := func(dir, name string, args ...string) error {
        ran = append(ran, name+" "+strings.Join(args, " "))
        return nil
    }

    err := Publish("/fake/output", "podcast: publish 2026-04-19", fakeRun)
    if err != nil { t.Fatal(err) }

    if len(ran) != 3 { t.Fatalf("expected 3 git commands, got %v", ran) }
    if !strings.Contains(ran[0], "add") { t.Error("missing git add") }
    if !strings.Contains(ran[1], "commit") { t.Error("missing git commit") }
    if !strings.Contains(ran[2], "push") { t.Error("missing git push") }
}
```

**Green:** Create `internal/git/publish.go`.
`Publish(dir, msg string, run runFunc)` runs `git add .`, `git commit -m msg`, `git push` each via `run`.
Default `run` uses `exec.Command` with `Dir` set.

---

## ~~Cycle 17 — `podcast list` command~~

**Package:** `cmd`

**Red — `cmd/list_test.go`:**
```go
func TestListCmd_PrintsEpisodes(t *testing.T) {
    dir := t.TempDir()
    m := episode.Meta{Title: "Rust Wins", Slug: "rust-wins",
        DurationSeconds: 300, FileSizeBytes: 1024,
        PublishedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
    m.WriteTo(dir)

    var buf bytes.Buffer
    err := runList(dir, &buf)
    if err != nil { t.Fatal(err) }
    if !strings.Contains(buf.String(), "Rust Wins") { t.Error("title missing") }
}
```

**Green:** Add `cmd/list.go`. Extract the core logic into `runList(outputDir string, w io.Writer) error` so it's testable.
Cobra command calls `runList(viper.GetString("output.dir"), os.Stdout)`.

---

## ~~Cycle 18 — `podcast feed` command~~

**Red — `cmd/feed_test.go`:**
```go
func TestFeedCmd_WritesFeedXML(t *testing.T) {
    dir := t.TempDir()
    m := episode.Meta{Title: "Ep 1", Slug: "ep-1",
        PublishedAt: time.Now(), DurationSeconds: 60, FileSizeBytes: 500}
    m.WriteTo(dir)

    cfg := feed.Config{Title: "Pod", BaseURL: "https://example.com"}
    err := runFeed(dir, cfg)
    if err != nil { t.Fatal(err) }

    data, _ := os.ReadFile(filepath.Join(dir, "feed.xml"))
    if !strings.Contains(string(data), "<rss") { t.Error("invalid feed.xml") }
}
```

**Green:** Add `cmd/feed.go`. Extract `runFeed(outputDir string, cfg feed.Config) error`.
Calls `feed.ScanMetas` → `feed.Build` → writes `output/feed.xml`.

---

## ~~Cycle 19 — `podcast generate` command~~

**Red — `cmd/generate_test.go`:**
```go
func TestGenerateCmd_WritesMeta(t *testing.T) {
    dir := t.TempDir()

    fakeJoplin := &fakeClient{notes: []joplin.Note{
        {ID: "n1", Title: "Rust Wins", Body: "# Rust Wins\n\nGreat article."},
    }}
    fakeTTS := &fakeTTS{}

    err := runGenerate(context.Background(), fakeJoplin, fakeTTS, dir)
    if err != nil { t.Fatal(err) }

    metas, _ := feed.ScanMetas(dir)
    if len(metas) != 1 { t.Fatalf("expected 1 meta, got %d", len(metas)) }
    if metas[0].Title != "Rust Wins" { t.Errorf("title: %q", metas[0].Title) }
}
```

Define `fakeClient` and `fakeTTS` as test-local types implementing `joplin.Client` and `tts.Provider`.

**Green:** Add `cmd/generate.go`. Extract `runGenerate(ctx, client, provider, outputDir)`.
For each note from `SearchNotes`: parse markdown → `SpeakableText()` → `Synthesise()` → write meta → `AddTag(published)`.

---

## ~~Cycle 20 — `podcast archive` command~~

**Red — `cmd/archive_test.go`:**
```go
func TestArchiveCmd_RemovesOldEpisodes(t *testing.T) {
    dir := t.TempDir()
    old := episode.Meta{Slug: "old-ep",
        PublishedAt: time.Now().Add(-100 * 24 * time.Hour)}
    old.WriteTo(dir)
    os.WriteFile(filepath.Join(dir, "old-ep.mp3"), make([]byte, 1000), 0644)

    err := runArchive(dir, ArchiveOptions{OlderThan: 90 * 24 * time.Hour, DryRun: false})
    if err != nil { t.Fatal(err) }

    if _, err := os.Stat(filepath.Join(dir, "old-ep.mp3")); !errors.Is(err, os.ErrNotExist) {
        t.Error("mp3 should be removed")
    }
}

func TestArchiveCmd_DryRunKeepsFiles(t *testing.T) { … }
```

**Green:** Add `cmd/archive.go`. Extract `runArchive(outputDir string, opts ArchiveOptions) error`.
`ArchiveOptions` holds `OlderThan time.Duration`, `MaxSize int64`, `Slug string`, `DryRun bool`.
Match metas against criteria, remove `.mp3` + `.meta.yaml` pairs unless `DryRun`.

---

## ~~Cycle 21 — `podcast select` command~~

~~This has the interactive key-binding UI; test via an injected reader.~~

**Red — `cmd/select_test.go`:**
```go
func TestSelectCmd_AddsTagOnA(t *testing.T) {
    fakeJoplin := &fakeClient{notes: []joplin.Note{
        {ID: "n1", Title: "Rust Wins"},
    }}
    input := strings.NewReader("a\n")

    err := runSelect(context.Background(), fakeJoplin, input, io.Discard)
    if err != nil { t.Fatal(err) }

    if !fakeJoplin.taggedQueued["n1"] { t.Error("note not tagged as queued") }
}

func TestSelectCmd_SkipsOnS(t *testing.T) { … }
func TestSelectCmd_QuitsOnQ(t *testing.T) { … }
```

**Green:** Add `cmd/select.go`. Extract `runSelect(ctx, client, in io.Reader, out io.Writer) error`.
~~Loop: print note summary, read one keystroke, dispatch `a/s/q`.~~

---

## ~~Cycle 22 — `podcast publish` command~~

**Red — `cmd/publish_test.go`:**
```go
func TestPublishCmd_RunsGit(t *testing.T) {
    var ran []string
    fakeRun := func(dir, name string, args ...string) error {
        ran = append(ran, strings.Join(append([]string{name}, args...), " "))
        return nil
    }
    err := runPublish("/fake/output", fakeRun)
    if err != nil { t.Fatal(err) }
    if len(ran) != 3 { t.Fatalf("got %v", ran) }
}
```

**Green:** Add `cmd/publish.go`. Thin wrapper over `git.Publish`; injects the run function for testing.

---

## ~~Cycle 23 — `podcast all` command~~

**Red — `cmd/all_test.go`:**
```go
func TestAllCmd_CallsGenerateFeedPublish(t *testing.T) {
    var called []string
    err := runAll(func(step string) error {
        called = append(called, step)
        return nil
    })
    if err != nil { t.Fatal(err) }
    if !slices.Equal(called, []string{"generate", "feed", "publish"}) {
        t.Errorf("wrong order: %v", called)
    }
}
```

**Green:** Add `cmd/all.go`. `runAll` accepts a step-runner func. Production code passes functions that call `runGenerate`, `runFeed`, `runPublish`.

---

## Summary Table

| Cycle | Package | New symbols | Dependency |
|-------|---------|-------------|------------|
| ~~1~~  | ~~markdown~~ | ~~`StripFrontmatter`~~ | ~~none~~ |
| ~~2~~  | ~~markdown~~ | ~~`ExtractTitle`~~ | ~~none~~ |
| ~~3~~  | ~~markdown~~ | ~~`ExtractDescription`~~ | ~~none~~ |
| ~~4~~  | ~~markdown~~ | ~~`StripMarkdown`~~ | ~~none~~ |
| ~~5~~  | ~~markdown~~ | ~~`CapWords`~~ | ~~none~~ |
| ~~6~~  | ~~markdown~~ | ~~`Parse`~~ | ~~1–5~~ |
| ~~7~~  | ~~markdown~~ | ~~`SpeakableText` test~~ | ~~6~~ |
| ~~8~~  | ~~joplin~~   | ~~`HTTPClient.SearchNotes`~~ | ~~none~~ |
| ~~9~~  | ~~joplin~~   | ~~`HTTPClient.GetNoteBody`~~ | ~~none~~ |
| ~~10~~ | ~~joplin~~   | ~~`HTTPClient.AddTag`~~ | ~~none~~ |
| ~~11~~ | ~~episode~~  | ~~`Meta`, `WriteTo`, `ReadMeta`~~ | ~~yaml.v3~~ |
| ~~12~~ | ~~episode~~  | ~~`Slugify`~~ | ~~none~~ |
| ~~13~~ | ~~tts~~      | ~~`SayProvider`~~ | ~~none~~ |
| ~~14~~ | ~~feed~~     | ~~`Build`~~ | ~~episode~~ |
| ~~15~~ | ~~feed~~     | ~~`ScanMetas`~~ | ~~episode~~ |
| ~~16~~ | ~~git~~      | ~~`Publish`~~ | ~~none~~ |
| ~~17~~ | ~~cmd~~      | ~~`podcast list`~~ | ~~episode, feed~~ |
| ~~18~~ | ~~cmd~~      | ~~`podcast feed`~~ | ~~feed~~ |
| ~~19~~ | ~~cmd~~      | ~~`podcast generate`~~ | ~~joplin, tts, markdown, episode~~ |
| ~~20~~ | ~~cmd~~      | ~~`podcast archive`~~ | ~~episode~~ |
| ~~21~~ | ~~cmd~~      | ~~`podcast select`~~ | ~~joplin~~ |
| ~~22~~ | ~~cmd~~      | ~~`podcast publish`~~ | ~~git~~ |
| ~~23~~ | ~~cmd~~      | ~~`podcast all`~~ | ~~19, 18, 22~~ |

Complete cycles 1–16 before any cmd work. Within each group the cycles are independent and can be done in parallel.
