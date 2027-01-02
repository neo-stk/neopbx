package exportfile

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/serverzone"
)

func TestCSVShape(t *testing.T) {
	data, err := CSV([]string{"id", "note", "at"}, [][]string{
		{"1", "a, b", Time(time.Date(2026, 12, 2, 14, 3, 5, 123456789, time.FixedZone("CET", 3600)))},
		{"2", "line\nbreak", ""},
		{"3", "carriage\rreturn", `say "hi"`},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("\xef\xbb\xbf")) {
		t.Fatalf("no byte order mark: %q", data[:8])
	}
	want := "\xef\xbb\xbfid,note,at\r\n1,\"a, b\",2026-12-02T13:03:05.123Z\r\n2,\"line\nbreak\",\r\n3,\"carriage\rreturn\",\"say \"\"hi\"\"\"\r\n"
	if string(data) != want {
		t.Fatalf("csv = %q\nwant %q", data, want)
	}
	rows, err := Read(data, ',')
	if err != nil {
		t.Fatal(err)
	}
	if rows[0][0] != "id" || rows[1][2] != "2026-12-02T13:03:05.123Z" || rows[2][1] != "line\nbreak" || rows[3][1] != "carriage\rreturn" || rows[3][2] != `say "hi"` {
		t.Fatalf("read back %q", rows)
	}
}

func TestEmptyCSVIsTheMarkAlone(t *testing.T) {
	var buf bytes.Buffer
	if err := NewWriter(&buf).Flush(); err != nil {
		t.Fatal(err)
	}
	if buf.String() != BOM {
		t.Fatalf("empty csv = %q", buf.String())
	}
}

func TestSemicolon(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriterSep(&buf, ';')
	_ = w.Write([]string{"a", "b;c"})
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if buf.String() != BOM+"a;\"b;c\"\r\n" {
		t.Fatalf("csv = %q", buf.String())
	}
}

func TestTextAndUnText(t *testing.T) {
	for in, want := range map[string]string{
		"=1+1": "'=1+1", "+x": "'+x", "-1": "'-1", "@a": "'@a", "\tx": "'\tx", "plain": "plain", "": "", "'=x": "''=x", "'plain": "'plain",
	} {
		if got := Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
		if back := UnText(Text(in)); back != in {
			t.Errorf("UnText(Text(%q)) = %q", in, back)
		}
	}
}

func TestTime(t *testing.T) {
	if Time(time.Time{}) != "" || TimeOf(nil) != "" {
		t.Fatal("unset time is not empty")
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if got := Time(at); got != "2026-01-02T03:04:05.000Z" {
		t.Fatalf("Time = %q", got)
	}
	back, err := ParseTime(Time(at))
	if err != nil || !back.Equal(at) {
		t.Fatalf("ParseTime = %v, %v", back, err)
	}
}

func TestAmountAndInt(t *testing.T) {
	if got := Amount(123450, "EUR"); got != "1234.50" {
		t.Errorf("Amount EUR = %q", got)
	}
	if got := Amount(1235, "JPY"); got != "1235" {
		t.Errorf("Amount JPY = %q", got)
	}
	if got := Int(1234567); got != "1234567" {
		t.Errorf("Int = %q", got)
	}
}

func TestNameTakesTheServerDay(t *testing.T) {
	auckland, err := time.LoadLocation("Pacific/Auckland")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(serverzone.Swap(auckland))
	// 20:00 UTC on 2 December is 09:00 on 3 December in Auckland.
	now := time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC)
	if got := Name("call-records", "csv", now); got != "call-records-2026-12-03.csv" {
		t.Fatalf("Name = %q", got)
	}
	if !strings.HasSuffix(Name("x", "pdf", now), "-2026-12-03.pdf") {
		t.Fatal("pdf name")
	}
}

func TestPeriodName(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	first := time.Date(2026, 10, 31, 23, 0, 0, 0, time.UTC) // 1 November in Berlin
	if got := PeriodName("calls-report", "csv", first, first.Add(time.Hour), berlin); got != "calls-report-2026-11-01.csv" {
		t.Errorf("one day: %q", got)
	}
	if got := PeriodName("calls-report", "csv", first, first.AddDate(0, 0, 29), berlin); got != "calls-report-2026-11-01--2026-11-30.csv" {
		t.Errorf("a month: %q", got)
	}
}
