// Package ocr recognises text with the system's Tesseract, when installed.
package ocr

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"quire/internal/engine"
)

// ErrMissing explains how to get OCR working.
var ErrMissing = errors.New(missing())

func missing() string {
	switch runtime.GOOS {
	case "windows":
		return "text recognition needs Tesseract: install it with “winget install UB-Mannheim.TesseractOCR”, then start Quire again"
	case "darwin":
		return "text recognition needs Tesseract: install it with Homebrew (“brew install tesseract”), then try again"
	}
	return "text recognition needs Tesseract: install the “tesseract-ocr” package (called “tesseract” on Fedora and Arch), then try again"
}

// Languages lists installed language packs; nil when Tesseract is missing.
func Languages() []string {
	b, err := quiet(exec.Command("tesseract", "--list-langs")).Output()
	if err != nil {
		return nil
	}
	var out []string
	for i, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l = strings.TrimSpace(l); i > 0 && l != "" && l != "osd" {
			out = append(out, l)
		}
	}
	return out
}

// Read recognises words in a PNG. scale converts pixels to points.
func Read(ctx context.Context, png []byte, lang string, scale float64) ([]engine.Word, error) {
	if _, err := exec.LookPath("tesseract"); err != nil {
		return nil, ErrMissing
	}
	if lang == "" {
		lang = "eng"
	}
	for _, r := range lang {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' || r == '+' || r >= '0' && r <= '9') {
			return nil, errors.New("bad language name")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	c := quiet(exec.CommandContext(ctx, "tesseract", "stdin", "stdout", "-l", lang, "--dpi", "300", "tsv"))
	c.Stdin = bytes.NewReader(png)
	var errb bytes.Buffer
	c.Stderr = &errb
	b, err := c.Output()
	if err != nil {
		return nil, errors.New("text recognition failed: " + strings.TrimSpace(errb.String()))
	}
	var out []engine.Word
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 12 || f[0] != "5" || strings.TrimSpace(f[11]) == "" {
			continue
		}
		if conf, _ := strconv.ParseFloat(f[10], 64); conf < 30 {
			continue
		}
		n := func(i int) float64 { v, _ := strconv.ParseFloat(f[i], 64); return v * scale }
		out = append(out, engine.Word{Text: strings.TrimSpace(f[11]), X: n(6), Y: n(7), W: n(8), H: n(9)})
	}
	return out, nil
}
