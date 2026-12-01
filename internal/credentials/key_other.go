//go:build !darwin && !windows

package credentials

import "github.com/7innng/mornstack/internal/model"

func Load(endpoint string) (string, error) {
	return "", model.NewError(model.InvalidInput, "API Key storage requires macOS Keychain or Windows Credential Manager.")
}
func Save(endpoint, key string) error { _, err := Load(endpoint); return err }

func Remove(endpoint string) error { _, err := Load(endpoint); return err }
