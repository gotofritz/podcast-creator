package git

import (
	"os/exec"
)

type runFunc func(dir, name string, args ...string) error

func defaultRun(dir, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	return cmd.Run()
}

func Publish(dir, msg string, run runFunc) error {
	if run == nil {
		run = defaultRun
	}
	if err := run(dir, "git", "add", "."); err != nil {
		return err
	}
	if err := run(dir, "git", "commit", "-m", msg); err != nil {
		return err
	}
	return run(dir, "git", "push")
}
