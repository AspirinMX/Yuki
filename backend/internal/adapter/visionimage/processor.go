package visionimage

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/AspirinMX/yuki/internal/core/media"
)

// Processor uses libvips' thumbnail operation, which can shrink images during decoding.
type Processor struct {
	slots chan struct{}
}

func NewProcessor() *Processor {
	return &Processor{slots: make(chan struct{}, 2)}
}

func (p *Processor) ResizeJPEG(ctx context.Context, source io.Reader, maxEdge int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	buffered := bufio.NewReader(source)
	prefix, err := buffered.Peek(512)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if !isRasterImage(prefix) {
		return nil, fmt.Errorf("unsupported raster image format")
	}

	dir, err := os.MkdirTemp("", "yuki-vision-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	input := filepath.Join(dir, "original")
	if err := saveOriginal(ctx, input, buffered); err != nil {
		return nil, err
	}

	output := filepath.Join(dir, "vision.jpg")
	cmd := exec.CommandContext(ctx, "vips", "thumbnail", input, output+"[Q=82,strip]", strconv.Itoa(maxEdge), "--height", strconv.Itoa(maxEdge), "--size", "down", "--fail-on", "error")
	cmd.Env = append(os.Environ(), "VIPS_CONCURRENCY=2")
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("decode or resize image: %w", err)
	}
	f, err := os.Open(output)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, media.MaxVisionBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > media.MaxVisionBytes {
		return nil, fmt.Errorf("JPEG exceeds %d bytes", media.MaxVisionBytes)
	}
	dims, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if dims.Width > maxEdge || dims.Height > maxEdge {
		return nil, fmt.Errorf("JPEG exceeds %d pixels on an edge", maxEdge)
	}
	return data, nil
}

type cancelableReader struct {
	ctx context.Context
	io.Reader
}

func (r cancelableReader) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(buf)
}

func saveOriginal(ctx context.Context, path string, source io.Reader) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, io.LimitReader(cancelableReader{ctx: ctx, Reader: source}, media.MaxUploadBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if n > media.MaxUploadBytes {
		return fmt.Errorf("source exceeds %d bytes", media.MaxUploadBytes)
	}
	return closeErr
}

// Check the bytes before invoking a decoder. libvips also has loaders for documents.
func isRasterImage(prefix []byte) bool {
	switch http.DetectContentType(prefix) {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "image/bmp", "image/x-icon", "image/tiff":
		return true
	}
	if bytes.HasPrefix(prefix, []byte("II*\x00")) || bytes.HasPrefix(prefix, []byte("MM\x00*")) {
		return true
	}
	if len(prefix) < 16 || string(prefix[4:8]) != "ftyp" {
		return false
	}
	// HEIF/HEIC/AVIF advertise their format as the major brand or a compatible brand.
	for offset := 8; offset+4 <= len(prefix); offset += 4 {
		if offset == 12 {
			continue
		} // The minor version is an integer.
		switch string(prefix[offset : offset+4]) {
		case "avif", "avis", "heic", "heix", "hevc", "hevx", "mif1", "msf1":
			return true
		}
	}
	return false
}
