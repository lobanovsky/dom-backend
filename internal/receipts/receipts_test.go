package receipts

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestPrintOrder(t *testing.T) {
	a := New("/archive")
	pair := func(kind string, n int) Pair {
		return Pair{Kind: kind, Accounts: [2]map[string]bool{{fmt.Sprintf("%010d", n): true}, {fmt.Sprintf("%010d", n+10): true}}}
	}
	items := []Pair{pair("apartment", 1), pair("parking_space", 2), pair("commercial", 3)}
	reads := 0
	read := func(file string) (string, error) {
		reads++
		if strings.Contains(file, "кап-ремонт") {
			return "Лицевой счёт: 0000000011\fЛицевой счёт: 0000000013\fЛицевой счёт: 0000000012", nil
		}
		return "Лицевой счет: 0000000003\fЛицевой счет: 0000000002\fЛицевой счет: 0000000001", nil
	}
	args, err := a.pageArgs("2026-12", items, read)
	if err != nil || reads != 4 || len(args) != 14 {
		t.Fatal(args, reads, err)
	}
	for i, want := range []string{"3", "1", "2", "3", "1", "2"} {
		if args[3+i*2] != want || strings.Contains(args[2+i*2], "кап-ремонт") != (i%2 == 1) {
			t.Fatal(args)
		}
	}
	if _, e := a.pageArgs("2026-12", append(items, pair("apartment", 4)), read); !errors.Is(e, ErrMissing) {
		t.Fatal(e)
	}
	if _, e := a.pageArgs("2026-12", append(items, items[0]), read); !errors.Is(e, ErrAmbiguous) {
		t.Fatal(e)
	}
	if _, e := lookupPage(pageIndex("Лицевой счёт: 0000000001\fЛицевой счёт: 0000000001"), items[0].Accounts[0]); !errors.Is(e, ErrAmbiguous) {
		t.Fatal(e)
	}
}
