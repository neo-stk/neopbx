package contract

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The seed writes two calls to help lines (cmd/devseed, seedCalls): 116 123
// and 0800 111 0 111, with the number and without the mark, as an engine
// that knew no help lines wrote them. No answer of the suite may hold any
// form of those numbers, for any role: the call log and a call's page,
// the person's own calls, exports, reports, the audit log, the live
// calls (decision P86). And the calls must be there, marked, so this test
// cannot pass on empty goldens.
func TestNoGoldenHoldsTheNumberOfAHelpLine(t *testing.T) {
	// Every form, also with separators: a digit run that holds the number.
	forms := []*regexp.Regexp{
		regexp.MustCompile(`116\D{0,3}123`),
		regexp.MustCompile(`800\D{0,3}111\D{0,3}0\D{0,3}111`),
		regexp.MustCompile(`8001110111`),
	}
	marked := 0
	err := filepath.WalkDir(filepath.Join("testdata", "golden"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".json") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		// The answers, not what the suite sent (a case searches for the
		// number on purpose).
		var golden map[string]json.RawMessage
		if err := json.Unmarshal(b, &golden); err != nil {
			return err
		}
		delete(golden, "request")
		b, err = json.MarshalIndent(golden, "", " ")
		if err != nil {
			return err
		}
		text := string(b)
		for _, re := range forms {
			if loc := re.FindStringIndex(text); loc != nil {
				t.Errorf("%s holds a help line's number: ...%s...", path, text[max(0, loc[0]-80):min(len(text), loc[1]+40)])
			}
		}
		marked += strings.Count(text, `"help_line": true`)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if marked == 0 {
		t.Error("no golden shows a call to a help line: the seed's calls are missing, so this test proves nothing")
	}
}
