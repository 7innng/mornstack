package media

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/7innng/mornstack/internal/model"
)

func TestArchiveValidatesDeduplicatesAndCollects(t *testing.T) {
	dir := t.TempDir()
	archive, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(t.TempDir(), "paste")
	if err := os.WriteFile(original, encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	fromFile, err := archive.Save(model.ImageInput{Path: original})
	if err != nil {
		t.Fatal(err)
	}
	data := base64.StdEncoding.EncodeToString(encoded.Bytes())
	fromClipboard, err := archive.Save(model.ImageInput{Base64: "data:image/png;base64," + data})
	if err != nil || fromClipboard != fromFile || len(fromFile.ID) != 64 {
		t.Fatalf("dedupe failed: %v %v", fromClipboard, err)
	}
	recovered, err := archive.Base64(fromClipboard)
	if err != nil || recovered.Base64 != data {
		t.Fatalf("Base64 round trip failed: %v", err)
	}
	if _, err := archive.Save(model.ImageInput{Base64: base64.StdEncoding.EncodeToString([]byte("not a screenshot"))}); model.PublicError(err).Code != model.InvalidInput {
		t.Fatalf("non-image accepted: %v", err)
	}
	if _, err := archive.Path(model.Image{ID: "../escape", MIMEType: "image/png"}); err == nil {
		t.Fatal("path traversal was accepted")
	}
	path, err := archive.Path(fromFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := archive.Collect(map[string]bool{fromFile.ID: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("referenced media was removed")
	}
	if err := archive.Collect(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unreferenced media remains")
	}
}
