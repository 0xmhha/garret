package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/0xmhha/garret/internal/audit"
	"github.com/0xmhha/garret/internal/config"
	"github.com/0xmhha/garret/internal/datadir"
	"github.com/0xmhha/garret/internal/id"
	"github.com/0xmhha/garret/internal/store"
	"github.com/0xmhha/garret/internal/store/sqlcgen"
)

// Audit record of a join mode change; it is a server-level event without
// an actor, because the command runs on the host without signing in.
const (
	joinModeChangedAction = "server.join_mode_changed"
	joinModeSubjectKind   = "server"
)

var errNoDataDir = errors.New("the data directory does not exist; start garret serve once first")

// adminJoinMode shows the kept join mode, or changes it from the data
// directory (decisions.md D14). The change takes effect at the next start.
func adminJoinMode(args []string, d deps) int {
	const cmd = "admin join-mode"
	env := config.Environment{OS: d.platform.GOOS, Home: d.platform.Home, XDGDataHome: os.Getenv("XDG_DATA_HOME"), Hostname: d.hostname}
	fset := flag.NewFlagSet(cmd, flag.ContinueOnError)
	data := fset.String("data", config.DefaultDataDir(env), "data directory of the server")
	if code, done := parseFlags(fset, modeSynopsis, args, d.stdout, d.stderr); done {
		return code
	}
	if fset.NArg() > 1 {
		_, _ = fmt.Fprintln(d.stderr, "usage: "+modeSynopsis)
		return exitUsage
	}
	var target joinMode
	if fset.NArg() == 1 {
		var err error
		if target, err = parseJoinMode(fset.Arg(0)); err != nil {
			_, _ = fmt.Fprintf(d.stderr, "garret %s: %v\nusage: %s\n", cmd, err, modeSynopsis)
			return exitUsage
		}
	}
	if _, err := os.Stat(*data); errors.Is(err, fs.ErrNotExist) {
		return fail(d, cmd, errNoDataDir)
	}
	dir, err := datadir.Open(*data)
	if err != nil {
		return fail(d, cmd, err)
	}
	kept, err := keptJoinMode(dir)
	if err != nil && target == "" {
		return fail(d, cmd, err)
	}
	switch {
	case target == "" && kept == "":
		_, _ = fmt.Fprintln(d.stdout, "No join mode is kept yet; garret serve asks on its first start.")
		return exitOK
	case target == "":
		_, _ = fmt.Fprintf(d.stdout, "Join mode: %s\n", describeJoinMode(kept))
		return exitOK
	case target == kept:
		_, _ = fmt.Fprintf(d.stdout, "The join mode is already %s.\n", describeJoinMode(kept))
		return exitOK
	}
	locked, err := changeJoinMode(context.Background(), d, dir, kept, target)
	if err != nil {
		return fail(d, cmd, err)
	}
	_, _ = fmt.Fprintf(d.stdout, "Join mode: %s, from the next start of garret serve. Restart a running server to apply it.\n",
		describeJoinMode(target))
	if len(locked) > 0 {
		_, _ = fmt.Fprintf(d.stdout, "warning: these accounts have no active client certificate and cannot sign in while client certificates are on: %s\n",
			strings.Join(locked, ", "))
	}
	return exitOK
}

// changeJoinMode keeps target in dir and records the change in the audit
// log in one transaction, so a failed write leaves no record. When target
// is enroll it returns the enabled accounts without an active certificate.
func changeJoinMode(ctx context.Context, d deps, dir *datadir.Dir, from, to joinMode) ([]string, error) {
	db, err := store.Open(ctx, dir.DBPath())
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	ids, err := id.NewGenerator(d.clock, rand.Reader)
	if err != nil {
		return nil, err
	}
	rec := audit.NewRecorder(ids, d.clock)
	var locked []string
	err = db.WriteTx(ctx, func(tx *sql.Tx) error {
		if to == joinEnroll {
			if locked, err = sqlcgen.New(tx).ListUsernamesWithoutActiveCertificate(ctx, d.clock.Now().UnixMilli()); err != nil {
				return err
			}
		}
		if err := rec.Record(ctx, tx, audit.Event{Action: joinModeChangedAction, SubjectKind: joinModeSubjectKind,
			SubjectID: joinModeFile, Data: map[string]any{"from": string(from), "to": string(to)}}); err != nil {
			return err
		}
		return keepJoinMode(dir, to)
	})
	return locked, err
}

// describeJoinMode names a mode with what it means for client certificates.
func describeJoinMode(m joinMode) string {
	if m == joinEnroll {
		return "enroll (client certificates on)"
	}
	return "browser (client certificates off)"
}
