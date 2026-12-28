package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// @openspec full-run#all-goes-well
func TestAllCmd_CallsStepsInOrder(t *testing.T) {
	var called []string
	var taggedIDs []string

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) {
			called = append(called, "generate")
			return []string{"n1", "n2"}, nil, nil, nil
		},
		feed: func() (string, string, error) {
			called = append(called, "feed")
			return "", "", nil
		},
		publish: func() (bool, error) {
			called = append(called, "publish")
			return false, nil
		},
		tag: func(ids []string) error {
			called = append(called, "tag")
			taggedIDs = ids
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(called, []string{"generate", "feed", "publish", "tag"}) {
		t.Errorf("wrong order: %v", called)
	}
	if !slices.Equal(taggedIDs, []string{"n1", "n2"}) {
		t.Errorf("tag received wrong IDs: %v", taggedIDs)
	}
}

// @openspec full-run#feed-or-publishing-fails
func TestAllCmd_TagNotCalledOnFeedFailure(t *testing.T) {
	tagCalled := false

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) { return []string{"n1"}, nil, nil, nil },
		feed:           func() (string, string, error) { return "", "", errors.New("feed failed") },
		publish:        func() (bool, error) { return false, nil },
		tag: func(ids []string) error {
			tagCalled = true
			return nil
		},
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if tagCalled {
		t.Error("tag must not be called when feed fails — note would be lost from queue")
	}
}

// @openspec full-run#feed-or-publishing-fails
func TestAllCmd_TagNotCalledOnPublishFailure(t *testing.T) {
	tagCalled := false

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) { return []string{"n1"}, nil, nil, nil },
		feed:           func() (string, string, error) { return "", "", nil },
		publish:        func() (bool, error) { return false, errors.New("publish failed") },
		tag: func(ids []string) error {
			tagCalled = true
			return nil
		},
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if tagCalled {
		t.Error("tag must not be called when publish fails — note would be lost from queue")
	}
}

// @openspec full-run#generating-fails
func TestAllCmd_StopsOnGenerateError(t *testing.T) {
	var called []string

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) {
			called = append(called, "generate")
			return nil, nil, nil, errors.New("generate failed")
		},
		feed: func() (string, string, error) {
			called = append(called, "feed")
			return "", "", nil
		},
		publish: func() (bool, error) {
			called = append(called, "publish")
			return false, nil
		},
		tag: func(ids []string) error {
			called = append(called, "tag")
			return nil
		},
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if len(called) != 1 || called[0] != "generate" {
		t.Errorf("expected only generate to run, got %v", called)
	}
}

// @openspec full-run#feed-fails
//
// TestAllCmd_RollsBackFilesOnFeedFailure verifies that when feed fails after
// generation, the generated MP3 and meta files are removed so a rerun can
// synthesise the batch without tripping the existing-file conflict check.
func TestAllCmd_RollsBackFilesOnFeedFailure(t *testing.T) {
	dir := t.TempDir()
	mp3Path := filepath.Join(dir, "article-one.mp3")
	metaPath := filepath.Join(dir, "article-one.meta.yaml")

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) {
			_ = os.WriteFile(mp3Path, []byte("fake"), 0644)
			_ = os.WriteFile(metaPath, []byte("fake"), 0644)
			return []string{"n1"}, [][]string{{mp3Path, metaPath}}, nil, nil
		},
		feed:    func() (string, string, error) { return "", "", errors.New("feed failed") },
		publish: func() (bool, error) { return false, nil },
		tag:     func(ids []string) error { return nil },
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Errorf("expected files rolled back after feed failure, found: %v", names)
	}
}

// @openspec full-run#publishing-fails
//
// TestAllCmd_RollsBackFilesWhenPublishFailsBeforeCommit verifies that generated
// files are removed when publish fails before creating a local git commit (e.g.
// .git missing, git-add error). No local state has been created, so removal is
// safe and lets the batch be retried cleanly once the problem is fixed.
func TestAllCmd_RollsBackFilesWhenPublishFailsBeforeCommit(t *testing.T) {
	dir := t.TempDir()
	mp3Path := filepath.Join(dir, "article-two.mp3")
	metaPath := filepath.Join(dir, "article-two.meta.yaml")

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) {
			_ = os.WriteFile(mp3Path, []byte("fake"), 0644)
			_ = os.WriteFile(metaPath, []byte("fake"), 0644)
			return []string{"n1"}, [][]string{{mp3Path, metaPath}}, nil, nil
		},
		feed:    func() (string, string, error) { return "", "", nil },
		publish: func() (bool, error) { return false, errors.New("git not a repository") },
		tag:     func(ids []string) error { return nil },
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Errorf("expected files rolled back when publish fails before commit, found: %v", names)
	}
}

// @openspec full-run#push-fails
//
// TestAllCmd_PreservesFilesWhenPublishFailsAfterCommit verifies that generated
// files are NOT removed when publish fails after a local commit was created
// (e.g. git push fails). The files are already in the local history; deleting
// them would leave the repo dirty and make retries dangerous.
func TestAllCmd_PreservesFilesWhenPublishFailsAfterCommit(t *testing.T) {
	dir := t.TempDir()
	mp3Path := filepath.Join(dir, "article-three.mp3")
	metaPath := filepath.Join(dir, "article-three.meta.yaml")

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) {
			_ = os.WriteFile(mp3Path, []byte("fake"), 0644)
			_ = os.WriteFile(metaPath, []byte("fake"), 0644)
			return []string{"n1"}, [][]string{{mp3Path, metaPath}}, nil, nil
		},
		feed:    func() (string, string, error) { return "", "", nil },
		publish: func() (bool, error) { return true, errors.New("git push failed") },
		tag:     func(ids []string) error { return nil },
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) == 0 {
		t.Error("generated files must be preserved when publish fails after commit — files are already in local git history")
	}
}

// @openspec full-run#no-earlier-feed
//
// TestAllCmd_RollsBackFeedXMLWhenPublishFailsBeforeCommit verifies that feed.xml
// is removed alongside the generated note files when publish fails before a local
// git commit is created. A feed.xml left on disk would advertise episodes whose
// MP3/meta files were rolled back; a subsequent standalone 'podcast publish' would
// push that broken RSS feed without the episodes being present.
func TestAllCmd_RollsBackFeedXMLWhenPublishFailsBeforeCommit(t *testing.T) {
	dir := t.TempDir()
	mp3Path := filepath.Join(dir, "article.mp3")
	metaPath := filepath.Join(dir, "article.meta.yaml")
	feedPath := filepath.Join(dir, "feed.xml")

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) {
			_ = os.WriteFile(mp3Path, []byte("fake"), 0644)
			_ = os.WriteFile(metaPath, []byte("fake"), 0644)
			return []string{"n1"}, [][]string{{mp3Path, metaPath}}, nil, nil
		},
		feed: func() (string, string, error) {
			_ = os.WriteFile(feedPath, []byte("<rss/>"), 0644)
			return feedPath, "", nil // no previous feed
		},
		publish: func() (bool, error) { return false, errors.New("git not a repository") },
		tag:     func(ids []string) error { return nil },
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	// feed.xml must be removed: leaving it would allow 'podcast publish' to push
	// a feed that references episodes whose files were just deleted.
	if _, statErr := os.Stat(feedPath); statErr == nil {
		t.Error("feed.xml must be removed when publish fails before commit — it references rolled-back episodes")
	}
	// Note files must also be gone so the batch can be retried cleanly.
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Errorf("expected empty dir after rollback, found: %v", names)
	}
}

// @openspec full-run#publishing-fails
//
// TestAllCmd_RestoresPreviousFeedWhenPublishFailsBeforeCommit verifies that when
// a pre-existing feed.xml is replaced by feed() and then publish fails before
// committing, runAll copies the backup back to feed.xml rather than deleting it.
// Deleting it would leave no feed; a subsequent 'podcast publish' could push an
// empty state to the live site.
func TestAllCmd_RestoresPreviousFeedWhenPublishFailsBeforeCommit(t *testing.T) {
	dir := t.TempDir()
	feedXML := filepath.Join(dir, "feed.xml")
	prevBackup := filepath.Join(dir, ".feed-prev.xml")

	if err := os.WriteFile(feedXML, []byte("<rss>old</rss>"), 0644); err != nil {
		t.Fatal(err)
	}
	mp3Path := filepath.Join(dir, "article.mp3")
	metaPath := filepath.Join(dir, "article.meta.yaml")

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) {
			_ = os.WriteFile(mp3Path, []byte("fake"), 0644)
			_ = os.WriteFile(metaPath, []byte("fake"), 0644)
			return []string{"n1"}, [][]string{{mp3Path, metaPath}}, nil, nil
		},
		feed: func() (string, string, error) {
			// Simulate backup-then-replace that the real closure performs.
			_ = os.Rename(feedXML, prevBackup)
			_ = os.WriteFile(feedXML, []byte("<rss>new</rss>"), 0644)
			return feedXML, prevBackup, nil
		},
		publish: func() (bool, error) { return false, errors.New("git not a repository") },
		tag:     func(ids []string) error { return nil },
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	// feed.xml must be restored to the pre-run content so a subsequent
	// 'podcast publish' pushes the last good feed, not an empty state.
	content, readErr := os.ReadFile(feedXML)
	if readErr != nil {
		t.Fatalf("feed.xml must be present after rollback (restored from backup): %v", readErr)
	}
	if string(content) != "<rss>old</rss>" {
		t.Errorf("feed.xml content = %q, want restored content %q", string(content), "<rss>old</rss>")
	}
	// The backup temp file must be gone (copied back, then removed by deferred cleanup).
	if _, err := os.Stat(prevBackup); err == nil {
		t.Error("backup file must be cleaned up after rollback")
	}
	// Generated note files must be gone.
	for _, p := range []string{mp3Path, metaPath} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("note file %s must be removed after rollback", filepath.Base(p))
		}
	}
}

// @openspec full-run#feed-cannot-be-put-back
//
// TestRunAll_SurfacesRestoreErrorAlongsidePublishError verifies that when the
// pre-commit rollback cannot restore the previous feed.xml (e.g. the backup
// file is gone), the restore error is returned alongside the original publish
// error. Silently discarding it would leave the user with no indication that
// feed.xml is now in a bad state while all episode files have been deleted.
func TestRunAll_SurfacesRestoreErrorAlongsidePublishError(t *testing.T) {
	dir := t.TempDir()
	feedPath := filepath.Join(dir, "feed.xml")
	if err := os.WriteFile(feedPath, []byte("<rss>new</rss>"), 0644); err != nil {
		t.Fatal(err)
	}

	publishErr := errors.New("simulated publish failure")

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) { return nil, nil, nil, nil },
		feed: func() (string, string, error) {
			// Return a nonexistent prevPath to force restoreFeed to fail when
			// runAll tries to read it during rollback.
			return feedPath, filepath.Join(dir, "nonexistent-backup.xml"), nil
		},
		publish: func() (bool, error) { return false, publishErr },
		tag:     func(ids []string) error { return nil },
	})

	if err == nil {
		t.Fatal("expected error, got nil")
	}
	// The original publish error must be preserved so callers can diagnose it.
	if !errors.Is(err, publishErr) {
		t.Errorf("publish error must be accessible via errors.Is, got: %v", err)
	}
	// The restore error (unreadable backup) must also be surfaced.
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("restore error (ErrNotExist for missing backup) must be in returned error, got: %v", err)
	}
}

// TestBackupFeed_SourceUnchanged verifies that backupFeed copies rather than
// renames: the source file must still exist with its original content after
// the call so that a crash between backup and the subsequent new-feed write
// never leaves the output directory without a valid feed.xml.
func TestBackupFeed_SourceUnchanged(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "feed.xml")
	if err := os.WriteFile(src, []byte("<rss>original</rss>"), 0644); err != nil {
		t.Fatal(err)
	}

	backupPath, err := backupFeed(src, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(backupPath) //nolint:errcheck

	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("source file missing after backup: %v", err)
	}
	if string(data) != "<rss>original</rss>" {
		t.Errorf("source content changed: got %q, want %q", string(data), "<rss>original</rss>")
	}
}

// TestBackupFeed_CopyMatchesSource verifies that the backup contains the same
// content as the source.
func TestBackupFeed_CopyMatchesSource(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "feed.xml")
	const want = "<rss>original</rss>"
	if err := os.WriteFile(src, []byte(want), 0644); err != nil {
		t.Fatal(err)
	}

	backupPath, err := backupFeed(src, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(backupPath) //nolint:errcheck

	data, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("backup file missing: %v", err)
	}
	if string(data) != want {
		t.Errorf("backup content = %q, want %q", string(data), want)
	}
}

// @openspec full-run#copy-of-the-feed
//
// TestAllCmd_BackupNotStagedByPublish verifies that the feed backup file is
// never present inside outputDir when publish runs. git add -A stages every
// file in the output directory; a backup left there would be committed to git
// and then deleted by the deferred cleanup, dirtying the repo on every run.
func TestAllCmd_BackupNotStagedByPublish(t *testing.T) {
	dir := t.TempDir()
	feedPath := filepath.Join(dir, "feed.xml")
	if err := os.WriteFile(feedPath, []byte("<rss>old</rss>"), 0644); err != nil {
		t.Fatal(err)
	}

	var dirContentsAtPublish []string
	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) { return nil, nil, nil, nil },
		feed: func() (string, string, error) {
			// Backup must go outside outputDir (dir) so git add -A never sees it.
			backupPath, backupErr := backupFeed(feedPath, os.TempDir())
			if backupErr != nil {
				return "", "", backupErr
			}
			if writeErr := os.WriteFile(feedPath, []byte("<rss>new</rss>"), 0644); writeErr != nil {
				_ = os.Remove(backupPath)
				return "", "", writeErr
			}
			return feedPath, backupPath, nil
		},
		publish: func() (bool, error) {
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				dirContentsAtPublish = append(dirContentsAtPublish, e.Name())
			}
			return true, nil
		},
		tag: func(ids []string) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range dirContentsAtPublish {
		if strings.HasPrefix(name, ".") {
			t.Errorf("temp file %q was present in outputDir when publish ran — git add -A would have staged and committed it", name)
		}
	}
}

// @openspec full-run#feed-cannot-be-put-back
//
// TestAllCmd_PreservesEpisodeFilesWhenFeedRestoreFails verifies that when
// feed.xml cannot be restored during pre-commit rollback, the generated episode
// files are NOT deleted. Because restore failed, feed.xml still contains the
// new content that references those episodes; removing the episode files would
// leave the checkout with a feed pointing at missing MP3/meta pairs.
func TestAllCmd_PreservesEpisodeFilesWhenFeedRestoreFails(t *testing.T) {
	dir := t.TempDir()
	feedPath := filepath.Join(dir, "feed.xml")
	mp3Path := filepath.Join(dir, "article.mp3")
	metaPath := filepath.Join(dir, "article.meta.yaml")

	if err := os.WriteFile(feedPath, []byte("<rss>new</rss>"), 0644); err != nil {
		t.Fatal(err)
	}

	publishErr := errors.New("simulated publish failure")

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) {
			_ = os.WriteFile(mp3Path, []byte("fake"), 0644)
			_ = os.WriteFile(metaPath, []byte("fake"), 0644)
			return []string{"n1"}, [][]string{{mp3Path, metaPath}}, nil, nil
		},
		feed: func() (string, string, error) {
			// Nonexistent backup forces restoreFeed to fail during rollback.
			return feedPath, filepath.Join(dir, "nonexistent-backup.xml"), nil
		},
		publish: func() (bool, error) { return false, publishErr },
		tag:     func(ids []string) error { return nil },
	})

	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, publishErr) {
		t.Errorf("publish error must be in returned error, got: %v", err)
	}
	// feed.xml restore failed — episode files must be preserved because feed.xml
	// still references them. Removing them would create a broken feed.
	if _, statErr := os.Stat(mp3Path); statErr != nil {
		t.Error("mp3 must be preserved when feed restore fails — feed.xml still references it")
	}
	if _, statErr := os.Stat(metaPath); statErr != nil {
		t.Error("meta file must be preserved when feed restore fails — feed.xml still references it")
	}
}

// @openspec full-run#feed-cannot-be-put-back
//
// TestAllCmd_KeepsBackupWhenRestoreFails verifies that when restoreFeed fails
// during pre-commit rollback, the backup file is NOT deleted by the deferred
// cleanup. The backup is the only intact copy of the previous feed; discarding
// it makes manual recovery impossible.
func TestAllCmd_KeepsBackupWhenRestoreFails(t *testing.T) {
	dir := t.TempDir()
	backupPath := filepath.Join(dir, "backup.xml")
	if err := os.WriteFile(backupPath, []byte("<rss>old</rss>"), 0644); err != nil {
		t.Fatal(err)
	}
	// Point newFeedPath into a nonexistent subdirectory so restoreFeed's
	// CreateTemp call fails — the backup itself remains intact and readable.
	newFeedPath := filepath.Join(dir, "missing-subdir", "feed.xml")

	publishErr := errors.New("simulated publish failure")

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) { return nil, nil, nil, nil },
		feed:           func() (string, string, error) { return newFeedPath, backupPath, nil },
		publish:        func() (bool, error) { return false, publishErr },
		tag:            func(ids []string) error { return nil },
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	// Backup must still exist — it is the only intact copy of the previous feed.
	if _, statErr := os.Stat(backupPath); statErr != nil {
		t.Errorf("backup must be preserved when restore fails, got stat error: %v", statErr)
	}
}

// TestAllCmd_LegacyRegen_KeepsSnapsWhenFeedRestoreFails verifies that when a
// legacy-regen episode's new files are preserved because feed.xml restore failed,
// the corresponding .tmp-snap files (the only copy of the previous MP3/meta) are
// also preserved. Deleting them would destroy the user's only rollback path even
// though the backup feed is deliberately kept for manual recovery.
func TestAllCmd_LegacyRegen_KeepsSnapsWhenFeedRestoreFails(t *testing.T) {
	dir := t.TempDir()

	// Simulate a legacy-regen note: old MP3/meta renamed to .tmp-snap before
	// synthesis; new files written in place.
	oldMP3 := filepath.Join(dir, "article.mp3")
	oldMeta := filepath.Join(dir, "article.meta.yaml")
	snapMP3 := filepath.Join(dir, "article.mp3.tmp-snap")
	snapMeta := filepath.Join(dir, "article.meta.yaml.tmp-snap")

	if err := os.WriteFile(snapMP3, []byte("old audio"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapMeta, []byte("old meta"), 0644); err != nil {
		t.Fatal(err)
	}

	feedPath := filepath.Join(dir, "feed.xml")
	if err := os.WriteFile(feedPath, []byte("<rss>new</rss>"), 0644); err != nil {
		t.Fatal(err)
	}

	publishErr := errors.New("simulated publish failure")

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) {
			// Write new files (synthesis output).
			_ = os.WriteFile(oldMP3, []byte("new audio"), 0644)
			_ = os.WriteFile(oldMeta, []byte("new meta"), 0644)
			// noteFiles = new paths; noteSnaps = snap paths (legacy-regen pattern).
			return []string{"n1"},
				[][]string{{oldMP3, oldMeta}},
				[][]string{{snapMP3, snapMeta}},
				nil
		},
		feed: func() (string, string, error) {
			// Nonexistent backup forces restoreFeed to fail.
			return feedPath, filepath.Join(dir, "nonexistent-backup.xml"), nil
		},
		publish: func() (bool, error) { return false, publishErr },
		tag:     func(ids []string) error { return nil },
	})

	if err == nil {
		t.Fatal("expected error, got nil")
	}

	// Snap files must be preserved: they are the only copy of the old MP3/meta.
	if _, statErr := os.Stat(snapMP3); statErr != nil {
		t.Errorf("snapMP3 (%s) must be preserved when feed restore fails: %v", snapMP3, statErr)
	}
	if _, statErr := os.Stat(snapMeta); statErr != nil {
		t.Errorf("snapMeta (%s) must be preserved when feed restore fails: %v", snapMeta, statErr)
	}
}

// TestRestoreFeed_RestoredFileHas0644Mode verifies that restoreFeed sets the
// restored feed.xml to 0644 regardless of the umask-controlled mode of the
// temporary file created by os.CreateTemp (typically 0600). An unexpected 0600
// mode would break web-server reads and regress the guarantee made by runFeed.
func TestRestoreFeed_RestoredFileHas0644Mode(t *testing.T) {
	dir := t.TempDir()
	backup := filepath.Join(dir, "backup.xml")
	feedXML := filepath.Join(dir, "feed.xml")
	if err := os.WriteFile(backup, []byte("<rss/>"), 0644); err != nil {
		t.Fatal(err)
	}
	// Create feed.xml first so restoreFeed has a target to overwrite.
	if err := os.WriteFile(feedXML, []byte("<rss>old</rss>"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := restoreFeed(backup, feedXML); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(feedXML)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0644 {
		t.Errorf("restored feed.xml mode = %04o, want 0644", got)
	}
}

// @openspec full-run#tagging-fails
//
// TestAllCmd_PreservesFilesOnTagFailure verifies that generated files are NOT
// removed when the tag step fails. By the time tag runs, some notes may already
// be marked published in Joplin; rolling back their files would leave those
// episodes permanently lost because the notes will never reappear in the queue.
func TestAllCmd_PreservesFilesOnTagFailure(t *testing.T) {
	dir := t.TempDir()
	mp3Path := filepath.Join(dir, "article-four.mp3")
	metaPath := filepath.Join(dir, "article-four.meta.yaml")

	err := runAll(allRunner{
		generateAssets: func() ([]string, [][]string, [][]string, error) {
			_ = os.WriteFile(mp3Path, []byte("fake"), 0644)
			_ = os.WriteFile(metaPath, []byte("fake"), 0644)
			return []string{"n1"}, [][]string{{mp3Path, metaPath}}, nil, nil
		},
		feed:    func() (string, string, error) { return "", "", nil },
		publish: func() (bool, error) { return true, nil },
		tag:     func(ids []string) error { return errors.New("tag failed") },
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) == 0 {
		t.Error("generated files must be preserved when tag fails — notes may already be marked published in Joplin")
	}
}
