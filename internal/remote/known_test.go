package remote

import (
	"slices"
	"testing"
)

func TestKnownLookupNamesTheLineSshChecks(t *testing.T) {
	for _, tc := range []struct {
		config, name string
	}{
		{"hostname build-box.lan\nport 22\nhostkeyalias none\n", "build-box.lan"},
		{"hostname 10.0.0.7\nport 2222\n", "[10.0.0.7]:2222"},
		{"hostname 10.0.0.7\nport 22\nhostkeyalias laptop\n", "laptop"},
	} {
		if name, _ := knownLookup(tc.config, "/srv/u"); name != tc.name {
			t.Errorf("%q: name %q, want %q", tc.config, name, tc.name)
		}
	}
	_, files := knownLookup("hostname desk\nuserknownhostsfile ~/.ssh/known_hosts ~/.ssh/known_hosts2\nglobalknownhostsfile /etc/ssh/ssh_known_hosts none\n", "/srv/u")
	want := []string{"/srv/u/.ssh/known_hosts", "/srv/u/.ssh/known_hosts2", "/etc/ssh/ssh_known_hosts"}
	if !slices.Equal(files, want) {
		t.Errorf("files %q, want %q", files, want)
	}
}

func TestFoundKeysSkipsRevokedAndCertificateAuthorities(t *testing.T) {
	out := `# Host desk found: line 1
desk ED25519 SHA256:/HafnnNMHHCh/kGc/fP+XWbSUIA2nhx9ZOJRz1xxUeY
# Host desk found: line 3 REVOKED
desk ED25519 SHA256:aWV5QfaPA/JhZS2T87GOApCdnI5+kFRn44BALdOvte4
# Host desk found: line 4 CA
desk ED25519 SHA256:aWV5QfaPA/JhZS2T87GOApCdnI5+kFRn44BALdOvte4
# Host desk found: line 5
desk RSA SHA256:A8onn3wwIpt6CRu/pplxzFd98kS/xePh4b8ntp2XC0Q
`
	want := []string{"SHA256:/HafnnNMHHCh/kGc/fP+XWbSUIA2nhx9ZOJRz1xxUeY", "SHA256:A8onn3wwIpt6CRu/pplxzFd98kS/xePh4b8ntp2XC0Q"}
	if got := foundKeys(out); !slices.Equal(got, want) {
		t.Fatalf("keys %q, want %q", got, want)
	}
}
