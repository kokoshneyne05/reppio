package product

import "testing"

func TestReleaseVersion(t *testing.T) {
	orig := Commit
	defer func() { Commit = orig }()

	if orig != "" {
		want := "v" + Version + " (" + orig + ")"
		if got := ReleaseVersion(); got != want {
			t.Fatalf("injected ReleaseVersion() = %q, want %q", got, want)
		}
	}

	cases := []struct {
		commit string
		want   string
	}{
		{commit: "", want: "v" + Version},
		{commit: "5857e08", want: "v" + Version + " (5857e08)"},
		{commit: "5857e08-x", want: "v" + Version + " (5857e08-x)"},
	}
	for _, tc := range cases {
		Commit = tc.commit
		if got := ReleaseVersion(); got != tc.want {
			t.Errorf("Commit=%q: ReleaseVersion() = %q, want %q", tc.commit, got, tc.want)
		}
	}
}
