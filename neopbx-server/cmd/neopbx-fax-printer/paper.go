package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
)

// maxPaper is the largest document the app hands over to print.
const maxPaper = 64 << 20

// paperPrintersCmd writes this computer's printers for the app to offer
// (docs/fax.md, Through a computer).
func paperPrintersCmd(args []string) int {
	f := flag.NewFlagSet("paper-printers", flag.ExitOnError)
	dir := f.String("dir", "", "the app's folder for the printer")
	_ = f.Parse(args)
	if *dir == "" {
		usage()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	id, name, printers, err := faxprinter.NewLocal(*dir).Offer(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if printers == nil {
		printers = []faxprinter.LocalPrinter{}
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"computer": id, "name": name, "printers": printers})
	return 0
}

// paperPrintCmd prints the fax on standard input, or follows it when it was
// given before, and writes a line for each change until it ended.
func paperPrintCmd(args []string) int {
	f := flag.NewFlagSet("paper-print", flag.ExitOnError)
	dir := f.String("dir", "", "the app's folder for the printer")
	j := faxprinter.LocalJob{}
	f.StringVar(&j.ID, "job", "", "the server's number of the job")
	f.StringVar(&j.Printer, "printer", "", "the printer's name in the system")
	f.IntVar(&j.Copies, "copies", 1, "copies")
	f.BoolVar(&j.TwoSided, "two-sided", false, "print on both sides")
	_ = f.Parse(args)
	if *dir == "" || j.Printer == "" || j.Copies < 1 || j.Copies > 10 {
		usage()
	}
	var err error
	if j.PDF, err = io.ReadAll(io.LimitReader(os.Stdin, maxPaper)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	out := json.NewEncoder(os.Stdout)
	if err := faxprinter.NewLocal(*dir).Print(ctx, j, func(s faxprinter.LocalState) { _ = out.Encode(s) }); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
