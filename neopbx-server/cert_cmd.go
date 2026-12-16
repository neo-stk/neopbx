package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

const certUsage = `cert status | check --cert FILE [--key FILE] [--host NAME] | import --cert FILE [--key FILE] [--no-use] | self-signed`

// runCert is "cert": the certificate store on this machine, for a shell
// on the server (neopbx local cert ...). It works on the data folder and
// the database directly; the running server takes a change within a
// minute, or at once on SIGHUP.
func runCert(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server "+certUsage)
		return exitUsage
	}
	switch args[0] {
	case "status":
		return certStatus(args[1:], stdout, stderr)
	case "check", "import":
		return certFiles(args[0], args[1:], stdout, stderr)
	case "self-signed":
		return certSelfSigned(args[1:], stdout, stderr)
	}
	fmt.Fprintln(stderr, "usage: neopbx-server "+certUsage)
	return exitUsage
}

// certConfig reads the settings with the saved ones, as the server does.
func certConfig(ctx context.Context) (*config.Config, *store.DB, error) {
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		return nil, nil, err
	}
	db, err := store.Open(ctx, cfg.Database, cfg.DatabasePath)
	if err != nil {
		return nil, nil, err
	}
	saved, err := db.AllConfig(ctx)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	if cfg, err = config.Load(os.Getenv, saved); err != nil {
		db.Close()
		return nil, nil, err
	}
	return cfg, db, nil
}

func printInfo(w io.Writer, i certs.Info, now time.Time) {
	fmt.Fprintf(w, "  names:       %s\n", strings.Join(i.Names, ", "))
	fmt.Fprintf(w, "  issuer:      %s\n", i.Issuer)
	fmt.Fprintf(w, "  valid:       %s to %s (%d days left)\n", i.NotBefore.UTC().Format(time.RFC3339), i.NotAfter.UTC().Format(time.RFC3339), max(int(i.NotAfter.Sub(now).Hours()/24), 0))
	fmt.Fprintf(w, "  key:         %s\n", i.KeyType)
	fmt.Fprintf(w, "  sha256:      %s\n", i.Fingerprint)
}

// certStatus prints the chosen source and each source's certificate.
func certStatus(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server cert status")
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cfg, db, err := certConfig(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	defer db.Close()
	now := time.Now()
	st := certs.NewStore(cfg.DataDir)
	fmt.Fprintf(stdout, "Source: %s. Public host: %s. Store: %s\n", cfg.CertSource, orNone(cfg.PublicHost), st.Path())
	for _, src := range certs.Sources {
		var b *certs.Bundle
		var err error
		if src == certs.SourceFiles {
			if cfg.CertFile == "" {
				continue
			}
			b, err = certs.Parse(readOrNil(cfg.CertFile), readOrNil(cfg.CertKeyFile))
		} else {
			b, err = st.Load(src)
		}
		switch {
		case err != nil:
			fmt.Fprintf(stdout, "%s: does not read: %v\n", src, err)
		case b == nil:
			fmt.Fprintf(stdout, "%s: none\n", src)
		default:
			fmt.Fprintf(stdout, "%s:\n", src)
			printInfo(stdout, b.Info, now)
			if err := certs.Check(b, now, cfg.PublicHost); err != nil {
				fmt.Fprintf(stdout, "  not usable:  %v\n", err)
			}
		}
	}
	return exitOK
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

func readOrNil(path string) []byte {
	b, _ := os.ReadFile(path)
	return b
}

// certFiles is "cert check" (read and check the files, change nothing)
// and "cert import" (keep them as the uploaded certificate and, unless
// --no-use, switch to it).
func certFiles(cmd string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cert "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	certFile := fs.String("cert", "", "the certificate with its chain (PEM)")
	keyFile := fs.String("key", "", "the private key (PEM); the certificate file when empty")
	host := fs.String("host", "", "check against this host name instead of the public host")
	noUse := fs.Bool("no-use", false, "keep it without switching to it (import)")
	if err := fs.Parse(args); err != nil || *certFile == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server "+certUsage)
		return exitUsage
	}
	if *keyFile == "" {
		*keyFile = *certFile
	}
	certPEM, err := os.ReadFile(*certFile)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	keyPEM, err := os.ReadFile(*keyFile)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	b, err := certs.Parse(certPEM, keyPEM)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: the certificate is refused: %v\n", err)
		return exitFailed
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	check := *host
	var db *store.DB
	var cfg *config.Config
	if cmd == "import" || check == "" {
		if cfg, db, err = certConfig(ctx); err != nil {
			fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
			return exitFailed
		}
		defer db.Close()
		if check == "" {
			check = cfg.PublicHost
		}
	}
	now := time.Now()
	if err := certs.Check(b, now, check); err != nil {
		fmt.Fprintf(stderr, "neopbx-server: the certificate is refused: %v\n", err)
		return exitFailed
	}
	fmt.Fprintln(stdout, "The certificate and the key fit:")
	printInfo(stdout, b.Info, now)
	if cmd == "check" {
		return exitOK
	}
	st := certs.NewStore(cfg.DataDir)
	if err := st.Save(certs.SourceUploaded, b); err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	ownLikeTheDataFolder(cfg.DataDir, st.Path())
	err = db.InTx(ctx, func(tx *store.Tx) error {
		if !*noUse {
			if err := store.PutConfig(ctx, tx, "certs.source", string(certs.SourceUploaded), now); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaLocal, Name: "neopbx local"}, auditlog.Entry{
			Action: "certificate.imported", TargetType: "certificate",
			Details: map[string]any{"names": b.Info.Names, "fingerprint_sha256": b.Info.Fingerprint, "use": !*noUse}})
	})
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	fmt.Fprintln(stdout, "Kept as the uploaded certificate. The running server takes it within a minute (or at once on SIGHUP).")
	return exitOK
}

// certSelfSigned replaces the self-signed certificate.
func certSelfSigned(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "usage: neopbx-server cert self-signed")
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cfg, db, err := certConfig(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	defer db.Close()
	b, err := certs.SelfSigned(cfg.PublicHost, time.Now())
	if err == nil {
		st := certs.NewStore(cfg.DataDir)
		err = st.Save(certs.SourceSelfSigned, b)
		ownLikeTheDataFolder(cfg.DataDir, st.Path())
	}
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
		return exitFailed
	}
	_ = auditlog.Write(ctx, db, auditlog.Actor{Via: auditlog.ViaLocal, Name: "neopbx local"}, auditlog.Entry{
		Action: "certificate.self_signed_made", TargetType: "certificate",
		Details: map[string]any{"names": b.Info.Names, "fingerprint_sha256": b.Info.Fingerprint}})
	fmt.Fprintln(stdout, "Made a new self-signed certificate:")
	printInfo(stdout, b.Info, time.Now())
	return exitOK
}

// ownLikeTheDataFolder gives what root wrote in the store the data
// folder's owner, so the server (another user) can read it.
func ownLikeTheDataFolder(dataDir, dir string) {
	if os.Geteuid() != 0 {
		return
	}
	fi, err := os.Stat(dataDir)
	if err != nil {
		return
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	_ = filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err == nil {
			_ = os.Lchown(p, int(st.Uid), int(st.Gid))
		}
		return nil
	})
}
