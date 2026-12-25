package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// get writes files, by slash-separated name, into a directory of their own and
// asks the handler serving it for url.
func get(t *testing.T, files map[string]string, url string) *httptest.ResponseRecorder {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	htmlInjector(dir).ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
	return w
}

func TestInjectsBeforeLastBody(t *testing.T) {
	// The first </body> is text in a script, not the end of the page.
	head := "<html><body><script>var s = '</body>';</script><p>a</p>"
	tail := "</body></html>\n"
	w := get(t, map[string]string{"page.html": head + tail}, "/page.html")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d, want %d", w.Code, http.StatusOK)
	}
	// The whole page is compared, so the script is there only once.
	if got, want := w.Body.String(), head+liveReloadScript+tail; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAppendsWithoutBody(t *testing.T) {
	page := "<p>a</p>\n"
	w := get(t, map[string]string{"page.html": page}, "/page.html")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d, want %d", w.Code, http.StatusOK)
	}
	if got, want := w.Body.String(), page+liveReloadScript; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestServesIndex(t *testing.T) {
	files := map[string]string{
		"index.html":       "<body>top</body>",
		"rules/index.html": "<body>rules</body>",
	}
	cases := map[string]string{
		"/":       "<body>top" + liveReloadScript + "</body>",
		"/rules/": "<body>rules" + liveReloadScript + "</body>",
	}
	for url, want := range cases {
		w := get(t, files, url)
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d, want %d", url, w.Code, http.StatusOK)
		}
		if got := w.Body.String(); got != want {
			t.Errorf("%s: got %q, want %q", url, got, want)
		}
	}
}

func TestLeavesOtherFilesAlone(t *testing.T) {
	// Each holds what would draw the script into an HTML page.
	files := map[string]string{
		"draw.js":   "var end = '</body>';\n",
		"livw.css":  "/* </body> */\n",
		"data.json": `{"html":"</body>"}`,
	}
	for name, want := range files {
		w := get(t, files, "/"+name)
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d, want %d", name, w.Code, http.StatusOK)
		}
		if got := w.Body.String(); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

func TestMissingPageIsNotFound(t *testing.T) {
	files := map[string]string{"index.html": "<body></body>"}
	for _, url := range []string{"/missing.html", "/missing/", "/missing.js", "/missing"} {
		if w := get(t, files, url); w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want %d", url, w.Code, http.StatusNotFound)
		}
	}
}

func TestFolderWithoutIndexIsNotFound(t *testing.T) {
	files := map[string]string{
		"index.html": "<body></body>",
		"js/app.js":  "console.log(1)",
	}
	w := get(t, files, "/js/")
	if w.Code != http.StatusNotFound {
		t.Errorf("status %d, want %d", w.Code, http.StatusNotFound)
	}
	if body := w.Body.String(); strings.Contains(body, "app.js") {
		t.Errorf("body lists the folder: %q", body)
	}
}
