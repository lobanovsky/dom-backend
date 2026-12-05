package receipts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var (
	ErrMissing    = errors.New("receipt page not found")
	ErrAmbiguous  = errors.New("more than one receipt page matches")
	periodPattern = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)
	accountLabel  = regexp.MustCompile(`(?i)лицевой[\s\p{Zs}]+сч[её]т[\s\p{Zs}]*:[\s\p{Zs}]*([0-9](?:[\s\p{Zs}]*[0-9]){9})\b`)
)

type Archive struct {
	dir     string
	running chan struct{}
}

func New(dir string) *Archive        { return &Archive{dir: dir, running: make(chan struct{}, 2)} }
func ValidPeriod(period string) bool { return periodPattern.MatchString(period) }
func Supported(kind string) bool     { return suffix(kind) != "" }

func suffix(kind string) string {
	switch kind {
	case "apartment", "commercial":
		return "кв"
	case "parking_space":
		return "мм"
	default:
		return ""
	}
}

func (a *Archive) files(kind, period string) [2]string {
	folder := filepath.Join(a.dir, period)
	return [2]string{
		filepath.Join(folder, period+"-"+suffix(kind)+".pdf"),
		filepath.Join(folder, period+"-кап-ремонт-"+suffix(kind)+".pdf"),
	}
}

func (a *Archive) Months(kind string) ([]string, error) {
	months := make([]string, 0)
	entries, err := os.ReadDir(a.dir)
	if errors.Is(err, os.ErrNotExist) {
		return months, nil
	}
	if err != nil {
		return nil, err
	}
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		if !entry.IsDir() || !ValidPeriod(entry.Name()) {
			continue
		}
		files := a.files(kind, entry.Name())
		available := true
		for _, file := range files {
			st, err := os.Lstat(file)
			if errors.Is(err, os.ErrNotExist) {
				available = false
				break
			}
			if err != nil {
				return nil, err
			}
			if !st.Mode().IsRegular() {
				available = false
				break
			}
		}
		if available {
			months = append(months, entry.Name())
		}
	}
	return months, nil
}

func (a *Archive) PDF(ctx context.Context, kind, period string, accounts [2]map[string]bool) ([]byte, error) {
	if !ValidPeriod(period) || !Supported(kind) {
		return nil, ErrMissing
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	select {
	case a.running <- struct{}{}:
		defer func() { <-a.running }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	files := a.files(kind, period)
	args := []string{"--empty", "--pages"}
	folder, err := os.Lstat(filepath.Dir(files[0]))
	if err != nil || !folder.IsDir() {
		return nil, ErrMissing
	}
	for i, file := range files {
		st, err := os.Lstat(file)
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrMissing
		}
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() {
			return nil, ErrMissing
		}
		output, err := exec.CommandContext(ctx, "pdftotext", "-enc", "UTF-8", file, "-").Output()
		if err != nil {
			return nil, fmt.Errorf("read receipt text: %w", err)
		}
		page, err := findPage(string(output), accounts[i])
		if err != nil {
			return nil, err
		}
		args = append(args, file, strconv.Itoa(page))
	}
	args = append(args, "--", "-")
	pdf, err := exec.CommandContext(ctx, "qpdf", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("combine receipt pages: %w", err)
	}
	return pdf, nil
}

func findPage(text string, accounts map[string]bool) (int, error) {
	found := 0
	for i, page := range strings.Split(text, "\f") {
		for _, match := range accountLabel.FindAllStringSubmatch(page, -1) {
			account := strings.Map(func(r rune) rune {
				if unicode.IsSpace(r) {
					return -1
				}
				return r
			}, match[1])
			if !accounts[account] {
				continue
			}
			if found != 0 && found != i+1 {
				return 0, ErrAmbiguous
			}
			found = i + 1
		}
	}
	if found == 0 {
		return 0, ErrMissing
	}
	return found, nil
}
