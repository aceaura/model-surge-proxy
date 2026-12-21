package egress

import (
	"context"
	"testing"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/internal/testkit"
	"github.com/aceaura/model-surge-proxy/backend/store"
)

func TestReassignPortsIntegration(t *testing.T) {
	pool := testkit.PostgresPool(t)
	ctx := context.Background()
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	repo := NewRepo(pool, nil)
	if _, err := pool.Exec(ctx, `INSERT INTO subscriptions (id,name,url) VALUES ('sub_1','Sub','http://example.com/sub')`); err != nil {
		t.Fatalf("seed subscription: %v", err)
	}
	for i, row := range []struct {
		id   string
		port int
	}{{"egr_a", 17890}, {"egr_b", 17891}, {"egr_c", 17892}} {
		if _, err := pool.Exec(ctx, `INSERT INTO egresses
			(id,name,subscription_id,node_name,listen_port,username,password) VALUES
			($1,$2,'sub_1','node-a',$3,'u','p')`, row.id, row.id+"-name", row.port); err != nil {
			t.Fatalf("seed egress %d: %v", i, err)
		}
	}

	previous, assigned, err := repo.ReassignPorts(ctx, 18000, 18002)
	if err != nil {
		t.Fatalf("reassign: %v", err)
	}
	if len(previous) != 3 || previous["egr_a"] != 17890 || previous["egr_c"] != 17892 {
		t.Fatalf("previous ports mismatch: %#v", previous)
	}
	if assigned["egr_a"] != 18000 || assigned["egr_b"] != 18001 || assigned["egr_c"] != 18002 {
		t.Fatalf("assigned ports must follow stable order: %#v", assigned)
	}
	value, err := repo.Get(ctx, "egr_b")
	if err != nil || value.ListenPort != 18001 {
		t.Fatalf("persisted port = %d, %v", value.ListenPort, err)
	}

	if err := repo.RestorePorts(ctx, previous); err != nil {
		t.Fatalf("restore: %v", err)
	}
	value, err = repo.Get(ctx, "egr_b")
	if err != nil || value.ListenPort != 17891 {
		t.Fatalf("restored port = %d, %v", value.ListenPort, err)
	}

	// Only one free port for three egresses must fail without changes.
	if _, _, err := repo.ReassignPorts(ctx, 18003, 18003); apperr.CodeOf(err) != apperr.InvalidRequest {
		t.Fatalf("insufficient range error = %v", err)
	}
	value, err = repo.Get(ctx, "egr_a")
	if err != nil || value.ListenPort != 17890 {
		t.Fatalf("failed reassignment must not change ports: %d, %v", value.ListenPort, err)
	}
}
