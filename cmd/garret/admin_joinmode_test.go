package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xmhha/garret/internal/datadir"
	"github.com/0xmhha/garret/internal/store"
	"github.com/0xmhha/garret/internal/store/sqlcgen"
)

// newDataDir returns a data directory with a migrated database holding
// one enabled member without a client certificate.
func newDataDir(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "data")
	dir, err := datadir.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, err := store.Open(ctx, dir.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	err = db.WriteTx(ctx, func(tx *sql.Tx) error {
		return sqlcgen.New(tx).InsertUser(ctx, sqlcgen.InsertUserParams{ID: "u1", Username: "carol", DisplayName: "Carol",
			PasswordHash: "x", Role: "member", CreatedAt: 1})
	})
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// joinModeEvents returns the "from>to" pairs of the recorded changes.
func joinModeEvents(t *testing.T, root string) []string {
	t.Helper()
	dir, err := datadir.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, err := store.Open(ctx, dir.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var got []string
	err = db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT json_extract(data, '$.from') || '>' || json_extract(data, '$.to')
			FROM audit_events WHERE action = ? AND actor_id IS NULL ORDER BY created_at, id`, joinModeChangedAction)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return err
			}
			got = append(got, s)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAdminJoinMode(t *testing.T) {
	root := newDataDir(t)
	steps := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
		wantKept string // "" means no file
		noOut    string
	}{
		{name: "show before the first start", wantCode: exitOK, wantOut: "No join mode is kept yet"},
		{name: "unknown mode", args: []string{"maybe"}, wantCode: exitUsage, wantOut: "join mode must be enroll or browser"},
		{name: "two modes", args: []string{"enroll", "browser"}, wantCode: exitUsage, wantOut: "usage: "},
		{name: "change to browser", args: []string{"browser"}, wantCode: exitOK, wantOut: "Join mode: browser (client certificates off), from the next start",
			wantKept: "browser\n", noOut: "warning"},
		{name: "show", wantCode: exitOK, wantOut: "Join mode: browser", wantKept: "browser\n"},
		{name: "same mode again", args: []string{"browser"}, wantCode: exitOK, wantOut: "already browser", wantKept: "browser\n"},
		{name: "back to enroll warns about accounts without certificates", args: []string{"enroll"}, wantCode: exitOK,
			wantOut: "cannot sign in while client certificates are on: carol", wantKept: "enroll\n"},
	}
	for _, s := range steps {
		d, _, _, out := depsFor(t, t.TempDir())
		code := runWith(append([]string{"admin", "join-mode", "--data", root}, s.args...), d)
		if code != s.wantCode || !strings.Contains(out.String(), s.wantOut) {
			t.Fatalf("%s: exit %d, want %d with %q:\n%s", s.name, code, s.wantCode, s.wantOut, out)
		}
		if s.noOut != "" && strings.Contains(out.String(), s.noOut) {
			t.Fatalf("%s: output has %q:\n%s", s.name, s.noOut, out)
		}
		b, err := os.ReadFile(filepath.Join(root, joinModeFile))
		if s.wantKept == "" && err == nil || s.wantKept != "" && string(b) != s.wantKept {
			t.Fatalf("%s: kept %q (%v), want %q", s.name, b, err, s.wantKept)
		}
	}
	if got := joinModeEvents(t, root); strings.Join(got, ",") != ">browser,browser>enroll" {
		t.Fatalf("audit events %q", got)
	}
}

func TestAdminJoinModeReplacesAnUnknownValue(t *testing.T) {
	root := newDataDir(t)
	if err := os.WriteFile(filepath.Join(root, joinModeFile), []byte("maybe\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, _, _, out := depsFor(t, t.TempDir())
	if code := runWith([]string{"admin", "join-mode", "--data", root}, d); code != exitError ||
		!strings.Contains(out.String(), "run garret admin join-mode to choose again") {
		t.Fatalf("show unknown value exit %d:\n%s", code, out)
	}
	d, _, _, out = depsFor(t, t.TempDir())
	if code := runWith([]string{"admin", "join-mode", "--data", root, "browser"}, d); code != exitOK {
		t.Fatalf("replace unknown value exit %d:\n%s", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(root, joinModeFile)); string(b) != "browser\n" {
		t.Fatalf("kept %q", b)
	}
}

func TestAdminJoinModeWithoutDataDir(t *testing.T) {
	d, _, _, out := depsFor(t, t.TempDir())
	missing := filepath.Join(t.TempDir(), "data")
	if code := runWith([]string{"admin", "join-mode", "--data", missing, "browser"}, d); code != exitError ||
		!strings.Contains(out.String(), "start garret serve once first") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if _, err := os.Stat(missing); err == nil {
		t.Fatal("the command created the data directory")
	}
}
