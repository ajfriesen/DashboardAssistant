package main

import (
	"encoding/json"

	"dashboard-assistant-licensed/immich"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The on-screen pages read their words from web/i18n.json. A key missing in
// one language shows up as the bare key on a screen nobody tests in that
// language, so the shape is checked here instead.

func loadStrings(t *testing.T) map[string]map[string]string {
	t.Helper()
	b, err := webFS.ReadFile("web/i18n.json")
	if err != nil {
		t.Fatalf("read web/i18n.json: %v", err)
	}
	var s map[string]map[string]string
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatalf("parse web/i18n.json: %v", err)
	}
	return s
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var placeholder = regexp.MustCompile(`\{\w+\}`)

func TestEveryLanguageHasEveryString(t *testing.T) {
	s := loadStrings(t)
	en, de := s["en"], s["de"]
	if len(en) == 0 || len(de) == 0 {
		t.Fatalf("want English and German strings, got %d and %d", len(en), len(de))
	}
	if got, want := strings.Join(keysOf(de), " "), strings.Join(keysOf(en), " "); got != want {
		t.Errorf("German keys differ from English:\n de: %s\n en: %s", got, want)
	}
	for k, text := range en {
		a := placeholder.FindAllString(text, -1)
		b := placeholder.FindAllString(de[k], -1)
		sort.Strings(a)
		sort.Strings(b)
		if strings.Join(a, ",") != strings.Join(b, ",") {
			t.Errorf("%s: placeholders %v in English, %v in German", k, a, b)
		}
	}
}

// What a page asks for: data-i18n* attributes and t("…") calls.
// A t() call with a key built at run time ("info." + field) is not matched;
// those keys are listed in the page and checked by name below.
var usedKey = regexp.MustCompile(`data-i18n(?:-html|-aria|-alt)?="([^"]+)"|\bt\("([^"]+)"[,)]`)

func TestPagesUseOnlyKnownStrings(t *testing.T) {
	en := loadStrings(t)["en"]
	pages := map[string][]byte{"licensed/immich/immich.html": immich.Page()}
	for _, page := range []string{"web/waiting.html", "web/sponsor.html"} {
		b, err := webFS.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		pages[page] = b
	}
	for page, b := range pages {
		html := string(b)
		if !strings.Contains(html, `<script src="/i18n.js"></script>`) {
			t.Errorf("%s does not load /i18n.js", page)
		}
		used := usedKey.FindAllStringSubmatch(html, -1)
		if len(used) == 0 {
			t.Errorf("%s uses no strings from web/i18n.json", page)
		}
		if page == "web/sponsor.html" {
			for _, f := range []string{"name", "hostname", "mac", "ip", "machine_id", "node_id", "model", "serial", "version", "ha_url", "api_url"} {
				if !strings.Contains(html, `"`+f+`"`) {
					t.Errorf("%s no longer lists info field %q", page, f)
				}
				used = append(used, []string{"", "info." + f, ""})
			}
		}
		for _, m := range used {
			key := m[1] + m[2]
			if _, ok := en[key]; !ok {
				t.Errorf("%s uses %q, which web/i18n.json does not have", page, key)
			}
		}
	}
}

func TestI18nScriptCarriesTheStrings(t *testing.T) {
	rec := httptest.NewRecorder()
	handleI18nScript(rec, httptest.NewRequest("GET", "/i18n.js", nil))
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Errorf("content type %q", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"waiting.title_offline"`) || !strings.Contains(body, "Warte auf ein Netzwerk") {
		t.Errorf("the script does not carry the string table")
	}
}
