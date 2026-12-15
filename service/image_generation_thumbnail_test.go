package service

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGetOrCreateImageGenerationThumbnail(t *testing.T) {
	dir := t.TempDir()
	origPath := filepath.Join(dir, "sample.png")

	// Create a 1200x800 PNG image.
	img := image.NewNRGBA(image.Rect(0, 0, 1200, 800))
	for y := 0; y < 800; y++ {
		for x := 0; x < 1200; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 256), G: uint8(y % 256), B: 180, A: 255})
		}
	}
	f, err := os.Create(origPath)
	require.NoError(t, err)
	require.NoError(t, png.Encode(f, img))
	require.NoError(t, f.Close())

	thumbPath, mimeType, ok := GetOrCreateImageGenerationThumbnail(context.Background(), origPath)
	require.True(t, ok)
	require.Equal(t, "image/jpeg", mimeType)
	require.Equal(t, ImageGenerationThumbnailPath(origPath), thumbPath)

	tf, err := os.Open(thumbPath)
	require.NoError(t, err)
	defer tf.Close()
	decoded, err := jpeg.Decode(tf)
	require.NoError(t, err)
	require.Equal(t, 400, decoded.Bounds().Dx())
	require.Equal(t, 266, decoded.Bounds().Dy())

	// Second call hits existing disk cache without error.
	thumbPath2, mimeType2, ok2 := GetOrCreateImageGenerationThumbnail(context.Background(), origPath)
	require.True(t, ok2)
	require.Equal(t, thumbPath, thumbPath2)
	require.Equal(t, "image/jpeg", mimeType2)
}

func TestGetOrCreateImageGenerationThumbnailSkipsTinyImage(t *testing.T) {
	dir := t.TempDir()
	origPath := filepath.Join(dir, "tiny.png")

	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	f, err := os.Create(origPath)
	require.NoError(t, err)
	require.NoError(t, png.Encode(f, img))
	require.NoError(t, f.Close())

	thumbPath, mimeType, ok := GetOrCreateImageGenerationThumbnail(context.Background(), origPath)
	require.False(t, ok)
	require.Empty(t, thumbPath)
	require.Empty(t, mimeType)
	_, statErr := os.Stat(ImageGenerationThumbnailPath(origPath))
	require.True(t, os.IsNotExist(statErr))
}
