package buildinfo

import "testing"

func TestString(t *testing.T) {
	original := Version
	t.Cleanup(func() { Version = original })
	for _, test := range []struct{ version, want string }{
		{"", "开发版"},
		{"development", "开发版"},
		{"V261210_172400", "开发版"},
		{"V261210_172401", "V261210_172401"},
		{"V261210_172499", "V261210_172499"},
	} {
		Version = test.version
		if got := String(); got != test.want {
			t.Errorf("String() with Version=%q = %q, want %q", test.version, got, test.want)
		}
	}
}

func TestLinkedVersion(t *testing.T) {
	if Version == "" {
		t.Skip("run with -ldflags '-X ai-ppt-agent/internal/buildinfo.Version=V261210_172401' to check injection")
	}
	if !versionPattern.MatchString(Version) || String() != Version {
		t.Fatalf("linked version %q was not exposed unchanged: %q", Version, String())
	}
}
