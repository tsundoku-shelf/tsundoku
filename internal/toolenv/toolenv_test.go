package toolenv

import (
	"strings"
	"testing"
)

func TestEnvIsMinimal(t *testing.T) {
	t.Setenv("TSUNDOKU_OIDC_CLIENT_SECRET", "secret")
	for _, kv := range Env() {
		if strings.HasPrefix(kv, "TSUNDOKU_") || strings.Contains(kv, "secret") {
			t.Errorf("leaked %q", kv)
		}
	}
}

func TestCommandKeepsArgs(t *testing.T) {
	name, argv := Command("/bin/tool", []string{"a", "b"}, true)
	if len(argv) < 2 || argv[len(argv)-1] != "b" || argv[len(argv)-2] != "a" {
		t.Errorf("args lost: %s %v", name, argv)
	}
}
