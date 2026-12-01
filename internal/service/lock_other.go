//go:build !unix && !windows

package service

import (
	"os"

	"github.com/7innng/mornstack/internal/model"
)

func lockDataDir(string) (*os.File, error) {
	return nil, model.NewError(model.SandboxUnsupported, "Mornstack is not supported on this platform.")
}
