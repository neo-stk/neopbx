package widget

import (
	"errors"
	"testing"
)

// One address holds at most UploadsPerAddressAtOnce of the server's
// UploadsAtOnce reads, so a few slow senders cannot take every slot (#616).
func TestAnAddressHoldsOneUploadAtATime(t *testing.T) {
	s := NewService(Options{})
	pia := Visitor{Address: "198.51.100.65"}
	release, err := s.uploadSlot(pia)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.uploadSlot(pia); !errors.Is(err, ErrFilesRateLimited) {
		t.Fatalf("a second upload of the address at once: %v", err)
	}
	var others []func()
	for i := 0; i < UploadsAtOnce-1; i++ {
		r, err := s.uploadSlot(Visitor{Address: "198.51.100." + string(rune('1'+i))})
		if err != nil {
			t.Fatalf("another address %d: %v", i, err)
		}
		others = append(others, r)
	}
	if _, err := s.uploadSlot(Visitor{Address: "203.0.113.9"}); !errors.Is(err, ErrFilesRateLimited) {
		t.Fatalf("an upload over the server's at once: %v", err)
	}
	release()
	again, err := s.uploadSlot(pia)
	if err != nil {
		t.Fatalf("the address after its upload ended: %v", err)
	}
	again()
	for _, r := range others {
		r()
	}
	if _, err := s.uploadSlot(Visitor{Address: "203.0.113.9"}); err != nil {
		t.Fatalf("a slot after all were given back: %v", err)
	}
}
