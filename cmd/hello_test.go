package cmd_test

import (
	"testing"

	"github.com/user/podcast-creator/cmd"
)

func TestHelloSmoke(t *testing.T) {
	t.Log("cmd package compiled successfully")
	_ = cmd.Execute
}
