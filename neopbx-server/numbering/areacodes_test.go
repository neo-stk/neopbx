package numbering

import "testing"

func TestSubscriberLeavesTheAreaCodeOut(t *testing.T) {
	de, err := Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(areaCodes()["DE"]); n != 5202 {
		t.Errorf("%d German area codes, the Bundesnetzagentur lists 5202", n)
	}
	// Haan's code 02129 starts with Solingen's 0212, and Groß Glienicke's has
	// five digits
	for code, local := range map[string]string{"30": "23125000", "2129": "1234", "212": "81234", "33201": "12345"} {
		if got, ok := de.Subscriber("+49" + code + local); got != local || !ok {
			t.Errorf("0%s %s: %q %v", code, local, got, ok)
		}
	}
	for what, e164 := range map[string]string{"a mobile": "+4917139200001", "toll-free": "+498001110111", "Austria": "+4310345678", "an area code alone": "+4930"} {
		if got, ok := de.Subscriber(e164); ok || got != "" {
			t.Errorf("%s: %q, want none", what, got)
		}
	}
	at, err := Get("AT")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := at.Subscriber("+4310345678"); ok || at.HasAreaCodes() {
		t.Errorf("Austria's area codes are not known here, got %q", got)
	}
}
