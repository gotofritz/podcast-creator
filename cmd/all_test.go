package cmd

import (
	"errors"
	"slices"
	"testing"
)

func TestAllCmd_CallsGenerateFeedPublish(t *testing.T) {
	var called []string
	err := runAll(func(step string) error {
		called = append(called, step)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(called, []string{"generate", "feed", "publish"}) {
		t.Errorf("wrong order: %v", called)
	}
}

func TestAllCmd_StopsOnError(t *testing.T) {
	var called []string
	err := runAll(func(step string) error {
		called = append(called, step)
		if step == "generate" {
			return errors.New("generate failed")
		}
		return nil
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if len(called) != 1 || called[0] != "generate" {
		t.Errorf("expected only generate to be called, got %v", called)
	}
}
