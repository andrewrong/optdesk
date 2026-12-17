package main

import (
	"net/http"
	"strings"
	"testing"
)

// covers: A4
func TestGlossaryRouteRegistered(t *testing.T) {
	t.Parallel()
	f, ok := pageFamilyOfRoute("glossary")
	if !ok || f.name != "glossary_page" || f.build == nil || f.named == nil {
		t.Fatalf("glossary family = %+v, ok %v", f, ok)
	}
	a, _ := testApp(t, "")
	h := siteHandler(a, fakeClock{postNow}, "", siteReaders{}, echoHandler, http.NotFoundHandler())
	rec := settingsGet(t, h, http.MethodGet, "/glossary")
	if rec.Code != http.StatusOK {
		t.Fatalf("/glossary: %d %.200q", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"title":"术语表"`) {
		t.Fatalf("no title: %.300q", rec.Body)
	}
	validateValuationDoc(t, rec.Body.Bytes(), "page.glossary_page.v1.json")
}
