package receipts

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type cachedPages struct {
	info  os.FileInfo
	pages map[string]int
}

// Храним только номера страниц. Для выдачи PDF всегда проверяем исходные файлы заново.
func (a *Archive) Available(ctx context.Context, kind, period string, accounts [2]map[string]bool) (bool, error) {
	if !ValidPeriod(period) || !Supported(kind) {
		return false, nil
	}
	for i, file := range a.files(kind, period) {
		pages, err := a.pages(ctx, file)
		if err != nil {
			return false, err
		}
		if _, err := lookupPage(pages, accounts[i]); err != nil {
			return false, nil
		}
	}
	return true, nil
}

func (a *Archive) pages(ctx context.Context, file string) (map[string]int, error) {
	select {
	case a.indexLock <- struct{}{}:
		defer func() { <-a.indexLock }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	folder, err := os.Lstat(filepath.Dir(file))
	if err != nil || !folder.IsDir() {
		return nil, ErrMissing
	}
	st, err := os.Lstat(file)
	if err != nil || !st.Mode().IsRegular() {
		return nil, ErrMissing
	}
	if c, ok := a.indexes[file]; ok && os.SameFile(c.info, st) && c.info.Size() == st.Size() && c.info.ModTime().Equal(st.ModTime()) {
		return c.pages, nil
	}
	work, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	output, err := exec.CommandContext(work, "pdftotext", "-enc", "UTF-8", file, "-").Output()
	if err != nil {
		return nil, err
	}
	pages := pageIndex(string(output))
	if len(a.indexes) >= 64 {
		clear(a.indexes)
	}
	a.indexes[file] = cachedPages{st, pages}
	return pages, nil
}
