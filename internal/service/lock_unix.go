//go:build unix

package service

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/7innng/mornstack/internal/model"
)

func lockDataDir(dir string) (*os.File, error) {
	file, err := os.OpenFile(filepath.Join(dir, "service.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, model.NewError(model.Conflict, "This Mornstack data directory is already open.")
		}
		return nil, err
	}
	return file, nil
}
