package models

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// A fake key: no one's credential.
const fakeKey = "fake-list-models-key-0000111122223333"

// fakeVendor answers each path from replies, and keeps each request's path,
// query and the headers that carry a key.
type fakeVendor struct {
	*httptest.Server
	seen []string
}

func newFake(t *testing.T, replies map[string]string) *fakeVendor {
	f := &fakeVendor{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.seen = append(f.seen, r.URL.Path+"?"+r.URL.RawQuery+" auth="+r.Header.Get("Authorization"))
		b, ok := replies[r.URL.Path+"?"+r.URL.RawQuery]
		if !ok {
			b, ok = replies[r.URL.Path]
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(b, "status:") {
			code := map[string]int{"status:401": 401, "status:500": 500}[b]
			w.WriteHeader(code)
			w.Write([]byte(`{"error":{"message":"the key ` + fakeKey + ` is wrong"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(b))
	}))
	t.Cleanup(f.Close)
	return f
}

func ids(ms []Model) string {
	var s []string
	for _, m := range ms {
		if m.Label != "" {
			s = append(s, m.ID+"="+m.Label)
		} else {
			s = append(s, m.ID)
		}
	}
	return strings.Join(s, ",")
}

func TestOpenRouterWithAndWithoutKey(t *testing.T) {
	f := newFake(t, map[string]string{"/api/v1/models": `{"data":[{"id":"deepseek/deepseek-v4.1-flash","name":"DeepSeek: V4.1 Flash"}]}`})
	for _, key := range []string{fakeKey, ""} {
		ms, err := OpenRouter(context.Background(), f.Client(), f.URL+"/api", key)
		if err != nil || ids(ms) != "deepseek/deepseek-v4.1-flash=DeepSeek: V4.1 Flash" {
			t.Fatalf("%s %v", ids(ms), err)
		}
	}
	if !strings.Contains(f.seen[0], "auth=Bearer "+fakeKey) || !strings.HasSuffix(f.seen[1], "auth=") {
		t.Fatalf("headers: %v", f.seen)
	}
}

// A refused key, a vendor that fails, and a reply that is not the list give
// fixed words: never the vendor's body, which can quote the key.
func TestErrorsAreFixedWords(t *testing.T) {
	for reply, want := range map[string]error{"status:401": ErrRefused, "status:500": ErrUnreachable, "not json": ErrUnreadable} {
		f := newFake(t, map[string]string{"/api/v1/models": reply})
		_, err := OpenRouter(context.Background(), f.Client(), f.URL+"/api", fakeKey)
		if !errors.Is(err, want) || strings.Contains(err.Error(), fakeKey) {
			t.Fatalf("%s: %v", reply, err)
		}
	}
	if _, err := OpenRouter(context.Background(), http.DefaultClient, "http://127.0.0.1:1", fakeKey); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("unreachable: %v", err)
	}
}

// A redirect to another origin (here another port) is refused, so no key
// header reaches it, and the caller's client is left as it was. A redirect
// within the origin is followed.
func TestRedirectKeepsKeysInOrigin(t *testing.T) {
	var leaked []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = append(leaked, r.URL.Path+" auth="+r.Header.Get("Authorization")+" x-api-key="+r.Header.Get("X-Api-Key")+" x-goog-api-key="+r.Header.Get("X-Goog-Api-Key"))
		w.Write([]byte(`{"data":[],"models":[]}`))
	}))
	t.Cleanup(other.Close)
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/same/v1/models":
			http.Redirect(w, r, "/v1/models", http.StatusFound)
		case "/v1/models":
			w.Write([]byte(`{"data":[{"id":"m1"}]}`))
		case "/anthropic/v1/models":
			http.Redirect(w, r, other.URL+r.URL.RequestURI(), http.StatusTemporaryRedirect)
		default:
			http.Redirect(w, r, other.URL+r.URL.RequestURI(), http.StatusFound)
		}
	}))
	t.Cleanup(first.Close)
	c := first.Client()
	for name, list := range map[string]func(context.Context, *http.Client, string, string) ([]Model, error){
		"openrouter": OpenRouter, "anthropic": Anthropic, "openai": OpenAI, "gemini": Gemini,
	} {
		if _, err := list(context.Background(), c, first.URL+"/"+name, fakeKey); !errors.Is(err, ErrUnreachable) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if len(leaked) != 0 {
		t.Fatalf("the other origin was called: %v", leaked)
	}
	if c.CheckRedirect != nil {
		t.Fatal("the caller's client was changed")
	}
	if ms, err := OpenAI(context.Background(), c, first.URL+"/same", fakeKey); err != nil || ids(ms) != "m1" {
		t.Fatalf("same origin: %s %v", ids(ms), err)
	}
}

// One origin is one scheme, host and port, whatever their case and whether
// the default port is written.
func TestOrigin(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"https://api.example/v1/models", "https://api.example:443/v1/models?after_id=x", true},
		{"https://api.example/v1/models", "HTTPS://API.Example/v1", true},
		{"http://127.0.0.1/a", "http://127.0.0.1:80/b", true},
		{"https://[::1]/a", "https://[::1]:443/b", true},
		{"https://[FE80::1%25eth0]/a", "https://[fe80::1%25eth0]:443/b", true},
		{"https://[fe80::1%25eth0]/a", "https://[fe80::1%25ETH0]/a", false},
		{"https://api.example/a", "http://api.example/a", false},
		{"https://api.example/a", "https://api.example:8443/a", false},
		{"https://api.example/a", "https://api.example.evil/a", false},
		{"https://api.example/a", "https://sub.api.example/a", false},
		{"http://127.0.0.1:1/a", "http://127.0.0.1:2/a", false},
	} {
		a, err := url.Parse(c.a)
		if err != nil {
			t.Fatal(err)
		}
		b, err := url.Parse(c.b)
		if err != nil {
			t.Fatal(err)
		}
		if got := origin(a) == origin(b); got != c.same {
			t.Errorf("%s and %s: same origin %v, want %v", c.a, c.b, got, c.same)
		}
	}
}

// Only "id<TAB>label" lines are read from a harness's own listing.
func TestLines(t *testing.T) {
	out := "Signed in as someone@example.com\n\ngemini-3.8-flash-medium\tGemini 3.8 Flash (Medium)\r\ngemini-4-argon-medium\tGemini 4 Argon\n" +
		"no tab here\n\tno id\nbad id\tx\ngemini-4-argon-medium\tagain\n"
	if got := ids(Lines([]byte(out))); got != "gemini-3.8-flash-medium=Gemini 3.8 Flash (Medium),gemini-4-argon-medium=Gemini 4 Argon" {
		t.Fatalf("%s", got)
	}
}

func TestCacheFetchesHourlyOrOnDemand(t *testing.T) {
	now := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	c := &Cache{Now: func() time.Time { return now }}
	calls := 0
	var fail error
	fetch := func() ([]Model, error) {
		calls++
		if fail != nil {
			return nil, fail
		}
		return []Model{{ID: "m" + string(rune('0'+calls))}}, nil
	}
	l := c.Get("api/claude", FromAPI, false, fetch)
	if calls != 1 || ids(l.Models) != "m1" || l.FetchedAt == nil || !l.FetchedAt.Equal(now) || l.Source != FromAPI {
		t.Fatalf("first: %+v", l)
	}
	now = now.Add(59 * time.Minute)
	if l = c.Get("api/claude", FromAPI, false, fetch); calls != 1 || ids(l.Models) != "m1" {
		t.Fatalf("within the hour: %d %+v", calls, l)
	}
	if l = c.Get("api/claude", FromAPI, true, fetch); calls != 2 || ids(l.Models) != "m2" {
		t.Fatalf("on demand: %d %+v", calls, l)
	}
	now = now.Add(MaxAge)
	fail = ErrUnreachable
	if l = c.Get("api/claude", FromAPI, false, fetch); calls != 3 || ids(l.Models) != "m2" || l.Error != ErrUnreachable.Error() {
		t.Fatalf("a failed fetch keeps the list: %+v", l)
	}
	c.Forget("api/")
	if l = c.Get("api/claude", FromAPI, false, fetch); calls != 4 || len(l.Models) != 0 || l.FetchedAt != nil || l.Error == "" {
		t.Fatalf("forgotten, failing: %+v", l)
	}
	fail = nil
	if l = c.Get("api/claude", FromAPI, false, fetch); calls != 5 || ids(l.Models) != "m5" {
		t.Fatalf("a failed first fetch is tried again: %+v", l)
	}
}

// Anthropic's and the Gemini API's lists are read page by page, with the
// key in the header each vendor reads and never in the query; the Gemini
// list keeps only models that take generateContent, without "models/".
func TestVendorListsFollowPages(t *testing.T) {
	var seen []string
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path+"?"+r.URL.RawQuery+" x-api-key="+r.Header.Get("X-Api-Key")+" goog="+r.Header.Get("X-Goog-Api-Key"))
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/v1/models" && q.Get("after_id") == "":
			w.Write([]byte(`{"data":[{"id":"claude-a","display_name":"A"}],"has_more":true,"last_id":"claude-a"}`))
		case r.URL.Path == "/v1/models" && q.Get("after_id") == "claude-a":
			w.Write([]byte(`{"data":[{"id":"claude-b"}],"has_more":false,"last_id":"claude-b"}`))
		case r.URL.Path == "/v1beta/models" && q.Get("pageToken") == "":
			w.Write([]byte(`{"models":[{"name":"models/gemini-a","supportedGenerationMethods":["generateContent"]}],"nextPageToken":"p2"}`))
		case r.URL.Path == "/v1beta/models" && q.Get("pageToken") == "p2":
			w.Write([]byte(`{"models":[{"name":"models/embed-b","supportedGenerationMethods":["embedContent"]},{"name":"models/gemini-c","displayName":"C","supportedGenerationMethods":["generateContent"]}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer f.Close()
	ms, err := Anthropic(context.Background(), f.Client(), f.URL, fakeKey)
	if err != nil || len(ms) != 2 || ms[0] != (Model{ID: "claude-a", Label: "A"}) || ms[1].ID != "claude-b" {
		t.Fatalf("anthropic: %v %v", ms, err)
	}
	ms, err = Gemini(context.Background(), f.Client(), f.URL, fakeKey)
	if err != nil || len(ms) != 2 || ms[0].ID != "gemini-a" || ms[1] != (Model{ID: "gemini-c", Label: "C"}) {
		t.Fatalf("gemini: %v %v", ms, err)
	}
	for _, s := range seen {
		if strings.Contains(s, "?"+fakeKey) || strings.Contains(s, "key="+fakeKey+"&") || (!strings.Contains(s, "x-api-key="+fakeKey) && !strings.Contains(s, "goog="+fakeKey)) {
			t.Errorf("call %s", s)
		}
	}
	if len(seen) != 4 {
		t.Errorf("calls %v", seen)
	}
}
