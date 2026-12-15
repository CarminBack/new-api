package service

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"sync"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	imageGenerationThumbMaxSide    = 400
	imageGenerationThumbQuality    = 75
	imageGenerationThumbSkipBytes  = 80 * 1024
	imageGenerationThumbMaxWorkers = 2
)

var (
	imageThumbSem      = make(chan struct{}, imageGenerationThumbMaxWorkers)
	imageThumbInflight sync.Map // map[string]*imageThumbCall
)

type imageThumbCall struct {
	done chan struct{}
	path string
	ok   bool
}

func ImageGenerationThumbnailPath(originalPath string) string {
	if originalPath == "" {
		return ""
	}
	return originalPath + ".thumb.jpg"
}

// GetOrCreateImageGenerationThumbnail returns a disk-cached JPEG thumbnail for
// an archived image generation file. Resize concurrency is bounded to avoid
// CPU spikes when gallery views load many uncached tiles at once.
// Returns ok=false when the original image is already small or cannot be
// decoded, signaling the caller to serve the original file instead.
func GetOrCreateImageGenerationThumbnail(ctx context.Context, originalPath string) (string, string, bool) {
	thumbPath := ImageGenerationThumbnailPath(originalPath)
	if thumbPath == "" {
		return "", "", false
	}

	if stat, err := os.Stat(thumbPath); err == nil && stat.Mode().IsRegular() && stat.Size() > 0 {
		return thumbPath, "image/jpeg", true
	}

	call := &imageThumbCall{done: make(chan struct{})}
	if existing, loaded := imageThumbInflight.LoadOrStore(originalPath, call); loaded {
		c := existing.(*imageThumbCall)
		select {
		case <-c.done:
			if c.ok {
				return c.path, "image/jpeg", true
			}
			return "", "", false
		case <-ctx.Done():
			return "", "", false
		}
	}

	defer func() {
		close(call.done)
		imageThumbInflight.Delete(originalPath)
	}()

	// Re-check disk cache after winning singleflight race.
	if stat, err := os.Stat(thumbPath); err == nil && stat.Mode().IsRegular() && stat.Size() > 0 {
		call.path = thumbPath
		call.ok = true
		return thumbPath, "image/jpeg", true
	}

	// Acquire bounded worker slot so simultaneous gallery loads cannot saturate CPU.
	select {
	case imageThumbSem <- struct{}{}:
		defer func() { <-imageThumbSem }()
	case <-ctx.Done():
		return "", "", false
	}

	if ok := generateJPEGThumbnailFile(originalPath, thumbPath); ok {
		call.path = thumbPath
		call.ok = true
		return thumbPath, "image/jpeg", true
	}
	return "", "", false
}

func generateJPEGThumbnailFile(originalPath, thumbPath string) bool {
	origStat, err := os.Stat(originalPath)
	if err != nil || !origStat.Mode().IsRegular() || origStat.Size() == 0 {
		return false
	}

	file, err := os.Open(originalPath)
	if err != nil {
		return false
	}
	defer file.Close()

	src, _, err := image.Decode(file)
	if err != nil {
		return false
	}

	bounds := src.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return false
	}

	// Skip re-encoding if already small enough in both dimensions and file size.
	if srcW <= imageGenerationThumbMaxSide && srcH <= imageGenerationThumbMaxSide && origStat.Size() <= imageGenerationThumbSkipBytes {
		return false
	}

	dstW, dstH := fitThumbnailDimensions(srcW, srcH, imageGenerationThumbMaxSide)
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	// Fill opaque white background so transparent PNGs encode cleanly as JPEG.
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	xdraw.BiLinear.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)

	tmpFile, err := os.CreateTemp(filepath.Dir(thumbPath), ".thumb-*.tmp")
	if err != nil {
		return false
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := jpeg.Encode(tmpFile, dst, &jpeg.Options{Quality: imageGenerationThumbQuality}); err != nil {
		_ = tmpFile.Close()
		return false
	}
	if err := tmpFile.Close(); err != nil {
		return false
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return false
	}
	if err := os.Rename(tmpPath, thumbPath); err != nil {
		return false
	}
	cleanupTmp = false
	return true
}

func fitThumbnailDimensions(w, h, maxSide int) (int, int) {
	if w <= maxSide && h <= maxSide {
		return w, h
	}
	if w >= h {
		dstH := (h * maxSide) / w
		if dstH < 1 {
			dstH = 1
		}
		return maxSide, dstH
	}
	dstW := (w * maxSide) / h
	if dstW < 1 {
		dstW = 1
	}
	return dstW, maxSide
}
