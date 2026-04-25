package tts

import (
	"context"
	osexec "os/exec"
	"testing"
)

func TestSayProvider_CallsCorrectCommands(t *testing.T) {
	var cmds [][]string
	fakeExec := func(_ context.Context, name string, args ...string) *osexec.Cmd {
		cmds = append(cmds, append([]string{name}, args...))
		return osexec.Command("true")
	}

	p := &SayProvider{Voice: "Ava", Rate: 175, execCmd: fakeExec}
	err := p.Synthesise(context.Background(), "Hello world.", "/tmp/out.mp3")
	if err != nil {
		t.Fatal(err)
	}

	if len(cmds) != 2 {
		t.Fatalf("expected 2 commands, got %d", len(cmds))
	}
	if cmds[0][0] != "say" {
		t.Errorf("first command should be say")
	}
	if cmds[1][0] != "ffmpeg" {
		t.Errorf("second command should be ffmpeg")
	}
}
