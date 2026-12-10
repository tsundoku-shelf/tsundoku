package metadata_test

import (
	"testing"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

func TestCredentialFields(t *testing.T) {
	single := metadata.Info{ID: "a"}
	if f := single.Fields(); len(f) != 1 || f[0].Name != "api_key" || !f[0].Secret {
		t.Errorf("default field %+v", f)
	}
	if err := metadata.ValidateCredentials(single, "any key at all"); err != nil {
		t.Error("a single field takes the value as it is:", err)
	}
	two := metadata.Info{ID: "b", CredentialFields: []metadata.CredentialField{{Name: "username", Label: "username"}, {Name: "password", Label: "password", Secret: true}}}
	m, err := metadata.ParseCredentials(two, `{"username":" me ","password":"p w","extra":"x"}`)
	if err != nil || m["username"] != "me" || m["password"] != "p w" || len(m) != 2 {
		t.Errorf("%v %v", m, err)
	}
	for _, bad := range []string{"", "key", "[]", `{"username":"me"}`, `{"username":"me","password":""}`, `{"username":1,"password":"x"}`} {
		if err := metadata.ValidateCredentials(two, bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}
