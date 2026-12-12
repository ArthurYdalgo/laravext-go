package laravext

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestTwoPagesCantShareARoute(t *testing.T) {
	_, err := parse(fstest.MapFS{
		"(guest)/login/page.tsx": {},
		"(app)/login/page.tsx":   {},
	}, defaults().Extensions, false)
	if err == nil || !strings.Contains(err.Error(), "/login") {
		t.Fatalf("got %v", err)
	}
}

func TestOnlyFilesWithTheExtensionsAreConventions(t *testing.T) {
	pages, err := parse(fstest.MapFS{
		"page.md":            {},
		"(app)/error.jsx":    {},
		"(app)/a/page.jsx":   {},
		"(app)/a/page.d.ts":  {},
		"(app)/a/mypage.jsx": {},
	}, []string{"jsx"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages[0].URI != "/a" || pages[0].Conventions.Error != "(app)/error.jsx" {
		t.Fatalf("got %+v", pages)
	}
}
