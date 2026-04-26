package cmd

import (
	"errors"
	"slices"
	"testing"
)

func TestAllCmd_CallsStepsInOrder(t *testing.T) {
	var called []string
	var taggedIDs []string

	err := runAll(allRunner{
		generateAssets: func() ([]string, error) {
			called = append(called, "generate")
			return []string{"n1", "n2"}, nil
		},
		feed: func() error {
			called = append(called, "feed")
			return nil
		},
		publish: func() error {
			called = append(called, "publish")
			return nil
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

func TestAllCmd_TagNotCalledOnFeedFailure(t *testing.T) {
	tagCalled := false

	err := runAll(allRunner{
		generateAssets: func() ([]string, error) { return []string{"n1"}, nil },
		feed:           func() error { return errors.New("feed failed") },
		publish:        func() error { return nil },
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

func TestAllCmd_TagNotCalledOnPublishFailure(t *testing.T) {
	tagCalled := false

	err := runAll(allRunner{
		generateAssets: func() ([]string, error) { return []string{"n1"}, nil },
		feed:           func() error { return nil },
		publish:        func() error { return errors.New("publish failed") },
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

func TestAllCmd_StopsOnGenerateError(t *testing.T) {
	var called []string

	err := runAll(allRunner{
		generateAssets: func() ([]string, error) {
			called = append(called, "generate")
			return nil, errors.New("generate failed")
		},
		feed: func() error {
			called = append(called, "feed")
			return nil
		},
		publish: func() error {
			called = append(called, "publish")
			return nil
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
