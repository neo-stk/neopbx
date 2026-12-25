package main

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
)

// allLanguages is a folder with every language: en has the texts given,
// the others a German-like copy, then the changes are laid over it.
func allLanguages(en string, others string, changes map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for _, l := range i18n.Languages {
		text := others
		if l.Code == "en" {
			text = en
		}
		fsys[l.Code+".json"] = &fstest.MapFile{Data: []byte(text)}
	}
	for name, text := range changes {
		if text == "" {
			delete(fsys, name)
			continue
		}
		fsys[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return fsys
}

const enJSON = `{"meta":{"lang":"en"},"common":{"save":"Save","ok":"OK"},"calls":{"count":"{count} calls","count#one":"{count} call"}}`
const deJSON = `{"meta":{"lang":"xx"},"common":{"save":"Speichern","ok":"OK"},"calls":{"count":"{count} Anrufe","count#one":"{count} Anruf","count#few":"{count} Anrufe"}}`

func TestI18nAuditPassesAWellKeptFolder(t *testing.T) {
	r, err := auditLanguages(allLanguages(enJSON, deJSON, nil))
	if err != nil || len(r.failures) > 0 || r.languages != 26 || r.keys != 4 {
		t.Fatalf("%+v %v", r, err)
	}
	if len(r.english) != 25 || !strings.HasSuffix(r.english[0], "common.ok") {
		t.Errorf("texts still in English: %v", r.english)
	}
}

func TestI18nAuditFindsEachProblem(t *testing.T) {
	for name, c := range map[string]struct {
		changes map[string]string
		want    string
	}{
		"missing key":   {map[string]string{"de.json": `{"meta":{"lang":"de"},"common":{"save":"Speichern"},"calls":{"count":"x"}}`}, "de.json lacks common.ok"},
		"extra key":     {map[string]string{"fr.json": strings.Replace(deJSON, `"ok":"OK"`, `"ok":"OK","more":"Plus"`, 1)}, "fr.json has common.more, which en.json lacks"},
		"empty text":    {map[string]string{"it.json": strings.Replace(deJSON, `"Speichern"`, `" "`, 1)}, "it.json: common.save is empty"},
		"broken file":   {map[string]string{"pl.json": `{"common":`}, "pl.json: unexpected end"},
		"number":        {map[string]string{"pl.json": `{"common":{"save":1}}`}, "pl.json: common.save is neither a text nor an object"},
		"missing file":  {map[string]string{"ja.json": ""}, "ja.json is missing (Japanese)"},
		"unknown file":  {map[string]string{"he.json": deJSON}, "he.json is no language file"},
		"lone plural":   {map[string]string{"cs.json": strings.Replace(deJSON, `}}`, `,"x#few":"y"}}`, 1)}, "the plural form calls.x#few stands next to no key"},
		"formal German": {map[string]string{"de.json": strings.Replace(deJSON, `"Speichern"`, `"Speichern Sie Ihre Datei"`, 1)}, `de.json: common.save says "Sie"`},
		"no en.json":    {map[string]string{"en.json": ""}, "en.json is missing"},
	} {
		r, err := auditLanguages(allLanguages(enJSON, deJSON, c.changes))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		found := false
		for _, f := range r.failures {
			if strings.Contains(f, c.want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: failures %v lack %q", name, r.failures, c.want)
		}
	}
}

func TestI18nAuditOfAnEmptyFolderPasses(t *testing.T) {
	for _, fsys := range []fstest.MapFS{{}, {".gitkeep": {}}} {
		r, err := auditLanguages(fsys)
		if err != nil || !r.empty || len(r.failures) != 0 {
			t.Errorf("%+v %v", r, err)
		}
	}
}
