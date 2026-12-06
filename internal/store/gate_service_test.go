package store

import (
	"context"
	"errors"
	"testing"
)

func TestRenameServiceAccess(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	gate := NewGate(pool)
	const phone = "79990009137"
	var id int64
	for _, name := range []string{"Старое описание", "Другое описание"} {
		var rowID int64
		err := pool.QueryRow(ctx, `INSERT INTO gate_service_accesses(category,name,phone) VALUES('staff',$1,$2) RETURNING id`, name, phone).Scan(&rowID)
		if err != nil {
			t.Fatal(err)
		}
		cleanup(t, pool, "gate_service_accesses", rowID)
		id = rowID
	}
	if _, err := pool.Exec(ctx, `INSERT INTO gate_service_access_zones(access_id,zone,status) VALUES($1,'parking','revoked')`, id); err != nil {
		t.Fatal(err)
	}
	if err := gate.RenameServiceAccess(ctx, id, "   "); !errors.Is(err, ErrInvalid) {
		t.Fatalf("blank name: %v", err)
	}
	if err := gate.RenameServiceAccess(ctx, -1, "Электрик"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing access: %v", err)
	}
	if err := gate.RenameServiceAccess(ctx, id, "  Электрик  "); err != nil {
		t.Fatal(err)
	}
	var renamed int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM gate_service_accesses WHERE phone=$1 AND name='Электрик'`, phone).Scan(&renamed); err != nil || renamed != 2 {
		t.Fatalf("renamed %d rows: %v", renamed, err)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM gate_service_access_zones WHERE access_id=$1 AND zone='parking'`, id).Scan(&status); err != nil || status != "revoked" {
		t.Fatalf("zone status %q: %v", status, err)
	}
}
