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
	dir       string
	running   chan struct{}
	indexLock chan struct{}
	indexes   map[string]cachedPages
}

func New(dir string) *Archive {
	return &Archive{dir: dir, running: make(chan struct{}, 2), indexLock: make(chan struct{}, 1), indexes: make(map[string]cachedPages)}
}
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
	return a.Batch(ctx, period, []Pair{{Kind: kind, Accounts: accounts}})
}

type Pair struct {
	Kind     string
	Label    string
	Accounts [2]map[string]bool
}

type PageError struct {
	Label string
	Cause error
}

func (e *PageError) Error() string { return e.Label + ": " + e.Cause.Error() }
func (e *PageError) Unwrap() error { return e.Cause }

func (a *Archive) Batch(ctx context.Context, period string, pairs []Pair) ([]byte, error) {
	if !ValidPeriod(period) || len(pairs) == 0 {
		return nil, ErrMissing
	}
	timeout := 20 * time.Second
	if len(pairs) > 1 {
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case a.running <- struct{}{}:
		defer func() { <-a.running }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	args, err := a.pageArgs(period, pairs, func(file string) (string, error) {
		folder, err := os.Lstat(filepath.Dir(file))
		if err != nil || !folder.IsDir() {
			return "", ErrMissing
		}
		st, err := os.Lstat(file)
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrMissing
		}
		if err != nil {
			return "", err
		}
		if !st.Mode().IsRegular() {
			return "", ErrMissing
		}
		output, err := exec.CommandContext(ctx, "pdftotext", "-enc", "UTF-8", file, "-").Output()
		if err != nil {
			return "", fmt.Errorf("read receipt text: %w", err)
		}
		return string(output), nil
	})
	if err != nil {
		return nil, err
	}
	args = append(args, "--", "-")
	pdf, err := exec.CommandContext(ctx, "qpdf", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("combine receipt pages: %w", err)
	}
	return pdf, nil
}

// Разбираем каждый файл архива один раз, даже если его страницы нужны сотням помещений.
func (a *Archive) pageArgs(period string, pairs []Pair, read func(string) (string, error)) ([]string, error) {
	indexes := map[string]map[string]int{}
	used := map[string]bool{}
	args := []string{"--empty", "--pages"}
	for _, pair := range pairs {
		if !Supported(pair.Kind) {
			return nil, ErrMissing
		}
		for i, file := range a.files(pair.Kind, period) {
			label := pair.Label + " · " + [2]string{"ЖКУ", "Капремонт"}[i]
			if indexes[file] == nil {
				text, err := read(file)
				if err != nil {
					return nil, &PageError{label, err}
				}
				indexes[file] = pageIndex(text)
			}
			page, err := lookupPage(indexes[file], pair.Accounts[i])
			if err != nil {
				return nil, &PageError{label, err}
			}
			key := file + ":" + strconv.Itoa(page)
			if used[key] {
				return nil, &PageError{label, ErrAmbiguous}
			}
			used[key] = true
			args = append(args, file, strconv.Itoa(page))
		}
	}
	return args, nil
}

func pageIndex(text string) map[string]int {
	pages := map[string]int{}
	for i, page := range strings.Split(text, "\f") {
		for _, match := range accountLabel.FindAllStringSubmatch(page, -1) {
			account := strings.Map(func(r rune) rune {
				if unicode.IsSpace(r) {
					return -1
				}
				return r
			}, match[1])
			if old := pages[account]; old != 0 && old != i+1 {
				pages[account] = -1
			} else {
				pages[account] = i + 1
			}
		}
	}
	return pages
}

func lookupPage(pages map[string]int, accounts map[string]bool) (int, error) {
	found := 0
	for number, enabled := range accounts {
		page := pages[number]
		if !enabled || page == 0 {
			continue
		}
		if page < 0 || found != 0 && found != page {
			return 0, ErrAmbiguous
		}
		found = page
	}
	if found == 0 {
		return 0, ErrMissing
	}
	return found, nil
}
