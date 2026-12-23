//go:build calls

package calls_test

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// The menus of two companies say the same prompt, each in the voice of its
// own prompt set, also where the second one's menu names a set of the
// first (#231).
func TestAMenuSpeaksWithItsDepartmentsPromptSet(t *testing.T) {
	t.Parallel()
	sales, support := phonefarm.Tones[5], phonefarm.Tones[6]
	lib := prompts.NewLibrary(prompts.MustLoad())
	lib.SetRecordings(map[prompts.CustomKey]string{
		{Set: 3, Language: "en", Sound: "ivr.welcome"}: recorded("sales"),
		{Set: 4, Language: "en", Sound: "ivr.welcome"}: recorded("support"),
	}, prompts.Sets{Departments: map[string]int64{"1": 3, "2": 4}, MultiCompany: true, Owners: map[int64]string{3: "1", 4: "2"}})

	first, second := salesMenu(), salesMenu()
	first.DepartmentID = 1
	first.Options = []ivr.Option{{Key: "1", Action: ivr.ActionDestination, Destination: &calling.Destination{Kind: ivr.Kind, ID: "2"}}}
	second.ID, second.Number, second.DepartmentID, second.PromptSetID = 2, "501", 2, "3"

	pbx := calls.Start(t, librarySetup(menuStore{1: first, 2: second}, lib, func(*ivr.Resolver) {}, nil))
	putMedia(t, pbx, recordings(map[string]float64{"sales": sales, "support": support}))

	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, sales))
	must(t, out.SendDTMF(ctx, "1"))
	must(t, out.HearsOnly(ctx, support))
	must(t, out.Hangup(ctx))
	if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	pbx.AssertIdle(ctx)
}
