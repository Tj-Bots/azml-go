package types

import "testing"

func TestAutoLeechOnByItself(t *testing.T) {
	u := &UserSettings{}
	u.AutoLeechOnByItself()
	if !u.AutoLeech {
		t.Fatal("not turned on")
	}
	u = &UserSettings{AutoLeechSet: true}
	u.AutoLeechOnByItself()
	if u.AutoLeech {
		t.Fatal("turned on although he turned it off")
	}
}
