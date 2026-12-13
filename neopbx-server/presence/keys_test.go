package presence

import (
	"errors"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func ptr(v int64) *int64 { return &v }

func TestKeysAreCheckedNumberedAndKeptInOrder(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		w := o.world()
		seen := w.SeenFrom(o.ben)
		visible := func(id int64) bool { x, ok := w.Extensions[id]; return ok && seen.Contains(x.DepartmentID) }
		keys, err := CheckKeys([]Key{
			{Kind: KeyLine},
			{Kind: KeyBLF, ExtensionID: ptr(o.ada), Label: " Ada "},
			{Kind: KeySpeedDial, Value: "+493023125000", Label: "Reception"},
			{Kind: KeyNone},
			{Kind: KeyDTMF, Value: "*1#"},
		}, visible)
		if err != nil {
			t.Fatal(err)
		}
		if keys[1].Position != 2 || keys[1].Label != "Ada" || keys[4].Position != 5 || keys[0].Line != 1 {
			t.Fatalf("keys %+v", keys)
		}
		o.tx(func(tx *store.Tx) error { return SetKeys(o.ctx, tx, o.dev[o.ben], keys) })
		got, err := Keys(o.ctx, db, o.dev[o.ben])
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 5 || got[1].Number != "201" || got[1].Name != "Ext 201" || *got[1].ExtensionID != o.ada || got[2].Value != "+493023125000" {
			t.Fatalf("read back %+v", got)
		}

		for name, c := range map[string]struct {
			key  Key
			want error
		}{
			"hidden target":  {Key{Kind: KeyBLF, ExtensionID: ptr(o.mira)}, ErrKeyTargetHidden},
			"no target":      {Key{Kind: KeyIntercom}, ErrKeyTargetMissing},
			"letters":        {Key{Kind: KeySpeedDial, Value: "call me"}, ErrKeyValueInvalid},
			"empty dial":     {Key{Kind: KeySpeedDial}, ErrKeyValueInvalid},
			"bad status":     {Key{Kind: KeyStatus, Value: "Out Now"}, ErrKeyValueInvalid},
			"unknown kind":   {Key{Kind: "door"}, ErrKeyKindInvalid},
			"line 17":        {Key{Kind: KeyLine, Line: 17}, ErrKeyLineInvalid},
			"label newline":  {Key{Kind: KeyNone, Label: "a\nb"}, ErrKeyLabelInvalid},
			"label too long": {Key{Kind: KeyNone, Label: "abcdefghijabcdefghijabcdefghijabcdefghijx"}, ErrKeyLabelInvalid},
		} {
			if _, err := CheckKeys([]Key{c.key}, visible); !errors.Is(err, c.want) {
				t.Errorf("%s: got %v, want %v", name, err, c.want)
			}
		}
		if _, err := CheckKeys(make([]Key, MaxKeys+1), visible); !errors.Is(err, ErrKeysTooMany) {
			t.Errorf("too many keys: %v", err)
		}

		// A deleted extension leaves its key in place without a target.
		o.tx(func(tx *store.Tx) error { _, err := o.calls.DeleteExtension(o.ctx, tx, o.ada); return err })
		got, _ = Keys(o.ctx, db, o.dev[o.ben])
		if len(got) != 5 || got[1].ExtensionID != nil || got[1].Kind != KeyBLF {
			t.Errorf("after the delete %+v", got)
		}
	})
}
