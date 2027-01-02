package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The managers' way back from an update puts the database from before it in
// place, for the server from before. What a restore does for the sign-ins
// (afterRestore) the newer server's binary does then, in two steps while no
// server runs: "way-back before" notes what the newer database knows has ended,
// "way-back after" ends the sign-ins of the older one and what has ended since.
// It never migrates, since the older server has to open the database. The way
// back goes on when a step fails, and the manager says so.

func init() {
	subcommands["way-back"] = subcommand{
		usage: "way-back before|after        for the managers' rollback: end the sign-ins of a database put back",
		run:   runWayBack, asOwner: true,
	}
}

func runWayBack(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("way-back", flag.ContinueOnError)
	fs.SetOutput(stderr)
	kept := fs.String("kept-at", "", "when the database that is put back was kept (RFC 3339)")
	run := fs.String("run", "", "the manager's run, the same in both steps")
	step := ""
	if len(args) > 0 {
		step, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 || step != "before" && step != "after" {
		fmt.Fprintln(stderr, "usage: neopbx-server "+subcommands["way-back"].usage)
		return exitUsage
	}
	until := time.Now()
	if t, err := time.Parse(time.RFC3339, *kept); err == nil {
		until = t
	}
	cfg, err := config.Load(os.Getenv, nil)
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		if step == "before" {
			err = backup.NoteEnded(ctx, backup.Env{Config: cfg}, until, *run)
		} else {
			err = afterWayBack(ctx, cfg, *run)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	return exitOK
}

func afterWayBack(ctx context.Context, cfg *config.Config, run string) error {
	e, noteErr := backup.TakeNoted(cfg.DataDir, run)
	db, err := backup.OpenInstall(ctx, backup.Env{Config: cfg})
	if err != nil {
		return err
	}
	if db == nil {
		return errors.New("there is no database")
	}
	defer db.Close()
	err = putBack(ctx, db, e)
	if e != nil && err == nil {
		// The Docker manager's restore left a note of its own with the same. The
		// next start would hold it against the entry putBack wrote
		if _, err := backup.TakeEnded(cfg.DataDir); err != nil {
			log.Printf("WARN: remove the note of the restore: %v", err)
		}
	}
	return errors.Join(noteErr, err)
}

// putBack is afterRestore for a database the managers put back; e may be nil.
func putBack(ctx context.Context, db *store.DB, e *backup.Ended) error {
	actor := localActor()
	if e != nil && e.AskedBy != "" {
		actor = auditlog.Actor{ID: e.AskedByID, Name: e.AskedBy, Via: auditlog.ViaSystem}
	}
	err := endSignIns(ctx, db)
	details := map[string]any{"database_put_back": true}
	if e != nil {
		k, carryErr := carryEnded(ctx, db, e, actor.ID, actor.Name, time.Now())
		k.audit(details)
		err = errors.Join(err, carryErr)
	} else {
		details["not_compared"] = allParts()
	}
	return errors.Join(err, auditlog.Write(ctx, db, actor, auditlog.Entry{Action: "update.go_back_requested", TargetType: "server", Details: details}))
}
