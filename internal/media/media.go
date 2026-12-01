// Package media owns the private content-addressed screenshot archive.
package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/7innng/mornstack/internal/model"
)

const MaxImageBytes = 12 << 20
const MaxImagesPerTodo = 16
const maxPixels = 32_000_000

type Archive struct {
	dir string
}

func Open(dir string) (*Archive, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return &Archive{dir: dir}, nil
}

func (a *Archive) Save(input model.ImageInput) (model.Image, error) {
	data, err := readInput(input)
	if err != nil {
		return model.Image{}, err
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 ||
		int64(config.Width)*int64(config.Height) > maxPixels {
		return model.Image{}, model.NewError(model.InvalidInput, "Use a valid PNG, JPEG, or GIF screenshot within the size limit.")
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return model.Image{}, model.NewError(model.InvalidInput, "The screenshot could not be decoded.")
	}
	mime := map[string]string{"png": "image/png", "jpeg": "image/jpeg", "gif": "image/gif"}[format]
	if mime == "" {
		return model.Image{}, model.NewError(model.InvalidInput, "Unsupported screenshot format.")
	}

	digest := sha256.Sum256(data)
	ref := model.Image{ID: hex.EncodeToString(digest[:]), MIMEType: mime, SizeBytes: int64(len(data))}
	path, err := a.Path(ref)
	if err != nil {
		return model.Image{}, err
	}
	if _, err := os.Stat(path); err == nil {
		return ref, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return model.Image{}, err
	}

	file, err := os.CreateTemp(a.dir, ".upload-*")
	if err != nil {
		return model.Image{}, err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return model.Image{}, err
	}
	return ref, os.Rename(file.Name(), path)
}

func (a *Archive) Path(ref model.Image) (string, error) {
	extension := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif"}[ref.MIMEType]
	if extension == "" || !validID(ref.ID) {
		return "", model.NewError(model.InvalidInput, "Invalid screenshot reference.")
	}
	return filepath.Join(a.dir, ref.ID+extension), nil
}

func (a *Archive) Base64(ref model.Image) (model.ImageData, error) {
	path, err := a.Path(ref)
	if err != nil {
		return model.ImageData{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return model.ImageData{}, err
	}
	defer f.Close()
	data, err := readLimited(f)
	if err != nil {
		return model.ImageData{}, err
	}
	return model.ImageData{Image: ref, Base64: base64.StdEncoding.EncodeToString(data)}, nil
}

// Collect deletes only archive files no persisted todo or running snapshot needs.
func (a *Archive) Collect(referenced map[string]bool) error {
	entries, err := os.ReadDir(a.dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			continue
		}
		ext := filepath.Ext(name)
		id := strings.TrimSuffix(name, ext)
		archiveImage := validID(id) && (ext == ".png" || ext == ".jpg" || ext == ".gif")
		if !strings.HasPrefix(name, ".upload-") && (!archiveImage || referenced[id]) {
			continue
		}
		if err := os.Remove(filepath.Join(a.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (a *Archive) Stats() (int, int64, error) {
	entries, err := os.ReadDir(a.dir)
	if err != nil {
		return 0, 0, err
	}
	var count int
	var total int64
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		ext := filepath.Ext(name)
		id := strings.TrimSuffix(name, ext)
		if !validID(id) || (ext != ".png" && ext != ".jpg" && ext != ".gif") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		count++
		total += info.Size()
	}
	return count, total, nil
}

func validID(id string) bool {
	if len(id) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil && id == strings.ToLower(id)
}

func readInput(input model.ImageInput) ([]byte, error) {
	if (input.Path == "") == (input.Base64 == "") {
		return nil, model.NewError(model.InvalidInput, "Provide a screenshot path or Base64, not both.")
	}
	if input.Path != "" {
		if !filepath.IsAbs(input.Path) {
			return nil, model.NewError(model.InvalidInput, "Screenshot path must be absolute.")
		}
		info, err := os.Stat(input.Path)
		if err != nil || !info.Mode().IsRegular() {
			return nil, model.NewError(model.InvalidInput, "Screenshot file is not readable.")
		}
		if info.Size() > MaxImageBytes {
			return nil, model.NewError(model.InputTooLarge, "A screenshot exceeds 12 MiB.")
		}
		f, err := os.Open(input.Path)
		if err != nil {
			return nil, model.NewError(model.InvalidInput, "Screenshot file is not readable.")
		}
		defer f.Close()
		return readLimited(f)
	}
	text := input.Base64
	if strings.HasPrefix(text, "data:") {
		header, payload, ok := strings.Cut(text, ",")
		if !ok || !strings.HasPrefix(header, "data:image/") || !strings.HasSuffix(header, ";base64") {
			return nil, model.NewError(model.InvalidInput, "Invalid screenshot data URL.")
		}
		text = payload
	}
	if len(text) > base64.StdEncoding.EncodedLen(MaxImageBytes) {
		return nil, model.NewError(model.InputTooLarge, "A screenshot exceeds 12 MiB.")
	}
	data, err := readLimited(base64.NewDecoder(base64.StdEncoding, strings.NewReader(text)))
	if err != nil {
		var tooLarge *model.Error
		if errors.As(err, &tooLarge) {
			return nil, err
		}
		return nil, model.NewError(model.InvalidInput, "Invalid Base64 screenshot.")
	}
	return data, nil
}

func readLimited(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxImageBytes {
		return nil, model.NewError(model.InputTooLarge, "A screenshot exceeds 12 MiB.")
	}
	return data, nil
}

func (a *Archive) SaveImages(retained []model.Image, inputs []model.ImageInput) ([]model.Image, error) {
	images := make([]model.Image, 0, len(retained)+len(inputs))
	images = append(images, retained...)
	seen := make(map[string]bool, len(retained)+len(inputs))
	for _, image := range retained {
		seen[image.ID] = true
	}
	for _, input := range inputs {
		image, err := a.Save(input)
		if err != nil {
			return nil, err
		}
		if !seen[image.ID] {
			images = append(images, image)
			seen[image.ID] = true
		}
	}
	return images, nil
}
