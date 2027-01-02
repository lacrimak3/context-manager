//go:build !windows

package updater

import (
	"os"
	"os/exec"
	"syscall"
)

func replaceBinary(exePath, tmpPath string) error {
	return os.Rename(tmpPath, exePath)
}

func startDetached(exePath string, args []string, env []string) error {
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer devNull.Close()

	cmd := exec.Command(exePath, args...)
	cmd.Env = env
	cmd.Stdin = devNull
	cmd.Stdout = devNull
	cmd.Stderr = devNull
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func RestartSelf() error {
	exePath, err := resolveExecutablePath("")
	if err != nil {
		return err
	}
	return syscall.Exec(exePath, os.Args, os.Environ())
}
