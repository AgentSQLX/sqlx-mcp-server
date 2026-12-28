package version

import "testing"

func TestVersion(t *testing.T) {
	if String() == "" || Number() == "" {
		t.Fatal("a build without a release has no name")
	}
	release = "v1.2.3"
	t.Cleanup(func() { release = "" })
	if String() != "v1.2.3" || Number() != "1.2.3" {
		t.Fatal(String(), Number())
	}
}
